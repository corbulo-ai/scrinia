package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestChainEnd: a read with several own variables (a library call's loads, one cell read each) ends its other-code
// chain only where every one was replaced. The other-code chain (variable 0) of the stated function: entry -> op 1 ->
// op 2 -> op 3, and a merge (row 0) before op 4 (another branch). A read whose variables were replaced at op 3 and at
// op 1 ends at op 1 (further back: other code between op 1 and op 3 may still write the variable op 1 replaced), in
// either order; a read one of whose variables has no replacing write, or whose points lie on no one chain (op 4 behind
// a merge), has no end.
func TestChainEnd(t *testing.T) {
	t.Parallel()
	const oc = 0
	x := &model.AcrossFacts{Prev: model.AcrossPrev{
		Def:       []model.OpIx{1, 2, 3, 4},
		Partition: []uint32{oc, oc, oc, oc},
		Kind:      []model.MemNodeKind{model.MemEntry, model.MemDef, model.MemDef, model.MemMerge},
		Ref:       []uint32{0, 1, 2, 0},
	}}
	op := func(n uint32) cellbind.Node { return cellbind.Node{Kind: model.MemDef, Ref: n} }
	none := cellbind.Node{}
	tests := []struct {
		name   string
		points []cellbind.Node
		want   cellbind.Node
		ok     bool
	}{
		{"one variable", []cellbind.Node{op(2)}, op(2), true},
		{"the same point twice", []cellbind.Node{op(2), op(2)}, op(2), true},
		{"the further point, nearer first", []cellbind.Node{op(3), op(1)}, op(1), true},
		{"the further point, further first", []cellbind.Node{op(1), op(3)}, op(1), true},
		{"the entry is furthest back", []cellbind.Node{op(2), cellbind.EntryNode}, cellbind.EntryNode, true},
		{"a variable not replaced", []cellbind.Node{op(2), none}, none, false},
		{"not replaced first", []cellbind.Node{none, op(2)}, none, false},
		{"points on no one chain", []cellbind.Node{op(2), op(4)}, none, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := chainEnd(x, oc, tt.points)
			require.Equal(t, tt.ok, ok)
			require.Equal(t, tt.want, got)
		})
	}
}
