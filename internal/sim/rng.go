package sim

import "math/rand/v2"

// Stream namespaces. Every consumer of randomness (a link, a router) gets
// its own PCG stream derived from the run seed, so that extra draws in one
// place never shift the draws made somewhere else.
const (
	streamLink uint64 = 1 << 32
	streamNode uint64 = 2 << 32
)

// LinkStream returns the stream identifier of link number i.
func LinkStream(i int) uint64 { return streamLink | uint64(uint32(i)) }

// NodeStream returns the stream identifier of node number i.
func NodeStream(i int) uint64 { return streamNode | uint64(uint32(i)) }

// NewRand returns a PCG generator for the given seed and stream. The same
// (seed, stream) pair always yields the same sequence.
func NewRand(seed, stream uint64) *rand.Rand {
	s1 := splitmix64(seed ^ splitmix64(stream))
	s2 := splitmix64(s1 ^ stream)
	return rand.New(rand.NewPCG(s1, s2))
}

// splitmix64 is a well-known 64-bit mixing function used to turn related
// inputs (seed, seed+1, stream ids) into unrelated generator states.
func splitmix64(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	z := x
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}
