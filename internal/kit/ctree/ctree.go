// Package ctree is the checked tree: what a language's compiler adapter hands the kit after the compiler resolved
// it. Every name is already bound to its declaration, every value carries its type, and the operations the
// language performs without syntax (conversions, construction) are explicit nodes. A language package fills it;
// kit/lower and kit/front read it. Nothing here names a language: a construct one language has and the kit does
// not is an extension node the language lowers itself (Ext).
package ctree

import "github.com/corbulo-ai/scrinia/internal/model"

// Site is a byte range of the file the node is in.
type Site struct{ Start, End uint32 }

// File is one source file's checked tree: the types and callables declared in it, in source order.
type File struct {
	Path    string
	Types   []*Type
	Funcs   []*Func
	Globals []*Global
	Opaque  []FileOpaque // the file's parts the language did not translate, outside every callable
	// Imports are the file's import declarations in source order; ImportsStated that they are every one the file
	// makes outside its functions and classes (model.UnitImportsStated: none is then "imports nothing"). A file the
	// language reads only in part (a library slice) does not state them.
	Imports       []Import
	ImportsStated bool
	// ReferenceObjects: every object of the file's language is reached through a reference (model.UnitReferenceObjects)
	ReferenceObjects bool
	// SignaturesStated: its callables and calls carry every signature fact (model.DeclaredSignaturesStated)
	SignaturesStated bool
	// Err is why the language could not read the file's declarations (nil: it could). The file's translate sub-unit
	// fails alone with it, as a defect of the indexer; the unit's other files stand.
	Err error
}

// Import is one import declaration of a file (an import statement's name, an include): the name it binds ("" for
// none: an include) and what it imports. A module or file (Member zero): Path, the imported module's or file's path in
// the checkout, or for one outside it (a library module, a system header) its name as written. One member of a module
// (Member set, Path ""): the member's kind and name, and the module it is imported from (Member.Pkg, a path as Path).
type Import struct {
	Site   Site
	Kind   model.ImportKind
	Name   string
	Path   string
	Member ImportMember
}

// ImportMember is the member one import binds: its kind (model.SymUnknown where the module's source does not fix what
// the name is), the module it is imported from and its name there.
type ImportMember struct {
	Kind      model.SymKind
	Pkg, Name string
}

// FileOpaque is a part of a file the language did not translate (a preprocessor arm no configuration selected): its
// range, construct row and reason, and the layers it leaves open.
type FileOpaque struct {
	Site   Site
	Row    uint16
	Reason model.Reason
	Open   model.Layers
}

// Global is a variable of the unit outside every callable, named by its qualified Name.
type Global struct {
	Name     string
	Type     *TypeRef
	Exported bool
	Outside  bool
	// Visibility is what the language's access rules make it (File.Access Stated; zero: the language gives it none)
	Visibility model.Visibility
	// Value is the literal its declaration initialises it with (an ExprLit; model.DeclaredValuesStated); nil: none,
	// or an initialiser that is no literal
	Value *Expr
	// ReadOnly: the language forbids writing it after its initialisation (a const object; model.DeclReadOnly)
	ReadOnly bool
	Site     Site
	// NotImported: a variable of library code whose readers and writers are in the library's source, which the unit
	// does not hold (model.DeclBodyNotImported).
	NotImported bool
}

// Type is a declared class, struct or record.
type Type struct {
	Name    string // qualified name: the owner every member names
	Site    Site
	Nominal bool // a call of its overridable members dispatches over its declared subtypes (model.DeclNominal)
	Final   bool // no type can derive from it
	// Abstract: it is never instantiated itself (an abstract class): only its subtypes' instances run its members
	// (model.DeclAbstract)
	Abstract bool
	Outside  bool // code outside the repository can name it (and, unless Final, derive from it)
	// NominalMembers: its fields are read and written only by declaration, never by a value's shape: every access the
	// language allows names the field's declaration (model.DeclNominalMembers)
	NominalMembers bool
	// MixesIn: its bases are mixed in one after another, a class's superclass the last of Bases (model.DeclMixesIn)
	MixesIn bool
	// Visibility is what the language's access rules make it (File.Access Stated; zero: the language gives it none)
	Visibility model.Visibility
	Bases      []Base
	Fields     []*Field
	Methods    []*Func // members declared inside the type (bodies included when defined there)
	// Kind is what the type is (model.TypeDeclClass when zero: a class, struct or record); an enumeration lists its
	// Variants, an alias names Aliased.
	Kind     model.TypeDeclKind
	Variants []Variant
	Aliased  *TypeRef
	// Decorators are applied to the type where it is defined, outermost first.
	Decorators []Decorator
	// MethodSet is, in a language stating its types' method sets (front.MethodSets), the methods a lookup on an
	// instance of the type reaches: per member name, the method its linearisation gives (the type's own or a base's),
	// in the order the lookup reads them. MethodSetOpen: the lookup is not all known (a base the language cannot fix,
	// a name bound other than by one method of the unit), so a name the set does not list may name a method.
	MethodSet     []MethodRef
	MethodSetOpen bool
}

// MethodRef is a method of a type's method set: the name it is reached by and the method, by its owner (a type of
// the unit, by its qualified name) and its ordinal among the owner's declarations of the name.
type MethodRef struct {
	Name  string
	Owner string
	Ord   uint32
}

// Variant is a member of an enumeration: its name and constant value.
type Variant struct {
	Name  string
	Value int64
	Site  Site
}

// Decorator is code applied to a declaration where it is defined: Key is its expression as written, Apply the call
// that applies it (an expression of the body of Scope, the callable that runs the definition), Sym what the
// decorator resolves to (Kind SymInvalid: not resolved).
type Decorator struct {
	Key   string
	Site  Site
	Apply *Expr
	Scope *Func
	Sym   Sym
}

// Base is a declared base of a type, in declaration order, which is the language's precedence (most specific
// first, as C3 reads them).
type Base struct {
	Name string
	Pkg  string // the library package declaring the base ("": the unit's own)
	Site Site
	// Before: its members stand before the type's own (model.BasePrepends)
	Before bool
}

// Field is a data member.
type Field struct {
	Name string
	Type *TypeRef
	Site Site
	// NotImported: a field of library code whose accessors are in the library's source, which the unit does not hold
	// (model.DeclBodyNotImported).
	NotImported bool
	// NamedUnseen: code the index does not resolve may name it (a C++ template's dependent member access of its
	// name, a member pointer applied): its readers and writers are open (model.DeclNamedUnseen)
	NamedUnseen bool
	// ReadOnly: the language forbids writing it once its object is made (Java's final; model.DeclReadOnly)
	ReadOnly bool
	// Outside: code outside the repository can name it (model.DeclOutside)
	Outside bool
	// Visibility is what the language's access rules make it (File.Access Stated; zero: the language gives it none)
	Visibility model.Visibility
}

// Func is a callable: a free function, or a member of Owner.
type Func struct {
	Name     string // a free function's qualified name; a member's own name
	Owner    string // the qualified name of the type declaring a member; "" for a free function
	Kind     model.CallableKind
	Instance bool // it runs on a receiver (this)
	Params   []*Param
	// SignatureParams: parameters no position binds (model.DeclSignatureOnly: *args, keyword-only, **kwargs, C's ...);
	// Doc: its doc comment's text (model.AttributeDoc; "" for none)
	SignatureParams []*Param
	Doc             string
	Result          *TypeRef
	Virtual         bool // a derived type may override it
	Abstract        bool // it has no body of its own anywhere (pure)
	Exported        bool // other files of the unit can name it
	Outside         bool // code outside the repository can call it
	// Visibility is what the language's access rules make it (File.Access Stated; zero: the language gives it none,
	// a closure)
	Visibility model.Visibility
	Role       model.CallableRole
	Site       Site
	Body       *Stmt // nil: declared here, defined nowhere in this file
	// NotImported: a callable of library code whose body is in the library's source, which the unit does not hold
	// (model.DeclBodyNotImported); it has no Body.
	NotImported bool
	// Overload is the overload key of a callable whose owner declares more than one of its name ("": the name is
	// its identity), Ord its ordinal among them (the order the language fixes, independent of file order).
	Overload string
	Ord      uint32
	Sig      string // an overload's parameter signature, which tells it apart in names ("(int, int)")
	// Match is a method's override slots as the language states them, one per line (model.Decls.Match): the
	// methods of one slot replace each other along the bases ("": its name and parameter types are its slot).
	Match string
	// Bases are a closure's interfaces (Java: the functional interface a lambda or method reference is converted
	// to): the closure is an instance of a type of its own deriving from them, whose one member is the closure itself,
	// filling the slots Match states (model.DeclBase under a closure).
	Bases []*Base
	// Captures are a closure's captured variables, in the order its value lists them. Parent is the key text of
	// the callable a closure is declared under and Ord its ordinal there; the kit sets both when it declares it.
	Captures []Capture
	Parent   string
	// Decorators are applied to the callable where it is defined, outermost first.
	Decorators []Decorator
	// Async: the callable suspends at its awaits and returns a promise of its result; Generator: calling it makes
	// an iterator whose steps run the body to its next yield.
	Async, Generator bool
	// Synthetic: the language's own code, which no source of the program writes as a callable (model.DeclSynthetic).
	Synthetic bool
	// Err is why the language could not translate the callable's body (nil: it could): a defect of the indexer. The
	// callable keeps its declaration and fails alone; the file's others stand. Its Body is then any statement.
	Err error
}

// LocalID identifies a local variable or parameter inside one callable.
type LocalID uint32

// StmtKind is the kind of a statement.
type StmtKind uint8

// Statement kinds.
const (
	StmtInvalid  StmtKind = iota
	StmtBlock             // List in order
	StmtLocal             // Local declared, initialised by its Init
	StmtExpr              // X evaluated, its value unused
	StmtIf                // X then Then, else Else (nil: none)
	StmtWhile             // while X: Body
	StmtDoWhile           // Body, then while X
	StmtFor               // Init; while X: Body, Post
	StmtReturn            // return X (nil: no value)
	StmtBreak             // leave the innermost loop or switch (Name set: the Breakable label of that name)
	StmtContinue          // next iteration of the innermost loop (Name set: the loop under the Breakable label of that name)
	StmtNull              // nothing
	StmtOpaque            // not modelled: Row, Reason; its Exprs still evaluate
	StmtForEach           // for each element of X (the language's iteration protocol), bound to Local's ID: Body; with ByRef, X is an array place and Local is bound to each element's address
	StmtSwitch            // evaluate X once, go to the StmtCase inside Body whose value equals it (else its default, else out); cases fall through
	StmtCase              // a case label of the enclosing StmtSwitch: value X (nil: default), then Body
	StmtLabel             // label Name on Body
	StmtGoto              // go to label Name of the callable
	StmtThrow             // raise X (nil: raise again the value the enclosing handler caught)
	StmtTry               // Body protected by Catches (in order), Else after Body when it raised nothing, Finally on every way out
)

// Catch is one handler of a StmtTry: it catches a raised value of one of Types (none: every value), bound to Local
// (nil: unbound), and runs Body.
type Catch struct {
	Types []*TypeRef
	Local *Local
	Body  *Stmt
	Site  Site
}

// Stmt is one statement.
type Stmt struct {
	Kind   StmtKind
	Site   Site
	Row    uint16 // the language's construct row it was translated by
	List   []*Stmt
	Local  *Local
	X      *Expr
	Then   *Stmt
	Else   *Stmt
	Init   *Stmt
	Post   *Expr
	Body   *Stmt
	Reason model.Reason
	Exprs  []*Expr // StmtOpaque: the expressions inside it, still evaluated
	// Open is what a StmtOpaque leaves open (0: control, values and calls). Hides marks one whose code may call, read or
	// write what no operand of it says: the lists of what does so to any declaration are open for it
	Open  model.Layers
	Hides bool
	Name  string // StmtLabel, StmtGoto: the label; StmtBreak, StmtContinue: the label they name ("": the innermost)
	// Breakable marks a StmtLabel a break may leave by its name (Java: break L ends the labelled statement), and
	// whose loop, when Body is one, a continue may name: the label is a scope of control, its statement's alone (two
	// statements may carry one name), and no goto target
	Breakable bool
	// Written is where the statement's own token was written (a case label's comparison is the case's); nil: it
	// is written where its enclosing node is
	Written *Written
	// Group marks a StmtBlock that opens no scope (one declaration statement declaring several variables): its
	// statements belong to the enclosing block, so a cleanup one declares lasts to that block's end.
	Group bool
	// ByRef marks a StmtForEach over an array place whose variable refers to each element (C++ for (T &x : a)): it is
	// bound to the element's address, so a write through it is a write of the element
	ByRef bool
	// Overloadable marks a StmtForEach whose iteration runs methods of X's class that the program may declare (C++
	// begin() and end()): model.OpOverloadable on its step
	Overloadable bool
	// StmtTry: the handlers, in order, and the finaliser (nil: none). Else is the try's else part (nil: none).
	Catches []*Catch
	Finally *Stmt
}

// Local is a declared local variable.
type Local struct {
	Name string
	ID   LocalID
	Type *TypeRef
	Init *Expr // nil: no initialiser
	// Construct builds the variable in its own storage, after Init when it has one (an expression whose Target is the
	// variable's address: a C++ constructor, T x(args), with no Init — the storage holds nothing before it runs — or
	// an aggregate's initialiser over a fresh Init); its Cleanup is in force only once it has run. nil: none
	Construct *Expr
	Site      Site
	// Cleanup runs when the rest of the enclosing block is left by any way (normal end, break, continue, return,
	// raise), in reverse declaration order: an automatic object's destructor (nil: none).
	Cleanup *Expr
}

// ExprKind is the kind of an expression.
type ExprKind uint8

// Expression kinds.
const (
	ExprInvalid    ExprKind = iota
	ExprLit                 // a literal: Lit, Text
	ExprLocal               // the value of local or parameter Local
	ExprThis                // the receiver
	ExprGlobal              // the value of global Sym
	ExprCall                // a call of Sym (a function, or a method of Recv), Args
	ExprCallValue           // a call of the function value X, Args
	ExprOperator            // Op over X (and Y)
	ExprLogical             // && (And) or || over X, Y
	ExprAssign              // Target = Y; with Op set, Target = Target Op Y
	ExprField               // field Sym of X
	ExprIndex               // X[Y]
	ExprDeref               // *X
	ExprCond                // X ? Then : Else
	ExprConvert             // X converted (Convert) to the node's Type
	ExprConstruct           // a new object of Type built by constructor Sym with Args (Heap: allocated, its address; Target: built in the place the pointer Target is, its value that pointer)
	ExprCollection          // an aggregate of Args in order
	ExprOpaque              // not modelled: Row, Reason; its Recv and Args still evaluate; Sym.Name, when set, is the member of Recv it reads (a field) or, with Call, calls (a method)
	ExprExt                 // a language's own construct, lowered by Ext
	ExprFuncRef             // the function or method Sym as a value (a method bound to receiver X when X is set)
	ExprClosure             // a closure: the value of callable Func, capturing its Captures from the enclosing callable
	ExprAddr                // the address of the place X (a local, global, field, element, or what a pointer points at)
	ExprSeq                 // X evaluated for its effects, then Y: the value is Y's (a comma expression)
	ExprZero                // the zero value of the node's type (a member an initialiser leaves out)
	ExprTemp                // a temporary holding X's value, and its address (a reference bound to a value)
	// ExprRecord is a new object of Type whose fields Fields[i] are set to Args[i], in order: an aggregate's
	// initialiser, or a record held by value with no initialiser (no Fields). With Target set the fields are written
	// in the place the pointer Target is (an initialiser run in a variable's own storage), and the value is Target.
	ExprRecord
	ExprAwait // suspend until X settles; its value is X's settled value
	ExprYield // suspend, handing X out (nil: no value); with Delegate, every value of the iterable X
	// ExprTypeAssert is a run-time test of X's type against Asserted, in form Assert (model.AssertForm): whether X
	// holds Asserted (AssertTest, a boolean), X as Asserted or a failure (AssertPanic, a checked cast), X as Asserted
	// where the language proved it holds it (AssertRefine)
	ExprTypeAssert
	// ExprBlock is statement Stmt run, then X's value: an expression holding statements (a switch expression, a
	// block expression). A break or continue in Stmt leaves only what Stmt itself encloses.
	ExprBlock
)

// Capture is a variable a closure captures from its enclosing callable: the enclosing callable's Outer (or its
// receiver, This), known in the closure's body as Inner.
type Capture struct {
	Outer   LocalID
	Inner   LocalID
	This    bool
	Name    string
	Type    *TypeRef
	ByRef   bool // the closure shares the variable (else it holds a copy taken when it is created)
	Written bool // the closure writes it
	Site    Site
	// Init is an init-capture's value (C++ [y = x + 1]): computed where the closure is made, into a variable of the
	// enclosing callable no source names (Outer), which the closure captures. nil for a captured variable.
	Init *Expr
}

// SymKind is what a reference names.
type SymKind uint8

// Reference kinds.
const (
	SymInvalid SymKind = iota
	SymFunction
	SymMethod
	SymField
	SymGlobal
)

// Sym is a resolved reference: a free function or global by qualified Name, a member by Owner and Name. A callable
// of an overloaded name is one of its overloads: Overload is its key (the name with its parameter types), Ord its
// ordinal among the declarations of its owner and name.
type Sym struct {
	Kind     SymKind
	Pkg      string // the library package of a declaration outside the repository ("": the unit's own)
	Name     string
	Owner    string
	Ord      uint32
	Overload string
	// Match is, for a method of a library's nominal type that a subtype may replace, the slots it fills
	// (model.SymNominal): a call through it dispatches over the type's subtypes.
	Match string
	// Module marks a SymGlobal that is a module object of the unit, Name its qualified name (model.SymModule): its
	// members are the module's globals.
	Module bool
}

// Expr is one expression.
type Expr struct {
	Kind    ExprKind
	Site    Site
	Row     uint16
	Type    *TypeRef
	Lit     model.LitKind
	Text    string // ExprLit: the literal's value as text
	Bits    uint64 // ExprLit: an integer's value
	Local   LocalID
	Sym     Sym
	Recv    *Expr // ExprCall of a method: the receiver (nil: this)
	Args    []*Expr
	X, Y    *Expr
	Then    *Expr
	Else    *Expr
	Target  *Expr
	Op      model.OperatorKind
	And     bool
	Convert model.ConvertKind
	Heap    bool
	Post    bool // ExprAssign with Op: the expression's value is the target's value before the store (x++)
	Static  bool // ExprCall of a method: that member itself, never an override (a qualified call, Base::f())
	// Other is, on an ExprCall of a method, why what runs may be other code than the member that Sym names, which the program doesn't
	// tell (ReasonInvalid: it is the member, or an override): the call has the member as its callee, and is open beside it.
	Other model.Reason
	// Call marks an ExprOpaque that is a call whose callee the language does not fix: it is an opaque call (its
	// callees are open there), never only an opaque value.
	Call bool
	// Class is, on an ExprOpaque, the class of the unit whose name the expression is, as a value (what its decorators made of it,
	// where they are not known to leave it the class): the record names it.
	Class string
	// Unread is, on an ExprOpaque, code inside it that was not read (a StmtOpaque): it runs before the value is there.
	Unread *Stmt
	// Keywords are a call's keyword arguments (f(x=v)), after its positional Args: each binds the parameter its
	// keyword names. Spread marks an argument whose elements bind the following parameters (f(*xs), f(**kw)).
	Keywords []*Expr
	// Keyword is the keyword naming an argument of a call's Keywords (model.CallArgs.Name)
	Keyword string
	Spread  bool
	// Fields are an ExprRecord's fields, each with its Args entry.
	Fields []Sym
	// AllSet marks an ExprRecord whose Fields are every field of its record: no cell of the new object is left as
	// created (model.OpAllSet on its construction)
	AllSet bool
	// Keys make an ExprCollection a map display: Keys[i] is the key Args[i] is stored under, in order (nil: Args[i]
	// is a mapping whose every entry the display copies). nil for a collection of elements by position.
	Keys []*Expr
	// Length is how many elements an ExprCollection is made with, where the source gives that and not the elements (new int[n]); it is computed
	// before the collection is made, and Args after it: the elements that are made with it (the inner lists of new int[n][m]).
	Length *Expr
	// Panics are the implicit failures the operation may raise, as the language defines them (the kit's may-fail
	// marks: a division by zero, an index out of range, a dereference of nothing).
	Panics model.MayPanic
	// Dunder is, on an ExprIndex read or an assignment's ExprIndex target whose container has no established type,
	// the method the container's class runs for the access (Python's __getitem__, __setitem__): the lowering adds an
	// open call of that member on the container after the element op (Lowerer.OpenMember), so what the access may
	// run is open; Row is the access's row. "" for a container of a known type.
	Dunder string
	// Overloadable marks an ExprOperator, an ExprConvert or an ExprAssign's operator (Op) that may run a callable of the
	// program, whichever its operands' types choose, where no type establishes which: model.OpOverloadable, Open.
	Overloadable bool
	// Reason is an opaque expression's reason, and an ExprConvert's whose value is open (ReasonInvalid: exact).
	Reason model.Reason
	Ext    Ext
	Func   *Func // ExprClosure: the closure's callable (Kind CallableClosure)
	// Assert and Asserted are an ExprTypeAssert's form and the type it tests
	Assert   model.AssertForm
	Asserted *TypeRef
	// Stmt is an ExprBlock's statement, run before its value
	Stmt     *Stmt
	Delegate bool // ExprYield: yield every value of X, then its result
	// Written is where the expression's own token was written, which the ops it lowers to carry (model.Expansions);
	// nil for a node the language made with no token of its own: it is written where its enclosing node is
	Written *Written
}

// Ext is a construct of one language that the kit has no node for. The language lowers it through the kit's
// lowering interface, so its ops are written by the same builder as every other node's.
type Ext interface {
	Lower(l Lowerer, e *Expr) model.ValIx
}

// Lowerer is what an extension may ask of the kit's lowering: evaluate a node, and emit the ops every language
// shares. kit/lower implements it.
type Lowerer interface {
	Expr(e *Expr) model.ValIx
	Head(e *Expr) model.OpHead
	CallMethod(e *Expr, s Sym, recv model.ValIx, args ...model.ValIx) model.ValIx
	// OpenMember is a call of member name on recv, a value of no established type, with args: an opaque call naming
	// the member, Open OpenDispatch (whichever class the value is decides what runs), on e's row and site.
	OpenMember(e *Expr, name string, recv model.ValIx, args ...model.ValIx) model.ValIx
	// SetFields writes each of record e's Fields with its Args value, in order, into the object obj is or points to
	// (ExprRecord).
	SetFields(e *Expr, obj model.ValIx)
	Ops() *model.BodyBuilder
}
