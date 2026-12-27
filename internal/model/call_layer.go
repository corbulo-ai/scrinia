package model

// CallLayer is the generation's call layer, stored once when the generation is published (a named record under
// its manifest address, store.GenCallLayerName): every node numbered generation-wide — the repository callables unit by
// unit (node = Base[unit] + the callable's unit-wide index), then the external declarations and dispatch nodes
// the call portions name, in order of first sight — and its forward and reverse adjacency as CSR
// rows, the dispatch nodes' candidates and callers included, and the indirect calls derive across resolves inside
// their function (EdgeKFuncValue, joined to the values' creation rows). A reader maps it in place instead of
// assembling it from every unit's call portions and node portions on every open. Its producer is publication
// (store.BuildCallLayer, stored by the pipeline before the pointer moves); the record of a manifest is written once
// (an unchanged rerun reuses it).
type CallLayer struct {
	Head    CallLayerHead  // its size
	Base    CallLayerBase  // per build unit its first node
	Nodes   CallLayerNodes // the nodes
	Fwd     CallLayerEdges // per node, the calls it makes
	Rev     CallLayerEdges // per node, the calls reaching it (a repository callable's, a dispatch node's; an external declaration's callers are its callers' forward rows)
	Strings Strings        // the external nodes' names
}

// CallLayerHead states the record's size. How long building it took is a run-report line, never stored.
type CallLayerHead struct {
	Nodes uint32 // nodes
	Edges uint32 // forward rows
}

// CallLayerBase is, per build unit, its first node.
type CallLayerBase struct {
	First []uint32 // the unit's first node: its callable of unit-wide index i is node First[unit] + i
}

// CallLayerNodes are the nodes. A repository callable has its unit and unit-wide index; an external node has Unit
// NoIndex and its declaration (Kind, Pkg, Recv, Name as declared, Key; readers print it as store.ExternalName).
type CallLayerNodes struct {
	Unit   []uint32       `none:"index"` // the build unit; NoIndex for an external node
	Row    []uint32       // a callable's unit-wide index; an external node's row among the external nodes
	Kind   []LinkUnitKind // LinkUnitRepo for a callable; the external declaration's kind otherwise
	Pkg    []StrIx        // an external node's package; NoStr for a callable
	Recv   []StrIx        // an external node's receiver; NoStr for a callable
	Name   []StrIx        // an external node's declared name (a dispatch node's: its method's); NoStr for a callable
	Key    []KeyHash      // the callable's or the external declaration's key
	Flags  []uint8        // the callable flags (Callable*)
	Compl  []Completeness // the caller set's completeness (a dispatch node's: its candidate set's)
	Reason []Reason       // why Compl is not Exact
	// CalleeOpen is a callable's count of calls with an open callee set (CallPortion's, from link): a call whose
	// callee did not resolve has no forward row, so a callees answer is complete only where it is 0. 0 for an
	// external node and for a callable of a failed calls unit (its callees are absent).
	CalleeOpen []uint32
}

// CallLayerEdges are one direction's adjacency: node n's rows are [Off[n], Off[n+1]).
type CallLayerEdges struct {
	Off   []uint32       // per node its first row; one more entry, the row count
	To    []uint32       // the node at the other end
	Kind  []EdgeKind     // the call family's edge kind
	Aux   []uint32       // the row's aux flags
	Sites []uint32       // the call sites the row stands for
	Compl []Completeness // the row's completeness
}
