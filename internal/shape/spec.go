// Package shape is the growth matrix's program generator: program shapes defined once, language-neutral, as
// a Program scaled by n, and built straight into the model through the kit (kit/ctree, kit/lower, kit/front) by the
// shape language (Language), with no source and no parser. Every step after translation (derive, link, across, every
// publication run, the held reader) then runs on them as on any language's. It is imported by test files only.
package shape

// Program is one language-neutral program: one module of types and functions, and the probes the reader matrix asks
// its questions from. Every name is the module's own; Module names it in the generation (its file is Module+".shape").
type Program struct {
	Module string
	Types  []TypeDecl
	Funcs  []FuncDecl
	Probes []Probe
}

// TypeKind is the form of a declared type.
type TypeKind uint8

// Type forms.
const (
	Struct    TypeKind = iota + 1 // a record of Fields with Methods
	Interface                     // Methods without bodies; a call through it dispatches over its implementers
)

// TypeDecl is a declared type: a struct of fields and methods, or an interface of methods (Body nil).
type TypeDecl struct {
	Name       string
	Kind       TypeKind
	Fields     []Field
	Methods    []FuncDecl
	Implements []string // the interfaces a struct implements: what a call through one of them may run
}

// Field is a field of a struct.
type Field struct {
	Name string
	Type Ref
}

// Ref is a type reference: a declared type by name, a function of Params returning Result, a list of Elem, or a
// channel of Elem. The zero Ref is an integer.
type Ref struct {
	Named string
	Func  *Sig
	List  *Ref
	Chan  *Ref
}

// Sig is a function's parameters and result (nil: nothing).
type Sig struct {
	Params []Ref
	Result *Ref
}

// FuncDecl is a function, or a method of the type that declares it.
type FuncDecl struct {
	Name   string
	Params []Param
	Result *Ref
	Body   []Stmt // nil on an interface method
}

// Param is a parameter.
type Param struct {
	Name string
	Type Ref
}

// StmtKind is the kind of a statement.
type StmtKind uint8

// Statement kinds.
const (
	Let     StmtKind = iota + 1 // Local := X
	Assign                      // Place = X
	Do                          // X evaluated, its value unused
	Return                      // return X (nil: nothing)
	If                          // if X (a condition of the shape's choosing) then Body else Else
	ForEach                     // for each element Local of the list X: Body
	Send                        // send X on the channel Place
	Spawn                       // run the call X (a Call) concurrently; the caller goes on at once
)

// Stmt is one statement.
type Stmt struct {
	Kind  StmtKind
	Local string
	Place *Expr
	X     *Expr
	Body  []Stmt
	Else  []Stmt
}

// ExprKind is the kind of an expression.
type ExprKind uint8

// Expression kinds.
const (
	Name       ExprKind = iota + 1 // the local or parameter Name
	This                           // the receiver
	FieldOf                        // field Name of X
	Call                           // a call of function Name with Args
	CallMethod                     // a call of method Name on X with Args: dispatched when X's type is an interface
	CallValue                      // a call of the function value X with Args
	FuncRef                        // function Name as a value
	Closure                        // a closure of Params capturing Captures, running Body
	New                            // a new Type (Name) with its fields zero
	List                           // a list of Args, its element type Elem
	Lit                            // an integer literal
	MakeChan                       // a new channel of Elem
	Recv                           // a value received from the channel X
)

// Expr is one expression.
type Expr struct {
	Kind     ExprKind
	Name     string
	X        *Expr
	Args     []*Expr
	Params   []Param
	Result   *Ref
	Captures []string
	Body     []Stmt
	Elem     Ref
	Int      uint64
}

// ProbeKind is what a probe names.
type ProbeKind uint8

// Probe kinds.
const (
	ProbeCallable ProbeKind = iota + 1 // the callable Func ("f" or "T.M")
)

// Probe is a named start of the reader matrix's questions.
type Probe struct {
	Role string
	Kind ProbeKind
	Func string
}

// Shape is a family of programs scaled by n. A program's size must grow linearly in n: the matrix checks it.
type Shape struct {
	Name string
	Make func(module string, n int) Program
}

// Callable is the name probe pr's callable is stored under in program p's unit: the module's qualified name.
func (p Program) Callable(pr Probe) string { return p.Module + "." + pr.Func }
