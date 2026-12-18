package dv

import (
	"fmt"
	"math/rand/v2"
	"testing"

	"ptdsim/internal/router"
	"ptdsim/internal/sim"
)

type sent struct {
	to  router.NodeID
	msg *Update
}

type timer struct {
	delay sim.Time
	tag   int
}

// fakeEnv records what the router does, without a scheduler or network.
type fakeEnv struct {
	neighbors []router.Neighbor
	sent      []sent
	timers    []timer
	rng       *rand.Rand
}

func (e *fakeEnv) Now() sim.Time                { return 0 }
func (e *fakeEnv) Neighbors() []router.Neighbor { return e.neighbors }
func (e *fakeEnv) Rand() *rand.Rand             { return e.rng }
func (e *fakeEnv) SetTimer(d sim.Time, tag int) { e.timers = append(e.timers, timer{d, tag}) }
func (e *fakeEnv) Send(to router.NodeID, m router.Message) {
	e.sent = append(e.sent, sent{to, m.(*Update)})
}

func newFake(neighbors ...router.Neighbor) *fakeEnv {
	return &fakeEnv{neighbors: neighbors, rng: rand.New(rand.NewPCG(1, 2))}
}

func vec(entries ...int) *Update {
	u := &Update{}
	for i := 0; i+1 < len(entries); i += 2 {
		u.Entries = append(u.Entries, Entry{Dest: router.NodeID(entries[i]), Metric: entries[i+1]})
	}
	return u
}

func route(hop router.NodeID, metric int) router.Route {
	return router.Route{NextHop: hop, Metric: metric}
}

func TestStartLearnsNeighborsAndArmsTimer(t *testing.T) {
	env := newFake(router.Neighbor{ID: 1, Cost: 2}, router.Neighbor{ID: 3, Cost: 5})
	r := New(0, DefaultConfig())
	r.Start(env)
	tab := r.Table()
	if len(tab) != 2 || tab[1] != route(1, 2) || tab[3] != route(3, 5) {
		t.Fatalf("table after start = %v", tab)
	}
	if len(env.timers) != 1 || env.timers[0].tag != tagPeriodic ||
		env.timers[0].delay < 0 || env.timers[0].delay >= 30000 {
		t.Fatalf("timers = %v, want one periodic timer in [0, 30000)", env.timers)
	}
	if len(env.sent) != 0 {
		t.Fatalf("naive DV must not send on start, sent %v", env.sent)
	}
}

func TestPeriodicUpdateSendsSortedVectorToAllNeighbors(t *testing.T) {
	env := newFake(router.Neighbor{ID: 0, Cost: 1}, router.Neighbor{ID: 4, Cost: 1})
	r := New(2, DefaultConfig())
	r.Start(env)
	r.OnMessage(4, vec(3, 1, 4, 0))
	r.OnTimer(tagPeriodic)
	if len(env.sent) != 2 || env.sent[0].to != 0 || env.sent[1].to != 4 {
		t.Fatalf("sent = %v", env.sent)
	}
	if got := env.sent[0].msg.String(); got != "DV[0:1 2:0 3:2 4:1]" {
		t.Fatalf("vector = %s", got)
	}
	if size := env.sent[0].msg.SizeBytes(); size != HeaderBytes+4*EntryBytes {
		t.Fatalf("size = %d", size)
	}
	if last := env.timers[len(env.timers)-1]; last.delay != 30000 {
		t.Fatalf("timer re-armed with %d, want 30000", last.delay)
	}
}

func TestBellmanFordPicksCheapestPath(t *testing.T) {
	// Router 0 with neighbors 1 (cost 1) and 2 (cost 4).
	env := newFake(router.Neighbor{ID: 1, Cost: 1}, router.Neighbor{ID: 2, Cost: 4})
	r := New(0, DefaultConfig())
	r.Start(env)
	r.OnMessage(1, vec(1, 0, 2, 1, 3, 5)) // 1 reaches 2 at 1, 3 at 5 (total 6)
	r.OnMessage(2, vec(2, 0, 3, 1))       // 2 reaches 3 at 1 (total 5, wins)
	tab := r.Table()
	want := map[router.NodeID]router.Route{1: route(1, 1), 2: route(1, 2), 3: route(2, 5)}
	if fmt.Sprint(tab) != fmt.Sprint(want) {
		t.Fatalf("table = %v, want %v", tab, want)
	}
}

func TestTieGoesToLowestNeighborID(t *testing.T) {
	env := newFake(router.Neighbor{ID: 5, Cost: 1}, router.Neighbor{ID: 2, Cost: 1})
	r := New(0, DefaultConfig())
	r.Start(env)
	r.OnMessage(5, vec(9, 3))
	r.OnMessage(2, vec(9, 3))
	if got := r.Table()[9]; got != route(2, 4) {
		t.Fatalf("route to 9 = %v, want via 2", got)
	}
}

func TestLinkDownForgetsNeighborVector(t *testing.T) {
	env := newFake(router.Neighbor{ID: 1, Cost: 1}, router.Neighbor{ID: 2, Cost: 1})
	r := New(0, DefaultConfig())
	r.Start(env)
	r.OnMessage(1, vec(3, 1))
	r.OnMessage(2, vec(3, 2))
	r.OnLinkChange(1, false, 1)
	tab := r.Table()
	if tab[3] != route(2, 3) {
		t.Fatalf("route to 3 = %v, want via 2 metric 3", tab[3])
	}
	if tab[1] != route(router.NoRoute, 16) {
		t.Fatalf("route to 1 = %v, want unreachable", tab[1])
	}
	r.OnLinkChange(1, true, 7)
	if tab := r.Table(); tab[1] != route(1, 7) {
		t.Fatalf("route to 1 after link up = %v, want via 1 metric 7", tab[1])
	}
}

func TestMetricIsCappedAtInfinity(t *testing.T) {
	cfg := Config{Infinity: 10, PeriodMs: 1000}
	env := newFake(router.Neighbor{ID: 1, Cost: 3})
	r := New(0, cfg)
	r.Start(env)
	r.OnMessage(1, vec(2, 8, 3, 10, 4, 6))
	tab := r.Table()
	if tab[2] != route(router.NoRoute, 10) || tab[3] != route(router.NoRoute, 10) {
		t.Fatalf("table = %v, want 2 and 3 unreachable at 10", tab)
	}
	if tab[4] != route(1, 9) {
		t.Fatalf("route to 4 = %v, want via 1 metric 9", tab[4])
	}
}

func TestIgnoresMessagesFromDownNeighbor(t *testing.T) {
	env := newFake(router.Neighbor{ID: 1, Cost: 1})
	r := New(0, DefaultConfig())
	r.Start(env)
	r.OnLinkChange(1, false, 1)
	r.OnMessage(1, vec(5, 1))
	if _, ok := r.Table()[5]; ok {
		t.Fatal("learned a route from a neighbor whose link is down")
	}
}

func TestConfigValidate(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatal(err)
	}
	for _, c := range []Config{{Infinity: 1, PeriodMs: 1}, {Infinity: 16, PeriodMs: 0}} {
		if c.Validate() == nil {
			t.Errorf("%+v: expected an error", c)
		}
	}
}
