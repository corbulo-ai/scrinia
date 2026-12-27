package model

// CallPortion is one unit's share of the call layer (section SecCallLayer of a KindCallLayer blob): per callable
// (unit-wide index order) its flags and caller-set completeness, and its adjacency (forward: callees; reverse:
// callers). Ends are rows of the portion's own unit table, so the portion changes only with this unit's calls. The
// forward portion is one blob holding every callable; the reverse portion (its stored in-degree) is sharded at the
// link-row shard bound: each shard holds a run of callables from Head.First, a callable whose callers pass the
// bound continuing in the next shard, every row in exactly one shard.
type CallPortion struct {
	Head    PortionHead  // the callables it holds
	Units   LinkUnits    // the portion's unit table: row 0 is its own unit
	Nodes   PortionNodes // its callables
	Ext     PortionExt   // the external declarations and fallback nodes its edges reach
	Edges   PortionEdges // its adjacency, one row range per callable
	Strings Strings      // the portion's string pool
}

// PortionHead places a call-layer portion's callables in its unit: its first callable's unit-wide index.
type PortionHead struct {
	First uint32 // unit-wide index of Nodes' first row (0 for a forward portion)
}

// PortionNodes are the unit's callables.
type PortionNodes struct {
	Key          []KeyHash      // the callable's declaration key, in unit-wide index order
	Flags        []uint8        // Callable* flags
	CallerCompl  []Completeness // completeness of its caller set
	CallerReason []Reason       // why an open caller set is open; ReasonInvalid when closed
	CalleeOpen   []uint32       // its calls with an open callee set
}

// PortionExt are the external declarations and fallback nodes a portion's edges reach.
type PortionExt struct {
	Unit []uint32  // row of Units (a library, missing or signature unit)
	Key  []KeyHash // the declaration's key (a fallback key for a fallback node)
	Recv []StrIx   // receiver type name, for readers; NoStr if none
	Name []StrIx   // declared name, for readers
}

// PortionEdges are compressed sparse rows: Off has one entry per callable plus one. An end is a callable (Unit row,
// Index its unit-wide index) or, with Unit NoIndex, row Index of Ext.
type PortionEdges struct {
	Off   []uint32       // per callable its first edge row; one more entry closes the last range
	Unit  []uint32       `none:"index"` // the other end's row of Units; NoIndex for a row of Ext
	Index []uint32       // the other end's unit-wide callable index, or its Ext row
	Kind  []EdgeKind     // call edge kind
	Aux   []uint32       // Aux* call flags
	Sites []uint32       // call sites the row stands for
	Compl []Completeness // completeness of the call
}

// GenIndex is one range part of the generation value index (section SecGenIndex of a KindIndex blob): key → units
// holding postings for it. A part's key range is a leaf of the prefix trie of the merged keys (store.Partition), so
// an edit rewrites the parts its keys touch.
type GenIndex struct {
	Key   []KeyHash // posting key, sorted
	Kind  []uint8   // Index* key kind
	First []uint32  // per key its first row of Units
	Count []uint32  // per key the units holding postings for it
	Units []uint32  // generation unit numbers
}
