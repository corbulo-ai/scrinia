package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// focusFacts is a fact graph of 9 facts on nodes 10…18 (fact i on node 10+i), each recording an edge from its node to
// the node of every fact it reaches:
//
//	0 → 1 → 2 ⇄ 3 → 4 (end "target")     a start reaching the target through a cycle
//	5 → 6 (a break at 16)                 a start reaching a break
//	7 → 8 (end "other")                   a start reaching another end only
//	3 → 6                                 so 0 reaches both the target and the break: the target wins
//	pending: none, or fact 8 in the pending variant
func focusFacts(pending bool) *factGraph {
	fg := newFactGraph()
	out := [][]uint32{{1}, {2}, {3}, {2, 4, 6}, nil, {6}, nil, {8}, nil}
	for i := range out {
		fg.node = append(fg.node, uint32(10+i))
		fg.out = append(fg.out, out[i])
		var es [][2]uint32
		for _, g := range out[i] {
			es = append(es, [2]uint32{uint32(10 + i), 10 + g})
		}
		fg.edges = append(fg.edges, es)
		fg.ends = append(fg.ends, nil)
		fg.brk = append(fg.brk, nil)
	}
	fg.ends[4] = []endAt{{node: 14, name: "target"}}
	fg.ends[8] = []endAt{{node: 18, name: "other"}}
	fg.brk[6] = []uint32{16}
	if pending {
		fg.pend[8] = true
	}
	fg.starts = []uint32{0, 5, 7, 2, 4}
	return fg
}

// The focused keys focusReach gives every start are the keys sig's walk from that start gives (cohortKey), over a
// cycle, a break, an end of another name and a pending fact.
func TestFocusReach_keysEqualTheWalk(t *testing.T) {
	t.Parallel()
	d := &Desc{Trajectories: query.GroupCohortFocus + "target"}
	for _, pending := range []bool{false, true} {
		fg := focusFacts(pending)
		bits := fg.focusReach(d, "target")
		require.NotNil(t, bits)
		seen := make([]uint32, len(fg.node))
		for i, st := range fg.starts {
			want, wantOK := fg.sig(d, st, uint32(i+1), seen)
			got, gotOK := bits[st].sig(d, len(fg.starts))
			require.Equal(t, wantOK, gotOK, "start fact %d pending %v", st, pending)
			if wantOK {
				require.Equal(t, cohortKey(want, d.Trajectories), cohortKey(got, d.Trajectories), "start fact %d", st)
			}
		}
	}
	keys := map[uint32]string{}
	fg := focusFacts(false)
	bits := fg.focusReach(d, "target")
	for _, st := range fg.starts {
		sig, _ := bits[st].sig(d, len(fg.starts))
		keys[st] = cohortKey(sig, d.Trajectories)
	}
	require.Equal(t, map[uint32]string{0: "target", 5: query.CohortIncomplete, 7: query.CohortNone, 2: "target", 4: "target"}, keys)
}

// A fact recording an end at a node it does not reach itself leaves the keying to the walk (focusReach nil).
func TestFocusReach_endOutsideItsFactFallsBack(t *testing.T) {
	t.Parallel()
	fg := focusFacts(false)
	fg.ends[7] = []endAt{{node: 14, name: "target"}}
	require.Nil(t, fg.focusReach(&Desc{Trajectories: query.GroupCohortFocus + "target"}, "target"))
}

// A cohort-every key is its end only where every way from the start ends there: not where one crosses a break (0, 2:
// they reach the target too), ends elsewhere (7), or ends at a node that carries no end at all. A node carrying another
// end beside it is such an end. The walk gives the same key.
func TestFocusReach_every(t *testing.T) {
	t.Parallel()
	d := &Desc{Trajectories: query.GroupCohortEvery + "target"}
	keys := func(fg *factGraph) map[uint32]string {
		bits := fg.focusReach(d, "target")
		require.NotNil(t, bits)
		seen := make([]uint32, len(fg.node))
		out := map[uint32]string{}
		for i, st := range fg.starts {
			walked, _ := fg.sig(d, st, uint32(i+1), seen)
			got, _ := bits[st].sig(d, len(fg.starts))
			out[st] = cohortKey(got, d.Trajectories)
			require.Equal(t, cohortKey(walked, d.Trajectories), out[st], "start fact %d", st)
		}
		return out
	}
	broken := query.CohortIncomplete
	require.Equal(t, map[uint32]string{0: broken, 5: broken, 7: query.CohortNone, 2: broken, 4: "target"}, keys(focusFacts(false)))
	whole := focusFacts(false)
	whole.brk[6] = nil
	whole.ends[6] = []endAt{{node: 16, name: "library_result"}, {node: 16, name: "target"}}
	require.Equal(t, map[uint32]string{0: "target", 5: "target", 7: query.CohortNone, 2: "target", 4: "target"}, keys(whole))
	whole.edges[0] = [][2]uint32{{10, 30}, {30, 11}} // a hop that passes node 30, no fact of its own
	require.Equal(t, "target", keys(whole)[0])
	shut := focusFacts(false)
	shut.brk[6], shut.closed[16] = nil, true // nothing more comes from node 16: no way that ends elsewhere, and no limit
	require.Equal(t, map[uint32]string{0: "target", 5: query.CohortNone, 7: query.CohortNone, 2: "target", 4: "target"}, keys(shut))
	unnamed := focusFacts(false)
	unnamed.brk[6] = nil
	require.Equal(t, map[uint32]string{0: query.CohortNone, 5: query.CohortNone, 7: query.CohortNone, 2: query.CohortNone, 4: "target"}, keys(unnamed))
}
