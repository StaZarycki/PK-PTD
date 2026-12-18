// Package router defines the contract between the simulator and routing
// protocols. A router is a state machine driven by three kinds of events
// (message, timer, link change) and it may only act through Env.
package router

import (
	"math/rand/v2"
	"sort"

	"ptdsim/internal/net"
	"ptdsim/internal/sim"
)

// NodeID identifies a router; it is the same as the network node id.
type NodeID = net.NodeID

// Message is a protocol message. SizeBytes is used for byte accounting.
type Message = net.Message

// Neighbor is an adjacent router over a link that is currently up.
type Neighbor = net.Neighbor

// NoRoute is the next hop of a destination that is unreachable.
const NoRoute NodeID = -1

// Env is everything a router can see and do.
type Env interface {
	Now() sim.Time
	Send(to NodeID, msg Message)      // delivered after the link delay, may be lost
	SetTimer(delay sim.Time, tag int) // fires OnTimer(tag)
	Neighbors() []Neighbor            // only links that are currently up, sorted by id
	Rand() *rand.Rand                 // this router's own random stream
}

// Route is one routing table entry.
type Route struct {
	NextHop NodeID
	Metric  int
}

// Router is a routing protocol instance running on one node.
type Router interface {
	Start(env Env)
	OnMessage(from NodeID, msg Message)
	OnTimer(tag int)
	OnLinkChange(neighbor NodeID, up bool, cost int)
	// Table returns a snapshot of the routing table without the router's own
	// entry. Callers must iterate over it in sorted key order.
	Table() map[NodeID]Route
}

// SortedKeys returns the keys of a map keyed by NodeID in ascending order.
// Use it instead of ranging over the map wherever the order matters.
func SortedKeys[V any](m map[NodeID]V) []NodeID {
	keys := make([]NodeID, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}
