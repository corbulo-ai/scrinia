package tree_sitter

/*
#cgo CFLAGS: -Iinclude -Isrc -std=c11 -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE
#include <tree_sitter/api.h>
#include "columns.h"
*/
import "C"

import (
	"fmt"
	"runtime"
	"unsafe"
)

// Local patch (PATCHES.md, "Tree columns").

// Flags of a node in [Columns].
const (
	ColumnNamed    = uint8(C.TS_GO_NAMED)
	ColumnExtra    = uint8(C.TS_GO_EXTRA)
	ColumnError    = uint8(C.TS_GO_ERROR)
	ColumnMissing  = uint8(C.TS_GO_MISSING)
	ColumnHasError = uint8(C.TS_GO_HAS_ERROR)
)

// Columns are the nodes of a subtree in depth-first order, a column for each fact: a node is its row. Kind is its
// symbol, Field its field in its parent (0: none), Start and End its bytes, Parent, First and Next the rows of its
// parent, its first child and its next sibling (-1: none). The types are the caller's own names of a symbol, a field
// and a row.
type Columns[K, F ~uint16, R ~int32] struct {
	Kind                []K
	Field               []F
	Start, End          []uint32
	Flags               []uint8
	Parent, First, Next []R
}

// CopyColumns copies the subtree of n, in one call into C: a cursor asked from Go takes a dozen calls for each node.
func CopyColumns[K, F ~uint16, R ~int32](n *Node) (*Columns[K, F, R], error) {
	count, err := descendants(n)
	if err != nil {
		return nil, err
	}
	c := &Columns[K, F, R]{Kind: make([]K, count), Field: make([]F, count), Start: make([]uint32, count), End: make([]uint32, count),
		Flags: make([]uint8, count), Parent: make([]R, count), First: make([]R, count), Next: make([]R, count)}
	got := copyColumns(n, count, unsafe.Pointer(&c.Kind[0]), unsafe.Pointer(&c.Field[0]), unsafe.Pointer(&c.Start[0]), unsafe.Pointer(&c.End[0]),
		unsafe.Pointer(&c.Flags[0]), unsafe.Pointer(&c.Parent[0]), unsafe.Pointer(&c.First[0]), unsafe.Pointer(&c.Next[0]))
	if got != count {
		return nil, fmt.Errorf("tree-sitter: a subtree of %d nodes has %d under its cursor", count, got)
	}
	return c, nil
}

// descendants is the number of nodes of n's subtree, n among them.
func descendants(n *Node) (int, error) {
	count := uint32(C.ts_node_descendant_count(n._inner))
	if count == 0 || count > ^uint32(0)>>1 {
		return 0, fmt.Errorf("tree-sitter: a subtree of %d nodes", count)
	}
	return int(count), nil
}

func copyColumns(n *Node, count int, kind, field, start, end, flags, parent, first, next unsafe.Pointer) int {
	got := int(C.ts_go_columns(n._inner, C.uint32_t(count), (*C.uint16_t)(kind), (*C.uint16_t)(field), (*C.uint32_t)(start), (*C.uint32_t)(end),
		(*C.uint8_t)(flags), (*C.int32_t)(parent), (*C.int32_t)(first), (*C.int32_t)(next)))
	runtime.KeepAlive(n)
	return got
}

// What [Node.Select] does with a node of a kind.
const (
	SelectPick  = uint8(C.TS_GO_PICK)  // it is given
	SelectScope = uint8(C.TS_GO_SCOPE) // it is the scope of what begins before its end
)

// Selected is a node [Node.Select] found, and the symbol of the innermost scope it is in (-1: none).
type Selected struct {
	Node  Node
	Scope int32
}

// Select gives the nodes of n's subtree, depth first, whose kind (by symbol) kinds picks, and every ERROR and MISSING node,
// below which it does not look: in two calls into C, one of which counts.
func (n *Node) Select(kinds []uint8) []Selected {
	if len(kinds) == 0 {
		kinds = []uint8{0}
	}
	pick, count := (*C.uint8_t)(&kinds[0]), C.uint32_t(len(kinds))
	found := C.ts_go_select(n._inner, pick, count, 0, nil, nil)
	if found == 0 {
		return nil
	}
	nodes, scope := make([]C.TSNode, found), make([]C.int32_t, found)
	C.ts_go_select(n._inner, pick, count, found, &nodes[0], &scope[0])
	runtime.KeepAlive(n)
	out := make([]Selected, found)
	for i := range out {
		out[i] = Selected{Node: Node{_inner: nodes[i]}, Scope: int32(scope[i])}
	}
	return out
}

// ChildValues are n's children in order, named says the named ones alone, in one call into C. Child and NamedChild find a child by counting from
// the first: a node with many comments keeps its children in one long row, and going through them by number takes the square of their count.
func (n *Node) ChildValues(named bool) []Node {
	count, only := n.ChildCount(), C.int(0)
	if named {
		count, only = n.NamedChildCount(), 1
	}
	if count == 0 {
		return nil
	}
	nodes := make([]C.TSNode, count)
	got := C.ts_go_children(n._inner, only, C.uint32_t(count), &nodes[0])
	runtime.KeepAlive(n)
	out := make([]Node, min(uint(got), count))
	for i := range out {
		out[i] = Node{_inner: nodes[i]}
	}
	return out
}
