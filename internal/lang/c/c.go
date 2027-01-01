// Package c is the C language on the kit: a clang dialect (lang/cfamily). It states C's files, driver and flags,
// and the rows of its construct table: what each clang class a C program has means in checked-tree terms.
package c

import (
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	clang "github.com/corbulo-ai/scrinia/internal/lang/cfamily/clangemit"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Dialect is C. A dialect that extends C (C++) embeds it and overrides what differs.
type Dialect struct{}

// Name is C's name.
func (Dialect) Name() string { return "C" }

// Claims reports C sources and headers.
func (Dialect) Claims(p string) bool { return ext(p) == ".c" || ext(p) == ".h" }

// Compiled reports a .c file: a translation unit; a header is read where it is included.
func (Dialect) Compiled(p string) bool { return ext(p) == ".c" }

// Driver is the C driver.
func (Dialect) Driver(tc clang.Toolchain) string { return tc.CC }

// Flags compile GNU C11, the default where no compilation database and no build file states a standard. The GNU
// dialect and not ISO C11: -std=c11 hides the POSIX and GNU declarations of the system headers (sigset_t and
// pthread_rwlock_t are errors under it), and gcc and clang both default to a GNU dialect, so a project that states
// no standard is written against one. C11 and not later: C17 changes no language rule, and the pinned clang reads
// C23 only in part. No spell checking: clang would read a name nothing declares as a near one that something does.
func (Dialect) Flags() []string { return []string{"-x", "c", "-std=gnu11", "-fno-spell-checking"} }

// Standard is the flag for a CMAKE_C_STANDARD value, in the GNU dialect (Flags says why).
func (Dialect) Standard(vars map[string]string) string {
	return map[string]string{"90": "-std=gnu90", "99": "-std=gnu99", "11": "-std=gnu11", "17": "-std=gnu17", "23": "-std=gnu2x"}[vars["CMAKE_C_STANDARD"]]
}

// Code is C's code version (codeversion: the code its units run, codePackages).
func (Dialect) Code() ([32]byte, error) { return codeversion.OfPackages(codePackages...) }

// Library is the package C's library declarations are named under (libc, POSIX, any system header).
func (Dialect) Library() string { return cfamily.LibC }

// UndefinedFails is true: C has no handler, so an undefined operation is an uncaught failure.
func (Dialect) UndefinedFails() bool { return true }

// Table is C's construct table: the clang adapter's base table with C's rows.
func (Dialect) Table() (*cfamily.Table, error) {
	base, err := cfamily.BaseTable()
	if err != nil {
		return nil, err
	}
	return base.With(Rows()...)
}

func ext(p string) string { return path.Ext(p) } // exact: .C and .H are C++ (lang/cpp)

// Rows are C's rows. C++ inherits them (lang/cpp appends its own).
func Rows() []cfamily.Row {
	return []cfamily.Row{
		{Class: "CompoundStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			s := &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n)}
			for _, k := range n.N {
				s.List = append(s.List, c.Stmt(k))
			}
			return s
		}},
		{Class: "DeclStmt", Stmt: DeclStmt},
		{Class: "NullStmt", Stmt: func(_ *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
		}},
		{Class: "IfStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			switch n.Consteval {
			case "plain": // if consteval { compile-time } else { run time }
				return runTimeBranch(c, n, n.Else)
			case "negated": // if !consteval { run time } else { compile-time }
				return runTimeBranch(c, n, n.Then)
			case "":
			default:
				c.Fail("IfStmt: consteval kind %q is neither plain nor negated", n.Consteval)
				return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
			}
			return WithPrelude(c, n, &ctree.Stmt{Kind: ctree.StmtIf, Site: cfamily.Site(n), X: c.Expr(n.Cond), Then: c.Stmt(n.Then), Else: c.Stmt(n.Else)})
		}},
		{Class: "WhileStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt { return loop(c, n, ctree.StmtWhile) }},
		{Class: "DoStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtDoWhile, Site: cfamily.Site(n), X: c.Expr(n.Cond), Body: c.Stmt(n.Body)}
		}},
		{Class: "ForStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt { return loop(c, n, ctree.StmtFor) }},
		{Class: "ReturnStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtReturn, Site: cfamily.Site(n), X: c.Value(n.Value)}
		}},
		{Class: "BreakStmt", Stmt: func(_ *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtBreak, Site: cfamily.Site(n)}
		}},
		{Class: "ContinueStmt", Stmt: func(_ *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtContinue, Site: cfamily.Site(n)}
		}},
		{Class: "SwitchStmt", Stmt: switchStmt},
		{Class: "CaseStmt", Stmt: caseStmt},
		{Class: "DefaultStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtCase, Site: cfamily.Site(n), Body: c.Stmt(n.Body)}
		}},
		{Class: "LabelStmt", Stmt: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtLabel, Site: cfamily.Site(n), Name: n.Label, Body: c.Stmt(n.Body)}
		}},
		{Class: "GotoStmt", Stmt: func(_ *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
			return &ctree.Stmt{Kind: ctree.StmtGoto, Site: cfamily.Site(n), Name: n.Label}
		}},
		{Class: "ParenExpr", Expr: only},
		{Class: "ConstantExpr", Expr: only},
		{Class: "ImplicitCastExpr", Expr: Cast},
		{Class: "CStyleCastExpr", Expr: Cast},
		{Class: "IntegerLiteral", Expr: literal(model.LitInt)},
		{Class: "CharacterLiteral", Expr: literal(model.LitRune)},
		{Class: "FloatingLiteral", Expr: literal(model.LitFloat)},
		{Class: "StringLiteral", Expr: literal(model.LitString)},
		{Class: "DeclRefExpr", Expr: declRef},
		{Class: "CallExpr", Expr: call},
		{Class: "BinaryOperator", Expr: binary},
		{Class: "CompoundAssignOperator", Expr: binary},
		{Class: "UnaryOperator", Expr: unary},
		{Class: "ArraySubscriptExpr", Expr: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprIndex, Site: cfamily.Site(n), Type: c.Type(n.T), X: indexed(c, n.N[0]), Y: c.Expr(n.N[1]),
				Panics: c.MayFail(model.PanicIndexRange)}
		}},
		{Class: "MemberExpr", Expr: member},
		{Class: "ConditionalOperator", Expr: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprCond, Site: cfamily.Site(n), Type: c.Type(n.T), X: c.Expr(n.N[0]), Then: c.Expr(n.N[1]), Else: c.Expr(n.N[2])}
		}},
		{Class: "CompoundLiteralExpr", Expr: only},
		{Class: "ImplicitValueInitExpr", Expr: func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
			return &ctree.Expr{Kind: ctree.ExprZero, Site: cfamily.Site(n), Type: c.Type(n.T)} // a record's: every field zero
		}},
		{Class: "OffsetOfExpr", Expr: sizeOf},
		{Class: "UnaryExprOrTypeTraitExpr", Expr: sizeOf},
		{Class: "RecoveryExpr", Expr: (*cfamily.Ctx).Gap},
		{Class: "InitListExpr", Expr: (*cfamily.Ctx).InitList},
	}
}

// only is a node that stands for its one child (parentheses, a constant the compiler folded).
func only(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) != 1 {
		c.Fail("%s at %d: %d children", n.C, n.S, len(n.N))
		return c.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	return c.Expr(n.N[0])
}

func literal(k model.LitKind) cfamily.ExprRule {
	return func(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
		e := &ctree.Expr{Kind: ctree.ExprLit, Site: cfamily.Site(n), Type: c.Type(n.T), Lit: k, Text: n.V}
		if k == model.LitString { // a string literal (an array of characters clang types char[N]): an immutable string value
			e.Type = ctree.Basic(model.BasicString, 0)
		}
		if k == model.LitInt {
			v, err := strconv.ParseUint(n.V, 10, 64)
			if err != nil {
				c.Fail("integer literal %q at %d: %v", n.V, n.S, err)
			}
			e.Bits = v
		}
		return e
	}
}

// declRef is a local, a parameter, a global or a function (as a value) by the declaration clang resolved.
func declRef(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Ref != nil && n.Ref.Kind == "EnumConstant" {
		if n.V == "" {
			// an enumerator whose value clang could not read (the emitter writes none): not known
			return c.NotModeled(n, cfamily.RowEnumUnknown, model.ReasonTypeCheckError)
		}
		return intLiteral(c, n) // an enumerator: its value
	}
	if n.Ref != nil && n.Ref.Foreign {
		// a constant of the function a local class is declared in, named by a member of the class: its value
		if n.V != "" {
			return intLiteral(c, n)
		}
		return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct) // a constant that is no integer
	}
	if id, ok := cfamily.LocalOf(n.Ref); ok {
		if n.Ref.RefType && !c.ByValue(id, false) { // a reference holds the address of what it refers to
			return &ctree.Expr{Kind: ctree.ExprDeref, Site: cfamily.Site(n), Type: c.Type(n.T),
				X: &ctree.Expr{Kind: ctree.ExprLocal, Site: cfamily.Site(n), Type: ctree.PointerTo(c.Type(n.T)), Local: id}}
		}
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: cfamily.Site(n), Type: c.Type(n.T), Local: id}
	}
	if n.Ref != nil && n.Ref.Kind == "Var" {
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: cfamily.Site(n), Type: c.Type(n.T), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: c.GlobalName(n.Ref), Pkg: c.Library(n.Ref)}}
	}
	if n.Ref != nil && n.Ref.Kind == "Function" && c.Ambiguous(n.Ref) {
		return c.NotModeled(n, 0, model.ReasonBuildModeDependent) // which program's function: not known here
	}
	if n.Ref != nil && (n.Ref.Kind == "Function" || n.Ref.Kind == "CXXMethod") {
		return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: cfamily.Site(n), Type: c.Type(n.T), Sym: c.FuncSym(n.Ref)} // a function as a value
	}
	return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
}

// call is a call of the function clang resolved (its callee is the function's declaration), or a call through a
// function value.
func call(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if len(n.N) == 0 {
		c.Fail("call at %d without a callee", n.S)
		return c.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	if n.Callee != nil && n.Callee.Builtin && n.Callee.Name == "__builtin_expect" && len(n.N) == 3 {
		return c.Expr(n.N[1]) // __builtin_expect(x, v) is x: v is only a branch hint
	}
	given := n.N[1:]
	if f, ok := fortifyForms[n.Callee.Name]; ok && n.Callee.Builtin && len(given) > f.fixed+f.added {
		// a compiler's checked form of the C library's function (fortifyForms): the plain call, and what the compiler
		// added (the flag, the size of the destination) is not translated
		given = slices.Concat(given[:f.fixed], given[f.fixed+f.added:])
	}
	args := c.Values(given)
	if n.Callee != nil && n.Callee.Kind == "CXXMethod" { // a static member function: no receiver
		return &ctree.Expr{Kind: ctree.ExprCall, Site: cfamily.Site(n), Type: c.Type(n.T), Sym: c.FuncSym(n.Callee), Args: args, Static: true}
	}
	if n.Callee != nil && n.Callee.Kind == "Function" && c.Ambiguous(n.Callee) {
		// a function several programs of the repository define, none of them in this file: which one runs depends
		// on the program built
		return &ctree.Expr{Kind: ctree.ExprOpaque, Site: cfamily.Site(n), Row: c.RowNo(n.C), Reason: model.ReasonBuildModeDependent, Type: c.Type(n.T), Args: args, Call: true}
	}
	if n.Callee != nil && c.Undeclared(n.Callee) {
		// no header the unit read declares the callee and no file defines it: the call and its result are not known
		return &ctree.Expr{Kind: ctree.ExprOpaque, Site: cfamily.Site(n), Row: c.RowNo(n.C), Reason: model.ReasonMissingDependency,
			Type: ctree.Unknown(model.ReasonMissingType), Args: args, Call: true}
	}
	if n.Callee != nil && n.Callee.Kind == "Function" {
		sym := c.FuncSym(n.Callee)
		if f, ok := fortifyForms[n.Callee.Name]; ok && n.Callee.Builtin {
			sym.Name = f.plain // a compiler's checked form of the C library's function (fortifyForms)
		}
		return &ctree.Expr{Kind: ctree.ExprCall, Site: cfamily.Site(n), Type: c.Type(n.T), Sym: sym, Args: args}
	}
	return &ctree.Expr{Kind: ctree.ExprCallValue, Site: cfamily.Site(n), Type: c.Type(n.T), X: c.Expr(n.N[0]), Args: args}
}

// fortifyForm is a compiler's checked form of a C library function, __builtin___X_chk for the plain function X: what
// X is named, how many arguments X takes before any the form adds, and how many it adds: the size of the destination,
// which every form puts after X's own, and the flag the printf family puts before that (clang 14's Builtins.def gives
// each form's arguments). Apple's headers with _FORTIFY_SOURCE define strcpy, memcpy, sprintf and the others as these
// (Libc secure/_string.h, secure/_stdio.h; glibc's inline wrappers call the same). The call does what X does, and ends
// the program where the destination is too small: a check of the compiler's, which the graph does not model (clang
// itself writes the plain call where it can prove the destination large enough). The key is the form's name.
type fortifyForm struct {
	plain        string
	fixed, added int
}

var fortifyForms = map[string]fortifyForm{
	"__builtin___strcpy_chk":    {"strcpy", 2, 1},
	"__builtin___strcat_chk":    {"strcat", 2, 1},
	"__builtin___stpcpy_chk":    {"stpcpy", 2, 1},
	"__builtin___strncpy_chk":   {"strncpy", 3, 1},
	"__builtin___strncat_chk":   {"strncat", 3, 1},
	"__builtin___strlcpy_chk":   {"strlcpy", 3, 1},
	"__builtin___strlcat_chk":   {"strlcat", 3, 1},
	"__builtin___memcpy_chk":    {"memcpy", 3, 1},
	"__builtin___memmove_chk":   {"memmove", 3, 1},
	"__builtin___mempcpy_chk":   {"mempcpy", 3, 1},
	"__builtin___memccpy_chk":   {"memccpy", 4, 1},
	"__builtin___memset_chk":    {"memset", 3, 1},
	"__builtin___sprintf_chk":   {"sprintf", 1, 2},
	"__builtin___vsprintf_chk":  {"vsprintf", 1, 2},
	"__builtin___snprintf_chk":  {"snprintf", 2, 2},
	"__builtin___vsnprintf_chk": {"vsnprintf", 2, 2},
}

var operators = map[string]model.OperatorKind{"+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul,
	"/": model.OperatorQuo, "%": model.OperatorRem, "&": model.OperatorAnd, "|": model.OperatorOr, "^": model.OperatorXor,
	"<<": model.OperatorShl, ">>": model.OperatorShr, "==": model.OperatorEq, "!=": model.OperatorNe, "<": model.OperatorLt,
	"<=": model.OperatorLe, ">": model.OperatorGt, ">=": model.OperatorGe}

// binary is an operator, a short-circuit && or ||, or an assignment (compound: the operator before the store).
func binary(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	at := cfamily.Site(n)
	switch {
	case n.Op == "=":
		return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: c.Type(n.T), Target: c.Expr(n.N[0]), Y: c.Expr(n.N[1])}
	case n.Op == ",":
		return &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: c.Type(n.T), X: c.Expr(n.N[0]), Y: c.Expr(n.N[1])}
	case n.Op == "&&" || n.Op == "||":
		return &ctree.Expr{Kind: ctree.ExprLogical, Site: at, Type: c.Type(n.T), And: n.Op == "&&", X: c.Expr(n.N[0]), Y: c.Expr(n.N[1])}
	case strings.HasSuffix(n.Op, "=") && operators[strings.TrimSuffix(n.Op, "=")] != model.OperatorInvalid && n.C == "CompoundAssignOperator":
		op := operators[strings.TrimSuffix(n.Op, "=")]
		return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: c.Type(n.T), Op: op, Target: c.Expr(n.N[0]), Y: c.Expr(n.N[1]),
			Panics: divides(c, op, n)}
	}
	if op, ok := operators[n.Op]; ok {
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: c.Type(n.T), Op: op, X: c.Expr(n.N[0]), Y: c.Expr(n.N[1]),
			Panics: divides(c, op, n)}
	}
	return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
}

// unary is an operator, a dereference, the address of a local, or an increment or decrement (a compound
// assignment by one; postfix yields the value before it).
func unary(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	at := cfamily.Site(n)
	x := n.N[0]
	switch n.Op {
	case "-":
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: c.Type(n.T), Op: model.OperatorNeg, X: c.Expr(x)}
	case "+":
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: c.Type(n.T), Op: model.OperatorPlus, X: c.Expr(x)}
	case "!":
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: c.Type(n.T), Op: model.OperatorNot, X: c.Expr(x)}
	case "~":
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: c.Type(n.T), Op: model.OperatorBitNot, X: c.Expr(x)}
	case "*":
		return &ctree.Expr{Kind: ctree.ExprDeref, Site: at, Type: c.Type(n.T), X: c.Expr(x), Panics: c.MayFail(model.PanicNilDeref)}
	case "&":
		switch p := c.Expr(x); p.Kind {
		case ctree.ExprDeref:
			return p.X
		case ctree.ExprFuncRef: // &f: the function's address is the function as a value
			return p
		case ctree.ExprLocal, ctree.ExprGlobal, ctree.ExprField, ctree.ExprIndex:
			if p.Kind == ctree.ExprLocal && buffer(x.T) { // where a buffer is is where its first element is (storage)
				p.Type = ctree.PointerTo(c.Type(x.T.Elem))
				return p
			}
			return &ctree.Expr{Kind: ctree.ExprAddr, Site: at, Type: c.Type(n.T), X: p}
		case ctree.ExprOpaque: // the address of what is not known
			return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: p.Row, Reason: p.Reason, Type: c.Type(n.T), Args: []*ctree.Expr{p}}
		case ctree.ExprRecord, ctree.ExprCollection:
			// a compound literal is an object of its own (C11 6.5.2.5): the address of the one it makes
			return &ctree.Expr{Kind: ctree.ExprTemp, Site: at, Type: c.Type(n.T), X: p}
		}
	case "++", "--":
		op := model.OperatorAdd
		if n.Op == "--" {
			op = model.OperatorSub
		}
		post := n.Post // the token order cannot say: inside a macro every token has the expansion's offset
		one := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: c.Type(n.T), Lit: model.LitInt, Text: "1", Bits: 1}
		return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: c.Type(n.T), Op: op, Post: post, Target: c.Expr(x), Y: one}
	}
	return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
}

// member is a field of a record value (.) or of the record a pointer points to (->).
func member(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Ref == nil || n.Ref.Kind != "Field" {
		return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
	}
	name := n.Ref.Name
	if n.Ref.Storage != "" {
		name = n.Ref.Storage // every member of a union is the one storage: a write through any is read through all
	}
	e := &ctree.Expr{Kind: ctree.ExprField, Site: cfamily.Site(n), Type: c.Type(n.T), X: c.Expr(n.N[0]),
		Sym: ctree.Sym{Kind: ctree.SymField, Name: name, Owner: c.RecordName(n.Ref.Owner), Pkg: c.Library(n.Ref)}}
	if n.Arrow {
		e.Panics = c.MayFail(model.PanicNilDeref) // p->f reads through p
	}
	if n.Ref.RefType {
		// a reference member holds the address of what it refers to: its use is that place
		e.Type = ctree.PointerTo(e.Type)
		return &ctree.Expr{Kind: ctree.ExprDeref, Site: e.Site, Type: c.Type(n.T), X: e}
	}
	return e
}

// divides is the mark of an integer division or remainder: its divisor may be zero.
func divides(c *cfamily.Ctx, op model.OperatorKind, n *cfamily.Node) model.MayPanic {
	if (op != model.OperatorQuo && op != model.OperatorRem) || n.T == nil || n.T.Builtin == "" {
		return 0
	}
	if k := c.Type(n.T).Basic; k == model.BasicInt || k == model.BasicUint {
		return c.MayFail(model.PanicDivideByZero)
	}
	return 0
}

// intLiteral is the integer value clang computed for n (an enumerator, a size), as a literal of n's type.
// sizeOf is a sizeof, alignof or offsetof: the value clang computed. One of a record clang found invalid has none
// (the unit's gap); one clang does not fix (a variable-length array's, a template's) is not modelled.
func sizeOf(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	switch {
	case n.Invalid:
		return c.Gap(n)
	case n.V == "":
		return c.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
	}
	return intLiteral(c, n)
}

func intLiteral(c *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprLit, Site: cfamily.Site(n), Type: c.Type(n.T), Lit: model.LitInt, Text: n.V}
	// clang writes the value in the signedness of its type: a signed 64-bit number, or an unsigned one above that
	// range (an enumerator of an unsigned long long type, ~0ULL)
	if v, err := strconv.ParseInt(n.V, 10, 64); err == nil {
		e.Bits = uint64(v)
		return e
	}
	v, err := strconv.ParseUint(n.V, 10, 64)
	if err != nil {
		c.Fail("integer value %q at %d: %v", n.V, n.S, err)
	}
	e.Bits = v
	return e
}
