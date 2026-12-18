package net

import (
	"fmt"
	"math/rand/v2"

	"ptdsim/internal/sim"
)

// Message is anything a router sends to a neighbor.
type Message interface {
	SizeBytes() int // used for byte accounting in metrics
}

// Neighbor is an adjacent node reachable over a link that is up.
type Neighbor struct {
	ID   NodeID
	Cost int
}

// Handler receives what the network delivers. The runner implements it and
// forwards the calls to routers.
type Handler interface {
	// Deliver hands msg, sent by from, to node to.
	Deliver(to, from NodeID, msg Message)
	// LinkChanged tells node that its link to neighbor changed state or cost.
	LinkChanged(node, neighbor NodeID, up bool, cost int)
}

// Stats counts messages handled by the network.
type Stats struct {
	Sent         uint64 // every Send call
	BytesSent    uint64
	Delivered    uint64
	DroppedDown  uint64 // link was down at send time
	Lost         uint64 // random loss at send time
	LostInFlight uint64 // link went down (or flapped) while the message was in flight
}

// Link is the run-time state of one bidirectional link.
type Link struct {
	Index  int
	A, B   NodeID
	Cost   int
	Delay  sim.Time
	Jitter sim.Time
	Loss   float64
	Up     bool

	// epoch grows on every up/down change. A message remembers the epoch at
	// send time and is lost if the epoch differs on arrival.
	epoch uint64
	// lastArrival keeps the channel FIFO per direction (0: A->B, 1: B->A).
	lastArrival [2]sim.Time
	rng         *rand.Rand
}

// Epoch returns the number of up/down changes the link has gone through.
func (l *Link) Epoch() uint64 { return l.epoch }

// Other returns the endpoint of the link that is not n.
func (l *Link) Other(n NodeID) NodeID {
	if n == l.A {
		return l.B
	}
	return l.A
}

type adjEntry struct {
	neighbor NodeID
	link     *Link
}

// Network connects the topology to the scheduler.
type Network struct {
	sched   *sim.Scheduler
	topo    *Topology
	links   []*Link
	byKey   map[[2]NodeID]*Link // lookup only, never iterated
	adj     [][]adjEntry        // per node, sorted by neighbor id
	handler Handler
	stats   Stats

	// Trace, if set, receives a line for every message that is dropped.
	Trace func(line string)
}

// New builds the network for a validated topology. Every link starts up and
// gets its own random stream derived from seed.
func New(sched *sim.Scheduler, topo *Topology, seed uint64) *Network {
	n := &Network{
		sched: sched,
		topo:  topo,
		byKey: make(map[[2]NodeID]*Link, len(topo.Links)),
		adj:   make([][]adjEntry, topo.Nodes),
	}
	for i, s := range topo.Links {
		l := &Link{
			Index: i, A: s.A, B: s.B, Cost: s.Cost,
			Delay: sim.Time(s.DelayMs), Jitter: sim.Time(s.JitterMs), Loss: s.Loss,
			Up:  true,
			rng: sim.NewRand(seed, sim.LinkStream(i)),
		}
		n.links = append(n.links, l)
		n.byKey[linkKey(s.A, s.B)] = l
		n.adj[s.A] = insertSorted(n.adj[s.A], adjEntry{s.B, l})
		n.adj[s.B] = insertSorted(n.adj[s.B], adjEntry{s.A, l})
	}
	return n
}

func insertSorted(s []adjEntry, e adjEntry) []adjEntry {
	i := len(s)
	for i > 0 && s[i-1].neighbor > e.neighbor {
		i--
	}
	s = append(s, adjEntry{})
	copy(s[i+1:], s[i:])
	s[i] = e
	return s
}

// SetHandler sets the receiver of deliveries and link notifications.
func (n *Network) SetHandler(h Handler) { n.handler = h }

// Topology returns the topology the network was built from.
func (n *Network) Topology() *Topology { return n.topo }

// Nodes returns the number of nodes.
func (n *Network) Nodes() int { return n.topo.Nodes }

// Links returns all links in topology order.
func (n *Network) Links() []*Link { return n.links }

// Link returns the link between a and b, or nil.
func (n *Network) Link(a, b NodeID) *Link { return n.byKey[linkKey(a, b)] }

// Stats returns a copy of the message counters.
func (n *Network) Stats() Stats { return n.stats }

// Neighbors returns the neighbors of node over links that are up, sorted by id.
func (n *Network) Neighbors(node NodeID) []Neighbor {
	var out []Neighbor
	for _, e := range n.adj[node] {
		if e.link.Up {
			out = append(out, Neighbor{ID: e.neighbor, Cost: e.link.Cost})
		}
	}
	return out
}

// Send transmits msg from one node to an adjacent one. The message is dropped
// at once if the link is down or the loss draw succeeds; otherwise a delivery
// event is scheduled after the link delay (plus jitter), never earlier than
// the previous message in the same direction. It returns whether the message
// was put on the wire. Sending to a non-adjacent node is a bug and panics.
func (n *Network) Send(from, to NodeID, msg Message) bool {
	l := n.Link(from, to)
	if l == nil {
		panic(fmt.Sprintf("net: send %d->%d: no such link", from, to))
	}
	n.stats.Sent++
	n.stats.BytesSent += uint64(msg.SizeBytes())
	if !l.Up {
		n.stats.DroppedDown++
		n.trace("drop (link down)", from, to, msg)
		return false
	}
	if l.Loss > 0 && l.rng.Float64() < l.Loss {
		n.stats.Lost++
		n.trace("drop (lost)", from, to, msg)
		return false
	}
	delay := l.Delay
	if l.Jitter > 0 {
		delay += sim.Time(l.rng.Int64N(int64(l.Jitter) + 1))
	}
	dir := 0
	if from == l.B {
		dir = 1
	}
	at := n.sched.Now() + delay
	if at < l.lastArrival[dir] {
		at = l.lastArrival[dir]
	}
	l.lastArrival[dir] = at

	epoch := l.epoch
	label := fmt.Sprintf("deliver %s->%s %v", n.topo.Name(from), n.topo.Name(to), msg)
	n.sched.At(at, label, func() {
		if l.epoch != epoch {
			n.stats.LostInFlight++
			n.trace("drop (link changed in flight)", from, to, msg)
			return
		}
		n.stats.Delivered++
		if n.handler != nil {
			n.handler.Deliver(to, from, msg)
		}
	})
	return true
}

// SetLinkUp brings the link between a and b up or down. Messages in flight
// on the link are lost. Both endpoints are notified at the same instant,
// endpoint A first. Setting the current state again does nothing.
func (n *Network) SetLinkUp(a, b NodeID, up bool) error {
	l := n.Link(a, b)
	if l == nil {
		return fmt.Errorf("no link %d-%d", a, b)
	}
	if l.Up == up {
		return nil
	}
	l.Up = up
	l.epoch++
	l.lastArrival = [2]sim.Time{}
	n.notify(l)
	return nil
}

// SetLinkCost changes the cost of the link between a and b. Endpoints are
// notified only if the link is up.
func (n *Network) SetLinkCost(a, b NodeID, cost int) error {
	l := n.Link(a, b)
	if l == nil {
		return fmt.Errorf("no link %d-%d", a, b)
	}
	if cost < 1 {
		return fmt.Errorf("link %d-%d: cost must be >= 1, got %d", a, b, cost)
	}
	if l.Cost == cost {
		return nil
	}
	l.Cost = cost
	if l.Up {
		n.notify(l)
	}
	return nil
}

func (n *Network) notify(l *Link) {
	if n.handler == nil {
		return
	}
	n.handler.LinkChanged(l.A, l.B, l.Up, l.Cost)
	n.handler.LinkChanged(l.B, l.A, l.Up, l.Cost)
}

func (n *Network) trace(what string, from, to NodeID, msg Message) {
	if n.Trace != nil {
		n.Trace(fmt.Sprintf("%s %s->%s %v", what, n.topo.Name(from), n.topo.Name(to), msg))
	}
}
