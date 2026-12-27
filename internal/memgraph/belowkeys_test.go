package memgraph

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestKeyDAG_holdsIsTheUnionBelow: on random condensations (each component calling components numbered
// below it) with random own keys, written by putOwn and putBelow as the below run writes them, holds answers, for
// every component and key, whether the union of the own keys of the components at or below it holds the key: the
// set the record stored flattened before. The answers are asked in a random order, so the memo is read part-filled.
func TestKeyDAG_holdsIsTheUnionBelow(t *testing.T) {
	t.Parallel()
	rng := &xorshift{s: 1695}
	for range 50 {
		nc, nk := 1+rng.IntN(40), 1+rng.IntN(12)
		s := &callSCCs{succs: make([][]uint32, nc), members: make([][]uint32, nc)}
		own := make([][]uint32, nc)
		for c := range nc {
			for d := range c {
				if rng.IntN(4) == 0 {
					s.succs[c] = append(s.succs[c], uint32(d))
				}
			}
			for k := range nk {
				if rng.IntN(6) == 0 {
					own[c] = append(own[c], uint32(100+k)) // key ids, not rows
				}
			}
		}
		row := map[uint32]uint32{}
		for k := range nk {
			row[uint32(100+k)] = uint32(k)
		}
		var spans, below []model.Span
		var members, belowComp []uint32
		_, err := putOwn(own, row, &spans, &members)
		require.NoError(t, err)
		_, err = putBelow(s, &below, &belowComp)
		require.NoError(t, err)
		d := newKeyDAG(spans, members, below, belowComp, nk)
		// the flattened sets, bottom-up
		flat := make([]map[uint32]bool, nc)
		for c := range nc {
			flat[c] = map[uint32]bool{}
			for _, k := range own[c] {
				flat[c][row[k]] = true
			}
			for _, x := range s.succs[c] {
				for k := range flat[x] {
					flat[c][k] = true
				}
			}
		}
		var asks [][2]uint32
		for c := range nc {
			for k := range nk {
				asks = append(asks, [2]uint32{uint32(c), uint32(k)})
			}
		}
		for i := len(asks) - 1; i > 0; i-- { // a fixed shuffle
			j := rng.IntN(i + 1)
			asks[i], asks[j] = asks[j], asks[i]
		}
		for _, a := range asks {
			require.Equal(t, flat[a[0]][a[1]], d.holds(a[0], a[1]), "component %d key %d", a[0], a[1])
		}
		require.False(t, d.holds(uint32(nc), 0), "a component past the family holds nothing")
		require.False(t, d.holds(0, uint32(nk)), "a key past the family is held nowhere")
	}
}

// TestKeyDAG_holdsConcurrent: questions running concurrently share a family's memo (keyReach's lock per key): the
// answers of a fan-out of every (component, key) at width 8 are the ones at width 1, under -race.
func TestKeyDAG_holdsConcurrent(t *testing.T) {
	t.Parallel()
	const nc, nk = 200, 5
	s := &callSCCs{succs: make([][]uint32, nc), members: make([][]uint32, nc)}
	own := make([][]uint32, nc)
	row := map[uint32]uint32{}
	for k := range nk {
		row[uint32(k)] = uint32(k)
	}
	for c := 1; c < nc; c++ {
		s.succs[c] = []uint32{uint32(c - 1), uint32(c / 2)}
		if c%37 == 0 {
			own[c] = []uint32{uint32(c % nk)}
		}
	}
	var spans, below []model.Span
	var members, belowComp []uint32
	_, err := putOwn(own, row, &spans, &members)
	require.NoError(t, err)
	_, err = putBelow(s, &below, &belowComp)
	require.NoError(t, err)
	var asks [][2]uint32
	for c := nc - 1; c >= 0; c-- {
		for k := range nk {
			asks = append(asks, [2]uint32{uint32(c), uint32(k)})
		}
	}
	answers := func(width int) []bool {
		d := newKeyDAG(spans, members, below, belowComp, nk)
		lim, err := capacity.Effective(capacity.MinClaimBytes(), width)
		require.NoError(t, err)
		units := make([]capacity.Unit, len(asks))
		for i := range units {
			units[i] = capacity.Unit{Name: "ask"}
		}
		out := make([]bool, 0, len(asks))
		require.NoError(t, capacity.Ordered(context.Background(), lim, capacity.QuestionMemory, "key dag test", units, nil,
			func(_ context.Context, i int) (bool, error) { return d.holds(asks[i][0], asks[i][1]), nil },
			func(_ int, r bool) error { out = append(out, r); return nil }))
		return out
	}
	require.Equal(t, answers(1), answers(8))
}

// xorshift is a fixed sequence of pseudo-random numbers for the tests' random shapes (the same on every run).
type xorshift struct{ s uint64 }

// IntN is the next number in [0, n).
func (x *xorshift) IntN(n int) int {
	x.s ^= x.s << 13
	x.s ^= x.s >> 7
	x.s ^= x.s << 17
	return int(x.s % uint64(n))
}
