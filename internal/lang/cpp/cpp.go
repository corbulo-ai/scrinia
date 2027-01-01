// Package cpp is C++ on the kit. Its dialect embeds C's (lang/c): C++ inherits every C row and everything C states
// (entries, the clang adapter), and overrides only its identity, files, driver and flags, and adds the rows of the
// clang classes C++ has and C does not. One construct has no kit node (delete: a destructor call, then the storage
// released) and is lowered here through the kit's lowering interface (ctree.Ext).
package cpp

import (
	"path"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/c"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	clang "github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Dialect is C++: C's dialect with C++'s identity, files and rows.
type Dialect struct{ c.Dialect }

// Name is C++'s name.
func (Dialect) Name() string { return "C++" }

// units are C++'s translation units; headers the files read only where included: headers proper, and the
// fragments a source or header includes (inline and template definitions, X-macro tables). Extensions match
// exactly, as compilers read them: .C and .H are C++ (.c and .h are C's).
var (
	units   = map[string]bool{".cc": true, ".cpp": true, ".cxx": true, ".c++": true, ".C": true}
	headers = map[string]bool{".hpp": true, ".hh": true, ".hxx": true, ".h++": true, ".H": true, ".inl": true, ".ipp": true,
		".tcc": true, ".tpp": true, ".txx": true, ".def": true, ".inc": true}
)

// Claims reports C++ sources and headers (a .h header is C's).
func (Dialect) Claims(p string) bool { return units[path.Ext(p)] || headers[path.Ext(p)] }

// Compiled reports a source file: a translation unit; a header is read where it is included.
func (Dialect) Compiled(p string) bool { return units[path.Ext(p)] }

// Driver is the C++ driver.
func (Dialect) Driver(tc clang.Toolchain) string { return tc.CXX }

// Flags compile GNU C++17, the default where no compilation database and no build file states a standard. The GNU
// dialect for C's reason (c.Dialect.Flags): the ISO mode hides declarations of the system headers a project
// compiled with a compiler's default sees. C++17 is gcc's default standard; a later one is read from the build
// files (Standard).
func (Dialect) Flags() []string { return []string{"-x", "c++", "-std=gnu++17"} }

// Standard is the flag for a CMAKE_CXX_STANDARD value, in the GNU dialect; 23 is the pinned clang's c++2b.
func (Dialect) Standard(vars map[string]string) string {
	return map[string]string{"98": "-std=gnu++98", "11": "-std=gnu++11", "14": "-std=gnu++14", "17": "-std=gnu++17", "20": "-std=gnu++20",
		"23": "-std=gnu++2b"}[vars["CMAKE_CXX_STANDARD"]]
}

// Code is C++'s code version (codeversion: the code its units run, codePackages).
func (Dialect) Code() ([32]byte, error) { return codeversion.OfPackages(codePackages...) }

// LibCXX is the package the C++ library's declarations are named under (the standard library and any other
// library a system header declares, by qualified name); one with C linkage is C's (cfamily.LibC).
const LibCXX = "c++"

// Library is LibCXX.
func (Dialect) Library() string { return LibCXX }

// UndefinedFails is true, as for C: an undefined operation may fail. A handler cannot catch one, so inside a try
// block no mark is written (cfamily.Ctx.MayFail; lang-kit.md §4).
func (Dialect) UndefinedFails() bool { return true }

// Table is C's table with C++'s rows.
func (d Dialect) Table() (*cfamily.Table, error) {
	t, err := d.Dialect.Table()
	if err != nil {
		return nil, err
	}
	return t.With(Rows()...)
}

// Rows are the rows C++ adds to C's.
func Rows() []cfamily.Row {
	return []cfamily.Row{
		{Class: "CXXMemberCallExpr", Expr: memberCall},
		{Class: "CXXOperatorCallExpr", Expr: operatorCall},
		{Class: "CXXConstructExpr", Expr: construct},
		{Class: "CXXTemporaryObjectExpr", Expr: construct},
		{Class: "CXXNewExpr", Expr: newExpr},
		{Class: "CXXDeleteExpr", Expr: deleteExpr},
		{Class: "CXXThisExpr", Expr: func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprThis, Site: cfamily.Site(n), Type: x.Type(n.T)}
		}},
		{Class: "CXXBoolLiteralExpr", Expr: func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			b := uint64(0)
			if n.V == "true" {
				b = 1
			}
			return &ctree.Expr{Kind: ctree.ExprLit, Site: cfamily.Site(n), Type: x.Type(n.T), Lit: model.LitBool, Text: n.V, Bits: b}
		}},
		{Class: "CXXNullPtrLiteralExpr", Expr: func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprLit, Site: cfamily.Site(n), Type: x.Type(n.T), Lit: model.LitNil, Text: "nullptr"}
		}},
		{Class: "ExprWithCleanups", Expr: only, Stmt: func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			if len(n.N) != 1 {
				x.Fail("%s at %d: %d children", n.C, n.S, len(n.N))
				return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
			}
			return x.Stmt(n.N[0]) // a full expression statement: its expression's own statement form (a throw)
		}},
		{Class: "MaterializeTemporaryExpr", Expr: temporary(only)},
		{Class: "CXXBindTemporaryExpr", Expr: only},
		{Class: "CXXStaticCastExpr", Expr: c.Cast},
		{Class: "CXXFunctionalCastExpr", Expr: temporary(c.Cast)},
		{Class: "CXXConstCastExpr", Expr: c.Cast},
		{Class: "DeclStmt", Stmt: declStmt},
		{Class: "CXXTryStmt", Stmt: tryStmt},
		{Class: "CXXCatchStmt", Stmt: func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			x.Fail("a catch handler outside its try at %d", n.S)
			return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
		}},
		{Class: "CXXThrowExpr", Stmt: throwStmt, Expr: throwExpr},
		{Class: "LambdaExpr", Expr: lambda},
		{Class: "CXXDefaultArgExpr", Expr: valueOf},
		{Class: "CXXDefaultInitExpr", Expr: valueOf},
		{Class: "CXXStdInitializerListExpr", Expr: only},
		{Class: "CXXForRangeStmt", Stmt: forRange},
	}
}

func only(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) != 1 {
		x.Fail("%s at %d: %d children", n.C, n.S, len(n.N))
		return x.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	return x.Expr(n.N[0])
}

// memberCall is a call of the member clang resolved, on the object its member expression names (through a pointer
// for ->). Whether it dispatches is the member's declaration's (virtual, its class final): link decides.
func memberCall(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) == 0 || n.N[0].C != "MemberExpr" || n.N[0].Ref == nil || len(n.N[0].N) != 1 {
		return x.NotModeled(n, 0, model.ReasonUnsupportedConstruct) // a call through a pointer to member
	}
	m := n.N[0]
	if len(n.N) == 1 && m.Ref.File == "" && stdString(m.Ref.Owner) && (m.Ref.Name == "c_str" || m.Ref.Name == "data") {
		// the standard string's characters ([string.accessors]: c_str() and data() point at its text): a conversion
		// keeping the text, as a std::string's query passed on as query.c_str() is read as its text. The string is the
		// object the member names: through the pointer for ->.
		s := x.Expr(m.N[0])
		if m.Arrow && s.Type != nil {
			s = &ctree.Expr{Kind: ctree.ExprDeref, Site: s.Site, Type: s.Type.Elem, X: s}
		} else if m.Arrow {
			return x.NotModeled(n, 0, model.ReasonInternalFailure) // a pointer clang gave no type
		}
		return &ctree.Expr{Kind: ctree.ExprConvert, Site: cfamily.Site(n), Type: x.Type(n.T), X: s, Convert: model.ConvertValue}
	}
	return &ctree.Expr{Kind: ctree.ExprCall, Site: cfamily.Site(n), Type: x.Type(n.T), Recv: receiver(x, m.N[0], m.Arrow),
		Sym: x.FuncSym(m.Ref), Args: x.Values(n.N[1:]), Static: m.Qualified || completeObject(m)}
}

// receiver is what a member runs on: the pointer it is called through (->), else the address of the object
// (this points to it; a temporary's address for an object no place holds).
func receiver(x *cfamily.Ctx, n *cfamily.Node, arrow bool) *ctree.Expr {
	if arrow {
		return x.Expr(n)
	}
	return cfamily.Addr(x.Expr(n))
}

// operatorCall is an overloaded operator: a member operator's receiver is its first operand.
func operatorCall(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Callee == nil || len(n.N) < 2 {
		return x.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
	}
	if n.Callee.Lambda { // a lambda called: a call of the closure value
		return &ctree.Expr{Kind: ctree.ExprCallValue, Site: cfamily.Site(n), Type: x.Type(n.T), X: x.Expr(n.N[1]), Args: x.Values(n.N[2:])}
	}
	if n.Callee.Owner != "" {
		return &ctree.Expr{Kind: ctree.ExprCall, Site: cfamily.Site(n), Type: x.Type(n.T), Recv: receiver(x, n.N[1], false),
			Sym: x.FuncSym(n.Callee), Args: x.Values(n.N[2:])}
	}
	return &ctree.Expr{Kind: ctree.ExprCall, Site: cfamily.Site(n), Type: x.Type(n.T),
		Sym: x.FuncSym(n.Callee), Args: x.Values(n.N[1:])}
}

// construct is an object built by the constructor clang chose: one the repository declares, or a library one (a
// library class's constructor is a library call, so its arguments reach a call its rule or gap states, never
// nothing); an implicit constructor is not named.
func construct(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprConstruct, Site: cfamily.Site(n), Type: x.Type(n.T), Args: x.Values(n.N)}
	if n.Callee != nil && (n.Callee.File != "" || !n.Callee.Implicit) {
		e.Sym = x.FuncSym(n.Callee)
		return e
	}
	if len(e.Args) == 1 && e.Args[0].Type != nil && e.Args[0].Type.Kind == ctree.TypePointer && e.Type != nil &&
		e.Type.Kind == ctree.TypeNamed && e.Args[0].Type.NamedOf() == e.Type.Named {
		// an implicit copy or move of a library class (its one argument refers to an object of the class): the
		// object's value, copied whole as the language copies it
		if a := e.Args[0]; a.Kind == ctree.ExprAddr {
			return a.X
		}
		return &ctree.Expr{Kind: ctree.ExprDeref, Site: e.Site, Type: e.Type, X: e.Args[0]}
	}
	return e
}

// temporary is handler h of a node that makes a temporary (a MaterializeTemporaryExpr binding one to a reference
// parameter, a functional cast std::string("…")), except where the temporary is the standard library's string made
// from characters alone: it holds their text ([string.cons]: basic_string(const charT*), basic_string_view(const
// charT*)), a conversion that keeps it, so a literal passed where a std::string is taken (pqxx's exec("…")) is read
// as that text. Only a temporary: a named string (std::string s("a")) is an object its members write
// (catalog/cxxstd's basic_string rules).
func temporary(h func(*cfamily.Ctx, *cfamily.Node) *ctree.Expr) func(*cfamily.Ctx, *cfamily.Node) *ctree.Expr {
	return func(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
		k := n
		for len(k.N) == 1 && k.N[0] != nil && (k == n || k.C == "ImplicitCastExpr" || k.C == "CXXBindTemporaryExpr") {
			k = k.N[0]
		}
		if k.C == "CXXConstructExpr" || k.C == "CXXTemporaryObjectExpr" {
			if from, ok := textConstruct(k); ok {
				return &ctree.Expr{Kind: ctree.ExprConvert, Site: cfamily.Site(n), Type: x.Type(n.T), X: x.Expr(from), Convert: model.ConvertValue}
			}
		}
		return h(x, n)
	}
}

// textConstruct is the character operand of a construction of the standard library's string or string view from a
// character pointer or array alone (the allocator, when clang writes it, a default argument).
func textConstruct(n *cfamily.Node) (*cfamily.Node, bool) {
	if n.T == nil || !n.T.System || !stdString(n.T.Record) || len(n.N) == 0 || n.N[0] == nil {
		return nil, false
	}
	for _, k := range n.N[1:] {
		if k == nil || k.C != "CXXDefaultArgExpr" {
			return nil, false
		}
	}
	t := n.N[0].T
	if t == nil || (t.Class != "Pointer" && t.Class != "ConstantArray") || t.Elem == nil || t.Elem.Builtin != "char" {
		return nil, false
	}
	return n.N[0], true
}

// stdString reports a record of the standard library's string or string view, its template arguments and inline
// namespaces aside (libstdc++'s std::__cxx11::basic_string<char>).
func stdString(record string) bool {
	name, _, _ := strings.Cut(record, "<")
	if !strings.HasPrefix(name, "std::") {
		return false
	}
	last := name[strings.LastIndex(name, "::")+2:]
	return last == "basic_string" || last == "basic_string_view"
}

// newExpr is a heap object: its construction, allocated.
func newExpr(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Array {
		return newArray(x, n)
	}
	for _, k := range n.N {
		if k != nil && (k.C == "CXXConstructExpr" || k.C == "CXXTemporaryObjectExpr") {
			e := construct(x, k)
			e.Site, e.Type, e.Heap = cfamily.Site(n), x.Type(n.T), true
			return e
		}
	}
	return &ctree.Expr{Kind: ctree.ExprConstruct, Site: cfamily.Site(n), Type: x.Type(n.T), Heap: true, Args: x.Exprs(n.N)}
}

// newArray is new T[n]: a collection made in its length. A length that is no constant may be negative or too large, which throws
// std::bad_array_new_length ([expr.new]/8), unless the allocator throws nothing. Its elements are the listed ones, or one of class T that
// stands for all, as the constructor makes it.
func newArray(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprCollection, Site: cfamily.Site(n), Type: x.Type(n.T), Heap: true}
	rest := n.N
	if len(rest) > 0 {
		if rest[0] != nil {
			if e.Length = x.Value(rest[0]); !n.Fixed && !n.Nullable {
				e.Panics = model.PanicMakeSize
			}
		}
		rest = rest[1:]
	}
	if n.Filled && len(rest) > 0 {
		switch k := rest[0]; {
		case k == nil:
		case k.C == "InitListExpr":
			e.Args = x.Values(k.N)
		case k.C == "CXXConstructExpr" || k.C == "CXXTemporaryObjectExpr":
			made := construct(x, k)
			if made.Type = nil; e.Type != nil {
				made.Type = e.Type.Elem
			}
			e.Args = []*ctree.Expr{made}
		}
		rest = rest[1:]
	}
	for _, g := range slices.Backward(x.Exprs(rest)) { // what the allocator is given is computed too
		e = &ctree.Expr{Kind: ctree.ExprSeq, Site: e.Site, Type: e.Type, X: g, Y: e}
	}
	return e
}

// deleteExpr is C++'s own construct: the destructor of the pointed-to object runs (dispatching when it is virtual),
// then its storage is released. The kit has no node for it; deleteOp lowers it through the kit.
func deleteExpr(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) != 1 {
		x.Fail("delete at %d: %d operands", n.S, len(n.N))
		return x.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	e := &ctree.Expr{Kind: ctree.ExprExt, Site: cfamily.Site(n), Type: x.Type(n.T), X: x.Expr(n.N[0])}
	op := deleteOp{}
	if n.Dtor != nil && n.Dtor.File != "" {
		ds := x.FuncSym(n.Dtor)
		op.dtor = &ds
	}
	e.Ext = op
	return e
}

type deleteOp struct{ dtor *ctree.Sym }

// Lower calls the destructor on the pointer (no call when the destructor is no repository declaration: a trivial
// or library one) and yields no value.
func (d deleteOp) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	p := l.Expr(e.X)
	if d.dtor != nil {
		l.CallMethod(e, *d.dtor, p)
	}
	return model.NoOp
}

// declStmt is C's, plus the destructor a class-typed local runs when its scope ends (the kit's cleanup): a
// destructor the repository declares is called on the local; one it does not (a library or implicit destructor)
// is the library's (K10).
func declStmt(cx *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	s := c.DeclStmt(cx, n)
	if len(s.List) != len(n.Vars) {
		cx.Fail("declaration at %d: %d statements for %d variables", n.S, len(s.List), len(n.Vars))
		return s
	}
	for i, st := range s.List {
		if st.Kind != ctree.StmtLocal {
			continue
		}
		lc, v := st.Local, n.Vars[i]
		self := &ctree.Expr{Kind: ctree.ExprLocal, Site: lc.Site, Type: lc.Type, Local: lc.ID}
		if v.Dtor != nil && v.Dtor.File != "" && !v.Static {
			at := ctree.Site{Start: v.E, End: v.E}
			lc.Cleanup = &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: ctree.Void(), Static: true, // the local's own type: never an override
				Recv: cfamily.Addr(self), Sym: cx.FuncSym(v.Dtor)}
		}
	}
	return s
}

// completeObject reports a member called with . on a variable of class type (not a reference): the variable is a
// complete object, so its dynamic type is its declared type and a virtual member is that type's own ([class.virtual]:
// only a call through a pointer or reference dispatches).
func completeObject(m *cfamily.Node) bool {
	if m.Arrow || len(m.N) != 1 {
		return false
	}
	b := m.N[0]
	for b != nil && (b.C == "ImplicitCastExpr" || b.C == "ParenExpr") && len(b.N) == 1 {
		b = b.N[0]
	}
	// the expression's type is never a reference (clang strips it): the variable's declared type says
	return b != nil && b.C == "DeclRefExpr" && b.Ref != nil && b.Ref.Kind == "Var" && !b.Ref.RefType && b.T != nil && b.T.Class == "Record"
}

// valueOf is a node that stands for the expression it names (a default argument, a default member initialiser).
func valueOf(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Value == nil {
		x.Fail("%s at %d without its expression", n.C, n.S)
		return x.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	return x.Expr(n.Value)
}
