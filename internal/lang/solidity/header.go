package solidity

// Construct rows the header walk names (table.go numbers them; never renumber).
const (
	rSourceFile    uint16 = 1
	rPragma        uint16 = 2
	rImport        uint16 = 8
	rComment       uint16 = 9
	rImportWhole   uint16 = 309
	rImportAliased uint16 = 310
)

// importForm is which of the four import forms a directive is (Solidity documentation, "Importing other Source
// Files").
type importForm uint8

const (
	formWhole   importForm = iota + 1 // import "f";
	formAlias                         // import "f" as N; or import * as N from "f";
	formMembers                       // import {A as B, C} from "f";
)

// memberFact is one name of a member import: the name f declares or imports, and the alias bound ("" for none).
type memberFact struct{ Name, Alias string }

// importFact is one import directive.
type importFact struct {
	Spec    string // the path as written, quotes removed
	Form    importForm
	Alias   string       // formAlias: the unit's name
	Members []memberFact // formMembers
	Start   uint32       // the directive's byte range and 1-based line
	End     uint32
	Line    uint32
}

// pragmaFact is one pragma directive: its name ("solidity", "abicoder", "experimental", …) and value as written.
type pragmaFact struct {
	Key, Value string
	Start, End uint32
	Line       uint32
}

// declKind is the kind of a top-level declaration: what import resolution needs of the name it binds.
type declKind uint8

const (
	declContract declKind = iota + 1
	declAbstract          // abstract contract
	declInterface
	declLibrary
	declStruct
	declEnum
	declError
	declEvent
	declValueType // user-defined value type (type T is uint256)
	declFunction  // free function
	declConstant  // file-level constant
)

var declKindNames = map[declKind]string{declContract: "contract", declAbstract: "abstract-contract",
	declInterface: "interface", declLibrary: "library", declStruct: "struct", declEnum: "enum", declError: "error",
	declEvent: "event", declValueType: "value-type", declFunction: "function", declConstant: "constant"}

// topDecl is one name a file declares at top level.
type topDecl struct {
	Kind   declKind
	Name   string
	Line   uint32
	Params int // a free function's parameter count (an operator it implements by `using … as -` is unary with one)
}

// usingGlobal is a file-level `using … for T global;`: the functions or library it attaches go wherever T is
// visible (Solidity documentation, "Using For").
type usingGlobal struct {
	Type, Text string
	Line       uint32
}

// varSpace is where a state variable lives.
type varSpace uint8

const (
	spaceStorage   varSpace = iota + 1 // a storage slot of the instance
	spaceTransient                     // a slot of transient storage (cleared after the transaction)
	spaceNone                          // an immutable: no slot (its value is in the code, set by the constructor)
	spaceConstant                      // a constant: no slot (its value is in the code, fixed at compile time)
)

// varFact is one state variable as resolve needs it for layouts: its name, type as written (canonical; "" when
// it does not read) and space.
type varFact struct {
	Name, Type string
	Space      varSpace
	Init       bool // written with an initialiser
	// Value is a constant's value when its initialiser is one integer literal without a unit, in decimal; "" otherwise
	// (constant evaluation is S13). A storage slot named by a constant is read by it (proxy slots).
	Value  string
	Public bool // public: it has a getter
	Sight  varSight
}

// varSight is whether a contract deriving from a state variable's sees it (Solidity documentation, "State Variable
// Visibility": a private variable is not visible in derived contracts).
type varSight uint8

const (
	sightUnstated varSight = iota // the header was written before the walk recorded it
	sightDerived                  // public or internal: seen by the deriving contracts
	sightPrivate                  // seen by its own contract only
)

// contractFact is one contract, interface or library: its bases as written (dotted paths, in order), its
// `layout at` expression and its state variables in order.
type contractFact struct {
	Kind   declKind
	Name   string
	Bases  []string
	Layout string
	Vars   []varFact
	Line   uint32
}

// fieldFact is one member of a struct as resolve needs it: its name and type as written (canonical).
type fieldFact struct{ Name, Type string }

// typeFact is a struct, enum, user-defined value type or error declared at top level (Owner "") or in a contract: what
// name resolution, sizes and getters need of it.
type typeFact struct {
	Owner, Name string
	Kind        declKind
	Fields      []fieldFact // a struct's members, an error's parameters; an enum's members by name (no type), in order
	Count       int         // an enum's members
	Under       string      // a value type's underlying type
	Anonymous   bool        // an anonymous event (no topic naming it)
}

// gap is a syntax gap: an ERROR or MISSING node; the directives and declarations it spans are not read.
type gap struct {
	Start, End, Line uint32
	Missing          string // the missing node's kind; "" for an ERROR node
}

// header is what one file's syntax says that resolve and this stage's translation need.
type header struct {
	Pragmas []pragmaFact
	Arith   arith // what the version pragmas decide of arithmetic
	Imports []importFact
	Decls   []topDecl
	Usings  []usingGlobal
	// Contracts and Types are the declarations other files' resolution reads: bases, layouts, member types.
	Contracts []contractFact
	Types     []typeFact
	// Funcs and Consts are what body translation reads of other files: callables' signatures, file-level constants.
	Funcs   []funcFact
	Consts  []varFact
	Gaps    []gap
	Rows    map[uint16]int64 // rows this stage's code translated, by occurrence
	Pending map[uint16]int64 // rows whose code is of a later stage, by occurrence (counted, not translated)
	// Unread are directives this stage could not read, with their line and why (an import form solc refuses, an
	// escape in an import path, a version range that does not parse).
	Unread []string
	// ABI is set for an ABI file (abi.go): the contract it describes and the source its compiler output names; an
	// ABI file has no other header facts.
	ABI *abiHead
}

// abiHead is what the parse step reads of an ABI file: the contract it describes and the source file its
// compiler output names ("" when it names none).
type abiHead struct{ Name, Source string }

func newHeader() *header { return &header{Rows: map[uint16]int64{}, Pending: map[uint16]int64{}} }
