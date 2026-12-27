package model

// BuildUnitNo is the number of a build unit (a Go package) in a generation's unit table.
type BuildUnitNo uint32

// Local is a node number inside one build unit. All node kinds share one number space; the unit numbers its nodes
// kind by kind, so a node's kind follows from the unit's per-kind base offsets.
type Local uint32

// Ref is the generation-wide identity of a node: build unit plus local number. It appears only in links and
// indexes, never inside a Body or a file fragment.
type Ref struct {
	Unit  BuildUnitNo // build unit holding the node
	Local Local       // node within that unit
}

// NodeKind is the kind of node a Ref names.
type NodeKind uint8

// Node kinds.
const (
	NodeInvalid    NodeKind = iota // zero value; never stored
	NodeDecl                       // a declaration (Decls row)
	NodeOp                         // an op of a callable body
	NodeBlock                      // a block of a callable body
	NodeLocal                      // a local storage slot of a callable body
	NodeOpaque                     // a not-modeled record
	NodeUnresolved                 // an unresolved reference
)
