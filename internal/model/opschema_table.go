package model

func slot(name string, k OperandKind) OperandSlot {
	return OperandSlot{Name: name, Kind: k, Role: RoleNoValue}
}

// val is a value slot with its role.
func val(name string, k OperandKind, r OperandRole) OperandSlot {
	return OperandSlot{Name: name, Kind: k, Role: r}
}

var none = OperandSlot{Kind: OperandNone, Role: RoleNoValue}

// opSchemas is the single source of truth for op layouts. Index = OpKind.
var opSchemas = [...]OpSchema{
	OpInvalid:     {},
	OpParam:       {Prim: "D8", Sub: SubParamKind, A: slot("Local", OperandLocal), B: slot("Position", OperandIndex), C: none, Extra: none, Result: true, Flags: OpImplicit | OpInstance, Origin: OriginNone, Source: SourceParam},
	OpCaptureIn:   {Prim: "V21", Sub: SubCaptureMode, A: slot("Local", OperandLocal), B: slot("Position", OperandIndex), C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceCapture},
	OpLiteral:     {Prim: "V1", Sub: SubNone, A: slot("Lit", OperandLit), B: slot("Constant", OperandOptSym), C: none, Extra: none, Result: true, Flags: OpImplicit, Origin: OriginLiteral, Source: SourceNone},
	OpZero:        {Prim: "V1", Sub: SubNone, A: none, B: none, C: none, Extra: none, Result: true, Origin: OriginZero, Source: SourceNone},
	OpDefine:      {Prim: "V2", Sub: SubAssignSemantics, A: slot("Local", OperandLocal), B: val("Value", OperandVal, RoleStored), C: none, Extra: none, Origin: OriginNone, Source: SourceOperands},
	OpAssign:      {Prim: "V3", Sub: SubAssignSemantics, A: slot("Local", OperandLocal), B: val("Value", OperandVal, RoleStored), C: none, Extra: none, Origin: OriginNone, Source: SourceOperands},
	OpUse:         {Prim: "V4", Sub: SubNone, A: slot("Local", OperandLocal), B: none, C: none, Extra: none, Result: true, Panics: PanicUninitialized, Flags: OpImplicit, Origin: OriginNone, Source: SourceDefUse},
	OpGlobalRead:  {Prim: "V4", Sub: SubNone, A: slot("Global", OperandSym), B: none, C: none, Extra: none, Result: true, Panics: PanicUninitialized, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpGlobalWrite: {Prim: "V3", Sub: SubAssignSemantics, A: slot("Global", OperandSym), B: val("Value", OperandVal, RoleStored), C: none, Extra: none, Origin: OriginNone, Source: SourceOperands},
	OpFieldRead: {Prim: "V5", Sub: SubNone, A: val("Base", OperandVal, RoleBase), B: slot("Field", OperandSym), C: none, Extra: none, Result: true,
		Panics: PanicNilDeref, Flags: OpImplicit | OpOverloadable, Origin: OriginNone, Source: SourceCell},
	OpFieldWrite: {Prim: "V6", Sub: SubAssignSemantics, A: val("Base", OperandVal, RoleBase), B: slot("Field", OperandSym), C: val("Value", OperandVal, RoleStored), Extra: none,
		Panics: PanicNilDeref, Flags: OpOverloadable, Origin: OriginNone, Source: SourceOperands},
	OpElemRead: {Prim: "V7", Sub: SubElemAccess, A: val("Base", OperandVal, RoleBase), B: val("Index", OperandVal, RoleKey), C: none, Extra: none, Result: true,
		Panics: PanicNilDeref | PanicIndexRange | PanicCorruptEncoding, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpSlice: {Prim: "V7", Sub: SubSliceForm, A: val("Base", OperandVal, RoleFlow), B: val("Low", OperandOptVal, RoleKey), C: val("High", OperandOptVal, RoleKey), Extra: val("Limit", OperandVal, RoleKey), Result: true,
		Panics: PanicNilDeref | PanicSliceRange, Origin: OriginNone, Source: SourceOperands},
	OpElemWrite: {Prim: "V8", Sub: SubElemStore, A: val("Base", OperandVal, RoleBase), B: val("Index", OperandVal, RoleKey), C: val("Value", OperandVal, RoleStored), Extra: none,
		Panics: PanicNilDeref | PanicIndexRange | PanicNilMapWrite | PanicPopEmpty | PanicCorruptEncoding, Origin: OriginNone, Source: SourceOperands},
	OpAppend:     {Prim: "V8", Sub: SubNone, A: val("Slice", OperandVal, RoleFlow), B: none, C: none, Extra: val("Elems", OperandVal, RoleFlow), Result: true, Flags: OpSpread, Origin: OriginNone, Source: SourceOperands},
	OpCopyElems:  {Prim: "V8", Sub: SubNone, A: val("Dst", OperandVal, RoleFlow), B: val("Src", OperandVal, RoleFlow), C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceOperands},
	OpInvalidate: {Prim: "V9", Sub: SubInvalidateForm, A: val("Collection", OperandVal, RoleBase), B: val("Key", OperandOptVal, RoleKey), C: none, Extra: none, Origin: OriginNone, Source: SourceNone},
	OpCall: {Prim: "V10", Sub: SubCallMode, A: val("Callee", OperandVal, RoleCallee), B: val("Receiver", OperandOptVal, RoleReceiver), C: none, Extra: val("Args", OperandVal, RoleArg), Result: true,
		Panics: PanicNilDeref | PanicOverflowChecked, Flags: OpSpread | OpImplicit | OpDelegated | OpStorageEnd, Origin: OriginNone, Source: SourceCall},
	OpExtract: {Prim: "V12", Sub: SubNone, A: val("Tuple", OperandVal, RoleFlow), B: slot("Slot", OperandIndex), C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceCall},
	OpOperator: {Prim: "V13", Sub: SubOperatorKind, A: val("X", OperandVal, RoleFlow), B: val("Y", OperandOptVal, RoleFlow), C: none, Extra: val("Rest", OperandVal, RoleFlow), Result: true,
		Panics: PanicNilDeref | PanicDivideByZero | PanicNegativeShift | PanicOverflow | PanicCorruptEncoding | PanicOverflowChecked, Flags: OpOverloadable, Origin: OriginNone, Source: SourceOperands},
	OpConvert: {Prim: "V14", Sub: SubConvertKind, A: val("Value", OperandVal, RoleFlow), B: none, C: none, Extra: none, Result: true,
		Panics: PanicNilDeref | PanicSliceRange | PanicEnumRange, Flags: OpImplicit | OpOverloadable, Origin: OriginNone, Source: SourceOperands},
	OpTypeAssert: {Prim: "V15", Sub: SubAssertForm, A: val("Value", OperandVal, RoleFlow), B: slot("Asserted", OperandType), C: none, Extra: none, Result: true,
		Panics: PanicFailedAssertion, Origin: OriginNone, Source: SourceOperands},
	OpConstructObject: {Prim: "V18", Sub: SubObjectForm, A: none, B: none, C: none, Extra: none, Result: true, Flags: OpAllSet, Origin: OriginCreation, Source: SourceNone},
	OpConstructCollection: {Prim: "V19", Sub: SubCollectionForm, A: val("Length", OperandOptVal, RoleSize), B: val("Capacity", OperandOptVal, RoleSize), C: none, Extra: val("Elems", OperandVal, RoleStored), Result: true,
		Panics: PanicMakeSize, Flags: OpImplicit, Origin: OriginCreation, Source: SourceNone},
	OpChanMake: {Prim: "R3", Sub: SubNone, A: val("Capacity", OperandOptVal, RoleSize), B: none, C: none, Extra: none, Result: true, Panics: PanicMakeSize, Origin: OriginCreation, Source: SourceNone},
	OpClosure:  {Prim: "V20", Sub: SubNone, A: slot("Callable", OperandSym), B: none, C: none, Extra: slot("Captures", OperandLocal), Result: true, Origin: OriginFunction, Source: SourceNone},
	OpFuncRef: {Prim: "V22", Sub: SubFuncRefForm, A: slot("Target", OperandSym), B: val("Bound", OperandOptVal, RoleBound), C: none, Extra: none, Result: true,
		Panics: PanicNilDeref, Origin: OriginFunction, Source: SourceNone},
	OpAddrLocal:  {Prim: "V23", Sub: SubNone, A: slot("Local", OperandLocal), B: none, C: none, Extra: none, Result: true, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpAddrGlobal: {Prim: "V23", Sub: SubNone, A: slot("Global", OperandSym), B: none, C: none, Extra: none, Result: true, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpAddrField: {Prim: "V23", Sub: SubNone, A: val("Base", OperandVal, RoleBase), B: slot("Field", OperandSym), C: none, Extra: none, Result: true,
		Panics: PanicNilDeref, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpAddrElem: {Prim: "V23", Sub: SubNone, A: val("Base", OperandVal, RoleFlow), B: val("Index", OperandVal, RoleKey), C: none, Extra: none, Result: true,
		Panics: PanicNilDeref | PanicIndexRange, Flags: OpImplicit, Origin: OriginNone, Source: SourceOperands},
	OpLoad:  {Prim: "V24", Sub: SubNone, A: val("Pointer", OperandVal, RoleBase), B: none, C: none, Extra: none, Result: true, Panics: PanicNilDeref, Flags: OpImplicit, Origin: OriginNone, Source: SourceCell},
	OpStore: {Prim: "V24", Sub: SubAssignSemantics, A: val("Pointer", OperandVal, RoleBase), B: val("Value", OperandVal, RoleStored), C: none, Extra: none, Panics: PanicNilDeref, Origin: OriginNone, Source: SourceOperands},
	OpIterNext: {Prim: "C6", Sub: SubIterSource, A: val("Source", OperandVal, RoleFlow), B: none, C: none, Extra: none, Result: true,
		Panics: PanicNilDeref, Flags: OpOverloadable, Origin: OriginNone, Source: SourceOperands},
	OpIterKey:     {Prim: "C6", Sub: SubNone, A: val("Iteration", OperandVal, RoleBase), B: slot("Position", OperandIndex), C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceCell},
	OpIterElem:    {Prim: "C6", Sub: SubNone, A: val("Iteration", OperandVal, RoleBase), B: slot("Position", OperandIndex), C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceCell},
	OpRecover:     {Prim: "C12", Sub: SubNone, A: none, B: none, C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceRecover},
	OpChanSend:    {Prim: "R4", Sub: SubNone, A: val("Channel", OperandVal, RoleBase), B: val("Value", OperandVal, RoleStored), C: none, Extra: none, Panics: PanicSendOnClosed, Suspends: true, Origin: OriginNone, Source: SourceOperands},
	OpChanRecv:    {Prim: "R5", Sub: SubRecvForm, A: val("Channel", OperandVal, RoleBase), B: none, C: none, Extra: none, Result: true, Suspends: true, Origin: OriginNone, Source: SourceCell},
	OpChanClose:   {Prim: "R6", Sub: SubNone, A: val("Channel", OperandVal, RoleBase), B: none, C: none, Extra: none, Panics: PanicCloseInvalid, Suspends: true, Origin: OriginNone, Source: SourceNone},
	OpMerge:       {Prim: "V27", Sub: SubMergeKind, A: none, B: none, C: none, Extra: val("Incoming", OperandIncoming, RoleFlow), Result: true, Origin: OriginNone, Source: SourceOperands},
	OpOpaqueValue: {Prim: "U3", Sub: SubNone, A: slot("Record", OperandOpaque), B: none, C: none, Extra: val("Inputs", OperandVal, RoleFlow), Result: true, Origin: OriginNone, Source: SourceOpaque},
	OpOpaqueStmt:  {Prim: "U1", Sub: SubNone, A: slot("Record", OperandOpaque), B: none, C: none, Extra: val("Inputs", OperandVal, RoleFlow), Origin: OriginNone, Source: SourceNone},
	OpCleanup:     {Prim: "C11", Sub: SubNone, A: none, B: none, C: none, Extra: none, Origin: OriginNone, Source: SourceNone},
	OpAwait: {Prim: "C14", Sub: SubNone, A: val("Value", OperandVal, RoleFlow), B: none, C: none, Extra: none, Result: true,
		Flags: OpOverloadable, Suspends: true, Origin: OriginNone, Source: SourceOperands},
	OpYield: {Prim: "C15", Sub: SubYieldForm, A: val("Value", OperandOptVal, RoleArg), B: none, C: none, Extra: none, Result: true, Suspends: true, Origin: OriginNone, Source: SourceParam},
	OpCatch: {Prim: "C12", Sub: SubNone, A: none, B: none, C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceRecover},
	OpCopyMembers: {Prim: "V25", Sub: SubCopyForm, A: val("Dst", OperandVal, RoleBase), B: val("Src", OperandVal, RoleStored), C: none, Extra: slot("Except", OperandSym),
		Panics: PanicNilDeref, Origin: OriginNone, Source: SourceOperands},
	OpIterDerived: {Prim: "C6", Sub: SubIterSource, A: val("Source", OperandVal, RoleFlow), B: none, C: none, Extra: none, Result: true, Origin: OriginNone, Source: SourceOperands},
	OpOpaqueCall:  {Prim: "U2", Sub: SubCallMode, A: slot("Record", OperandOpaque), B: val("Receiver", OperandOptVal, RoleReceiver), C: none, Extra: val("Args", OperandVal, RoleArg), Result: true, Flags: OpDelegated, Origin: OriginNone, Source: SourceOpaque},
}
