package treesitter

import (
	sitter "github.com/corbulo-ai/scrinia/internal/third_party/go-tree-sitter"
)

// Node is one node of a Tree, a small value valid until the tree is closed. Its byte offsets are the file's.
type Node struct {
	n sitter.Node
}

// Kind is the node's canonical kind (KindError for an ERROR node).
func (n Node) Kind() Kind { return Kind(n.n.KindId()) }

// IsNamed reports a named node (as opposed to an anonymous token).
func (n Node) IsNamed() bool { return n.n.IsNamed() }

// IsError reports an ERROR node: input the grammar could not parse.
func (n Node) IsError() bool { return n.n.IsError() }

// IsMissing reports a zero-width node the parser inserted to recover from an error.
func (n Node) IsMissing() bool { return n.n.IsMissing() }

// IsExtra reports a node the grammar allows anywhere (a comment, in most grammars).
func (n Node) IsExtra() bool { return n.n.IsExtra() }

// HasError reports whether the node is or contains an ERROR or MISSING node.
func (n Node) HasError() bool { return n.n.HasError() }

// Start is the node's first byte offset.
func (n Node) Start() uint32 { return uint32(n.n.StartByte()) }

// End is the byte offset after the node.
func (n Node) End() uint32 { return uint32(n.n.EndByte()) }

// ChildCount is the number of children, named and anonymous.
func (n Node) ChildCount() int { return int(n.n.ChildCount()) }

// Child returns child i (named or anonymous).
func (n Node) Child(i int) (Node, bool) {
	c, ok := n.n.ChildValue(uint(i))
	return Node{n: c}, ok
}

// NamedChildCount is the number of named children.
func (n Node) NamedChildCount() int { return int(n.n.NamedChildCount()) }

// NamedChild returns named child i.
func (n Node) NamedChild(i int) (Node, bool) {
	c, ok := n.n.NamedChildValue(uint(i))
	return Node{n: c}, ok
}

// Field returns the first child in field f.
func (n Node) Field(f Field) (Node, bool) {
	c, ok := n.n.ChildByFieldIdValue(uint16(f))
	return Node{n: c}, ok
}

// Cursor walks a subtree without allocating per node. It holds C memory: Close it.
type Cursor struct {
	c *sitter.TreeCursor
}

// Walk returns a cursor at n.
func (t *Tree) Walk(n Node) *Cursor { return &Cursor{c: n.n.Walk()} }

// Node is the node at the cursor.
func (c *Cursor) Node() Node { return Node{n: c.c.CurrentNode()} }

// Field is the field of the node at the cursor within its parent (0 for none).
func (c *Cursor) Field() Field { return Field(c.c.FieldId()) }

// FirstChild moves to the first child; false (not moved) for a leaf.
func (c *Cursor) FirstChild() bool { return c.c.GotoFirstChild() }

// NextSibling moves to the next sibling; false (not moved) at the last one.
func (c *Cursor) NextSibling() bool { return c.c.GotoNextSibling() }

// Parent moves to the parent; false (not moved) at the cursor's starting node.
func (c *Cursor) Parent() bool { return c.c.GotoParent() }

// Close frees the cursor.
func (c *Cursor) Close() { c.c.Close() }
