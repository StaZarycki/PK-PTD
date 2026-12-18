// Package sim is the discrete-event simulation core: a virtual clock and a
// deterministic event queue. It knows nothing about networks or protocols.
package sim

import (
	"container/heap"
	"fmt"
	"sort"
)

// Time is virtual time. One unit is one millisecond.
type Time int64

// Event is an action scheduled at a point in virtual time. Events scheduled
// for the same time run in the order in which they were scheduled, which is
// recorded in Seq. This makes every run with the same inputs identical.
type Event struct {
	At    Time
	Seq   uint64
	Label string

	action    func()
	cancelled bool
}

// Cancelled reports whether the event was cancelled before it ran.
func (e *Event) Cancelled() bool { return e.cancelled }

// eventHeap orders events by (At, Seq).
type eventHeap []*Event

func (h eventHeap) Len() int { return len(h) }
func (h eventHeap) Less(i, j int) bool {
	if h[i].At != h[j].At {
		return h[i].At < h[j].At
	}
	return h[i].Seq < h[j].Seq
}
func (h eventHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *eventHeap) Push(x any)   { *h = append(*h, x.(*Event)) }
func (h *eventHeap) Pop() any {
	old := *h
	n := len(old)
	e := old[n-1]
	old[n-1] = nil
	*h = old[:n-1]
	return e
}

// Scheduler holds the virtual clock and the queue of pending events.
// It is single-threaded by design.
type Scheduler struct {
	now       Time
	nextSeq   uint64
	queue     eventHeap
	processed uint64

	// OnEvent, if set, is called right before each event's action runs.
	// It is the hook used to write the event trace.
	OnEvent func(e *Event)
}

// NewScheduler returns a scheduler with the clock at zero and an empty queue.
func NewScheduler() *Scheduler { return &Scheduler{} }

// Now returns the current virtual time.
func (s *Scheduler) Now() Time { return s.now }

// Processed returns the number of events that have run so far.
func (s *Scheduler) Processed() uint64 { return s.processed }

// At schedules action to run at absolute time at. Scheduling in the past is
// a programming error and panics.
func (s *Scheduler) At(at Time, label string, action func()) *Event {
	if at < s.now {
		panic(fmt.Sprintf("sim: event %q scheduled at %d, before now (%d)", label, at, s.now))
	}
	e := &Event{At: at, Seq: s.nextSeq, Label: label, action: action}
	s.nextSeq++
	heap.Push(&s.queue, e)
	return e
}

// After schedules action to run delay units from now.
func (s *Scheduler) After(delay Time, label string, action func()) *Event {
	if delay < 0 {
		panic(fmt.Sprintf("sim: event %q scheduled with negative delay %d", label, delay))
	}
	return s.At(s.now+delay, label, action)
}

// Cancel marks an event so that it will not run. The event stays in the
// queue and is discarded when it reaches the front.
func (s *Scheduler) Cancel(e *Event) {
	if e != nil {
		e.cancelled = true
	}
}

// Peek returns the next event that will run, or nil if there is none.
func (s *Scheduler) Peek() *Event {
	for len(s.queue) > 0 {
		e := s.queue[0]
		if !e.cancelled {
			return e
		}
		heap.Pop(&s.queue)
	}
	return nil
}

// Step runs the next event and advances the clock to its time. It returns
// false when the queue is empty.
func (s *Scheduler) Step() bool {
	e := s.Peek()
	if e == nil {
		return false
	}
	heap.Pop(&s.queue)
	s.now = e.At
	s.processed++
	if s.OnEvent != nil {
		s.OnEvent(e)
	}
	e.action()
	return true
}

// RunUntil runs every event with time <= t and then sets the clock to t
// (if it is not already later).
func (s *Scheduler) RunUntil(t Time) {
	for {
		e := s.Peek()
		if e == nil || e.At > t {
			break
		}
		s.Step()
	}
	if t > s.now {
		s.now = t
	}
}

// Upcoming returns up to n pending events in the order in which they will run.
func (s *Scheduler) Upcoming(n int) []*Event {
	live := make([]*Event, 0, len(s.queue))
	for _, e := range s.queue {
		if !e.cancelled {
			live = append(live, e)
		}
	}
	sort.Slice(live, func(i, j int) bool { return eventHeap(live).Less(i, j) })
	if n >= 0 && len(live) > n {
		live = live[:n]
	}
	return live
}
