package model

// EdgeKind is the kind of an edge. Every kind belongs to one family (EdgeKind.Family). Implicit kinds are stored
// as a column of another table; their reverse direction is built at publish (EdgeKind.Implicit).
type EdgeKind uint8

// Edge kinds.
const (
	EdgeInvalid EdgeKind = iota // zero value; never stored

	EdgeVOperand         // value: operand → op using it (implicit: the Ops operand columns; reversed per body by the derived use index, UseTable)
	EdgeVDefUse          // value: definition of a local → a use it reaches (derived)
	EdgeVArgParam        // value: call site → callee parameter; the argument is the call's operand at the position in Aux (V11)
	EdgeVReceiverParam   // value: call site → callee receiver; the receiver value is the call's receiver operand (AuxBound: a method value → its method's receiver; the value is the reference's Bound operand)
	EdgeVReturnSlot      // value: returned value → the callable's result slot
	EdgeVResultCall      // value: callee result slot → the call's value
	EdgeVFieldWrite      // value: field write → the field's declaration node (same object not proven)
	EdgeVFieldRead       // value: field declaration node → field read (same object not proven)
	EdgeVFieldSameObject // value: memory write → read of the same object, any key (implicit: the across facts' hop rows)
	EdgeVGlobalWrite     // value: package variable write → the variable's declaration node
	EdgeVGlobalRead      // value: package variable declaration node → read
	EdgeVGlobalInit      // value: initialiser value → the package variable it initialises
	EdgeVElemStore       // value: element write → the collection object
	EdgeVElemLoad        // value: collection object → element read
	EdgeVChanSend        // value: send → the channel object
	EdgeVChanRecv        // value: channel object → receive
	EdgeVCaptureIn       // value: the closure's creation op in its parent → the closure's capture of the parent's variable (Aux: its position); exact: the capture is that variable's storage
	EdgeVPointsTo        // value: a value → an object it may point to (implicit: the across facts' origin rows)
	EdgeVCatalogueHop    // value: an op → another op of the same body through a library callee's rule (implicit: the across facts' library rows)

	EdgeCNext        // control: fall into the next block
	EdgeCTrue        // control: branch taken when the condition is true (implicit: the Succs Kind column)
	EdgeCFalse       // control: branch taken when the condition is false (implicit: the Succs Kind column)
	EdgeCDefault     // control: the default arm of a select (implicit: the Succs Kind column)
	EdgeCBack        // control: back edge to a loop header
	EdgeCBreak       // control: leave a loop, switch or select
	EdgeCContinue    // control: next iteration of a loop
	EdgeCGoto        // control: jump to a label
	EdgeCFallthrough // control: fall into the next switch case
	EdgeCReturn      // control: exit → the callable's normal exit (derived)
	EdgeCPanic       // control: a raising exit → where the raise goes first: the callable's raise exit (To NoIndex), or the catcher block of the region protecting the exit (To the catcher; Aux the region) (derived)
	EdgeCCleanup     // control: exit → a deferred call that runs on it, last registered first (derived)
	EdgeCRecover     // control: panic path → the recovery that resumes it (derived)
	EdgeCSelectArm   // control: a select → one of its communication arms (implicit: the Succs Kind column)
	EdgeCControlDep  // control: deciding branch → op whose execution it decides (derived)
	EdgeCExit        // control: block cut by a call that never returns → the callable's exit (derived; Aux: NoReturnKind, To: the call)

	EdgeKStatic    // call: call → the one callee it can reach
	EdgeKInterface // call: call through an interface → each implementing method (T8)
	EdgeKFuncValue // call: an indirect call → a callable value made in the calling function that its callee value can be (derive across's AcrossFuncValues joined at publication to the value's creation row)
	EdgeKCallback  // call: library call → the method of an operand the library calls (link's row, Aux the operand slot); a function value it invokes is an across library row (EndCallback)
	EdgeKReflect   // call: reflective call → candidates; open unless the name is constant (T10)
	EdgeKLinked    // call: a declaration without a body → the declaration that implements it (a linker directive), or itself when foreign code of its unit does (Open, ReasonForeignCode)
	EdgeKFallback  // call: an indirect call → its fallback node: the values that could arrive when the callee value's flow breaks; never followed, no call-layer row

	EdgeWKeyDispatch // wiring: lookup by key → the callables registered under it (W9)
	EdgeWWireMap     // wiring: a WireMaps row (implicit)
	EdgeWConfigBind  // wiring: a ConfigBinds row (implicit)

	// EdgeTEmbeds is type: a type → a type it embeds, whose members are promoted and never overridden; the embedder
	// is no subtype of it (T1.1). Aux: the embedded field's position among the struct's fields, or the member's
	// among an interface's embedded members.
	EdgeTEmbeds
	// EdgeTInherits is type: a type → a base whose members it inherits and may override; it is a subtype of the base
	// (T1). Aux: the base's position among the type's extends bases.
	EdgeTInherits
	// EdgeTImplements is type: a type → a contract it declares it satisfies, inheriting no members (T2). Aux: the
	// contract's position among the type's implements bases.
	EdgeTImplements
	// EdgeTOverrides is type: a method → the inherited method it replaces in its type's linearised bases, as the
	// language states it (SurfaceMethods.Overrides) (T7).
	EdgeTOverrides
	// EdgeTOwnerEscape is type: a value of a repository named type reached by reflection or unsafe access → that
	// type (its fields' accessor sets open). From a conversion op (to an interface: Reflection; an unsafe pointer
	// conversion: UnsafeAccess), or, with AuxContained, from a named type whose fields hold the target type by value,
	// pointer or element (whatever reaches the container reaches it).
	EdgeTOwnerEscape
	// EdgeTConstructs is type: an op that makes a value of a repository named type → that type's declaration: a
	// composite literal or new (ConstructObject), a zero value (Zero), a fresh collection's elements
	// (ConstructCollection), a conversion into another named type (Convert Value), each with every named type the
	// value holds in place (a struct's or array's members, an instance's type arguments); an instantiation of a
	// repository generic callable with the named types of its type arguments (its body may make them); a conversion
	// to an interface with every named type the boxed value holds in place or through pointers, slices, maps and
	// channels (AuxBoxed: the box's receiver, a decoder or reflection, may make values behind a pointer). Open
	// ReasonOutsideCode: an instantiation of a library generic, and a call whose callee may be library code with the
	// types its result holds in place or through a pointer: made where no op is seen. Which types code that runs may
	// hold values of (the reach run's dispatch candidates, rapid type analysis).
	EdgeTConstructs

	EdgeDContains // containment: declaration → declaration it contains (implicit: the Decls Parent column)
	// EdgeDGeneratedFrom: a generated file → the input file it was generated from, as its header names it or a
	// naming rule gives it (implicit: the generation's generated-from table).
	EdgeDGeneratedFrom
	// EdgeDRequires: a repository module → the module (a dependency version, or another repository module) the
	// build takes the code it requires from (implicit: the generation's requirements table).
	EdgeDRequires
)

// EdgeFamily is the family of an edge kind.
type EdgeFamily uint8

// Edge families.
const (
	FamilyInvalid EdgeFamily = iota // zero value; never stored
	FamilyValue                     // V: a value flows from one site to another
	FamilyControl                   // C: control flows or depends
	FamilyCall                      // K: a call reaches a callee
	FamilyWiring                    // W: a connection no syntax states (catalogue, convention)
	FamilyType                      // T: a relation between types and members
	FamilyContain                   // D: containment and declaration
)

// Edges is a table of generation-level edges between Refs (links blobs and indexes), sorted per kind and direction
// at publish.
type Edges struct {
	Kind []EdgeKind   // kind
	From []Ref        // source node
	To   []Ref        // target node
	Aux  []uint32     // kind-specific number: argument index, order, slot
	Prov []Provenance // evidence
}

// BodyEdges is a table of edges inside one callable (derived blob). From and To are rows of the Body: OpIx for
// value kinds, BlockIx for control kinds, by the edge kind.
type BodyEdges struct {
	Kind   []EdgeKind   // kind
	From   []uint32     // source row
	To     []uint32     // target row
	Aux    []uint32     // kind-specific number
	Prov   []Provenance // evidence
	Reason []Reason     // why an Open row is open; ReasonInvalid otherwise
}
