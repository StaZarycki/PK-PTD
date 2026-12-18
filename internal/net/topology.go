// Package net models the network: nodes, bidirectional links with cost,
// delay, loss and up/down state, and message delivery as simulation events.
// It knows nothing about routing protocols.
package net

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
)

// NodeID identifies a node. Nodes are numbered from 0.
type NodeID int

// LinkSpec describes one bidirectional link in a topology file.
type LinkSpec struct {
	A, B     NodeID
	Cost     int     // routing cost, >= 1
	DelayMs  int64   // fixed one-way delay
	JitterMs int64   // extra delay drawn uniformly from [0, JitterMs]
	Loss     float64 // probability that a message is lost, in [0, 1]
}

// Topology is a validated network description.
type Topology struct {
	Nodes int
	Names []string // optional display names, one per node
	Links []LinkSpec
}

type rawLink struct {
	A        *int    `json:"a"`
	B        *int    `json:"b"`
	Cost     *int    `json:"cost"`
	DelayMs  int64   `json:"delayMs"`
	JitterMs int64   `json:"jitterMs"`
	Loss     float64 `json:"loss"`
}

type rawTopology struct {
	Nodes int       `json:"nodes"`
	Names []string  `json:"names"`
	Links []rawLink `json:"links"`
}

// ParseTopology reads and validates a JSON topology. Unknown keys are
// rejected so that typos do not silently fall back to defaults. A link
// without "cost" gets cost 1.
func ParseTopology(r io.Reader) (*Topology, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var raw rawTopology
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("parse topology: %w", err)
	}
	t := &Topology{Nodes: raw.Nodes, Names: raw.Names}
	for i, l := range raw.Links {
		if l.A == nil || l.B == nil {
			return nil, fmt.Errorf("link %d: fields \"a\" and \"b\" are required", i)
		}
		cost := 1
		if l.Cost != nil {
			cost = *l.Cost
		}
		t.Links = append(t.Links, LinkSpec{
			A: NodeID(*l.A), B: NodeID(*l.B), Cost: cost,
			DelayMs: l.DelayMs, JitterMs: l.JitterMs, Loss: l.Loss,
		})
	}
	if err := t.Validate(); err != nil {
		return nil, err
	}
	return t, nil
}

// LoadTopology reads a topology from a JSON file.
func LoadTopology(path string) (*Topology, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	t, err := ParseTopology(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return t, nil
}

// Validate checks the topology for structural errors.
func (t *Topology) Validate() error {
	if t.Nodes < 1 {
		return fmt.Errorf("topology must have at least one node, got %d", t.Nodes)
	}
	if len(t.Names) != 0 {
		if len(t.Names) != t.Nodes {
			return fmt.Errorf("names: got %d names for %d nodes", len(t.Names), t.Nodes)
		}
		seen := make(map[string]bool, len(t.Names))
		for i, n := range t.Names {
			if n == "" {
				return fmt.Errorf("names: node %d has an empty name", i)
			}
			if seen[n] {
				return fmt.Errorf("names: duplicate name %q", n)
			}
			seen[n] = true
		}
	}
	seen := make(map[[2]NodeID]bool, len(t.Links))
	for i, l := range t.Links {
		if l.A < 0 || int(l.A) >= t.Nodes || l.B < 0 || int(l.B) >= t.Nodes {
			return fmt.Errorf("link %d (%d-%d): node out of range 0..%d", i, l.A, l.B, t.Nodes-1)
		}
		if l.A == l.B {
			return fmt.Errorf("link %d: self-loop on node %d", i, l.A)
		}
		k := linkKey(l.A, l.B)
		if seen[k] {
			return fmt.Errorf("link %d: duplicate link %d-%d", i, l.A, l.B)
		}
		seen[k] = true
		if l.Cost < 1 {
			return fmt.Errorf("link %d (%d-%d): cost must be >= 1, got %d", i, l.A, l.B, l.Cost)
		}
		if l.DelayMs < 0 || l.JitterMs < 0 {
			return fmt.Errorf("link %d (%d-%d): delay and jitter must be >= 0", i, l.A, l.B)
		}
		if math.IsNaN(l.Loss) || l.Loss < 0 || l.Loss > 1 {
			return fmt.Errorf("link %d (%d-%d): loss must be in [0, 1], got %v", i, l.A, l.B, l.Loss)
		}
	}
	return nil
}

// Name returns the display name of a node: its entry in Names or its number.
func (t *Topology) Name(n NodeID) string {
	if int(n) >= 0 && int(n) < len(t.Names) {
		return t.Names[n]
	}
	return strconv.Itoa(int(n))
}

// Diameter returns the largest shortest-path cost between any two connected
// nodes, with every link up. Unconnected pairs are ignored.
func (t *Topology) Diameter() int {
	const inf = math.MaxInt64 / 4
	n := t.Nodes
	d := make([][]int64, n)
	for i := range d {
		d[i] = make([]int64, n)
		for j := range d[i] {
			if i != j {
				d[i][j] = inf
			}
		}
	}
	for _, l := range t.Links {
		c := int64(l.Cost)
		if c < d[l.A][l.B] {
			d[l.A][l.B], d[l.B][l.A] = c, c
		}
	}
	for k := 0; k < n; k++ {
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				if d[i][k]+d[k][j] < d[i][j] {
					d[i][j] = d[i][k] + d[k][j]
				}
			}
		}
	}
	var max int64
	for i := range d {
		for j := range d[i] {
			if d[i][j] < inf && d[i][j] > max {
				max = d[i][j]
			}
		}
	}
	return int(max)
}

// RouteCostBound returns an upper bound on the cost of any loop-free route
// in the topology, also after links fail: (nodes - 1) * largest link cost.
func (t *Topology) RouteCostBound() int {
	maxCost := 0
	for _, l := range t.Links {
		if l.Cost > maxCost {
			maxCost = l.Cost
		}
	}
	return (t.Nodes - 1) * maxCost
}

// CheckInfinity validates a distance-vector "infinity" against the topology.
// It returns an error when inf is not larger than the diameter, because then
// some valid routes would be reported as unreachable. It returns a warning
// when inf is not larger than RouteCostBound: valid routes are fine with all
// links up, but a detour taken after a failure could reach inf.
func (t *Topology) CheckInfinity(inf int) (warning string, err error) {
	if inf < 2 {
		return "", fmt.Errorf("infinity must be >= 2, got %d", inf)
	}
	if d := t.Diameter(); d >= inf {
		return "", fmt.Errorf("infinity %d is not larger than the longest shortest path (%d) in the topology; "+
			"valid routes would be reported as unreachable; use infinity >= %d", inf, d, d+1)
	}
	if b := t.RouteCostBound(); b >= inf {
		return fmt.Sprintf("infinity %d may be too small after link failures: a loop-free route can cost up to %d; "+
			"use infinity >= %d to be safe", inf, b, b+1), nil
	}
	return "", nil
}

func linkKey(a, b NodeID) [2]NodeID {
	if a > b {
		a, b = b, a
	}
	return [2]NodeID{a, b}
}
