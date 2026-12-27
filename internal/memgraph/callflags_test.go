package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCallFlags: a link row's call flags. A library's call of a repository callable (EdgeKCallback) stores the
// operand slot it is passed at in aux, never flags: argument 0 is slot 3, whose bits would read as AuxDefer and
// AuxSpawn, and slot 8 as AuxCreation. Every other call kind's aux is its flags. Only a family whose Aux holds call
// bits (the link family) states a creation: a made memory-follow row is EdgeKStatic with a cell id in Aux.
func TestCallFlags(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		kind model.EdgeKind
		aux  uint32
		want uint32
	}{
		{"a callback at argument 0 is no deferred or spawned call", model.EdgeKCallback, 3, 0},
		{"a callback at argument 5 is no creation", model.EdgeKCallback, 8, 0},
		{"a deferred static call", model.EdgeKStatic, model.AuxDefer, model.AuxDefer},
		{"a function value's creation", model.EdgeKStatic, model.AuxCreation, model.AuxCreation},
		{"a spawned call through a value", model.EdgeKFuncValue, model.AuxSpawn, model.AuxSpawn},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, callFlags(tc.kind, tc.aux))
			require.Equal(t, tc.want&model.AuxCreation != 0, ResEdge{Fam: graphaccess.FamLink}.stored(&Adj{Kind: []model.EdgeKind{tc.kind},
				Aux: []uint32{tc.aux}, Slot: []uint32{0}}, 0).Creation)
		})
	}
	for _, fam := range []graphaccess.Family{FamCellCall, FamCellCaller, FamCellSegment} {
		t.Run("a made "+FamilyName(fam)+" row carrying a cell whose id has bit 3 is no creation", func(t *testing.T) {
			cell := cellBit | 8
			require.False(t, ResEdge{Fam: fam}.stored(&Adj{Kind: []model.EdgeKind{model.EdgeKStatic}, Aux: []uint32{cell},
				Slot: []uint32{0}}, 0).Creation)
		})
	}
}

// TestHandlerOpsValid: the wiring rows' HandlerOp column is one per row, each the row's own op, a call op of the body
// or an element write (a list router's element); anything else fails the load (a corrupt record), never drops the
// handler rows.
func TestHandlerOpsValid(t *testing.T) {
	t.Parallel()
	b := &model.Body{Ops: model.Ops{Kind: []model.OpKind{model.OpCall, model.OpLiteral, model.OpCall, model.OpElemWrite}}}
	for _, tc := range []struct {
		name    string
		w       model.AcrossWiring
		wantErr string
	}{
		{"the row's own call", model.AcrossWiring{Op: []model.OpIx{0}, HandlerOp: []model.OpIx{0}}, ""},
		{"a decorator's applying call", model.AcrossWiring{Op: []model.OpIx{0}, HandlerOp: []model.OpIx{2}}, ""},
		{"a list element's write", model.AcrossWiring{Op: []model.OpIx{0}, HandlerOp: []model.OpIx{3}}, ""},
		{"a shorter column", model.AcrossWiring{Op: []model.OpIx{0, 2}, HandlerOp: []model.OpIx{0}}, "2 wiring rows, 1 HandlerOp"},
		{"no call op", model.AcrossWiring{Op: []model.OpIx{0}, HandlerOp: []model.OpIx{1}}, "HandlerOp 1 is no call or element write op"},
		{"past the body", model.AcrossWiring{Op: []model.OpIx{0}, HandlerOp: []model.OpIx{9}}, "HandlerOp 9 is no call or element write op"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := handlerOpsValid(&tc.w, b)
			if tc.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tc.wantErr)
		})
	}
}
