package memgraph

import (
	"context"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// oneFunctionRun is a run over a graph of one function (callable 0) and one package variable (node 3) it reads, whose
// objects, kinds and steps are those given.
func oneFunctionRun(kinds []model.ObjectKind, h *heldObjects) (*run, *fnInfo) {
	x := &model.AcrossFacts{}
	x.Objects.Kind = kinds
	x.Objects.Type = make([]model.KeyHash, len(kinds))
	for range kinds {
		x.Objects.TypeWhy = append(x.Objects.TypeWhy, model.ReasonMissingType) // each member is its own holder (holdStep)
	}
	f := &fnInfo{x: x, b: &model.Body{}}
	f.off[0], f.n[0], f.off[1], f.n[1], f.off[2] = 1, 1, 2, 1, 3
	gr := &Graph{Kinds: []Kind{KindCallable, KindValue, KindBlock, KindDecl}, Owner: []uint32{0, 0, 0, 3},
		Flags: make([]Flag, 4), fns: []*fnInfo{f, nil, nil, nil}}
	gr.Flags[3] |= FlagGlobal
	gr.Fwd = Adj{Off: []uint32{0, 0, 0, 0, 1}, To: []uint32{1}, Fam: []graphaccess.Family{graphaccess.FamLink}, Kind: []model.EdgeKind{model.EdgeVGlobalRead}}
	gr.Rev = Adj{Off: make([]uint32, 5)}
	r := gr.newRun(&Desc{})
	r.ctx = context.Background()
	r.forwardTables()
	r.fw.objects[0] = h
	return r, f
}

// heldMember is the key of the member named by b.
func heldMember(b ...byte) heldKey {
	k := heldKey{kind: model.PartitionField}
	copy(k.key[:], b)
	return k
}

// TestHoldingsOf_oneAnswerWhateverTheOrder: an object two objects of a cycle hold is held by the same ways each time the
// question is asked, and the answer is not whole: a way through the cycle is left out.
func TestHoldingsOf_oneAnswerWhateverTheOrder(t *testing.T) {
	t.Parallel()
	// 0 is given to the function and holds 1 and 2, which hold each other and 3 both
	below := map[uint32][]heldStep{
		0: {{by: heldMember(1), to: 1}, {by: heldMember(2), to: 2}},
		1: {{by: heldMember(3), to: 2}, {by: heldMember(4), to: 3}},
		2: {{by: heldMember(5), to: 1}, {by: heldMember(6), to: 3}},
	}
	kinds := []model.ObjectKind{model.ObjParam, model.ObjRead, model.ObjRead, model.ObjRead}
	answers := map[string]bool{}
	for range 200 {
		r, f := oneFunctionRun(kinds, &heldObjects{below: below})
		r.fw.returned[0] = map[uint32]map[uint32]bool{}
		held, whole := r.holdingsOf(f, 3)
		require.Len(t, held, 1)
		require.False(t, whole, "a way of the cycle is left out")
		answers[r.fw.holds.textOf(held[0].ways)] = true
	}
	require.Len(t, answers, 1, "one index, one answer")
}

// TestHoldingsOf_keptWaysOfACycleAreNotWhole: the ways kept for an object of a cycle serve a second root; the answer built
// on them is not whole either, asked again or not.
func TestHoldingsOf_keptWaysOfACycleAreNotWhole(t *testing.T) {
	t.Parallel()
	below := map[uint32][]heldStep{
		0: {{by: heldMember(1), to: 2}},
		1: {{by: heldMember(2), to: 3}},
		2: {{by: heldMember(3), to: 3}, {by: heldMember(4), to: 4}},
		3: {{by: heldMember(5), to: 2}, {by: heldMember(6), to: 4}},
	}
	kinds := []model.ObjectKind{model.ObjParam, model.ObjParam, model.ObjRead, model.ObjRead, model.ObjRead}
	r, f := oneFunctionRun(kinds, &heldObjects{below: below})
	r.fw.returned[0] = map[uint32]map[uint32]bool{}
	for range 2 {
		held, whole := r.holdingsOf(f, 4)
		require.Len(t, held, 2, "both roots hold it")
		require.False(t, whole)
	}
}

// endsAfter is a context that ends once its error has been asked for left times.
type endsAfter struct {
	context.Context
	left int
}

func (c *endsAfter) Err() error {
	if c.left == 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

// variableChain is the objects of a function reading a package variable that leads down a chain of n members.
func variableChain(n int) ([]model.ObjectKind, *heldObjects) {
	h := &heldObjects{below: map[uint32][]heldStep{}, roots: map[uint32][]uint32{3: {0}}}
	kinds := []model.ObjectKind{model.ObjGlobal}
	for i := range n {
		h.below[uint32(i)] = []heldStep{{by: heldMember(byte(i), byte(i>>8), 1), to: uint32(i + 1)}}
		kinds = append(kinds, model.ObjRead)
	}
	return kinds, h
}

// TestWaysOf_endsWithItsQuestion: a question cancelled while a package variable's ways are made stops there with its
// context's error, and what was made by then is not kept as the variable's ways, nor as the function's stops. Control:
// not cancelled, the ways are one per object.
func TestWaysOf_endsWithItsQuestion(t *testing.T) {
	t.Parallel()
	const n = 500
	kinds, h := variableChain(n)
	r, _ := oneFunctionRun(kinds, h)
	require.Len(t, r.waysOf(3).byName, n+1, "control")
	require.NoError(t, r.err)

	r, _ = oneFunctionRun(kinds, h)
	r.ctx = &endsAfter{context.Background(), 10}
	require.LessOrEqual(t, len(r.waysOf(3).byName), 12, "it stops where the question ended")
	require.ErrorIs(t, r.err, context.Canceled)
	require.NotContains(t, r.fw.ways, uint32(3))

	r, f := oneFunctionRun(kinds, h)
	r.waysOf(3)
	r.ctx = &endsAfter{context.Background(), 10}
	r.stopsOf(f)
	require.ErrorIs(t, r.err, context.Canceled)
	require.NotContains(t, r.fw.stops, uint32(0))
}

// TestHoldTable_joinsAreCounted: the table counts each distinct way once (holdTable.made), however often it is asked for.
func TestHoldTable_joinsAreCounted(t *testing.T) {
	t.Parallel()
	tab := newHoldTable()
	build := func() {
		w := tab.written()
		for i := range 50 {
			w = tab.of(false, map[string]*holdWays{holdText(holdStep{by: heldMember(byte(i)), holder: heldMember(byte(i)).key}): w})
			tab.textOf(w)
		}
	}
	build()
	made := tab.bytes()
	require.Positive(t, made)
	build()
	require.Equal(t, made, tab.bytes(), fmt.Sprint("the same ways again: ", len(tab.byKey)))
}
