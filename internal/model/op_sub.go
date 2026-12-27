package model

// CallMode is the Sub of an OpCall: how the call runs.
type CallMode uint8

// Call modes.
const (
	CallInvalid CallMode = iota // zero value; never stored
	CallPlain                   // runs now; the caller waits for its results
	CallSpawn                   // R1 runs concurrently in a new unit of execution; the caller continues
	CallDefer                   // C11 registered to run when the enclosing callable exits, last registered first
	CallIterate                 // C6 a range over a function: the iteration calls the ranged function with the loop's yield function
)

// AssignSemantics is the Sub of ops that store a value: whether the stored value shares storage with its source.
type AssignSemantics uint8

// Assignment semantics.
const (
	AssignInvalid   AssignSemantics = iota // zero value; never stored
	AssignCopy                             // the value is copied: later writes through the source do not reach it
	AssignReference                        // the value refers to shared storage (pointer, slice, map, channel, function, interface)
)

// CaptureMode is the Sub of an OpCaptureIn.
type CaptureMode uint8

// Capture modes.
const (
	CaptureInvalid     CaptureMode = iota // zero value; never stored
	CaptureByReference                    // the closure shares the variable with its parent
	CaptureByValue                        // the closure holds a copy taken when it was created
)

// ElemAccess is the Sub of an OpElemRead.
type ElemAccess uint8

// Element access forms.
const (
	ElemInvalid     ElemAccess = iota // zero value; never stored
	ElemIndex                         // array, slice or pointer-to-array index
	ElemMapIndex                      // map lookup yielding the zero value when absent
	ElemMapIndexOk                    // map lookup yielding a (value, present) tuple
	ElemStringIndex                   // byte of a string
	ElemMember                        // the member of object A named by the run-time key B (a dynamic member read)
)

// ElemStore is the Sub of an OpElemWrite.
type ElemStore uint8

// Element store forms.
const (
	StoreInvalid ElemStore = iota // zero value; never stored
	StoreIndex                    // array or slice element
	StoreMap                      // map entry
	StoreMember                   // the member of object A named by the run-time key B (a dynamic member write)
)

// SliceForm is the Sub of an OpSlice.
type SliceForm uint8

// Slice forms.
const (
	SliceInvalid     SliceForm = iota // zero value; never stored
	SliceSimple                       // low and high bounds; Extra empty
	SliceFull                         // low, high and capacity bounds; Extra holds the capacity bound
	SliceClampedStep                  // low and high bounds clamped to the length, never failing; Extra holds the step
)

// InvalidateForm is the Sub of an OpInvalidate (primitive V9).
type InvalidateForm uint8

// Invalidation forms.
const (
	InvalidateInvalid   InvalidateForm = iota // zero value; never stored
	InvalidateMapDelete                       // remove key B from map A
	InvalidateClear                           // remove every entry of a map, or zero every element of a slice
	InvalidateMember                          // remove the member of object A named by the key B
)

// AssertForm is the Sub of an OpTypeAssert.
type AssertForm uint8

// Type assertion forms.
const (
	AssertInvalid  AssertForm = iota // zero value; never stored
	AssertPanic                      // yields the value as B or panics
	AssertCommaOk                    // yields a (value, ok) tuple
	AssertTest                       // yields whether A holds B (a type switch case test)
	AssertCaseBind                   // yields A as B inside the type switch clause that matched B
	AssertRefine                     // yields A as B where the language's flow typing proved A holds B; no run-time check
)

// ObjectForm is the Sub of an OpConstructObject.
type ObjectForm uint8

// Object construction forms.
const (
	ObjectInvalid ObjectForm = iota // zero value; never stored
	ObjectValue                     // a composite literal value
	ObjectPointer                   // the address of a fresh composite literal
	ObjectNew                       // a pointer to a fresh zero value
)

// CollectionForm is the Sub of an OpConstructCollection.
type CollectionForm uint8

// Collection construction forms.
const (
	CollectionInvalid      CollectionForm = iota // zero value; never stored
	CollectionSliceLiteral                       // a slice literal
	CollectionArrayLiteral                       // an array literal
	CollectionMapLiteral                         // a map literal
	CollectionMakeSlice                          // a slice made with length A and capacity B
	CollectionMakeMap                            // a map made with size hint A
	CollectionVariadic                           // the slice a call packs its trailing arguments into for a variadic parameter (implicit): its elements are the Elems operands, in order
)

// FuncRefForm is the Sub of an OpFuncRef.
type FuncRefForm uint8

// Function reference forms.
const (
	FuncRefInvalid     FuncRefForm = iota // zero value; never stored
	FuncRefFunction                       // a function named A
	FuncRefMethod                         // method A as the callee of a call whose receiver is the call's B
	FuncRefMethodValue                    // method A bound to receiver B, as a value
	FuncRefMethodExpr                     // method A as a function taking the receiver as its first argument
	FuncRefSuper                          // method A looked up after the enclosing class in the receiver's linearisation, bound to receiver B
	// FuncRefUnbound is method A read as a value from the object B with no receiver bound: called later, the method
	// runs with no receiver (a JavaScript method read off its object: `this` is undefined), an end the reader states.
	FuncRefUnbound
)

// IterSource is the Sub of an OpIterNext (what is iterated) and of an OpIterDerived (the iteration whose key or
// element it computes: IterKeys or IterString).
type IterSource uint8

// Iteration sources.
const (
	IterInvalid       IterSource = iota // zero value; never stored
	IterSlice                           // a slice; ordered
	IterArray                           // an array (iterated over a copy); ordered
	IterArrayPointer                    // a pointer to an array; ordered
	IterString                          // a string, by code point; ordered
	IterMap                             // a map; unordered
	IterChannel                         // a channel, until closed
	IterInteger                         // the integers from 0 below A
	IterFunction                        // an iterator function that yields to the loop body
	IterUnknown                         // an operand whose type is unknown (unresolved): which iteration it is stays open
	IterProtocol                        // the language's iterator protocol (an implicit iterator and next calls); ordered as the iterator yields
	IterAsyncProtocol                   // the language's asynchronous iterator protocol: each step is awaited
	IterKeys                            // the enumerable member names of an object
	IterIntegerRange                    // the integers from a number other than 0, or up to and with A: A bounds them, it is not how many
)

// ChanOperand is the channel op i of o (a send, a receive, a close, or an element of a range) sends on, receives
// from or closes: operand A of a send, a receive or a close, the ranged value of the iteration an element of a range
// over a channel takes (a receive per iteration); false for an element of any other iteration.
func ChanOperand(o *Ops, i int) (uint32, bool) {
	if o.Kind[i] != OpIterElem {
		return uint32(o.A[i]), true
	}
	it := uint32(o.A[i])
	if it >= uint32(len(o.Kind)) || o.Kind[it] != OpIterNext || IterSource(o.Sub[it]) != IterChannel {
		return 0, false
	}
	return uint32(o.A[it]), true
}

// YieldForm is the Sub of an OpYield.
type YieldForm uint8

// Yield forms.
const (
	YieldInvalid  YieldForm = iota // zero value; never stored
	YieldValue                     // produce the one value A
	YieldDelegate                  // produce every value of the iterable A, then yield its final result
)

// CopyForm is the Sub of an OpCopyMembers.
type CopyForm uint8

// Member copy forms.
const (
	CopyInvalid CopyForm = iota // zero value; never stored
	CopyAll                     // every member of B (an object spread); Extra is empty
	CopyExcept                  // every member of B except the members in Extra (a rest pattern)
)

// RecvForm is the Sub of an OpChanRecv.
type RecvForm uint8

// Receive forms.
const (
	RecvInvalid RecvForm = iota // zero value; never stored
	RecvPlain                   // yields the value
	RecvCommaOk                 // yields a (value, ok) tuple
)

// MergeKind is the Sub of an OpMerge.
//
// A Merge carries one (predecessor block, value) pair per incoming edge, so the joined value always has a defining
// op. Short-circuit boolean operators need this form in the body: `x := a && b` evaluates b only in the block the
// test of a branches to, so the value of the whole expression exists only at the join and must be a Merge of
// "a was false" and "b". Derive uses the same form for the joins of local variable versions, in the derived blob.
type MergeKind uint8

// Merge kinds.
const (
	MergeInvalid      MergeKind = iota // zero value; never stored
	MergeShortCircuit                  // the value of a short-circuit boolean expression (translate, body blob)
	MergeReaching                      // the joined versions of a local at a control join (derive, derived blob)
)
