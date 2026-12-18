package dv_test

import (
	"fmt"
	"testing"

	"ptdsim/internal/net"
	"ptdsim/internal/router"
	"ptdsim/internal/router/dv"
	"ptdsim/internal/runner"
	"ptdsim/internal/sim"
)

const (
	A, B, C, D = 0, 1, 2, 3
	none       = router.NoRoute
)

func r(hop router.NodeID, metric int) router.Route {
	return router.Route{NextHop: hop, Metric: metric}
}

type tables map[router.NodeID]map[router.NodeID]router.Route

func checkTables(t *testing.T, s *runner.Sim, want tables) {
	t.Helper()
	for node, wt := range want {
		got := s.Routers[node].Table()
		if fmt.Sprint(got) != fmt.Sprint(wt) {
			t.Errorf("router %d: table %v, want %v", node, got, wt)
		}
	}
}

func newSim(t *testing.T, topo *net.Topology, seed uint64) *runner.Sim {
	t.Helper()
	if err := topo.Validate(); err != nil {
		t.Fatal(err)
	}
	s, err := runner.New(runner.Options{Topology: topo, DV: dv.DefaultConfig(), Seed: seed})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func linear3() *net.Topology {
	return &net.Topology{Nodes: 3, Links: []net.LinkSpec{
		{A: A, B: B, Cost: 1, DelayMs: 10},
		{A: B, B: C, Cost: 1, DelayMs: 10},
	}}
}

// Hand calculation for A-B-C with unit costs:
// A: B via B (1), C via B (2); B: A via A (1), C via C (1); C: A via B (2), B via B (1).
func TestConvergesOnLinear3(t *testing.T) {
	for seed := uint64(1); seed <= 10; seed++ {
		s := newSim(t, linear3(), seed)
		// Two periods are enough for a diameter of 2.
		s.RunUntil(2 * 30000)
		checkTables(t, s, tables{
			A: {B: r(B, 1), C: r(B, 2)},
			B: {A: r(A, 1), C: r(C, 1)},
			C: {A: r(B, 2), B: r(B, 1)},
		})
	}
}

// Weighted topology where the direct link is not the shortest path:
//
//	A -1- B -2- C -1- D,  plus A -5- C
//
// A: B via B 1, C via B 3, D via B 4
// B: A via A 1, C via C 2, D via C 3
// C: A via B 3, B via B 2, D via D 1
// D: A via C 4, B via C 3, C via C 1
func TestConvergesOnWeighted4(t *testing.T) {
	topo := &net.Topology{Nodes: 4, Links: []net.LinkSpec{
		{A: A, B: B, Cost: 1, DelayMs: 10},
		{A: B, B: C, Cost: 2, DelayMs: 10},
		{A: C, B: D, Cost: 1, DelayMs: 10},
		{A: A, B: C, Cost: 5, DelayMs: 10},
	}}
	want := tables{
		A: {B: r(B, 1), C: r(B, 3), D: r(B, 4)},
		B: {A: r(A, 1), C: r(C, 2), D: r(C, 3)},
		C: {A: r(B, 3), B: r(B, 2), D: r(D, 1)},
		D: {A: r(C, 4), B: r(C, 3), C: r(C, 1)},
	}
	s := newSim(t, topo, 5)
	s.RunUntil(5 * 30000)
	checkTables(t, s, want)

	// Raising B-C to 10 makes A-C (5) the better way between the halves.
	if err := s.ScheduleLinkCost(s.Sched.Now()+1, B, C, 10); err != nil {
		t.Fatal(err)
	}
	s.RunUntil(s.Sched.Now() + 10*30000)
	checkTables(t, s, tables{
		A: {B: r(B, 1), C: r(C, 5), D: r(C, 6)},
		B: {A: r(A, 1), C: r(A, 6), D: r(A, 7)},
		C: {A: r(A, 5), B: r(A, 6), D: r(D, 1)},
		D: {A: r(C, 6), B: r(C, 7), C: r(C, 1)},
	})
}

// After B-C fails, the naive variant counts to infinity: A and B take turns
// raising their metric to C by one per update until both reach Infinity.
func TestCountToInfinityNaive(t *testing.T) {
	s := newSim(t, linear3(), 1)
	const failAt = 300000
	var metrics []int
	var hops []router.NodeID
	s.OnTableChange = func(c runner.TableChange) {
		if c.At >= failAt && c.Dest == C && (c.Node == A || c.Node == B) {
			metrics = append(metrics, c.New.Metric)
			hops = append(hops, c.New.NextHop)
		}
	}
	if err := s.ScheduleLinkUp(failAt, B, C, false); err != nil {
		t.Fatal(err)
	}
	s.RunUntil(failAt + 40*30000)

	inf := s.Infinity()
	want := []int{3}
	for m := 4; m < inf; m++ {
		want = append(want, m)
	}
	want = append(want, inf, inf) // the last one of A and B both reach inf
	if fmt.Sprint(metrics) != fmt.Sprint(want) {
		t.Fatalf("metrics to C after the failure = %v, want %v", metrics, want)
	}
	for i, h := range hops[:len(hops)-2] {
		if h == none {
			t.Fatalf("change %d has no next hop before reaching infinity", i)
		}
	}
	checkTables(t, s, tables{
		A: {B: r(B, 1), C: r(none, inf)},
		B: {A: r(A, 1), C: r(none, inf)},
		C: {A: r(none, inf), B: r(none, inf)},
	})
}

// A larger infinity makes the count longer, which is how the demo shows
// that the count really runs up to the configured value.
func TestCountToInfinityUsesConfiguredInfinity(t *testing.T) {
	s, err := runner.New(runner.Options{
		Topology: linear3(),
		DV:       dv.Config{Infinity: 32, PeriodMs: 1000},
		Seed:     3,
	})
	if err != nil {
		t.Fatal(err)
	}
	max := 0
	s.OnTableChange = func(c runner.TableChange) {
		if c.Dest == C && c.New.Metric > max {
			max = c.New.Metric
		}
	}
	s.ScheduleLinkUp(10000, B, C, false)
	s.RunUntil(sim.Time(10000 + 100*1000))
	if max != 32 {
		t.Fatalf("highest metric to C = %d, want 32", max)
	}
}
