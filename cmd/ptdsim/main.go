// Command ptdsim is the entry point of the routing simulator.
//
// Usage:
//
//	ptdsim run -scenario FILE [-run I] [-events] [-horizon MS] [-o FILE]
//	ptdsim check -topology FILE [-infinity N]
package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"

	"ptdsim/internal/net"
	"ptdsim/internal/router/dv"
	"ptdsim/internal/runner"
	"ptdsim/internal/sim"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:])
	case "check":
		err = cmdCheck(os.Args[2:])
	case "-h", "-help", "--help", "help":
		usage()
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `ptdsim: discrete-event simulator of distance-vector routing

Commands:
  run    -scenario FILE [-run I] [-events] [-horizon MS] [-o FILE]
         Run one run of a scenario and print the trace and the final tables.
  check  -topology FILE [-infinity N]
         Validate a topology file and the DV infinity against it.
`)
}

func cmdRun(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	scenarioPath := fs.String("scenario", "", "scenario JSON file (required)")
	run := fs.Int("run", 0, "run index; the seed is scenario seed + run")
	events := fs.Bool("events", false, "trace every event and dropped message, not only table changes")
	horizon := fs.Int64("horizon", 0, "override the scenario horizon (ms)")
	out := fs.String("o", "", "write output to this file instead of standard output")
	fs.Parse(args)
	if *scenarioPath == "" {
		return fmt.Errorf("run: -scenario is required")
	}
	sc, err := runner.LoadScenario(*scenarioPath)
	if err != nil {
		return err
	}
	if *horizon > 0 {
		sc.HorizonMs = *horizon
	}
	if *run < 0 || *run >= sc.Runs {
		return fmt.Errorf("run: -run must be in [0, %d)", sc.Runs)
	}

	var w io.Writer = os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return err
		}
		defer f.Close()
		w = f
	}
	bw := bufio.NewWriter(w)
	defer bw.Flush()

	fmt.Fprintf(bw, "scenario %s, run %d, seed %d, horizon %d ms\n", sc.Name, *run, sc.RunSeed(*run), sc.HorizonMs)
	s, err := sc.Build(*run, bw, *events)
	if err != nil {
		return err
	}
	s.RunUntil(sim.Time(sc.HorizonMs))

	st := s.Net.Stats()
	fmt.Fprintf(bw, "\n=== final tables at %d ms\n", s.Sched.Now())
	s.WriteTables(bw)
	fmt.Fprintf(bw, "\n=== summary\n")
	fmt.Fprintf(bw, "events processed:   %d\n", s.Sched.Processed())
	fmt.Fprintf(bw, "table changes:      %d (last at %d ms)\n", s.TableChanges(), s.LastTableChange())
	fmt.Fprintf(bw, "messages sent:      %d (%d bytes)\n", st.Sent, st.BytesSent)
	fmt.Fprintf(bw, "delivered:          %d\n", st.Delivered)
	fmt.Fprintf(bw, "dropped link down:  %d\n", st.DroppedDown)
	fmt.Fprintf(bw, "lost (random):      %d\n", st.Lost)
	fmt.Fprintf(bw, "lost in flight:     %d\n", st.LostInFlight)
	return nil
}

func cmdCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ExitOnError)
	path := fs.String("topology", "", "topology JSON file (required)")
	inf := fs.Int("infinity", dv.DefaultConfig().Infinity, "DV infinity to validate")
	fs.Parse(args)
	if *path == "" {
		return fmt.Errorf("check: -topology is required")
	}
	t, err := net.LoadTopology(*path)
	if err != nil {
		return err
	}
	fmt.Printf("nodes: %d, links: %d\n", t.Nodes, len(t.Links))
	fmt.Printf("diameter (longest shortest path): %d\n", t.Diameter())
	fmt.Printf("bound on any loop-free route:     %d\n", t.RouteCostBound())
	warn, err := t.CheckInfinity(*inf)
	if err != nil {
		return err
	}
	if warn != "" {
		fmt.Println("warning:", warn)
	} else {
		fmt.Printf("infinity %d: ok\n", *inf)
	}
	return nil
}
