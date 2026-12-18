package sim

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestEventsRunInTimeOrder(t *testing.T) {
	s := NewScheduler()
	var got []Time
	for _, at := range []Time{30, 10, 20, 0, 50} {
		at := at
		s.At(at, "", func() { got = append(got, s.Now()) })
	}
	for s.Step() {
	}
	want := []Time{0, 10, 20, 30, 50}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestSameTimeTieBrokenBySchedulingOrder(t *testing.T) {
	s := NewScheduler()
	var got []string
	for _, name := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		name := name
		s.At(100, name, func() { got = append(got, name) })
	}
	// An event scheduled at the same time from inside an event runs after
	// everything already queued for that time.
	s.At(100, "x", func() {
		s.After(0, "late", func() { got = append(got, "late") })
	})
	s.At(100, "z", func() { got = append(got, "z") })
	for s.Step() {
	}
	want := "a b c d e f g h z late"
	if strings.Join(got, " ") != want {
		t.Fatalf("order = %q, want %q", strings.Join(got, " "), want)
	}
}

func TestCancel(t *testing.T) {
	s := NewScheduler()
	ran := false
	e := s.At(5, "cancelled", func() { ran = true })
	s.At(6, "kept", func() {})
	s.Cancel(e)
	if !e.Cancelled() {
		t.Fatal("event not marked as cancelled")
	}
	if p := s.Peek(); p == nil || p.Label != "kept" {
		t.Fatalf("Peek = %v, want the kept event", p)
	}
	for s.Step() {
	}
	if ran {
		t.Fatal("cancelled event ran")
	}
	if s.Processed() != 1 {
		t.Fatalf("processed = %d, want 1", s.Processed())
	}
}

func TestRunUntil(t *testing.T) {
	s := NewScheduler()
	var ran []Time
	for _, at := range []Time{10, 20, 30} {
		s.At(at, "", func() { ran = append(ran, s.Now()) })
	}
	s.RunUntil(20)
	if len(ran) != 2 || s.Now() != 20 {
		t.Fatalf("after RunUntil(20): ran %v, now %d", ran, s.Now())
	}
	s.RunUntil(25)
	if s.Now() != 25 {
		t.Fatalf("clock = %d, want 25 (advanced to the target time)", s.Now())
	}
	s.RunUntil(100)
	if len(ran) != 3 || s.Now() != 100 {
		t.Fatalf("after RunUntil(100): ran %v, now %d", ran, s.Now())
	}
}

func TestSchedulingInThePastPanics(t *testing.T) {
	s := NewScheduler()
	s.RunUntil(50)
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()
	s.At(10, "past", func() {})
}

func TestUpcoming(t *testing.T) {
	s := NewScheduler()
	s.At(30, "c", func() {})
	s.At(10, "a", func() {})
	e := s.At(20, "cancelled", func() {})
	s.At(20, "b", func() {})
	s.Cancel(e)
	var labels []string
	for _, e := range s.Upcoming(10) {
		labels = append(labels, e.Label)
	}
	if got := strings.Join(labels, ","); got != "a,b,c" {
		t.Fatalf("Upcoming = %s, want a,b,c", got)
	}
	if n := len(s.Upcoming(2)); n != 2 {
		t.Fatalf("Upcoming(2) returned %d events", n)
	}
}

// trace runs a small randomized workload and returns its event trace.
func trace(seed uint64) string {
	s := NewScheduler()
	var b strings.Builder
	s.OnEvent = func(e *Event) { fmt.Fprintf(&b, "%d %d %s\n", e.At, e.Seq, e.Label) }
	rngs := []*rand.Rand{NewRand(seed, NodeStream(0)), NewRand(seed, NodeStream(1)), NewRand(seed, NodeStream(2))}
	var tick func(i int)
	tick = func(i int) {
		if s.Now() > 10000 {
			return
		}
		s.After(Time(rngs[i].Int64N(100)), fmt.Sprintf("tick %d", i), func() { tick(i) })
	}
	for i := range rngs {
		tick(i)
	}
	for s.Step() {
	}
	return b.String()
}

func TestSameSeedSameTrace(t *testing.T) {
	a, b := trace(42), trace(42)
	if a != b {
		t.Fatal("two runs with the same seed produced different traces")
	}
	if a == trace(43) {
		t.Fatal("different seeds produced the same trace")
	}
}

func TestRandStreamsAreIndependentAndRepeatable(t *testing.T) {
	a1, a2 := NewRand(1, LinkStream(0)), NewRand(1, LinkStream(0))
	b := NewRand(1, LinkStream(1))
	n := NewRand(1, NodeStream(0))
	same, diffLink, diffNode := true, false, false
	for i := 0; i < 100; i++ {
		x := a1.Uint64()
		if x != a2.Uint64() {
			same = false
		}
		if x != b.Uint64() {
			diffLink = true
		}
		if x != n.Uint64() {
			diffNode = true
		}
	}
	if !same {
		t.Error("the same (seed, stream) gave different sequences")
	}
	if !diffLink || !diffNode {
		t.Error("different streams gave the same sequence")
	}
	if NewRand(1, LinkStream(0)).Uint64() == NewRand(2, LinkStream(0)).Uint64() {
		t.Error("seeds 1 and 2 gave the same first value")
	}
}
