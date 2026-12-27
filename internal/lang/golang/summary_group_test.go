package golang

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A recursive group whose summaries still change at its fuse: every summary of it states the recursion as open beside
// what its last round found, so none reads as complete. A group that settles before its fuse has no such open.
func TestGroupAtItsFuseIsOpen(t *testing.T) {
	t.Parallel()
	group := func() *sumSearch {
		st := &sumSearch{on: map[sumKey]int{}, sofar: map[sumKey]*lang.LibrarySummary{}}
		for i, name := range []string{"a", "b"} {
			k := sumKey{path: "example.com/lib", name: name}
			st.on[k] = i
			st.order = append(st.order, pending{k: k})
		}
		a, b := st.order[0].k, st.order[1].k
		st.met = map[sumKey]map[sumKey]bool{a: {b: true}, b: {a: true}}
		return st
	}
	// each reading of a callable says the other of two callbacks until its reading number stops
	turning := func(stops int) func(pending) (*lang.LibrarySummary, error) {
		reads := map[sumKey]int{}
		return func(g pending) (*lang.LibrarySummary, error) {
			reads[g.k] = min(reads[g.k]+1, stops)
			return &lang.LibrarySummary{Callbacks: []lang.SummaryCallback{{Input: int32(reads[g.k] % 2)}}}, nil
		}
	}

	at := group()
	require.NoError(t, at.settle(6, turning(100)))
	settled := group()
	require.NoError(t, settled.settle(6, turning(3)))
	for _, g := range at.order {
		s := at.sofar[g.k]
		require.False(t, s.Complete(), g.k.name)
		require.Equal(t, []lang.SummaryOpen{{Reason: model.ReasonNotBuilt, About: "recursion through " + g.k.text()}}, s.Open)
		require.Len(t, s.Callbacks, 1, "what the last round found stays")
		require.True(t, settled.sofar[g.k].Complete(), g.k.name)
	}
}

// What one callable of a settled group states reaches every callable that reaches it by the group's calls, however many:
// in the ring a → b → c → d → a only d states anything of its own, three calls from a, and all four state it after.
// Taken in the order a, b, c, d a pass brings a row one call nearer to a; in the order d, c, b, a one pass brings it all
// the way: both orders end at the same summaries. d's rows are about its input 0, which each callable hands on from its
// own input 1, so the input a row is about turns with every call.
func TestGroupStatesReachTheWholeRing(t *testing.T) {
	t.Parallel()
	names := []string{"a", "b", "c", "d"}
	key := func(i int) sumKey { return sumKey{path: "example.com/lib", name: names[i%len(names)]} }
	callee := func(n string) lang.CalleeName { return lang.CalleeName{Pkg: "example.com/other", Name: n} }
	settled := func(order []int) map[sumKey]*lang.LibrarySummary {
		st := &sumSearch{sofar: map[sumKey]*lang.LibrarySummary{}, taken: map[sumKey][]taken{}}
		for _, i := range order {
			st.order = append(st.order, pending{k: key(i)})
			swap := map[int32]map[int32]bool{0: {1: true}, 1: {0: true}}
			st.taken[key(i)] = []taken{{callee: key(i + 1), in: swap, below: map[int32][]int32{0: {1}, 1: {0}}}}
		}
		require.NoError(t, st.settle(8, func(g pending) (*lang.LibrarySummary, error) {
			s := &lang.LibrarySummary{Params: 2, Read: []lang.CalleeName{g.k.callee()}}
			if g.k == key(3) {
				s.Panics = true
				s.Open = []lang.SummaryOpen{{Reason: model.ReasonOpenDispatch, About: "d"}}
				s.Effects = []lang.SummaryEffect{{Label: model.LabelFile, Input: 0}}
				s.Writes = []lang.SummaryWrite{{Below: 0, From: model.InputNone}}
				s.Stops, s.Named = []lang.CalleeName{callee("stop")}, []lang.CalleeName{callee("named")}
			}
			return s, nil
		}))
		return st.sofar
	}

	forward, back := settled([]int{0, 1, 2, 3}), settled([]int{3, 2, 1, 0})
	require.Equal(t, forward, back)
	for i := range names {
		s := forward[key(i)]
		require.True(t, s.Panics, names[i])
		require.Equal(t, []lang.SummaryOpen{{Reason: model.ReasonOpenDispatch, About: "d"}}, s.Open, names[i])
		require.Equal(t, []lang.CalleeName{callee("stop")}, s.Stops, names[i])
		require.Equal(t, []lang.CalleeName{callee("named")}, s.Named, names[i])
		require.Len(t, s.Read, len(names), names[i])
		// three calls from d for a, two for b, one for c, and none or a whole turn of four for d: input 0 or 1 by parity
		at := int32((3 - i) % 2)
		require.Equal(t, []lang.SummaryEffect{{Label: model.LabelFile, Input: at}}, s.Effects, names[i])
		require.True(t, slices.Contains(s.Writes, lang.SummaryWrite{Below: at, From: model.InputNone}), names[i])
		require.Len(t, s.Writes, 1, names[i])
	}
}

// A round walks a callable again only when one it met changed in the round before. In the ring a → b → c → a the second
// round changes c alone, so the third walks b, which calls it, and not a or c.
func TestGroupWalksWhatACalleeChanged(t *testing.T) {
	t.Parallel()
	key := func(n string) sumKey { return sumKey{path: "example.com/lib", name: n} }
	st := &sumSearch{sofar: map[sumKey]*lang.LibrarySummary{},
		met: map[sumKey]map[sumKey]bool{key("a"): {key("b"): true}, key("b"): {key("c"): true}, key("c"): {key("a"): true}}}
	for _, n := range []string{"a", "b", "c"} {
		st.order = append(st.order, pending{k: key(n)})
	}
	walks := map[string]int{}
	require.NoError(t, st.settle(20, func(g pending) (*lang.LibrarySummary, error) {
		walks[g.k.name]++
		n := int32(1)
		if g.k.name == "c" {
			n = int32(min(walks["c"], 2))
		}
		return &lang.LibrarySummary{Flows: []lang.SummaryFlow{{From: 0, To: n}}}, nil
	}))
	// round 0 walks and changes all three, round 1 walks all three and changes c, round 2 walks b, which stays
	require.Equal(t, map[string]int{"a": 2, "b": 3, "c": 2}, walks)
}
