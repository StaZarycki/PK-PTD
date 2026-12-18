package runner

import (
	"bytes"
	"strings"
	"testing"

	"ptdsim/internal/net"
	"ptdsim/internal/router/dv"
	"ptdsim/internal/sim"
)

const scenarioDir = "../../configs/scenarios/"

// runScenario runs one run of a scenario file with the full event trace.
func runScenario(t *testing.T, path string, run int) []byte {
	t.Helper()
	sc, err := LoadScenario(path)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s, err := sc.Build(run, &buf, true)
	if err != nil {
		t.Fatal(err)
	}
	s.RunUntil(sim.Time(sc.HorizonMs))
	s.WriteTables(&buf)
	return buf.Bytes()
}

// The stage 4 acceptance criterion: two runs with the same seed give an
// identical event trace, byte for byte. The lossy ring exercises every
// random stream (timer offsets, jitter, loss) and all event types.
func TestSameSeedGivesIdenticalTrace(t *testing.T) {
	for _, name := range []string{"cti-linear3.json", "ring5-lossy.json"} {
		a := runScenario(t, scenarioDir+name, 0)
		b := runScenario(t, scenarioDir+name, 0)
		if !bytes.Equal(a, b) {
			t.Errorf("%s: traces of two runs with the same seed differ", name)
		}
		if bytes.Equal(a, runScenario(t, scenarioDir+name, 1)) {
			t.Errorf("%s: runs 0 and 1 (different seeds) gave the same trace", name)
		}
	}
}

func TestLossyTraceContainsDrops(t *testing.T) {
	tr := string(runScenario(t, scenarioDir+"ring5-lossy.json", 0))
	for _, want := range []string{"drop (lost)", "link 0-1 down", "link 0-1 up", "link 3-4 cost 1"} {
		if !strings.Contains(tr, want) {
			t.Errorf("trace does not contain %q", want)
		}
	}
}

func TestCountToInfinityDemoTrace(t *testing.T) {
	sc, err := LoadScenario(scenarioDir + "cti-linear3.json")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	s, err := sc.Build(0, &buf, false)
	if err != nil {
		t.Fatal(err)
	}
	s.RunUntil(sim.Time(sc.HorizonMs))
	tr := buf.String()
	for _, want := range []string{
		"=== link B-C down",
		"table B: dest C via A metric 3 (was via C metric 1)",
		"table A: dest C via B metric 4 (was via B metric 2)",
		"table B: dest C via A metric 15",
		"dest C via - metric 16 (inf)",
	} {
		if !strings.Contains(tr, want) {
			t.Errorf("trace does not contain %q", want)
		}
	}
}

func TestParseScenarioDefaultsAndErrors(t *testing.T) {
	sc, err := ParseScenario(strings.NewReader(`{"name": "x", "topology": "t.json", "protocol": {"type": "dv"}}`))
	if err != nil {
		t.Fatal(err)
	}
	if sc.Protocol.Infinity != 16 || sc.Protocol.PeriodMs != 30000 || sc.Runs != 1 || sc.HorizonMs != DefaultHorizonMs {
		t.Fatalf("defaults not applied: %+v", sc)
	}
	bad := map[string]string{
		"ls not yet":    `{"topology": "t", "protocol": {"type": "ls"}}`,
		"unknown proto": `{"topology": "t", "protocol": {"type": "rip"}}`,
		"split horizon": `{"topology": "t", "protocol": {"type": "dv", "splitHorizon": true}}`,
		"no topology":   `{"protocol": {"type": "dv"}}`,
		"unknown key":   `{"topology": "t", "protocol": {"type": "dv"}, "sede": 1}`,
		"bad event":     `{"topology": "t", "protocol": {"type": "dv"}, "events": [{"atMs": 1, "type": "boom"}]}`,
		"late event":    `{"topology": "t", "protocol": {"type": "dv"}, "horizonMs": 10, "events": [{"atMs": 11, "type": "linkDown"}]}`,
		"cost missing":  `{"topology": "t", "protocol": {"type": "dv"}, "events": [{"atMs": 1, "type": "setCost"}]}`,
	}
	for name, src := range bad {
		if _, err := ParseScenario(strings.NewReader(src)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

func TestBuildRejectsEventOnMissingLink(t *testing.T) {
	sc, err := LoadScenario(scenarioDir + "cti-linear3.json")
	if err != nil {
		t.Fatal(err)
	}
	sc.Events = []ScenarioEvent{{AtMs: 1, Type: "linkDown", A: 0, B: 2}}
	if _, err := sc.Build(0, nil, false); err == nil {
		t.Fatal("expected an error for a link that does not exist")
	}
}

func TestNewRejectsTooSmallInfinity(t *testing.T) {
	topo := &net.Topology{Nodes: 20}
	for i := 0; i < 19; i++ {
		topo.Links = append(topo.Links, net.LinkSpec{A: net.NodeID(i), B: net.NodeID(i + 1), Cost: 1})
	}
	if _, err := New(Options{Topology: topo, DV: dv.DefaultConfig()}); err == nil {
		t.Fatal("infinity 16 on a 20-node line must be rejected")
	}
	s, err := New(Options{Topology: topo, DV: dv.Config{Infinity: 20, PeriodMs: 30000}})
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", s.Warnings)
	}
}
