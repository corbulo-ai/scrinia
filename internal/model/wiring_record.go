package model

// WiringRecord is the generation's wiring run: the routers of the
// program's wiring items composed across functions, made once when the generation is published, after the call
// layer and the reach run, and stored as a named record under its manifest address (store.GenWiringName). Each
// stored relation is one hop or one end per item, never a chain:
//   - on-router: per wiring item with a router operand, the maker items of the router object that operand can be (a
//     router constructor, the Group, With or Sub item that made a sub-router, or a framework's process-wide router);
//   - mounted-by: per maker, the items whose handler value's trajectory ends at its router (a Mount, a Use, an
//     absolute-path route), and whether its router is handed to a Serve item; with whether "mounted nowhere else" is
//     decided (every forward trajectory of its router is known);
//   - handler: per item whose handler is a function value (no one declaration key), the callables that value can be;
//   - router root: per item with a router, the makers its on-router and mounted-by hops end at, a maker nothing
//     mounts.
//   - full path: per item joined under its router's prefixes, its paths under every prefix above it;
//   - wrapped-by: per HTTP route item, the middleware items in front of it in the order a request runs them, and
//     what its chain as a whole is.
//
// The items are the held graph's wiring items, one row each in the order of their callable's call-layer node, then
// their row in its AcrossWiring. A maker reference is an item's row, or len(Fn)+i for the process-wide router of
// catalogue package Defaults[i].
type WiringRecord struct {
	Head WiringHead // its size, or that the run failed
	Fn   []uint32   // the item's callable (a call-layer node)
	Row  []uint32   // its row in the callable's AcrossWiring
	// Defaults are the catalogue packages whose process-wide router a row names, ascending
	Defaults []FrameworkID
	On       []Span         // per item: its run of OnTo (a Serve item's: the makers whose router its handler is)
	OnCompl  []Completeness // Exact: one maker; ClosedSet: several, each on some path; Open: OnKind and OnReason say why; Invalid: the item has no router
	OnReason []Reason       // why OnCompl is Open; ReasonInvalid otherwise
	OnKind   []StrIx        // the break kind (Strings) of an Open OnCompl; NoStr otherwise
	Mounts   []Span         // per item that is a maker: its run of MountBy
	Served   []uint8        // per maker: 1 when a Serve item's handler is its router
	// Nowhere is, per maker, whether its mounts are all known: Exact when every forward trajectory of its router is
	// known, Open (NowhereKind, NowhereReason) when one breaks; Invalid for an item that makes no router
	Nowhere       []Completeness
	NowhereReason []Reason       // why Nowhere is Open; ReasonInvalid otherwise
	NowhereKind   []StrIx        // the break kind of an Open Nowhere; NoStr otherwise
	Handlers      []Span         // per item whose handler is a function value (no one declaration key): its run of HandlerTo
	HandlerCompl  []Completeness // the completeness of that handler set; Invalid: no such handler
	HandlerReason []Reason       // why HandlerCompl is Open; ReasonInvalid otherwise
	HandlerKind   []StrIx        // the break kind of an Open HandlerCompl; NoStr otherwise
	Roots         []Span         // per item with a router: its run of RootTo
	RootCompl     []Completeness // Exact: one root on complete hops; ClosedSet: several; Open: RootKind and RootReason; Invalid: no router
	RootReason    []Reason       // why RootCompl is Open; ReasonInvalid otherwise
	RootKind      []StrIx        // the break kind of an Open RootCompl; NoStr otherwise
	Cycle         []uint8        // 1: a walk to the item's roots meets a router mounted under itself (folded)
	OnTo          []uint32       // maker references
	MountBy       []uint32       // item rows
	HandlerTo     []uint32       // call-layer nodes
	RootTo        []uint32       // maker references
	// Strings holds the break kinds; on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
	// Inst is, per item whose path or handler is a parameter of its function (AcrossWiring PathParam, HandlerParam),
	// its run of instances: one per call reaching the item, through callers that pass their own parameter on, with
	// the path a constant there.
	Inst []Span
	// InstFn is, per instance, the callable of its call (a call-layer node).
	InstFn []uint32
	// InstOp is the call's op in that callable.
	InstOp []uint32
	// InstPath is the instance's path as written (Strings), split from its method token when the item's rule writes
	// one.
	InstPath []StrIx
	// InstMethod is that token's method; MethodAny when the path carries none.
	InstMethod []RequestMethod
	// InstHandlers is the instance's run of InstHandlerTo: the callables the call's handler argument is (empty: the
	// item's own handler, or none known).
	InstHandlers []Span
	// InstHandlerTo are call-layer nodes.
	InstHandlerTo []uint32
	// InstCompl is, per item, Exact when every call on the way is a stored call and each instance's path and handler
	// are known; Open otherwise (InstReason); Invalid for an item with no instances to expand.
	InstCompl []Completeness
	// InstReason is why InstCompl is Open; ReasonInvalid otherwise.
	InstReason []Reason
	// Wrap is, per HTTP route or Serve item, its run of the Wrap row columns: the middleware items in front of it, the
	// wrapped-by rows (memgraph FamWrappedBy), computed once by the wiring run from the on-router, mounted-by and
	// registration-order rows; empty for every other item. A route made on several routers has one chain per router,
	// one after another, each row's branch in its WrapAux.
	Wrap []Span
	// WrapTo is, per row, the middleware item (an item row).
	WrapTo []uint32
	// WrapSlot is the row's place in the chain a request runs through, the first 0.
	WrapSlot []uint32
	// WrapCompl is Exact when the item is on a router of the route's lineage that is found and its place is stored;
	// Open otherwise (WrapReason, WrapAux).
	WrapCompl []Completeness
	// WrapReason is why WrapCompl is not Exact; ReasonInvalid otherwise.
	WrapReason []Reason
	// WrapAux is why the row is not Exact (its low byte: the item's place is not stored, or a router of the lineage is
	// one of several) and, above it, the router of a route made on several that its chain is of (branch k, 1 on).
	WrapAux []uint32
	// ChainCompl is, per HTTP route item, what its middleware chain as a whole is: Exact, ClosedSet (it is made on
	// several routers), or Open (ChainKeys say why); Invalid for every other item.
	ChainCompl []Completeness
	// Chain is, per item, its run of ChainKeys.
	Chain []Span
	// ChainKeys are the reasons a chain is not Exact (Strings), each its break kind and reason, in the order found.
	ChainKeys []StrIx
	// Front is, per HTTP route item, its run of the Front row columns: what certainly runs in front of its handler, in the
	// order it runs.
	Front []Span
	// FrontFn is, per row, the function (a call-layer node); NoIndex for one of a library, which FrontName names.
	FrontFn []uint32
	// FrontName is a library's name of it (Strings); NoStr for a function of the repository.
	FrontName []StrIx
	// FrontAt is where it is put there (Strings: file:line).
	FrontAt []StrIx
	// FrontRefuse is whether it can refuse the request.
	FrontRefuse []FrontRefuses
	// FrontHow are the places where it does, or where that is not known (Strings, joined by ", ").
	FrontHow []StrIx
	// Full is, per item whose path is joined under its router's prefixes (or a held route), its run of FullText: its
	// full paths, outermost prefix first, distinct and sorted, computed once by the wiring run; empty for every other
	// item.
	Full []Span
	// FullText are the full paths (Strings).
	FullText []StrIx
	// FullRoot is, per item, 1 when the root (no prefix at all) is one of its routers' prefixes.
	FullRoot []uint8
	// FullOpenKind is, per item, the break kind (Strings) of a full path set that is not all its values; NoStr when it
	// is.
	FullOpenKind []StrIx
	// FullOpenReason is why the set is open; ReasonInvalid otherwise.
	FullOpenReason []Reason
	// FullOpenDetail says what breaks it (Strings); NoStr when the set is not open.
	FullOpenDetail []StrIx
}

// FrontRefuses is whether what is in front of a route can refuse a request.
type FrontRefuses uint8

// Front refusals.
const (
	FrontRefusesInvalid FrontRefuses = iota // zero value; never stored
	FrontUnknown                            // not known: what it hands the request to is not held
	FrontNo                                 // no path of its code ends the request
	FrontYes                                // on some path it answers, returns or raises before what comes next
)

// WiringHead states the record's size, or that the wiring run failed. How long the run took is a run-report line,
// never stored.
type WiringHead struct {
	Items uint32 // wiring items; 0 on an Absent record, whose columns are empty
	// Absent is why the wiring run failed alone at publication: the generation has no wiring record
	// and every answer that needs it is incomplete; ReasonInvalid when the run succeeded
	Absent Reason
	// Lacks is, on a record the run made, the Absent reason of the input record it was made without (the reach record:
	// its run failed alone at publication): every decision the run reads that input for is a break or an
	// undecided row with this reason, and an answer reading what the record builds carries it. ReasonInvalid: made
	// with every input present (a record stored before the field reads so)
	Lacks Reason
}
