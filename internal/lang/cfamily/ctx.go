package cfamily

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Ctx is the translation of one declaration: what a row's rule reads and calls back into.
type Ctx struct {
	t         *Table
	owner     *Decl                  // the record whose member is being translated (nil for a free function)
	ov        overloads              // the unit's overloaded callables
	defined   map[string]bool        // the USRs of the callables the unit defines (gives a body)
	tests     map[string]bool        // the USRs of the functions a test framework's runner call registers (registeredTests)
	lib       string                 // the dialect's library package
	byValue   map[ctree.LocalID]bool // reference loop variables bound to an element's value (RowRefLoopVar)
	ub        bool                   // the dialect marks undefined operations may-fail
	tries     int                    // the try blocks the translation is inside
	handlers  int                    // the catch handlers the translation is inside (InHandler)
	unchecked int                    // the values clang recovered around (Gap) the translation is inside
	records   *records               // the program's records
	unit      string                 // the translation unit the declaration being translated was read from
	dups      map[string][]string    // per USR of a function with external linkage defined in several files: those files
	statics   map[string]bool        // the variables with internal linkage several translation units declare (internalVars)
	self      string                 // the file of the declaration being translated
	// source: self is a file the dialect compiles on its own (a translation unit's source, never a header): no other
	// translation unit reads a declaration it holds, so code outside the repository can name none of its records
	source bool
	own    bool // self is a header no code outside the repository includes (program.ownHeaders)
	// nominal: the declaration is a class whose fields are reached only by declaration (program.nominalRecords)
	nominal bool
	unseen  unseen             // the fields code the index does not resolve may name (program.unseenNames)
	opaque  []ctree.FileOpaque // the parts of the declaration's file it leaves open, outside every callable
	gap     model.Reason       // why the unit could not read what clang recovered around (gaps.unit)
	// returned holds, per Expr call in progress, the expressions its node's children's Expr calls returned: a rule
	// returning one of them returns a child's expression, written where the child is (Expr)
	returned [][]*ctree.Expr
	unread   bool // the function being translated has a part that was not read
	partial  int  // the functions translated that have one
	err      error
}

// MayFail is the mark of an operation whose undefined case is k, in a dialect that marks them (none otherwise).
// Inside a try block it is none: a mark is a raise a handler may catch, and an undefined operation is no exception
// (lang-kit.md §4, §9).
func (c *Ctx) MayFail(k model.MayPanic) model.MayPanic {
	if !c.ub || c.tries > 0 {
		return 0
	}
	return k
}

// InTry translates the body of a try block: the operations there carry no may-fail mark (MayFail).
func (c *Ctx) InTry(body func()) {
	c.tries++
	defer func() { c.tries-- }()
	body()
}

// InHandler translates the body of a catch handler: a throw; there raises again the object it handles.
func (c *Ctx) InHandler(body func()) {
	c.handlers++
	defer func() { c.handlers-- }()
	body()
}

// Handling reports whether the translation is inside a catch handler of the function being translated.
func (c *Ctx) Handling() bool { return c.handlers > 0 }

// LibC is the library package of every declaration with C linkage outside the repository: a C program's external
// names share one namespace, the program's, so a C function is identified by its name alone.
const LibC = "c"

// Library is the library package of a declaration r names outside the repository ("" for a repository one).
func (c *Ctx) Library(r *Ref) string { return c.libraryOf(r) }

func (c *Ctx) libraryOf(r *Ref) string {
	switch {
	case r.File != "":
		return ""
	case r.ExternC:
		return LibC
	}
	return c.lib
}

// overloads are the unit's callables whose owner and name declare more than one: per callable of a group
// (overloadIn: its owner and name, its overloadKey) its ordinal among them (in the order of their overload keys) and
// its key. Read through of.
type overloads map[string]overload

// overloadKey identifies a callable among the overloads of its name: its USR with its parameter signature. The USR
// alone does not: clang gives two function templates one USR when their parameters differ only in the
// ref-qualifier of a member function pointer (R (C::*)() const and R (C::*)() const &).
func overloadKey(r *Ref) string { return r.USR + "\x00" + r.Sig }

type overload struct {
	ord   uint32
	key   string
	again string // what tells it from the overloads before it of the same name and parameter list ("": none is)
}

// FuncSym is the reference to the function or member r names: an overload carries its ordinal and key; a function
// several files define (separate programs) is the definition of the file being translated (Ambiguous otherwise).
func (c *Ctx) FuncSym(r *Ref) ctree.Sym {
	s := ctree.Sym{Kind: ctree.SymFunction, Name: r.Q, Pkg: c.libraryOf(r)}
	if fs := c.dups[r.USR]; len(fs) > 0 && r.Owner == "" {
		s.Name = DefinedIn(r.Q, c.self)
	}
	if r.Owner != "" {
		s = ctree.Sym{Kind: ctree.SymMethod, Name: r.Name, Owner: c.RecordName(r.Owner), Pkg: c.libraryOf(r)}
		if slices.Contains(c.dups[r.USR], c.self) {
			s.Name = DefinedIn(r.Name, c.self) // a member several files define: this file's definition (function)
		}
	}
	if o, ok := c.ov.of(r); ok {
		s.Ord, s.Overload = o.ord, o.key
	}
	return s
}

// Fail records the translation's first error: the unit fails with it.
func (c *Ctx) Fail(format string, args ...any) {
	if c.err == nil {
		c.err = fmt.Errorf(format, args...)
	}
}

// RowNo is the row number of clang class class (0 when the table has none).
func (c *Ctx) RowNo(class string) uint16 {
	if r, ok := c.t.Row(class); ok {
		return r.No
	}
	return 0
}

// Site is a node's range.
func Site(n *Node) ctree.Site { return ctree.Site{Start: n.S, End: n.E} }

// expr translates a node as an expression through its class's row (Expr).
func (c *Ctx) expr(n *Node) *ctree.Expr {
	r, ok := c.t.Row(n.C)
	if !ok {
		c.Fail("clang class %s is in no row", n.C)
		return &ctree.Expr{Kind: ctree.ExprOpaque, Site: Site(n), Reason: model.ReasonInternalFailure}
	}
	if n.Unknown {
		return c.Gap(n)
	}
	if r.Expr == nil {
		return c.NotModeled(n, r.No, r.Reason)
	}
	e := r.Expr(c, n)
	if e.Row == 0 {
		e.Row = r.No
	}
	if n.LV && callClass[n.C] && (e.Kind == ctree.ExprCall || e.Kind == ctree.ExprCallValue) {
		// a call returning a reference yields its address; as an expression it is that place
		t := e.Type
		e.Type = ctree.PointerTo(t)
		return &ctree.Expr{Kind: ctree.ExprDeref, Site: e.Site, Row: e.Row, Type: t, X: e}
	}
	return e
}

var callClass = map[string]bool{"CallExpr": true, "CXXMemberCallExpr": true, "CXXOperatorCallExpr": true}

// Value translates n where a value is passed (an argument, a returned value, an initialiser): a glvalue there binds
// a reference, so it is the place's address (Addr); any other expression is its value. A class is a value like any
// other (ctree.TypeRef.Value): passing one by reference passes its address, passing one by value passes its value.
func (c *Ctx) Value(n *Node) *ctree.Expr {
	e := c.Expr(n)
	for n != nil && n.C == "ParenExpr" && len(n.N) == 1 {
		n = n.N[0]
	}
	if n == nil || !n.LV || e == nil {
		return e
	}
	return Addr(e)
}

// Addr is the address of what glvalue e names: a place's address, the pointer a dereference reads through, and for
// a value no place holds (a temporary C++ materialises) the address of a temporary holding it. A function stays
// itself (its address is the function as a value); an expression the unit does not model stays as it is.
func Addr(e *ctree.Expr) *ctree.Expr {
	switch e.Kind {
	case ctree.ExprDeref:
		return e.X
	case ctree.ExprLocal, ctree.ExprGlobal, ctree.ExprField, ctree.ExprIndex:
		return &ctree.Expr{Kind: ctree.ExprAddr, Site: e.Site, Row: e.Row, Type: ctree.PointerTo(e.Type), X: e, Written: e.Written}
	case ctree.ExprAssign:
		if t := e.Target; t.Kind == ctree.ExprLocal || t.Kind == ctree.ExprGlobal {
			// an assignment is its target (++i, a = b): the store, then the variable's address
			return &ctree.Expr{Kind: ctree.ExprSeq, Site: e.Site, Row: e.Row, Type: ctree.PointerTo(e.Type), X: e, Y: Addr(t), Written: e.Written}
		}
		return &ctree.Expr{Kind: ctree.ExprTemp, Site: e.Site, Row: e.Row, Type: ctree.PointerTo(e.Type), X: e, Written: e.Written}
	case ctree.ExprLit, ctree.ExprOperator, ctree.ExprConvert, ctree.ExprCall, ctree.ExprCallValue, ctree.ExprCond, ctree.ExprLogical,
		ctree.ExprConstruct, ctree.ExprRecord, ctree.ExprCollection, ctree.ExprZero, ctree.ExprExt, ctree.ExprSeq:
		// a value bound to a reference (a temporary C++ materialises): the temporary's address
		return &ctree.Expr{Kind: ctree.ExprTemp, Site: e.Site, Row: e.Row, Type: ctree.PointerTo(e.Type), X: e, Written: e.Written}
	case ctree.ExprInvalid, ctree.ExprThis, ctree.ExprOpaque, ctree.ExprFuncRef, ctree.ExprClosure, ctree.ExprAddr, ctree.ExprTemp,
		ctree.ExprAwait, ctree.ExprYield:
	}
	return e
}

// Values translates nodes with Value, in order.
func (c *Ctx) Values(ns []*Node) []*ctree.Expr {
	out := make([]*ctree.Expr, 0, len(ns))
	for _, n := range ns {
		if n != nil {
			out = append(out, c.Value(n))
		}
	}
	return out
}

// Exprs translates nodes as expressions, in order.
func (c *Ctx) Exprs(ns []*Node) []*ctree.Expr {
	out := make([]*ctree.Expr, 0, len(ns))
	for _, n := range ns {
		if n != nil {
			out = append(out, c.Expr(n))
		}
	}
	return out
}

// Stmt translates a node as a statement: through its row's statement rule, as an expression statement when it is
// an expression, else as a not-modelled statement that still evaluates its expression children.
func (c *Ctx) Stmt(n *Node) *ctree.Stmt {
	if n == nil {
		return nil
	}
	switch n.C {
	case classLost:
		return c.lost(n)
	case classUnder: // run as often as what stands before it says, which is not known: never, once or more
		return &ctree.Stmt{Kind: ctree.StmtWhile, Site: Site(n), Row: RowLost, Body: c.Stmt(n.Body),
			X: &ctree.Expr{Kind: ctree.ExprOpaque, Site: Site(n), Row: RowLost, Reason: c.gap, Type: ctree.Basic(model.BasicInt, 32)}}
	}
	if n.Lost != nil && !c.t.isExpr[n.C] {
		// a statement with a part clang did not read: what of it stands, and the part (after a label, which it is under)
		whole := *n
		whole.Lost = nil
		s, part := c.Stmt(&whole), c.lost(n)
		b := &ctree.Stmt{Kind: ctree.StmtBlock, Site: Site(n), Group: true, List: []*ctree.Stmt{part, s}}
		if labels[n.C] {
			b.List = []*ctree.Stmt{s, part}
		}
		return b
	}
	r, ok := c.t.Row(n.C)
	if !ok {
		c.Fail("clang class %s is in no row", n.C)
		return &ctree.Stmt{Kind: ctree.StmtNull}
	}
	switch {
	case r.Stmt != nil:
		s := r.Stmt(c, n)
		if s.Row == 0 {
			s.Row = r.No
		}
		if s.Written == nil {
			s.Written = written(n)
		}
		return s
	case c.t.isExpr[n.C]:
		x := c.Expr(n)
		if x.Kind == ctree.ExprDeref && (x.X.Kind == ctree.ExprCall || x.X.Kind == ctree.ExprCallValue) {
			x = x.X // a call returning a reference, its result discarded: the place it names is never read
		}
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: Site(n), X: x, Written: written(n)}
	}
	return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: Site(n), Row: r.No, Reason: r.Reason, Exprs: c.exprChildren(n), Written: written(n)}
}

// The emitter's own node classes: a run of a body's text that clang did not read (Node.Lost), and a block after a text
// that is no statement, a loop's or a condition's head by a macro nothing defines.
const (
	classLost  = "Lost"
	classUnder = "Under"
)

// labels are the statement classes that are a place to go to, and a variable's declaration, which comes before what is
// said of the variable.
var labels = map[string]bool{"CaseStmt": true, "DefaultStmt": true, "LabelStmt": true, "DeclStmt": true}

// lost is the text of n that clang did not read (Node.Lost), as code that is not known: each function and variable it
// names is an operand of it, so a function it may call is one whose callers are not all known, and a variable it may
// set holds a value not known after it.
func (c *Ctx) lost(n *Node) *ctree.Stmt {
	c.unread = true
	at := Site(n)
	b := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: c.RowNo("CompoundStmt"), Group: true}
	open := &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: RowLost, Reason: c.gap, Open: model.LayerControl | model.LayerValue}
	if n.Calls {
		open.Open |= model.LayerCall
	}
	if n.Through {
		open.Hides = true
	} else if open.Reason == model.ReasonParseRecovery {
		open.Reason = model.ReasonTypeCheckError // its text is known, what it is not
	}
	b.List = append(b.List, open)
	for _, x := range n.Lost {
		e := c.Expr(x)
		if e.Kind == ctree.ExprGlobal { // by its address: the text may set it
			e = Addr(e)
		}
		open.Exprs = append(open.Exprs, e)
		if id, ok := LocalOf(x.Ref); ok && x.Sets {
			t := c.Type(x.T)
			b.List = append(b.List, &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, Row: RowLost, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Row: RowLost, Type: t,
				Target: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: t, Local: id},
				Y:      &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: RowLost, Reason: c.gap, Type: t}}})
		}
	}
	return b
}

// Gap is node n as a value the unit could not read: what clang left in its tree where a declaration it found
// invalid is used (a RecoveryExpr around an access of a member whose type an absent header declares, a sizeof of a
// record with such a member). Its reason is the unit's (a missing dependency when an include of the unit is
// absent, else the source's own error); its expression children are still evaluated. Never clang's stand-in.
func (c *Ctx) Gap(n *Node) *ctree.Expr {
	c.unchecked++
	defer func() { c.unchecked-- }()
	e := c.NotModeled(n, 0, c.gap)
	if n.Lost != nil {
		e.Unread = c.lost(n)
	}
	return e
}

// NotModeled is node n recorded on row (0: its class's row; not modelled, for reason why), its expression children
// still evaluated.
func (c *Ctx) NotModeled(n *Node, row uint16, why model.Reason) *ctree.Expr {
	if row == 0 {
		row = c.RowNo(n.C)
	}
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: Site(n), Row: row, Reason: why, Type: c.Type(n.T), Args: c.exprChildren(n),
		Call: callNodes[n.C]}
}

// callNodes are clang's call classes: a not-modelled one is still a call, of a callee not known.
var callNodes = map[string]bool{"CallExpr": true, "CXXMemberCallExpr": true, "CXXOperatorCallExpr": true, "UserDefinedLiteral": true,
	"CUDAKernelCallExpr": true, "CXXConstructExpr": true, "CXXTemporaryObjectExpr": true, "CXXNewExpr": true, "CXXDeleteExpr": true}

// exprChildren are a node's children that are expressions (positional and named), translated.
func (c *Ctx) exprChildren(n *Node) []*ctree.Expr {
	var out []*ctree.Expr
	for _, k := range append(append([]*Node(nil), n.N...), n.Init, n.Cond, n.Inc, n.Value) {
		if k != nil && c.t.isExpr[k.C] {
			out = append(out, c.Expr(k))
		}
	}
	return out
}

// LocalOf is the local a declaration reference names, if it is one.
func LocalOf(r *Ref) (ctree.LocalID, bool) {
	if r == nil || r.Local == nil {
		return 0, false
	}
	return ctree.LocalID(*r.Local), true
}

// recordType is a record with its bases, fields and members. Code outside the repository can name it (Outside: it
// may derive from it) unless the record has internal linkage (an anonymous namespace's) or its definition is in a
// translation unit's own source file (c.source): another translation unit derives from a class only through its
// definition, which no header gives it.
func (c *Ctx) recordType(d *Decl) *ctree.Type {
	outside := !c.source && (d.Self == nil || !d.Self.Internal)
	t := &ctree.Type{Name: d.TypeName, Site: ctree.Site{Start: d.S, End: d.E}, Nominal: d.Polymorphic, Final: d.Final, Outside: outside,
		NominalMembers: c.nominal}
	if d.ArmsDiffer {
		// the file's arms define the record differently (program.alternatives): which members it has depends on the
		// program built, so the members this declaration lists are not all its members, and members another arm
		// gives it are not listed
		c.opaque = append(c.opaque, ctree.FileOpaque{Site: t.Site, Row: RowArmsDiffer, Reason: model.ReasonBuildModeDependent,
			Open: model.LayerDecl})
	}
	agg := aggregate(d)
	if agg {
		t.Kind = model.TypeDeclStruct // a C struct or union, a C++ one with no class behaviour, is no class
	}
	for _, b := range d.Bases {
		if b.T == nil || b.T.Record == "" {
			// a base naming no class: a type that depends on the template's parameters (tag<N - 1>, Parent), which
			// only an instantiation fixes. The template's own declaration has no such base to state: what the type
			// inherits and which members a call on it reaches through that base are open
			c.opaque = append(c.opaque, ctree.FileOpaque{Site: ctree.Site{Start: b.S, End: b.E}, Row: RowDependentBase,
				Reason: model.ReasonUnsupportedConstruct, Open: model.LayerDecl | model.LayerCall})
			continue
		}
		t.Bases = append(t.Bases, ctree.Base{Name: c.RecordName(b.T.Record), Site: ctree.Site{Start: b.S, End: b.E}})
	}
	for _, f := range d.Fields {
		if f.Name == "" {
			continue // an unnamed bit-field is padding: no member, and nothing can name it
		}
		// an aggregate is reached by declaration, so a field code the index does not resolve may name is marked; a
		// class's fields are open for its shape unless it is nominal, which no such code names (nominalRecords)
		t.Fields = append(t.Fields, &ctree.Field{Name: f.Name, Type: c.declared(f.T, f.Invalid), Site: ctree.Site{Start: f.S, End: f.E},
			Visibility: c.fieldVisibility(d.TypeName, f), Outside: outside && !c.own && c.fieldVisibility(d.TypeName, f) != model.VisibilityPrivate, NamedUnseen: agg && c.unseen.named(f.Name)})
	}
	for _, m := range d.Methods {
		if m.Pure {
			t.Abstract = true // a class declaring a pure virtual member is never instantiated itself ([class.abstract]/2)
		}
		if m.Self.Implicit && c.defined[m.Self.USR] {
			// a member clang declared itself where the source defines one of that identity outside the class: clang
			// lost the class's own declaration recovering from an error in it (an undefined macro, a base an absent
			// header declares: bitcoin's Q_OBJECT without Qt) and declared the implicit one in its place. One member
			// seen twice; the definition the source writes is the member, and the implicit one is no second callable.
			continue
		}
		if m.Body == nil && c.defined[m.Self.USR] {
			if len(c.dups[m.Self.USR]) == 0 {
				continue // defined outside the class: declared with its definition
			}
			// defined outside the class by several files (function): the class keeps its own declaration, which a
			// call from any other file names; which definition runs there depends on the program built
		}
		mc := &Ctx{t: c.t, owner: d, ov: c.ov, defined: c.defined, tests: c.tests, lib: c.lib, ub: c.ub, records: c.records, dups: c.dups, statics: c.statics, self: c.self, unit: c.unit, gap: c.gap}
		t.Methods = append(t.Methods, mc.function(m, d))
		c.partial += mc.partial
		if mc.err != nil {
			c.Fail("%v", mc.err)
		}
	}
	return t
}

// aggregate reports a record that is a plain aggregate (a C struct or union, a C++ record with no base, no virtual
// member and no member function of its own source): its kind is Struct. A record with any of them has a class's
// behaviour (dispatch, construction, inheritance) and stays a Class.
func aggregate(d *Decl) bool {
	if len(d.Bases) > 0 || d.Polymorphic {
		return false
	}
	for _, m := range d.Methods {
		if !m.Self.Implicit {
			return false
		}
	}
	return true
}

// function is a function or a member of owner, with its body when this declaration has one.
func (c *Ctx) function(d, owner *Decl) *ctree.Func {
	name := d.Self.Q
	if len(c.dups[d.Self.USR]) > 0 {
		name = DefinedIn(name, d.File)
	}
	f := &ctree.Func{Name: name, Kind: model.CallableFunction, Result: c.declared(d.Result, d.Invalid), Site: ctree.Site{Start: d.S, End: d.E},
		Exported: !d.Self.Internal, Outside: !d.Self.Internal && !d.Main, Abstract: d.Pure, Role: model.RoleNone, Visibility: c.visibility(d)}
	if o, ok := c.ov.of(d.Self); ok {
		f.Ord, f.Overload, f.Sig = o.ord, o.key, d.Self.Sig+o.again
	}
	if d.Main {
		f.Role = model.RoleMain
	}
	if d.Body != nil && (testMacro(d) || c.tests[d.Self.USR]) {
		f.Role = model.RoleTestEntry
	}
	if owner != nil {
		f.Name, f.Owner, f.Instance, f.Kind = d.Self.Name, owner.TypeName, d.Instance, model.CallableMethod
		if d.Body != nil && len(c.dups[d.Self.USR]) > 0 {
			// a member several files define outside its class (a generated parser beside the source it is generated
			// from, each a program's own): each definition is its own callable, named with its file as a function
			// several files define is. One name for both gave two bodies one callable, and the links of one were
			// read against the other.
			f.Name = DefinedIn(d.Self.Name, d.File)
		}
		f.Virtual = d.Self.Virtual && !owner.Final
		f.Outside = !d.Self.Internal
		if d.Ctor {
			f.Kind = model.CallableConstructor
		}
	}
	c.signature(f, d)
	c.unread = false
	defer func() {
		if c.unread {
			c.partial++
		}
	}()
	switch {
	case d.ArmsDiffer && d.Body != nil:
		// units select different arms of an #if in this body (a header read under different macros): which body runs
		// depends on the program built, so none is translated
		f.Body = opaqueBody(f, RowArmsDiffer, model.ReasonBuildModeDependent)
	case d.Open != 0 && d.Body != nil:
		// clang reported errors in this declaration and recovered around them, or it names a declaration that is
		// invalid: the body is not translated (program.placeErrors gives the reason), the unit's other
		// declarations stand
		c.unread = true
		f.Body = opaqueBody(f, RowInvalidDecl, d.Open)
	case owner != nil && d.Self.Implicit && (d.Body != nil || d.Special != ""):
		// an implicit special member: its body is the language's rule (clang attaches its own once the member is
		// used, which leaves the members' and bases' parts to code generation)
		f.Body = c.special(d, owner, f)
	case d.Body == nil && owner != nil && len(c.dups[d.Self.USR]) > 0:
		// a member several files define outside its class (each definition its own callable, named with its
		// file): the class's own declaration is what a call through the class, a dispatch included, reaches; which
		// definition runs depends on the program built, so its body is not known
		f.Body = opaqueBody(f, RowArmsDiffer, model.ReasonBuildModeDependent)
	case d.Body == nil:
	case owner != nil && d.Ctor:
		f.Body = c.ctorBody(d, owner)
	case owner != nil && d.Dtor:
		f.Body = c.dtorBody(d, owner)
	default:
		f.Body = c.Stmt(d.Body)
	}
	return f
}

// Context rows the adapter itself writes (constructor initialisers are clang declarations, not statements).
const (
	RowMemberInit     uint16 = ContextRows + iota // a constructor's member initialiser: a write of the member of this
	RowBaseInit                                   // a constructor's base initialiser: the base's constructor on this
	RowImplicitMember                             // an implicit special member's body (destructor, constructor, copy), by the language's rule
	RowSkippedArm                                 // a preprocessor arm no translation unit of the unit selected
	RowInvalidDecl                                // a declaration clang found errors in: its body is not translated
	RowStaticInit                                 // a static local or variable of static storage: its initialiser
	RowRefLoopVar                                 // a range-for whose loop variable refers to a scalar element: its writes through it are not modelled
	RowArmsDiffer                                 // a body (not translated) or a record (its members open) whose preprocessor arms the units read select differently
	RowUnread                                     // a header no compiled translation unit read: its declarations are not known
	RowDependentBase                              // a base that names no class (a type depending on a template's parameters)
	RowAbsentInclude                              // an include of a file no include directory of the unit holds: what it declares is not known
	RowAlternative                                // a definition of a name the file defines differently in another arm (program.alternatives)
	RowEnumUnknown                                // an enumerator whose value clang could not read: its value is not known
	RowLost                                       // text of a C function's body that clang did not read, around an error
)

// Closure is the callable of a closure (a lambda's call operator): its parameters and body, no receiver of its own.
func (c *Ctx) Closure(d *Decl) *ctree.Func {
	// the closure is a function of its own: a handler around the lambda is not one of its body's (Handling)
	handlers := c.handlers
	c.handlers = 0
	f := c.function(d, nil)
	c.handlers = handlers
	f.Name, f.Kind, f.Instance, f.Exported, f.Outside, f.Role = "", model.CallableClosure, false, false, false, model.RoleNone
	f.Ord, f.Overload, f.Sig, f.Visibility = 0, "", "", model.VisibilityInvalid // no name code calls it by
	return f
}

// IsRecord reports a class, struct or union type (not a lambda's closure type): a value held in place
// (ctree.TypeRef.Value).
func IsRecord(t *Type) bool { return t != nil && t.Record != "" }

// ByValue reports a reference variable bound to a value rather than an address (RowRefLoopVar), and marks one.
func (c *Ctx) ByValue(id ctree.LocalID, mark bool) bool {
	if mark {
		if c.byValue == nil {
			c.byValue = map[ctree.LocalID]bool{}
		}
		c.byValue[id] = true
	}
	return c.byValue[id]
}
