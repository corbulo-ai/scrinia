package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// narrowedGraph is a dispatch call whose receiver is stored narrowed to type T: callable 0 owns call site 2, whose
// link row goes to dispatch node 4 and whose narrow row to type node 5 (T); callable 1 owns value 3, the callee end
// of the edge the question takes. cand are the implementer type keys the dispatch node's stored candidate rows give
// callable 1.
func narrowedGraph(cand []model.KeyHash) *Graph {
	gr := &Graph{
		Kinds:    []Kind{KindCallable, KindCallable, KindValue, KindValue, KindCallable, KindType},
		Owner:    []uint32{0, 1, 0, 1, 4, 5},
		fns:      []*fnInfo{{}, {}, nil, nil, nil, nil},
		declBase: 5,
		decl:     []DeclKey{{Key: model.KeyHash{'T'}, Plane: KindType}},
		cl: &model.CallLayer{Nodes: model.CallLayerNodes{Unit: []uint32{0, 0, 0, 0, model.NoIndex, model.NoIndex},
			Key: make([]model.KeyHash, 6)}},
		candRecv: map[[2]uint32][]model.KeyHash{},
	}
	gr.Fwd = Adj{Off: []uint32{0, 0, 0, 2, 2, 2, 2}, To: []uint32{4, 5},
		Fam: []graphaccess.Family{graphaccess.FamLink, graphaccess.FamNarrow}, Kind: []model.EdgeKind{model.EdgeKInterface, model.EdgeInvalid}}
	if cand != nil {
		gr.candRecv[[2]uint32{4, 1}] = cand
	}
	return gr
}

// A narrowed call's callee that is no stored candidate of the call's dispatch node is a defect of the index: the
// stored rows disagree. It fails alone: the edge is not taken and the call is a
// break of the answer, absent with InternalFailure, never an error that ends the question — and with it the whole
// document. Controls: a candidate of the narrowed type is the callee the call runs; a candidate of another type is
// not, and neither is a break.
func TestNarrowed_calleeWithNoCandidateRowIsABreak(t *testing.T) {
	t.Parallel()
	gr := narrowedGraph(nil)
	r := gr.newRun(&Desc{})
	ok := r.narrowed(model.EdgeKInterface, 2, 2, 3)
	require.False(t, ok, "the edge to a callee the stored rows do not name is not taken")
	require.Len(t, r.res.Breaks, 1)
	b := r.res.Breaks[0]
	require.Equal(t, uint32(2), b.At, "the break is at the call")
	require.Equal(t, "absent", b.Kind)
	require.Equal(t, model.ReasonInternalFailure, b.Reason)
	require.Equal(t, "an index defect: a narrowed call's callee is no stored candidate of the call's dispatch node", b.Detail)
	require.Equal(t, []ResEdge{{From: 2, To: 1, Via: "narrowed callee", Candidate: true}}, b.Candidates, "the callee is the break's candidate")

	gr = narrowedGraph([]model.KeyHash{{'T'}})
	r = gr.newRun(&Desc{})
	ok = r.narrowed(model.EdgeKInterface, 2, 2, 3)
	require.True(t, ok)
	require.Empty(t, r.res.Breaks)

	gr = narrowedGraph([]model.KeyHash{{'U'}})
	r = gr.newRun(&Desc{})
	ok = r.narrowed(model.EdgeKInterface, 2, 2, 3)
	require.False(t, ok)
	require.Empty(t, r.res.Breaks)
}
