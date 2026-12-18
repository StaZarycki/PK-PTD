// Package dv implements a distance-vector router: distributed Bellman-Ford
//
//	D_x(y) = min over neighbors v of { c(x,v) + D_v(y) }
//
// Stage 4 provides the naive variant only: the table is recomputed whenever a
// vector arrives or a link changes, but it is sent to neighbors only by the
// periodic timer. Triggered updates, split horizon and poisoned reverse come
// in stage 5.
package dv

import (
	"fmt"
	"strings"

	"ptdsim/internal/router"
	"ptdsim/internal/sim"
)

// Config holds the protocol parameters.
type Config struct {
	// Infinity is the metric that means "unreachable" (16 in RIP). It must be
	// larger than the longest valid route; see net.Topology.CheckInfinity.
	Infinity int
	// PeriodMs is the interval of periodic full-table updates. Each router
	// starts its timer at a random offset in [0, PeriodMs).
	PeriodMs int64
}

// DefaultConfig returns RIP-like defaults: infinity 16, period 30 s.
func DefaultConfig() Config { return Config{Infinity: 16, PeriodMs: 30000} }

// Validate checks the parameters.
func (c Config) Validate() error {
	if c.Infinity < 2 {
		return fmt.Errorf("dv: infinity must be >= 2, got %d", c.Infinity)
	}
	if c.PeriodMs <= 0 {
		return fmt.Errorf("dv: periodMs must be > 0, got %d", c.PeriodMs)
	}
	return nil
}

// Entry is one (destination, metric) pair of a distance vector.
type Entry struct {
	Dest   router.NodeID
	Metric int
}

// Update is a DV message: the sender's full vector, sorted by Dest.
// It is immutable once sent.
type Update struct {
	Entries []Entry
}

// Message size convention (a model assumption, not RIP's wire format):
// 4 bytes of header and 4 bytes per entry (destination and metric).
const (
	HeaderBytes = 4
	EntryBytes  = 4
)

// SizeBytes implements router.Message.
func (u *Update) SizeBytes() int { return HeaderBytes + EntryBytes*len(u.Entries) }

// String renders the vector as "DV[dest:metric ...]".
func (u *Update) String() string {
	var b strings.Builder
	b.WriteString("DV[")
	for i, e := range u.Entries {
		if i > 0 {
			b.WriteByte(' ')
		}
		fmt.Fprintf(&b, "%d:%d", e.Dest, e.Metric)
	}
	b.WriteByte(']')
	return b.String()
}

const tagPeriodic = 1

// Router is a naive distance-vector router.
type Router struct {
	id  router.NodeID
	cfg Config
	env router.Env

	cost    map[router.NodeID]int                   // link cost to each neighbor that is up
	vectors map[router.NodeID]map[router.NodeID]int // last vector received from each neighbor
	table   map[router.NodeID]router.Route          // own table, without self
}

// New returns a router for node id. Call Start before use.
func New(id router.NodeID, cfg Config) *Router {
	return &Router{id: id, cfg: cfg}
}

// Start implements router.Router. It forgets all state, learns the direct
// neighbors and arms the periodic timer at a random offset.
func (r *Router) Start(env router.Env) {
	r.env = env
	r.cost = make(map[router.NodeID]int)
	r.vectors = make(map[router.NodeID]map[router.NodeID]int)
	r.table = make(map[router.NodeID]router.Route)
	for _, nb := range env.Neighbors() {
		r.cost[nb.ID] = nb.Cost
	}
	r.recompute()
	offset := sim.Time(env.Rand().Int64N(r.cfg.PeriodMs))
	env.SetTimer(offset, tagPeriodic)
}

// OnTimer implements router.Router: send the full vector to every neighbor
// and re-arm the timer.
func (r *Router) OnTimer(tag int) {
	if tag != tagPeriodic {
		return
	}
	r.broadcast()
	r.env.SetTimer(sim.Time(r.cfg.PeriodMs), tagPeriodic)
}

// OnMessage implements router.Router: store the neighbor's vector and
// recompute the table.
func (r *Router) OnMessage(from router.NodeID, msg router.Message) {
	u, ok := msg.(*Update)
	if !ok {
		return
	}
	if _, up := r.cost[from]; !up {
		return // the link went down; the network should not deliver this
	}
	v := make(map[router.NodeID]int, len(u.Entries))
	for _, e := range u.Entries {
		v[e.Dest] = e.Metric
	}
	r.vectors[from] = v
	r.recompute()
}

// OnLinkChange implements router.Router. When a link goes down, the vector
// learned from that neighbor is discarded at once (failure detection is
// immediate in this model).
func (r *Router) OnLinkChange(neighbor router.NodeID, up bool, cost int) {
	if up {
		r.cost[neighbor] = cost
	} else {
		delete(r.cost, neighbor)
		delete(r.vectors, neighbor)
	}
	r.recompute()
}

// Table implements router.Router. Unreachable destinations that the router
// has heard of stay in the table with metric Infinity and next hop NoRoute.
func (r *Router) Table() map[router.NodeID]router.Route {
	out := make(map[router.NodeID]router.Route, len(r.table))
	for k, v := range r.table {
		out[k] = v
	}
	return out
}

// Vector returns the update this router would send now.
func (r *Router) Vector() *Update {
	dests := router.SortedKeys(r.table)
	entries := make([]Entry, 0, len(dests)+1)
	self := false
	for _, d := range dests {
		if !self && d > r.id {
			entries = append(entries, Entry{Dest: r.id, Metric: 0})
			self = true
		}
		entries = append(entries, Entry{Dest: d, Metric: r.table[d].Metric})
	}
	if !self {
		entries = append(entries, Entry{Dest: r.id, Metric: 0})
	}
	return &Update{Entries: entries}
}

func (r *Router) broadcast() {
	msg := r.Vector()
	for _, nb := range router.SortedKeys(r.cost) {
		r.env.Send(nb, msg)
	}
}

// recompute runs one Bellman-Ford step over the stored neighbor vectors and
// reports whether the table changed. Ties go to the neighbor with the lowest
// id, because neighbors are scanned in ascending order with a strict "<".
func (r *Router) recompute() bool {
	inf := r.cfg.Infinity
	known := make(map[router.NodeID]bool)
	for d := range r.table {
		known[d] = true
	}
	// Building a set is order-independent; the set is walked in sorted order below.
	for v := range r.cost {
		known[v] = true
		for d := range r.vectors[v] {
			known[d] = true
		}
	}
	delete(known, r.id)

	neighbors := router.SortedKeys(r.cost)
	changed := false
	for _, d := range router.SortedKeys(known) {
		best, hop := inf, router.NoRoute
		for _, v := range neighbors {
			dv := 0
			if v != d {
				m, ok := r.vectors[v][d]
				if !ok {
					continue
				}
				dv = m
			}
			if c := r.cost[v] + dv; c < best {
				best, hop = c, v
			}
		}
		if best >= inf {
			best, hop = inf, router.NoRoute
		}
		nr := router.Route{NextHop: hop, Metric: best}
		if old, ok := r.table[d]; !ok || old != nr {
			r.table[d] = nr
			changed = true
		}
	}
	return changed
}
