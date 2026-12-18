// Package runner wires the scheduler, the network and the routers into one
// simulation, writes the trace and runs scenarios.
package runner

import (
	"fmt"
	"io"
	"math/rand/v2"
	"strings"

	"ptdsim/internal/net"
	"ptdsim/internal/router"
	"ptdsim/internal/router/dv"
	"ptdsim/internal/sim"
)

// Options configure a simulation.
type Options struct {
	Topology *net.Topology
	DV       dv.Config
	Seed     uint64

	// Trace receives the human-readable log. Nil disables it.
	Trace io.Writer
	// TraceEvents also logs every processed event and every dropped message,
	// not only routing table changes and topology events.
	TraceEvents bool
}

// TableChange describes one routing table entry that changed.
type TableChange struct {
	At       sim.Time
	Node     router.NodeID
	Dest     router.NodeID
	Old, New router.Route
	WasKnown bool // false if the destination is new in the table
}

// Sim is one simulation run.
type Sim struct {
	Sched   *sim.Scheduler
	Net     *net.Network
	Topo    *net.Topology
	Routers []router.Router

	// Warnings found while setting up (e.g. a risky infinity value).
	Warnings []string
	// OnTableChange, if set, is called for every changed table entry.
	OnTableChange func(c TableChange)

	infinity    int
	trace       io.Writer
	traceEvents bool
	snapshots   []map[router.NodeID]router.Route

	lastTableChange sim.Time
	tableChanges    uint64
}

// New builds a simulation with a naive DV router on every node. Routers are
// started by events at time 0, in node order.
func New(opt Options) (*Sim, error) {
	if opt.Topology == nil {
		return nil, fmt.Errorf("runner: no topology")
	}
	if err := opt.DV.Validate(); err != nil {
		return nil, err
	}
	warn, err := opt.Topology.CheckInfinity(opt.DV.Infinity)
	if err != nil {
		return nil, err
	}
	s := &Sim{
		Sched:       sim.NewScheduler(),
		Topo:        opt.Topology,
		infinity:    opt.DV.Infinity,
		trace:       opt.Trace,
		traceEvents: opt.TraceEvents,
	}
	if warn != "" {
		s.Warnings = append(s.Warnings, warn)
		s.logf("warning: %s", warn)
	}
	s.Net = net.New(s.Sched, opt.Topology, opt.Seed)
	s.Net.SetHandler(handler{s})
	if s.trace != nil && s.traceEvents {
		s.Sched.OnEvent = func(e *sim.Event) { s.logf("#%d %s", e.Seq, e.Label) }
		s.Net.Trace = func(line string) { s.logf("%s", line) }
	}
	n := opt.Topology.Nodes
	s.Routers = make([]router.Router, n)
	s.snapshots = make([]map[router.NodeID]router.Route, n)
	for i := 0; i < n; i++ {
		id := router.NodeID(i)
		s.Routers[i] = dv.New(id, opt.DV)
		s.snapshots[i] = map[router.NodeID]router.Route{}
		e := &env{s: s, id: id, rng: sim.NewRand(opt.Seed, sim.NodeStream(i))}
		s.Sched.At(0, "start "+s.Topo.Name(id), func() {
			s.Routers[id].Start(e)
			s.afterRouter(id)
		})
	}
	return s, nil
}

// Infinity returns the DV infinity used in this run.
func (s *Sim) Infinity() int { return s.infinity }

// LastTableChange returns the time of the most recent routing table change.
func (s *Sim) LastTableChange() sim.Time { return s.lastTableChange }

// TableChanges returns the number of table entry changes so far.
func (s *Sim) TableChanges() uint64 { return s.tableChanges }

// RunUntil advances the simulation to time t.
func (s *Sim) RunUntil(t sim.Time) { s.Sched.RunUntil(t) }

// ScheduleLinkUp schedules a link to go up or down at time at. All tables are
// written to the trace right before the change, so the log shows the state
// the change starts from.
func (s *Sim) ScheduleLinkUp(at sim.Time, a, b net.NodeID, up bool) error {
	if s.Net.Link(a, b) == nil {
		return fmt.Errorf("no link %d-%d", a, b)
	}
	what := "down"
	if up {
		what = "up"
	}
	label := fmt.Sprintf("link %s-%s %s", s.Topo.Name(a), s.Topo.Name(b), what)
	s.Sched.At(at, label, func() {
		s.topologyEvent(label)
		_ = s.Net.SetLinkUp(a, b, up)
	})
	return nil
}

// ScheduleLinkCost schedules a change of a link's cost at time at.
func (s *Sim) ScheduleLinkCost(at sim.Time, a, b net.NodeID, cost int) error {
	if s.Net.Link(a, b) == nil {
		return fmt.Errorf("no link %d-%d", a, b)
	}
	if cost < 1 {
		return fmt.Errorf("link %d-%d: cost must be >= 1, got %d", a, b, cost)
	}
	label := fmt.Sprintf("link %s-%s cost %d", s.Topo.Name(a), s.Topo.Name(b), cost)
	s.Sched.At(at, label, func() {
		s.topologyEvent(label)
		_ = s.Net.SetLinkCost(a, b, cost)
	})
	return nil
}

func (s *Sim) topologyEvent(label string) {
	if s.trace == nil {
		return
	}
	s.logf("=== tables before: %s", label)
	s.WriteTables(s.trace)
	s.logf("=== %s", label)
}

// WriteTables prints the routing table of every router.
func (s *Sim) WriteTables(w io.Writer) {
	for i := range s.Routers {
		s.WriteTable(w, router.NodeID(i))
	}
}

// WriteTable prints one router's table: destination, next hop, metric.
func (s *Sim) WriteTable(w io.Writer, id router.NodeID) {
	t := s.Routers[id].Table()
	fmt.Fprintf(w, "router %s\n", s.Topo.Name(id))
	fmt.Fprintf(w, "  %-6s %-6s %s\n", "dest", "next", "metric")
	for _, d := range router.SortedKeys(t) {
		fmt.Fprintf(w, "  %-6s %-6s %s\n", s.Topo.Name(d), s.hopName(t[d].NextHop), s.metricText(t[d].Metric))
	}
}

func (s *Sim) hopName(h router.NodeID) string {
	if h == router.NoRoute {
		return "-"
	}
	return s.Topo.Name(h)
}

func (s *Sim) metricText(m int) string {
	if m >= s.infinity {
		return fmt.Sprintf("%d (inf)", m)
	}
	return fmt.Sprint(m)
}

// afterRouter compares a router's table with its last snapshot and records
// every entry that changed, in destination order.
func (s *Sim) afterRouter(id router.NodeID) {
	cur := s.Routers[id].Table()
	old := s.snapshots[id]
	keys := map[router.NodeID]bool{}
	for k := range cur {
		keys[k] = true
	}
	for k := range old {
		keys[k] = true
	}
	for _, d := range router.SortedKeys(keys) {
		o, hadOld := old[d]
		n, hasNew := cur[d]
		if hadOld == hasNew && o == n {
			continue
		}
		if !hasNew {
			n = router.Route{NextHop: router.NoRoute, Metric: s.infinity}
		}
		s.tableChanges++
		s.lastTableChange = s.Sched.Now()
		if s.trace != nil {
			from := "new"
			if hadOld {
				from = fmt.Sprintf("via %s metric %s", s.hopName(o.NextHop), s.metricText(o.Metric))
			}
			s.logf("table %s: dest %s via %s metric %s (was %s)",
				s.Topo.Name(id), s.Topo.Name(d), s.hopName(n.NextHop), s.metricText(n.Metric), from)
		}
		if s.OnTableChange != nil {
			s.OnTableChange(TableChange{At: s.Sched.Now(), Node: id, Dest: d, Old: o, New: n, WasKnown: hadOld})
		}
	}
	s.snapshots[id] = cur
}

func (s *Sim) logf(format string, args ...any) {
	if s.trace == nil {
		return
	}
	line := fmt.Sprintf(format, args...)
	line = strings.TrimRight(line, "\n")
	fmt.Fprintf(s.trace, "%10d ms  %s\n", s.Sched.Now(), line)
}

// handler forwards network callbacks to routers.
type handler struct{ s *Sim }

func (h handler) Deliver(to, from net.NodeID, msg net.Message) {
	h.s.Routers[to].OnMessage(from, msg)
	h.s.afterRouter(to)
}

func (h handler) LinkChanged(node, neighbor net.NodeID, up bool, cost int) {
	h.s.Routers[node].OnLinkChange(neighbor, up, cost)
	h.s.afterRouter(node)
}

// env is the router.Env of one node.
type env struct {
	s   *Sim
	id  router.NodeID
	rng *rand.Rand
}

func (e *env) Now() sim.Time                             { return e.s.Sched.Now() }
func (e *env) Send(to router.NodeID, msg router.Message) { e.s.Net.Send(e.id, to, msg) }
func (e *env) Neighbors() []router.Neighbor              { return e.s.Net.Neighbors(e.id) }
func (e *env) Rand() *rand.Rand                          { return e.rng }

func (e *env) SetTimer(delay sim.Time, tag int) {
	label := fmt.Sprintf("timer %s tag=%d", e.s.Topo.Name(e.id), tag)
	e.s.Sched.After(delay, label, func() {
		e.s.Routers[e.id].OnTimer(tag)
		e.s.afterRouter(e.id)
	})
}
