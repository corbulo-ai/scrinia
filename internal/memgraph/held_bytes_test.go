package memgraph

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHeldBytes_matchesColumnSizes: heldBytes charges, per node, the element sizes of the graph's per-node columns,
// and per edge in each direction the element sizes of every edge column of Adj (each slice field but Off, which is
// per node), as reflect states them.
func TestHeldBytes_matchesColumnSizes(t *testing.T) {
	t.Parallel()
	gt := reflect.TypeOf(Graph{})
	perNode := 0
	for _, name := range []string{"Kinds", "Owner", "Op", "Flags", "Why", "Exit"} {
		f, ok := gt.FieldByName(name)
		require.True(t, ok, name)
		perNode += int(f.Type.Elem().Size())
	}
	at := reflect.TypeOf(Adj{})
	perEdge, off := 0, 0
	for i := range at.NumField() {
		f := at.Field(i)
		switch {
		case f.Type.Kind() != reflect.Slice:
		case f.Name == "Off":
			off = int(f.Type.Elem().Size())
		default:
			perEdge += int(f.Type.Elem().Size())
		}
	}
	const n, m = 7, 11
	gr := &Graph{Kinds: make([]Kind, n)}
	gr.Fwd.To = make([]uint32, m)
	adj, nodes := gr.heldBytes()
	require.Equal(t, n*perNode, nodes, "per node: %d bytes", perNode)
	require.Equal(t, 2*(off*(n+1)+perEdge*m), adj, "per edge: %d bytes, per offset %d", perEdge, off)
}
