package model

// OperandKind is what an operand slot of an op holds.
type OperandKind uint8

// Operand kinds.
const (
	OperandInvalid  OperandKind = iota // zero value; never in a schema
	OperandNone                        // the slot is unused; it holds NoOperand
	OperandVal                         // a value (ValIx); required
	OperandOptVal                      // a value (ValIx) or NoOp when absent
	OperandLocal                       // a local slot (LocalIx)
	OperandSym                         // a symbol (SymIx)
	OperandOptSym                      // a symbol (SymIx) or NoSym when absent
	OperandType                        // a type (TypeIx)
	OperandLit                         // a literal (LitIx)
	OperandIndex                       // a plain position (parameter index, tuple slot, capture position)
	OperandOpaque                      // a not-modeled record (OpaqueIx)
	OperandIncoming                    // Extra only: (predecessor BlockIx, ValIx) pairs
)

// SubEnum names the enum an op's or declaration's Sub column holds.
type SubEnum uint8

// Sub enums. Each value names the enum type of the same name without the Sub prefix.
const (
	SubInvalid         SubEnum = iota // zero value; never in a schema
	SubNone                           // Sub is unused and must be 0
	SubParamKind                      // ParamKind
	SubCaptureMode                    // CaptureMode
	SubAssignSemantics                // AssignSemantics
	SubElemAccess                     // ElemAccess
	SubElemStore                      // ElemStore
	SubSliceForm                      // SliceForm
	SubInvalidateForm                 // InvalidateForm
	SubCallMode                       // CallMode
	SubOperatorKind                   // OperatorKind
	SubConvertKind                    // ConvertKind
	SubAssertForm                     // AssertForm
	SubObjectForm                     // ObjectForm
	SubCollectionForm                 // CollectionForm
	SubFuncRefForm                    // FuncRefForm
	SubIterSource                     // IterSource
	SubRecvForm                       // RecvForm
	SubMergeKind                      // MergeKind
	SubImportKind                     // ImportKind
	SubTypeDeclKind                   // TypeDeclKind
	SubFieldKind                      // FieldKind
	SubCallableKind                   // CallableKind
	SubResultKind                     // ResultKind
	SubVariableKind                   // VariableKind
	SubYieldForm                      // YieldForm
	SubCopyForm                       // CopyForm
	SubBaseKind                       // BaseKind
)

// OperandRole is what a value operand means for the value of its op: whether that value is, or is computed from,
// the operand. The reader steps backward over the operands whose role makes them a source.
type OperandRole uint8

// Operand roles.
const (
	OperandRoleInvalid OperandRole = iota // zero value; never in a schema
	RoleNoValue                           // the slot holds no value (a local, a symbol, a type, a position, a record)
	RoleFlow                              // the op's value is, or is computed from, this operand
	RoleSize                              // the operand sizes what the op creates: a source of the created value
	RoleBase                              // the object accessed: the value is a cell of it and does not flow from it
	RoleKey                               // an index, key or bound selecting a cell or a range
	RoleStored                            // the value a write op stores
	RoleCallee                            // the function a call calls
	RoleReceiver                          // the receiver a call passes
	RoleArg                               // an argument a call passes
	RoleBound                             // the receiver a method value binds
)

// OriginKind is the kind of origin an op is: a value of it starts there (the closed list of origins).
type OriginKind uint8

// Origin kinds.
const (
	OriginKindInvalid OriginKind = iota // zero value; never in a schema
	OriginNone                          // the op is no origin: its value comes from its source
	OriginLiteral                       // a literal constant
	OriginZero                          // a zero value
	OriginCreation                      // a creation: an object, a collection, a channel, the storage of a local or variable
	OriginFunction                      // a function made a value (a closure or a reference)
)

// SourceKind is which stored rows step a value of an op backward to where it comes from.
type SourceKind uint8

// Source kinds.
const (
	SourceInvalid  SourceKind = iota // zero value; never in a schema
	SourceNone                       // nothing: the op yields no value the reader steps from, or it is an origin only
	SourceOperands                   // its operands whose role is RoleFlow or RoleStored (the op's own body row)
	SourceDefUse                     // the def→use rows of derive per function reaching the use
	SourceParam                      // the argument rows of the calls entering the callable
	SourceCapture                    // the capture row from the closure's parent value
	SourceCall                       // the call's rows: its link rows to callees, its across gap row, a catalogue rule
	SourceCell                       // the memory rows of derive across (a read of a cell), or the declaration node read
	SourceRecover                    // the panics a deferred call's recover receives
	SourceOpaque                     // the not-modelled record of an opaque op
)

// OperandSlot describes one operand slot of an op kind.
type OperandSlot struct {
	Name string      // accessor name in the generated view
	Kind OperandKind // what the slot holds
	Role OperandRole // what a value it holds means for the op's value
}

// OpSchema describes an op kind: the primitive it implements, the layout of its row and how the reader steps it. It
// is code-side metadata (never stored); the generated builders, views and Validate are derived from it.
type OpSchema struct {
	Prim     string      // catalogue id of the primitive the kind implements (MODEL-primitives.md)
	Sub      SubEnum     // enum of the Sub column
	A, B, C  OperandSlot // inline operand slots
	Extra    OperandSlot // variable-length operands; Kind OperandNone if unused
	Result   bool        // the op yields a value (its Type column is set)
	Panics   MayPanic    // implicit panics an op of this kind may be marked with
	Flags    OpFlags     // flags an op of this kind may carry
	Suspends bool        // other code may run, or another thread's writes become visible, at an op of this kind (Suspends)
	Origin   OriginKind  // the origin a value of it is; OriginNone when it is none
	Source   SourceKind  // the stored rows that step it backward; SourceNone when there are none
}

// OpSchemaOf returns the schema of k. The second result is false for OpInvalid and for values outside the enum.
func OpSchemaOf(k OpKind) (OpSchema, bool) {
	if k == OpInvalid || int(k) >= len(opSchemas) {
		return OpSchema{}, false
	}
	return opSchemas[k], true
}

// ValueOperands visits the value operands of op i of b, by the op kind's schema: the A, B and C slots typed as
// values (slots 0, 1, 2), then the Extra values (slot 3+j; the j-th incoming value of a merge op). An absent optional
// operand is not visited.
func ValueOperands(b *Body, i int, visit func(v OpIx, slot uint32)) {
	o := &b.Ops
	s, ok := OpSchemaOf(o.Kind[i])
	if !ok {
		return
	}
	nops := Operand(len(o.Kind))
	isVal := func(k OperandKind) bool { return k == OperandVal || k == OperandOptVal }
	for slot, v := range [3]Operand{o.A[i], o.B[i], o.C[i]} {
		if isVal([3]OperandSlot{s.A, s.B, s.C}[slot].Kind) && v < nops {
			visit(OpIx(v), uint32(slot))
		}
	}
	sp := o.Extra[i]
	extra := b.Operands[sp.Off : sp.Off+sp.N]
	switch {
	case isVal(s.Extra.Kind):
		for j, v := range extra {
			if v < nops {
				visit(OpIx(v), uint32(3+j))
			}
		}
	case s.Extra.Kind == OperandIncoming:
		for k := 1; k < len(extra); k += 2 {
			if extra[k] < nops {
				visit(OpIx(extra[k]), uint32(3+k/2))
			}
		}
	}
}

// DeclSubEnum returns the enum held by the Sub column of a declaration of kind k.
func DeclSubEnum(k DeclKind) SubEnum {
	switch k {
	case DeclImport:
		return SubImportKind
	case DeclTypeDecl:
		return SubTypeDeclKind
	case DeclField:
		return SubFieldKind
	case DeclCallable:
		return SubCallableKind
	case DeclParam:
		return SubParamKind
	case DeclResult:
		return SubResultKind
	case DeclVariable:
		return SubVariableKind
	case DeclBase:
		return SubBaseKind
	case DeclTypeParam, DeclNamespace, DeclVariant:
		return SubNone
	case DeclInvalid:
		return SubInvalid
	}
	return SubInvalid
}
