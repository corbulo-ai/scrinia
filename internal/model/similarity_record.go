package model

// SimilarityRecord is the generation's similarity layer: the classes
// of nodes that share a derived key and no edge — callables of one receiver type, directory, method name or factory
// shape whose signature shape keys are equal, and ops whose expression shape keys are equal — made once when the
// generation is published, after the call layer, and stored as a named record under its manifest address
// (store.GenSimilarityName). It stores keys, members and counts only: no feature a member holds (every comparison axis
// is a stored edge or a held attribute), and no threshold, majority or minimum beyond a class's own definition (a
// class has at least two members; an implementation or factory class at least two owners).
//
// Shapes has one entry per call-layer node (CallLayer numbering): the callable's signature shape key, or why it has
// none. Classes are in (Basis, Key) order, each class's members in (Node, Op) order and its breaks in (Kind, Node,
// Unit) order.
type SimilarityRecord struct {
	Head SimilarityHead // its size, or that the run failed
	// SignatureBasis is, per call-layer node, what its shape key is: none (no member of the population), a signature, an
	// arity (a parameter or result states no type), or unknown (ShapeWhy says why)
	SignatureBasis []SignatureBasis
	ShapeKey       []StrIx  // the shape key (Strings); NoStr unless SignatureBasis is a signature or an arity
	ShapeWhy       []Reason // why SignatureBasis is unknown; ReasonInvalid otherwise
	// Classes, one row per class
	ClassBasis  []ClassBasis   // what joins the members
	ClassKey    []StrIx        // the key the members share (Strings)
	ClassMember []Span         // the class's run of the member columns
	ClassCompl  []Completeness // Exact: every member of its scope is stored; Open: its breaks say what may be missing
	ClassBreak  []Span         // the class's run of the break columns; empty when Exact; classes with one break list share one run
	// Members: a callable (MemberOp NoIndex) or an op of a callable's body (its ordinal in Body.Ops)
	MemberNode []uint32 // call-layer node
	MemberOp   []uint32 `none:"index"` // op ordinal; NoIndex for a callable member
	// Breaks: what may be missing from a class, standing at a call-layer node, else a build unit, else the
	// generation
	BreakKind   []SimilarityBreak
	BreakNode   []uint32 `none:"index"` // the call-layer node it stands at; NoIndex when none
	BreakUnit   []uint32 `none:"index"` // the build unit it stands at when no node; NoIndex when none (then the generation)
	BreakReason []Reason // why
	// Strings holds the keys; on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
}

// SimilarityHead states the record's size, or that the similarity run failed. How long the run took is a
// run-report line, never stored.
type SimilarityHead struct {
	Nodes uint32 // call-layer nodes; 0 on an Absent record, whose columns are empty
	// Absent is why the similarity run failed alone at publication: the generation has no similarity
	// record and every answer that needs it is incomplete; ReasonInvalid when the run succeeded
	Absent Reason
}

// SignatureBasis is what a callable's signature shape key rests on.
type SignatureBasis uint8

// Signature bases.
const (
	SignatureInvalid SignatureBasis = iota // zero value; never stored
	SignatureNone                          // the node is no member of the population: not a function, method or static method with a body in a source-class file
	SignatureTyped                         // every parameter and result slot states its type
	SignatureArity                         // some slot states no type (an unannotated parameter or result): the key is weaker, its arity is what joins
	SignatureUnknown                       // a slot's type could not be established: no key, and no class joins it
)

// ClassBasis is what joins a class's members.
type ClassBasis uint8

// Class bases.
const (
	ClassInvalid           ClassBasis = iota // zero value; never stored
	ClassReceiverSignature                   // methods of one receiver type with one signature shape key
	ClassDirSignature                        // package-level functions of one directory with one signature shape key
	ClassImplementation                      // methods of one name and one signature shape key on at least two receiver types
	ClassFactory                             // methods of one name returning their own receiver type, with one first parameter shape, on at least two receiver types
	ClassShapeArgument                       // call arguments of one callee and slot with one expression shape key
	ClassShapeCondition                      // branch conditions with one expression shape key
	ClassShapeSwitch                         // switch subjects with one expression shape key
	ClassShapeReturn                         // returned values of one result slot with one expression shape key
	ClassReceiverArity                       // methods of one receiver type whose keys have basis arity, with one arity
	ClassDirArity                            // package-level functions of one directory whose keys have basis arity, with one arity
)

// classBasisTexts are the bases as answers name them.
var classBasisTexts = [...]string{ClassInvalid: "invalid", ClassReceiverSignature: "receiver-signature", ClassDirSignature: "dir-signature",
	ClassImplementation: "implementation", ClassFactory: "factory", ClassShapeArgument: "shape-argument", ClassShapeCondition: "shape-condition",
	ClassShapeSwitch: "shape-switch", ClassShapeReturn: "shape-return", ClassReceiverArity: "receiver-arity", ClassDirArity: "dir-arity"}

// Name is the basis as answers name it ("receiver-signature").
func (b ClassBasis) Name() string {
	if int(b) < len(classBasisTexts) {
		return classBasisTexts[b]
	}
	return "basis?"
}

// SimilarityBreak is the kind of a class's break: what may be missing from it.
type SimilarityBreak uint8

// Similarity break kinds.
const (
	SimilarityBreakInvalid SimilarityBreak = iota // zero value; never stored
	SimilarityBreakAbsent                         // a run unit failed alone: members of the class's scope may be missing
	SimilarityBreakShape                          // a callable of the class's scope has an unknown shape: it may be a member
)

// similarityBreakTexts are the break kinds as answers name them.
var similarityBreakTexts = [...]string{SimilarityBreakInvalid: "invalid", SimilarityBreakAbsent: "absent", SimilarityBreakShape: "shape_unknown"}

// Name is the break kind as answers name it ("absent", "shape_unknown").
func (k SimilarityBreak) Name() string {
	if int(k) < len(similarityBreakTexts) {
		return similarityBreakTexts[k]
	}
	return "break?"
}
