package runner

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"ptdsim/internal/net"
	"ptdsim/internal/router/dv"
	"ptdsim/internal/sim"
)

// Scenario is a JSON experiment description.
type Scenario struct {
	Name      string          `json:"name"`
	Topology  string          `json:"topology"` // path, relative to the scenario file
	Protocol  Protocol        `json:"protocol"`
	Seed      uint64          `json:"seed"`
	Runs      int             `json:"runs"`
	HorizonMs int64           `json:"horizonMs"`
	Events    []ScenarioEvent `json:"events"`

	// TopologyPath is Topology resolved to a usable path; set by LoadScenario.
	TopologyPath string `json:"-"`
}

// Protocol selects and configures the routing protocol.
type Protocol struct {
	Type             string `json:"type"` // "dv" (stage 4); "ls" comes in stage 5
	Infinity         int    `json:"infinity"`
	PeriodMs         int64  `json:"periodMs"`
	TriggeredUpdates bool   `json:"triggeredUpdates"`
	SplitHorizon     bool   `json:"splitHorizon"`
	PoisonedReverse  bool   `json:"poisonedReverse"`
}

// ScenarioEvent is a topology change at a given time.
type ScenarioEvent struct {
	AtMs int64  `json:"atMs"`
	Type string `json:"type"` // linkDown, linkUp, setCost
	A    int    `json:"a"`
	B    int    `json:"b"`
	Cost int    `json:"cost,omitempty"`
}

// Defaults applied to fields left out of a scenario file.
const (
	DefaultHorizonMs = 3_600_000
)

// ParseScenario reads a scenario, applies defaults and validates it.
// Topology paths are not resolved; see LoadScenario.
func ParseScenario(r io.Reader) (*Scenario, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var sc Scenario
	if err := dec.Decode(&sc); err != nil {
		return nil, fmt.Errorf("parse scenario: %w", err)
	}
	def := dv.DefaultConfig()
	if sc.Protocol.Infinity == 0 {
		sc.Protocol.Infinity = def.Infinity
	}
	if sc.Protocol.PeriodMs == 0 {
		sc.Protocol.PeriodMs = def.PeriodMs
	}
	if sc.Runs == 0 {
		sc.Runs = 1
	}
	if sc.HorizonMs == 0 {
		sc.HorizonMs = DefaultHorizonMs
	}
	if err := sc.validate(); err != nil {
		return nil, err
	}
	return &sc, nil
}

func (sc *Scenario) validate() error {
	switch sc.Protocol.Type {
	case "dv":
	case "ls":
		return fmt.Errorf("protocol \"ls\" is not implemented yet (stage 5)")
	default:
		return fmt.Errorf("unknown protocol type %q (want \"dv\")", sc.Protocol.Type)
	}
	p := sc.Protocol
	if p.TriggeredUpdates || p.SplitHorizon || p.PoisonedReverse {
		return fmt.Errorf("triggeredUpdates, splitHorizon and poisonedReverse are not implemented yet (stage 5)")
	}
	if sc.Topology == "" {
		return fmt.Errorf("scenario has no topology")
	}
	if sc.Runs < 1 {
		return fmt.Errorf("runs must be >= 1, got %d", sc.Runs)
	}
	if sc.HorizonMs <= 0 {
		return fmt.Errorf("horizonMs must be > 0, got %d", sc.HorizonMs)
	}
	for i, e := range sc.Events {
		switch e.Type {
		case "linkDown", "linkUp":
		case "setCost":
			if e.Cost < 1 {
				return fmt.Errorf("event %d: setCost needs cost >= 1", i)
			}
		default:
			return fmt.Errorf("event %d: unknown type %q (want linkDown, linkUp or setCost)", i, e.Type)
		}
		if e.AtMs < 0 || e.AtMs > sc.HorizonMs {
			return fmt.Errorf("event %d: atMs %d outside [0, horizonMs]", i, e.AtMs)
		}
	}
	return nil
}

// LoadScenario reads a scenario file. A relative topology path is resolved
// against the scenario file's directory first and the working directory second.
func LoadScenario(path string) (*Scenario, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc, err := ParseScenario(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	tp := filepath.FromSlash(sc.Topology)
	if !filepath.IsAbs(tp) {
		cand := filepath.Join(filepath.Dir(path), tp)
		if _, err := os.Stat(cand); err == nil {
			tp = cand
		}
	}
	sc.TopologyPath = tp
	return sc, nil
}

// RunSeed returns the seed of run i (0-based): scenario seed + i.
func (sc *Scenario) RunSeed(i int) uint64 { return sc.Seed + uint64(i) }

// Build loads the topology and returns a simulation for run i with all
// scenario events scheduled.
func (sc *Scenario) Build(run int, trace io.Writer, traceEvents bool) (*Sim, error) {
	path := sc.TopologyPath
	if path == "" {
		path = filepath.FromSlash(sc.Topology)
	}
	topo, err := net.LoadTopology(path)
	if err != nil {
		return nil, err
	}
	s, err := New(Options{
		Topology:    topo,
		DV:          dv.Config{Infinity: sc.Protocol.Infinity, PeriodMs: sc.Protocol.PeriodMs},
		Seed:        sc.RunSeed(run),
		Trace:       trace,
		TraceEvents: traceEvents,
	})
	if err != nil {
		return nil, err
	}
	for i, e := range sc.Events {
		at, a, b := sim.Time(e.AtMs), net.NodeID(e.A), net.NodeID(e.B)
		switch e.Type {
		case "linkDown":
			err = s.ScheduleLinkUp(at, a, b, false)
		case "linkUp":
			err = s.ScheduleLinkUp(at, a, b, true)
		case "setCost":
			err = s.ScheduleLinkCost(at, a, b, e.Cost)
		}
		if err != nil {
			return nil, fmt.Errorf("event %d: %w", i, err)
		}
	}
	return s, nil
}
