package net

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"ptdsim/internal/sim"
)

type seqMsg struct{ n int }

func (m seqMsg) SizeBytes() int { return 8 }
func (m seqMsg) String() string { return fmt.Sprintf("m%d", m.n) }

type delivery struct {
	at       sim.Time
	to, from NodeID
	n        int
}

type linkEvent struct {
	at             sim.Time
	node, neighbor NodeID
	up             bool
	cost           int
}

type recorder struct {
	sched *sim.Scheduler
	got   []delivery
	links []linkEvent
}

func (r *recorder) Deliver(to, from NodeID, msg Message) {
	r.got = append(r.got, delivery{r.sched.Now(), to, from, msg.(seqMsg).n})
}

func (r *recorder) LinkChanged(node, neighbor NodeID, up bool, cost int) {
	r.links = append(r.links, linkEvent{r.sched.Now(), node, neighbor, up, cost})
}

func setup(t *testing.T, topo *Topology, seed uint64) (*sim.Scheduler, *Network, *recorder) {
	t.Helper()
	if err := topo.Validate(); err != nil {
		t.Fatal(err)
	}
	s := sim.NewScheduler()
	n := New(s, topo, seed)
	r := &recorder{sched: s}
	n.SetHandler(r)
	return s, n, r
}

func pair(spec LinkSpec) *Topology {
	spec.A, spec.B = 0, 1
	if spec.Cost == 0 {
		spec.Cost = 1
	}
	return &Topology{Nodes: 2, Links: []LinkSpec{spec}}
}

func TestParseTopology(t *testing.T) {
	src := `{"nodes": 3, "names": ["A","B","C"], "links": [
		{"a": 0, "b": 1, "delayMs": 10},
		{"a": 1, "b": 2, "cost": 4, "delayMs": 5, "jitterMs": 3, "loss": 0.25}]}`
	topo, err := ParseTopology(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if topo.Nodes != 3 || len(topo.Links) != 2 {
		t.Fatalf("got %+v", topo)
	}
	if topo.Links[0].Cost != 1 {
		t.Errorf("missing cost should default to 1, got %d", topo.Links[0].Cost)
	}
	want := LinkSpec{A: 1, B: 2, Cost: 4, DelayMs: 5, JitterMs: 3, Loss: 0.25}
	if topo.Links[1] != want {
		t.Errorf("link 1 = %+v, want %+v", topo.Links[1], want)
	}
	if topo.Name(2) != "C" {
		t.Errorf("Name(2) = %q", topo.Name(2))
	}
}

func TestParseTopologyErrors(t *testing.T) {
	cases := map[string]string{
		"unknown key":      `{"nodes": 2, "links": [{"a": 0, "b": 1, "delay": 5}]}`,
		"no nodes":         `{"nodes": 0, "links": []}`,
		"missing endpoint": `{"nodes": 2, "links": [{"a": 0}]}`,
		"out of range":     `{"nodes": 2, "links": [{"a": 0, "b": 2}]}`,
		"negative node":    `{"nodes": 2, "links": [{"a": -1, "b": 1}]}`,
		"self loop":        `{"nodes": 2, "links": [{"a": 1, "b": 1}]}`,
		"duplicate":        `{"nodes": 2, "links": [{"a": 0, "b": 1}, {"a": 1, "b": 0}]}`,
		"zero cost":        `{"nodes": 2, "links": [{"a": 0, "b": 1, "cost": 0}]}`,
		"negative delay":   `{"nodes": 2, "links": [{"a": 0, "b": 1, "delayMs": -1}]}`,
		"loss above one":   `{"nodes": 2, "links": [{"a": 0, "b": 1, "loss": 1.5}]}`,
		"names count":      `{"nodes": 2, "names": ["A"], "links": []}`,
		"duplicate names":  `{"nodes": 2, "names": ["A", "A"], "links": []}`,
		"not json":         `nodes: 2`,
	}
	for name, src := range cases {
		if _, err := ParseTopology(strings.NewReader(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func line(n, cost int) *Topology {
	t := &Topology{Nodes: n}
	for i := 0; i+1 < n; i++ {
		t.Links = append(t.Links, LinkSpec{A: NodeID(i), B: NodeID(i + 1), Cost: cost})
	}
	return t
}

func TestCheckInfinity(t *testing.T) {
	// Line A-B-C: diameter 2, any route at most 2.
	if w, err := line(3, 1).CheckInfinity(16); err != nil || w != "" {
		t.Errorf("line3, inf 16: warning %q, err %v", w, err)
	}
	// A line of 20 nodes has a 19-hop route, so 16 is too small.
	if _, err := line(20, 1).CheckInfinity(16); err == nil {
		t.Error("line20, inf 16: expected an error")
	}
	if _, err := line(20, 1).CheckInfinity(20); err != nil {
		t.Errorf("line20, inf 20: %v", err)
	}
	// Ring of 10: diameter 5, but after one failure a route can take 9 hops.
	ring := line(10, 1)
	ring.Links = append(ring.Links, LinkSpec{A: 9, B: 0, Cost: 1})
	if d := ring.Diameter(); d != 5 {
		t.Errorf("ring10 diameter = %d, want 5", d)
	}
	if w, err := ring.CheckInfinity(8); err != nil || w == "" {
		t.Errorf("ring10, inf 8: want a warning and no error, got %q, %v", w, err)
	}
	// Costs count, not hops.
	if _, err := line(3, 10).CheckInfinity(16); err == nil {
		t.Error("line3 with cost 10, inf 16: expected an error (route cost 20)")
	}
}

func TestDeliveryAfterDelay(t *testing.T) {
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 25}), 1)
	s.RunUntil(100)
	n.Send(0, 1, seqMsg{1})
	n.Send(1, 0, seqMsg{2})
	for s.Step() {
	}
	want := []delivery{{125, 1, 0, 1}, {125, 0, 1, 2}}
	if fmt.Sprint(r.got) != fmt.Sprint(want) {
		t.Fatalf("got %v, want %v", r.got, want)
	}
	st := n.Stats()
	if st.Sent != 2 || st.Delivered != 2 || st.BytesSent != 16 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestLossRateMatchesProbability(t *testing.T) {
	for _, p := range []float64{0, 0.05, 0.2, 0.5, 1} {
		s, n, r := setup(t, pair(LinkSpec{DelayMs: 1, Loss: p}), 3)
		const total = 20000
		for i := 0; i < total; i++ {
			n.Send(0, 1, seqMsg{i})
		}
		for s.Step() {
		}
		lost := float64(total-len(r.got)) / total
		// 4 standard deviations of a binomial proportion, plus a little slack.
		tol := 4*math.Sqrt(p*(1-p)/total) + 1e-9
		if math.Abs(lost-p) > tol {
			t.Errorf("p=%v: measured loss %.4f, tolerance %.4f", p, lost, tol)
		}
		if st := n.Stats(); st.Lost+st.Delivered != total {
			t.Errorf("p=%v: lost %d + delivered %d != %d", p, st.Lost, st.Delivered, total)
		}
	}
}

func TestSendOnDownLinkIsDropped(t *testing.T) {
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 5}), 1)
	if err := n.SetLinkUp(0, 1, false); err != nil {
		t.Fatal(err)
	}
	if n.Send(0, 1, seqMsg{1}) {
		t.Fatal("Send on a down link reported success")
	}
	for s.Step() {
	}
	if len(r.got) != 0 || n.Stats().DroppedDown != 1 {
		t.Fatalf("got %v, stats %+v", r.got, n.Stats())
	}
	if len(n.Neighbors(0)) != 0 {
		t.Fatal("Neighbors lists a down link")
	}
}

func TestMessageInFlightIsLostWhenLinkGoesDown(t *testing.T) {
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 10}), 1)
	n.Send(0, 1, seqMsg{1})
	s.At(5, "down", func() { n.SetLinkUp(0, 1, false) })
	for s.Step() {
	}
	if len(r.got) != 0 || n.Stats().LostInFlight != 1 {
		t.Fatalf("got %v, stats %+v", r.got, n.Stats())
	}
}

func TestMessageInFlightIsLostWhenLinkFlaps(t *testing.T) {
	// Down and up again before arrival: the epoch differs, so it is lost,
	// while a message sent after the link came back is delivered.
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 10}), 1)
	n.Send(0, 1, seqMsg{1})
	s.At(3, "down", func() { n.SetLinkUp(0, 1, false) })
	s.At(4, "up", func() { n.SetLinkUp(0, 1, true) })
	s.At(5, "send", func() { n.Send(0, 1, seqMsg{2}) })
	for s.Step() {
	}
	if len(r.got) != 1 || r.got[0].n != 2 || r.got[0].at != 15 {
		t.Fatalf("got %v, want only m2 at 15", r.got)
	}
	if n.Link(0, 1).Epoch() != 2 {
		t.Fatalf("epoch = %d, want 2", n.Link(0, 1).Epoch())
	}
}

func TestFIFOWithJitter(t *testing.T) {
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 10, JitterMs: 50}), 9)
	const total = 2000
	for i := 0; i < total; i++ {
		i := i
		s.At(sim.Time(i), "send", func() { n.Send(0, 1, seqMsg{i}) })
	}
	for s.Step() {
	}
	if len(r.got) != total {
		t.Fatalf("delivered %d of %d", len(r.got), total)
	}
	for i, d := range r.got {
		if d.n != i {
			t.Fatalf("delivery %d carried message %d: order not preserved", i, d.n)
		}
		if i > 0 && d.at < r.got[i-1].at {
			t.Fatalf("delivery %d at %d is earlier than the previous one", i, d.at)
		}
		if d.at < sim.Time(d.n)+10 {
			t.Fatalf("message %d delivered at %d, before its minimum delay", d.n, d.at)
		}
	}
}

func TestLinkChangeNotifiesBothEndsAtOnce(t *testing.T) {
	s, n, r := setup(t, pair(LinkSpec{DelayMs: 1, Cost: 3}), 1)
	s.At(7, "down", func() { n.SetLinkUp(0, 1, false) })
	s.At(8, "down again", func() { n.SetLinkUp(0, 1, false) }) // no-op
	s.At(9, "up", func() { n.SetLinkUp(1, 0, true) })
	s.At(10, "cost", func() { n.SetLinkCost(0, 1, 5) })
	for s.Step() {
	}
	want := []linkEvent{
		{7, 0, 1, false, 3}, {7, 1, 0, false, 3},
		{9, 0, 1, true, 3}, {9, 1, 0, true, 3},
		{10, 0, 1, true, 5}, {10, 1, 0, true, 5},
	}
	if fmt.Sprint(r.links) != fmt.Sprint(want) {
		t.Fatalf("got %v\nwant %v", r.links, want)
	}
	if err := n.SetLinkUp(0, 0, false); err == nil {
		t.Error("expected an error for a missing link")
	}
}

func TestNeighborsSortedAndUpOnly(t *testing.T) {
	topo := &Topology{Nodes: 4, Links: []LinkSpec{
		{A: 0, B: 3, Cost: 3}, {A: 0, B: 1, Cost: 1}, {A: 2, B: 0, Cost: 2},
	}}
	_, n, _ := setup(t, topo, 1)
	if got := fmt.Sprint(n.Neighbors(0)); got != "[{1 1} {2 2} {3 3}]" {
		t.Fatalf("Neighbors(0) = %s", got)
	}
	n.SetLinkUp(0, 2, false)
	if got := fmt.Sprint(n.Neighbors(0)); got != "[{1 1} {3 3}]" {
		t.Fatalf("Neighbors(0) after 0-2 down = %s", got)
	}
}

// Draws on one link must not depend on traffic on another link.
func TestLinkStreamsAreIndependent(t *testing.T) {
	topo := &Topology{Nodes: 3, Links: []LinkSpec{
		{A: 0, B: 1, Cost: 1, DelayMs: 1, Loss: 0.5},
		{A: 1, B: 2, Cost: 1, DelayMs: 1, Loss: 0.5},
	}}
	pattern := func(extra bool) string {
		s, n, r := setup(t, topo, 11)
		for i := 0; i < 200; i++ {
			if extra {
				n.Send(1, 2, seqMsg{-1})
			}
			n.Send(0, 1, seqMsg{i})
		}
		for s.Step() {
		}
		var b strings.Builder
		for _, d := range r.got {
			if d.to == 1 {
				fmt.Fprintf(&b, "%d,", d.n)
			}
		}
		return b.String()
	}
	if pattern(false) != pattern(true) {
		t.Fatal("traffic on link 1-2 changed the losses on link 0-1")
	}
}
