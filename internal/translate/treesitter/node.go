package treesitter

import (
	"fmt"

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

// Children are the node's children, named and anonymous, in order. To go through them all, ask for them all: Child counts from the first
// each time.
func (n Node) Children() []Node { return nodesOf(n.n.ChildValues(false)) }

// NamedChildren are the node's named children in order (Children).
func (n Node) NamedChildren() []Node { return nodesOf(n.n.ChildValues(true)) }

func nodesOf(of []sitter.Node) []Node {
	out := make([]Node, len(of))
	for i, n := range of {
		out[i] = Node{n: n}
	}
	return out
}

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

// Columns are a tree's nodes copied out of the parser's memory (sitter.Columns), which outlive the tree; R is the caller's
// name of a node.
type Columns[R ~int32] = sitter.Columns[Kind, Field, R]

// Flags of a node in Columns.
const (
	ColumnNamed    = sitter.ColumnNamed
	ColumnExtra    = sitter.ColumnExtra
	ColumnError    = sitter.ColumnError
	ColumnMissing  = sitter.ColumnMissing
	ColumnHasError = sitter.ColumnHasError
)

// CopyColumns are t's nodes in depth-first order.
func CopyColumns[R ~int32](t *Tree) (*Columns[R], error) {
	c, err := sitter.CopyColumns[Kind, Field, R](&t.root.n)
	if err != nil {
		return nil, fmt.Errorf("copying a tree of grammar %s: %w", t.g.name, err)
	}
	return c, nil
}

// Found is a node Select gives, with the kind of the innermost scope it is in (InScope: in one).
type Found struct {
	Node
	Scope   Kind
	InScope bool
}

// Select are, depth first, the nodes of t whose kind pick says true of by its name, and every ERROR and MISSING node, below
// which it does not look. A node is in the scope of a kind that scope says true of when it begins before such a node's end, or
// at it without going past it. It looks at every node in the parser's own memory: a cursor asked from Go takes several calls
// for each.
func (t *Tree) Select(pick, scope func(kind string) bool) []Found {
	kinds := make([]uint8, 0, len(t.g.kinds))
	for _, k := range t.g.kinds {
		if k.ID == KindError {
			continue // always given
		}
		for int(k.ID) >= len(kinds) {
			kinds = append(kinds, 0)
		}
		if pick(k.Name) {
			kinds[k.ID] |= sitter.SelectPick
		}
		if scope(k.Name) {
			kinds[k.ID] |= sitter.SelectScope
		}
	}
	nodes := t.root.n.Select(kinds)
	out := make([]Found, len(nodes))
	for i, n := range nodes {
		out[i] = Found{Node: Node{n: n.Node}, Scope: Kind(n.Scope), InScope: n.Scope >= 0}
	}
	return out
}
