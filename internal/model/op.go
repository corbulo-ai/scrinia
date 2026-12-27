package model

// OpKind is the kind of an op: one primitive instance inside a block. OpSchemaOf gives each kind's operands.
type OpKind uint8

// Op kinds. The primitive each implements is in its schema (OpSchema.Prim).
const (
	OpInvalid             OpKind = iota // zero value; never stored
	OpParam                             // the value of a parameter or the receiver on entry; defines local A
	OpCaptureIn                         // inside a closure: the cell of the parent's variable captured at position B
	OpLiteral                           // a literal constant
	OpZero                              // the zero value of the op's type
	OpDefine                            // introduce local A with value B
	OpAssign                            // store value B in local A
	OpUse                               // read local A
	OpGlobalRead                        // read package variable A
	OpGlobalWrite                       // store value B in package variable A
	OpFieldRead                         // read field B of object A (through a pointer if A is one)
	OpFieldWrite                        // store value C in field B of object A
	OpElemRead                          // read element B of collection A
	OpSlice                             // slice A from B to C (NoVal: open bound); Extra holds the capacity bound
	OpElemWrite                         // store value C at element B of collection A
	OpAppend                            // append Extra to slice A, yielding the new slice
	OpCopyElems                         // copy elements of B into A, yielding the count copied
	OpInvalidate                        // remove key B from map A, or clear collection A
	OpCall                              // call callee A with receiver B (NoVal: none) and arguments Extra
	OpExtract                           // slot B of the tuple value A (a multi-result call, a comma-ok form)
	OpOperator                          // arithmetic, comparison, bitwise or introspection operator on A, B, Extra
	OpConvert                           // change the representation or type of A to the op's type
	OpTypeAssert                        // check or assert that A holds dynamic type B
	OpConstructObject                   // a fresh object of the op's type (fields are written by FieldWrite ops)
	OpConstructCollection               // a fresh collection of the op's type (elements written by ElemWrite ops; a variadic call's packed slice holds its Elems operands)
	OpChanMake                          // a fresh channel with capacity A (NoVal: unbuffered)
	OpClosure                           // a function value of closure A capturing the locals in Extra, in order
	OpFuncRef                           // a function or method value of A, bound to receiver B if any
	OpAddrLocal                         // the address of local A
	OpAddrGlobal                        // the address of package variable A
	OpAddrField                         // the address of field B of object A
	OpAddrElem                          // the address of element B of collection A
	OpLoad                              // read through pointer A
	OpStore                             // store value B through pointer A
	OpIterNext                          // advance iteration over A; yields whether an element is available
	OpIterKey                           // the key or index of the current element of iteration A (an OpIterNext); B: its position among the yield function's parameters of a range over a function
	OpIterElem                          // the current element of iteration A (an OpIterNext); B: its position among the yield function's parameters of a range over a function
	OpRecover                           // stop a panic in progress and yield its value (nil if none)
	OpChanSend                          // send value B on channel A
	OpChanRecv                          // receive from channel A
	OpChanClose                         // close channel A
	OpMerge                             // the value that reaches a join, chosen by the predecessor block control came from
	OpOpaqueValue                       // U3 a value whose relation to its operands is unknown; A is its Opaques row
	OpOpaqueStmt                        // U1 code present but not translated; A is its Opaques row
	OpOpaqueCall                        // U2 a call whose callee is unknown; A its Opaques row (naming the callee), B the receiver
	OpCleanup                           // C11 the deferred calls of the callable run here: before a return or panic exit, and in the recovered block
	OpAwait                             // suspend until the computation A settles; yields what A settles to, read as derived from A (a candidate, not a copy), or raises what it failed with
	OpYield                             // suspend the generator, producing A (Sub Value) or every value of the iterable A (Sub Delegate); yields the value it is resumed with
	OpCatch                             // the value in flight at the entry of a protected region's handler or finaliser block (what was raised); always that block's first op
	OpCopyMembers                       // copy the members of object B into object A: all of them, or all except the members in Extra
	OpIterDerived                       // the current step's key or element that the language computes from the iterated value A itself, held in no cell of it (Sub: what is iterated): a for…in member name, a string's code point
)

// OpFlags are boolean properties of an op.
type OpFlags uint8

// Op flags.
const (
	OpSpread       OpFlags = 1 << iota // the last Extra operand is spread into the variadic parameter (Call, Append)
	OpImplicit                         // the op has no syntax of its own; the language inserts it (an implicit conversion, an implicit address or dereference of a method receiver, a promoted field step, a call the language makes for a construct: a JSX element's runtime call)
	OpAllSet                           // a composite literal of a struct that sets every field of it: no cell of the object is left as created (ConstructObject)
	OpOverloadable                     // what the op runs is chosen by its operand's type and may be a callable of the program (an operator method, an accessor, a conversion or iteration protocol); such an op may raise
	OpDelegated                        // the call runs its callee's code on the caller's state (a delegatecall): what the callee writes to its own instance's fields, it writes to the caller's
	OpExpanded                         // translated from a macro's expansion or a derive (the language's rules applied to the invocation): its site is the invocation's, or the span of the caller's own tokens it stands for
	OpStorageEnd                       // a call the language makes where a local's storage ends, with that storage's address (Rust's implicit Drop::drop(&mut x) at the end of x's scope): the callee cannot keep the address past the call and the storage is dead after it, so the call hands on what the storage holds, never the storage (Call)
	OpInstance                         // a receiver that refers to its type's one storage instance (a Solidity contract's this, typed as a pointer to the contract): entering a callable writes none of the instance's storage; every callable of the type, of the types deriving from it, and their constructors run on that one object, named by the declaration whose field a cell is (Param)
)

// Operand is one operand of an op. Which index type it holds is fixed by the op kind's schema; read operands
// through the typed views (Body.AsCall and the like), never directly.
type Operand uint32

// NoOperand fills an operand slot the schema does not use.
const NoOperand Operand = ^Operand(0)

// Ops is a Body's op table: one row per op, ops of one block contiguous. A value is the row of the op that
// produces it (ValIx); the operand columns are the operand→op value edges (primitive edge V Operand).
type Ops struct {
	Kind   []OpKind     // kind
	Sub    []uint8      // kind-specific sub-kind; its enum is the schema's Sub
	Flags  []OpFlags    // flags
	Panics []MayPanic   // implicit panics the op can raise; a subset of its schema's Panics
	Prov   []Provenance // evidence
	Type   []TypeIx     // the type of the value the op yields (primitive T11); NoType if it yields none
	Site   []Site       // function-relative anchor
	A      []Operand    // first operand
	B      []Operand    // second operand
	C      []Operand    // third operand
	Extra  []Span       // variable-length operands: a run of Body.Operands
}
