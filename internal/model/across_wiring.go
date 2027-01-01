package model

import (
	"strconv"
	"strings"
)

// PathJoin is how a route's path combines with the prefix of the router it is registered on (the catalogue rule's).
type PathJoin uint8

// Path joins.
const (
	PathJoinInvalid   PathJoin = iota // zero value: the item names no path
	JoinAbsolute                      // the path is the whole route: no prefix applies (net/http's mux)
	JoinConcat                        // the prefix of the router, then the path, as written (chi)
	JoinConcatTrimmed                 // the prefix of the router without its trailing slashes, then the path (gorilla/mux)
	JoinSlashTrimmed                  // the prefix without its trailing slashes, a slash when the path starts with none, then the path; an empty path adds nothing (fiber)
	JoinClean                         // the prefix and the path joined as one cleaned slash-separated path, keeping the path's trailing slash; an empty path adds nothing (gin)
	JoinNest                          // the prefix, then the path; a path "/" adds nothing: a nested router's root route is the prefix itself
)

// WiringSub is where the sub-router a wiring item makes appears.
type WiringSub uint8

// Sub-router places.
const (
	WiringSubInvalid       WiringSub = iota // zero value; never stored
	WiringSubNone                           // the item makes no router
	WiringSubResult                         // the call's result SubSlot is the router: a fresh object at the call (a constructor, With)
	WiringSubCallbackParam                  // parameter SubParam of the function in Handler is the router
	WiringSubBoth                           // one router at both places: passed to the function in Handler as parameter SubParam and returned as result SubSlot (chi Route, Group)
)

// WiringPrev is what precedes a wiring item in its function's registration order.
type WiringPrev uint8

// Registration-order nodes.
const (
	WiringPrevInvalid WiringPrev = iota // zero value; never stored
	WiringPrevEntry                     // no wiring call of this function runs before it
	WiringPrevItem                      // a wiring item: Ref is its row
	WiringPrevMerge                     // several paths meet: Ref is a WiringMerges row
)

// UseScope is which registrations of its router a middleware item is in front of (the catalogue rule's).
type UseScope uint8

// Use scopes.
const (
	UseScopeInvalid   UseScope = iota // zero value: the item registers no middleware
	UseScopeLater                     // the registrations made on the router after the item
	UseScopeAll                       // every registration on the router, whatever the order
	UseScopeMade                      // the registrations on the router the item's call makes
	UseScopeCall                      // the registration the item's own call makes
	UseScopeEarlier                   // the registrations made on the router before the item (a layer wrapping the routes already added)
	UseScopeDecorated                 // the routes whose handler is the declaration Type names (a decorated method's callable key), or a method of the class it names (a decorated class's declaration key: the route's own Type)
	UseScopeUnread                    // routes the call does not name: something stands in front of routes of its router (none known: of its framework) that no rule reads; RawPath says what
	UseScopeHere                      // what the item's call is written in: the route, router or mount whose arguments hold it, or the route whose handler's declaration does
	UseScopeParams                    // the registration the item's own call makes: the code of the types of its handler's parameters runs in front of it
)

// AcrossWiringMerges are the joins of a function's registration order: where paths with different last wiring items
// meet before a later one. In is the merge's run of WiringMergeIn rows, one per predecessor of Block.
type AcrossWiringMerges struct {
	Block []BlockIx // the block the merge is placed at
	In    []Span    // its run of WiringMergeIn rows
}

// AcrossWiringMergeIn are the inputs of the registration-order merges: per predecessor block what reaches the
// merge from it.
type AcrossWiringMergeIn struct {
	From []BlockIx    // the predecessor block
	Kind []WiringPrev // what reaches the merge from it
	Ref  []uint32     // WiringPrevItem: the item row; WiringPrevMerge: the WiringMerges row; 0 for WiringPrevEntry
}

// AcrossWiring are a function's wiring items (primitives W1, W3, W4, W8): one row per catalogued wiring call and
// handler operand, in op order (the item of a call is found by its op) — a router made, a route, a group or mount, a middleware, a registration — with the objects its
// router and its handler can be, as origin sets of the call's operands (rows of Sets; NoIndex: none). Nothing is
// composed across functions: the router a registration is on is an object, and where a call makes or is handed a
// sub-router the item says where it appears (SubKind, SubSlot), so the item at that call is the router's parent.
// A path that is no constant at the call is absent and the item Open (ReasonDynamicName). Strings holds the paths.
type AcrossWiring struct {
	Op            []OpIx           // the wiring call
	Kind          []WiringItemKind // what it registers
	Router        []SetID          // the objects the router registered on can be (the receiver's origins); NoIndex for a constructor and the default router
	RouterOperand []uint32         // which operand of the call Router is: 1 the receiver, 3+i argument i; 0 when Router is none
	Method        []RequestMethod  // a route's method; MethodNone when the item is no route
	Path          []StrIx          // the path, prefix or key, without a method token; NoStr when the item has none or it is no constant
	RawPath       []StrIx          // the path argument as written; NoStr likewise
	Handler       []SetID          // the objects the handler, sub-router or middleware operand can be; NoIndex when the item has none
	HandlerOp     []OpIx           // the call whose operand Handler is: Op, or for a decorator's registration the call applying the decorator to the declaration it decorates
	Callable      []KeyHash        // the declaration the handler is when it is one function, closure or bound method; zero otherwise
	Entry         []EntryKind      // an item that is an entry (a route, a served handler, a registration): how the outside world invokes its handler; EntryInvalid otherwise
	Runs          []EntryRuns      // such an item: whether its handler's activations may run at once (the rule's; RunsUnstated when the rule says nothing)
	Framework     []FrameworkID    // the rule's catalogue package
	Rule          []uint32         // the rule's number in it
	Compl         []Completeness   // Exact: one router object (or the default router) and one function or closure handler; Open: a set is open or the path is no constant; else ClosedSet
	Reason        []Reason         // why Open; ReasonInvalid otherwise
	Join          []PathJoin       // how the path combines with the router's prefix
	Default       []uint8          // the router is a root known without its object: 1 the framework's process-wide router (all such items of Framework are one router; for a Serve, the router it serves: its handler is nil); 2 a value of a type every value of which is a root router (catalog RootRouters: one root among others)
	SubKind       []WiringSub      // where the router this item makes appears
	SubSlot       []uint32         // the result slot the router is (WiringSubResult, WiringSubBoth)
	SubParam      []uint32         // the parameter of the function in Handler the router is (WiringSubCallbackParam, WiringSubBoth)
	TagKey        []StrIx          // a struct bind (ItemConfigBind of a struct): the tag key under which the fields name their configuration keys; NoStr otherwise
	// Type is a struct bind's bound type: the declaration key of the named type — the pointee of the bound argument,
	// or the type of the bound result; zero, and the item Open (DynamicName), when it is no named type. For a route a
	// class member's decorator registers, the class's declaration key; for a decorator's middleware
	// (UseScopeDecorated), the declaration it is applied to (a method's callable key, a class's declaration key);
	// for a keyed item, a key that is a class's declaration.
	Type  []KeyHash
	Scope []UseScope // a middleware item (ItemUse, ItemWith): which registrations it is in front of
	// Table is, for a registration that hands a table to the framework (a catalogue Wiring.Table: gRPC
	// RegisterService's service descriptor, cobra Execute's root command), the objects the table operand can be; the
	// rows it serves are the ItemTableRow items whose Router object is reached from them. NoIndex otherwise.
	Table []SetID
	// PathParam is, for an item whose path argument is no constant but the position of a parameter of its own
	// function (a registration inside a wrapper), that position; NoIndex otherwise. HandlerParam likewise for the
	// handler argument. The wiring run expands such an item at each call of the function (WiringRecord Inst*).
	PathParam []uint32
	// HandlerParam is the position of the parameter the handler argument is, as PathParam; NoIndex otherwise.
	HandlerParam []uint32
	// HandlerSlot is the operand slot of HandlerOp the handler argument is (1 the receiver, 3+i argument i); 0 when
	// the item has none.
	HandlerSlot []uint32
	// MethodPrefixed is 1 when the item's rule writes a method token before the path ("POST /",
	// catalog.PathMethodPrefixed): an expanded path is split the same way.
	MethodPrefixed []uint8
	// PrevKind and Prev are the registration order: the function's wiring calls are the definitions of one variable
	// (whatever router each is on), and an item names what precedes it — the item before it of the same call, else
	// the last item of the nearest wiring call before its own, a merge where paths meet, or the entry.
	PrevKind []WiringPrev
	Prev     []uint32 // WiringPrevItem: the item row; WiringPrevMerge: the WiringMerges row; 0 for WiringPrevEntry
	// HandlerGlobal is, for an item whose rule names its handler as a member of the handler operand (catalog
	// Wiring.Member) where that operand is a module object (SymModule), the declaration key of the module's global
	// of that name: the handler is that variable's value (Handler is NoIndex). Zero otherwise.
	HandlerGlobal []KeyHash
	// KeyOp and KeySlot are, for a keyed item (ItemProvide, ItemInject), the op and its operand slot (Body.CallOperand
	// numbering: 0 a member read's object) whose value is the key; KeySlot NoIndex: the item names no key operand (an
	// injection by declared type, or one whose key is not known: Open). Keyed is its form. A generation stored before
	// the columns has none of them.
	KeyOp []OpIx
	// KeySlot is the operand slot of KeyOp whose value is the key (above).
	KeySlot []uint32
	// Keyed is a keyed item's form (KeyedForm flags); 0 for any other item.
	Keyed []KeyedForm
	// Source is, for a request value read (ItemRequestParam), where the value comes from (the request's body, a path
	// parameter, a header); InputInvalid for any other item. A generation stored before the column has none.
	Source []InputSource
	// Owner is the class declaration an item belongs to beside its handler: for a class a decorator's list names
	// (an injection by type of each class of a module's controllers list), the decorated class; for a router made from
	// a class (catalog Wiring.From: an application from its root module), that class. Zero otherwise; a generation
	// stored before the column has none.
	Owner []KeyHash
	// Listed is a list item's own class (a controller a module lists, whose Owner is the module); zero otherwise.
	Listed []KeyHash
	// PathParts is, for an item whose path argument is no constant (Path NoStr), the text the function puts together for it,
	// with DynamicPart in the place of each part that is no constant ("<dynamic>/api/x"), or a DynamicRef where the part is a
	// variable of the module or of the function, without a method token; NoStr for any other item. A generation stored before the column has none.
	PathParts []StrIx
}

// DynamicPart stands in a path for a part that is no constant where it is given.
const DynamicPart = "<dynamic>"

// What a part of a path that is no constant in its function is read from (DynamicRef): its value may be known from outside.
const (
	DynamicGlobal byte = 'g' // a package variable: the index is its row of the body's Syms
	DynamicLocal  byte = 'l' // a variable of the function (a parameter, one with a default): its row of the body's Locals
)

// DynamicRef stands in AcrossWiring.PathParts for a part that is variable ix of kind.
func DynamicRef(kind byte, ix uint32) string {
	return "<dynamic:" + string(kind) + strconv.FormatUint(uint64(ix), 10) + ">"
}

// ResolveDynamic is text with each DynamicRef replaced by what of gives for it, DynamicPart where that is not known (of nil: each);
// constant: no part of it is left open.
func ResolveDynamic(text string, of func(kind byte, ix uint32) (string, bool)) (out string, constant bool) {
	const start = "<dynamic:"
	var b strings.Builder
	for {
		i := strings.Index(text, start)
		if i < 0 {
			break
		}
		end := strings.IndexByte(text[i:], '>')
		if end < len(start)+2 {
			break // no reference: text of the program
		}
		ix, err := strconv.ParseUint(text[i+len(start)+1:i+end], 10, 32)
		if err != nil {
			break
		}
		b.WriteString(text[:i])
		part, ok := "", false
		if of != nil {
			part, ok = of(text[i+len(start)], uint32(ix))
		}
		if !ok {
			part = DynamicPart
		}
		b.WriteString(part)
		text = text[i+end+1:]
	}
	b.WriteString(text)
	out = b.String()
	for strings.Contains(out, DynamicPart+DynamicPart) {
		out = strings.ReplaceAll(out, DynamicPart+DynamicPart, DynamicPart)
	}
	return out, !strings.Contains(out, DynamicPart)
}
