package tree_sitter

/*
#cgo CFLAGS: -Iinclude -Isrc -std=c11 -D_POSIX_C_SOURCE=200112L -D_DEFAULT_SOURCE
#include <tree_sitter/api.h>
*/
import "C"

// Local patch (PATCHES.md, "Node values").
//
// The upstream accessors return *Node, which escapes to the heap on every call (the cgo call
// prevents inlining): one allocation per node visited. These return the node by value.

// CurrentNode returns the cursor's current node by value.
func (tc *TreeCursor) CurrentNode() Node {
	return Node{_inner: C.ts_tree_cursor_current_node(&tc._inner)}
}

// ChildValue returns child i by value; false when there is none.
func (n *Node) ChildValue(i uint) (Node, bool) {
	return nodeValue(C.ts_node_child(n._inner, C.uint(i)))
}

// NamedChildValue returns named child i by value; false when there is none.
func (n *Node) NamedChildValue(i uint) (Node, bool) {
	return nodeValue(C.ts_node_named_child(n._inner, C.uint(i)))
}

// ChildByFieldIdValue returns the first child with field id fieldId by value; false when there is none.
func (n *Node) ChildByFieldIdValue(fieldId uint16) (Node, bool) {
	return nodeValue(C.ts_node_child_by_field_id(n._inner, C.uint16_t(fieldId)))
}

func nodeValue(node C.TSNode) (Node, bool) {
	if node.id == nil {
		return Node{}, false
	}
	return Node{_inner: node}, true
}
