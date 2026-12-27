package python

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// builtinExceptions are the exception classes Python's builtins module defines (3.10; 3.11's exception groups and
// 3.13's PythonFinalizationError): a handler naming one that neither the module nor the function binds catches the
// builtin.
var builtinExceptions = map[string]bool{"BaseException": true, "Exception": true, "ArithmeticError": true,
	"AssertionError": true, "AttributeError": true, "BlockingIOError": true, "BrokenPipeError": true, "BufferError": true,
	"ChildProcessError": true, "ConnectionAbortedError": true, "ConnectionError": true, "ConnectionRefusedError": true,
	"ConnectionResetError": true, "EOFError": true, "EnvironmentError": true, "FileExistsError": true,
	"FileNotFoundError": true, "FloatingPointError": true, "GeneratorExit": true, "IOError": true, "ImportError": true,
	"IndentationError": true, "IndexError": true, "InterruptedError": true, "IsADirectoryError": true, "KeyError": true,
	"KeyboardInterrupt": true, "LookupError": true, "MemoryError": true, "ModuleNotFoundError": true, "NameError": true,
	"NotADirectoryError": true, "NotImplementedError": true, "OSError": true, "OverflowError": true,
	"PermissionError": true, "ProcessLookupError": true, "RecursionError": true, "ReferenceError": true,
	"RuntimeError": true, "StopAsyncIteration": true, "StopIteration": true, "SyntaxError": true, "SystemError": true,
	"SystemExit": true, "TabError": true, "TimeoutError": true, "TypeError": true, "UnboundLocalError": true,
	"UnicodeDecodeError": true, "UnicodeEncodeError": true, "UnicodeError": true, "UnicodeTranslateError": true,
	"ValueError": true, "ZeroDivisionError": true, "BaseExceptionGroup": true, "ExceptionGroup": true,
	"PythonFinalizationError": true}

// catchTypes are the classes a handler's type expression names: a tuple names several. A class of the unit is its
// qualified name, a builtin or a library class its library package and name (library.go); an expression the source does not fix
// (a variable, a call) is not established.
func (x *fn) catchTypes(n *Node) []*ctree.TypeRef {
	if n.C == "Tuple" {
		var out []*ctree.TypeRef
		for _, e := range n.List("elts") {
			out = append(out, x.catchTypes(e)...)
		}
		return out
	}
	if n.C == "Name" && !x.isLocal(n.Str("id")) && builtinExceptions[n.Str("id")] && x.u.unbound(x.m, x.local, n.Str("id")) {
		return []*ctree.TypeRef{ctree.PointerTo(ctree.LibraryNamed(builtinsPkg, n.Str("id")))}
	}
	if n.C != "Name" || !x.isLocal(n.Str("id")) {
		switch b := x.u.dotted(x.m, x.local, n); b.kind {
		case kClass:
			return []*ctree.TypeRef{ctree.PointerTo(ctree.Named(b.qn))}
		case kLibrary:
			return []*ctree.TypeRef{ctree.PointerTo(libraryType(b.qn))}
		}
	}
	return []*ctree.TypeRef{unknownType()}
}

// try is try/except/else/finally: each handler catches its types (none: every exception), bound to its name for the
// handler's body; the else part runs when the body raised nothing; the finaliser on every way out.
func (x *fn) try(n *Node) *ctree.Stmt {
	at := site(n)
	s := &ctree.Stmt{Kind: ctree.StmtTry, Site: at, Row: x.row(n), Body: x.block(n.List("body"), at)}
	for _, h := range n.List("handlers") {
		c := &ctree.Catch{Site: site(h)}
		if t := h.Node("type"); t != nil {
			c.Types = x.catchTypes(t)
		}
		name := h.Str("name")
		if name != "" {
			c.Local = &ctree.Local{Name: name, ID: x.id(name), Type: unknownType(), Site: site(h)}
			x.caughtNames[name]++ // at module level the handler's name is read as the caught value in its body
		}
		x.handlers++
		c.Body = x.block(h.List("body"), site(h))
		x.handlers--
		if name != "" {
			x.caughtNames[name]--
		}
		s.Catches = append(s.Catches, c)
	}
	if els := n.List("orelse"); len(els) > 0 {
		s.Else = x.block(els, at)
	}
	if fin := n.List("finalbody"); len(fin) > 0 {
		s.Finally = x.block(fin, site(fin[0]))
	}
	return s
}

// raise raises its exception; with a cause (raise X from Y) X is evaluated, then Y, then X is raised. A bare raise
// inside a handler raises the caught exception again; anywhere else it raises the exception being handled by a
// caller (or a RuntimeError), a value the function does not fix.
func (x *fn) raise(n *Node) *ctree.Stmt {
	at := site(n)
	exc := n.Node("exc")
	if exc == nil {
		if x.handlers > 0 {
			return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, Row: x.row(n)}
		}
		return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, Row: x.row(n),
			X: &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Type: unknownType()}}
	}
	cause := n.Node("cause")
	if cause == nil {
		return &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, Row: x.row(n), X: x.expr(exc)}
	}
	tmp := x.tempLocal("raise", n, x.expr(exc))
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n), List: []*ctree.Stmt{tmp,
		{Kind: ctree.StmtExpr, Site: site(cause), X: x.expr(cause)},
		{Kind: ctree.StmtThrow, Site: at, X: x.useTemp(tmp)}}}
}

// assert is: if not test: raise AssertionError(msg), the message evaluated only when the test fails (python -O
// removes asserts; the index reads the program as written). The failure constructs the builtin AssertionError, a
// call of the builtins module the catalogue names (pybuiltins: an assertion).
func (x *fn) assert(n *Node) *ctree.Stmt {
	at := site(n)
	var msg []*ctree.Expr
	if m := n.Node("msg"); m != nil {
		msg = append(msg, x.expr(m))
	}
	failure := x.libraryCall(n, "AssertionError", msg, nil)
	return &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: x.row(n),
		X:    &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorNot, X: x.test(n.Node("test"))},
		Then: &ctree.Stmt{Kind: ctree.StmtThrow, Site: at, X: failure}}
}

// with is PEP 343's translation, one item at a time (several items nest):
//
//	mgr = EXPR; exit_ok = True; VAR = mgr.__enter__()
//	try:
//	    try: BODY
//	    except BaseException as e:
//	        exit_ok = False
//	        if not mgr.__exit__(type(e), e, tb): raise
//	finally:
//	    if exit_ok: mgr.__exit__(None, None, None)
//
// __enter__ and __exit__ are the manager's class's methods when the source fixes its class (a library class's, as its
// other methods are called: libraryClassOf), else open calls. An async with calls __aenter__ and __aexit__ and awaits
// what each returns.
func (x *fn) with(n *Node) *ctree.Stmt {
	return x.withItems(n, n.List("items"))
}

func (x *fn) withItems(n *Node, items []*Node) *ctree.Stmt {
	if len(items) == 0 {
		return x.block(n.List("body"), site(n))
	}
	it := items[0]
	at := site(n)
	ctx := it.Node("context_expr")
	cls := x.classOf(ctx)
	mgr := x.tempLocal("with", ctx, x.expr(ctx))
	libPkg, libCls := libraryClassOf(x.typeOf(ctx))
	switch {
	case cls != "":
		mgr.Local.Type = ctree.PointerTo(ctree.Named(cls))
	case libPkg != "":
		mgr.Local.Type = ctree.PointerTo(ctree.LibraryNamed(libPkg, libCls))
	}
	flag := x.tempLocal("exit", ctx, x.boolLit(ctx, true))
	enterName, exitName := "__enter__", "__exit__"
	if n.C == "AsyncWith" {
		enterName, exitName = "__aenter__", "__aexit__"
	}
	call := func(name string, args []*ctree.Expr) *ctree.Expr {
		var c *ctree.Expr
		if libPkg != "" {
			// a manager of a library class the source fixes: the class's method, as a call of it is named, its result
			// the one the class declares (a coroutine of it for an async with's)
			t := libraryMethodResult(libPkg, libCls, name)
			if n.C == "AsyncWith" {
				t = ctree.FuncOf(nil, t)
			}
			c = &ctree.Expr{Kind: ctree.ExprCall, Site: site(ctx), Type: t, Recv: x.useTemp(mgr),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg, Owner: libCls, Name: name}, Args: args}
		} else {
			c = x.methodOn(ctx, mgr, cls, name, args)
		}
		if n.C == "AsyncWith" { // async with awaits what the manager's methods return: the coroutine's result
			c = &ctree.Expr{Kind: ctree.ExprAwait, Site: c.Site, Type: awaitedType(c.Type), X: c}
		}
		return c
	}
	enter := call(enterName, nil)
	setUp := &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(ctx), X: enter}
	if v := it.Node("optional_vars"); v != nil {
		if t := x.target(v); t != nil {
			setUp = &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(v), X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site(v), Target: t, Y: enter}}
		} else {
			setUp = &ctree.Stmt{Kind: ctree.StmtOpaque, Site: site(v), Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{enter}}
		}
	}
	exc := &ctree.Local{Name: "with exception", ID: x.id("with exception@" + strconv.Itoa(int(ctx.S))), Type: unknownType(), Site: site(ctx)}
	excVal := &ctree.Expr{Kind: ctree.ExprLocal, Site: site(ctx), Type: unknownType(), Local: exc.ID}
	opaqueArg := func() *ctree.Expr {
		return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(ctx), Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Type: unknownType()}
	}
	handler := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(ctx), List: []*ctree.Stmt{
		x.setTemp(flag, x.boolLit(ctx, false)),
		{Kind: ctree.StmtIf, Site: site(ctx),
			X: &ctree.Expr{Kind: ctree.ExprOperator, Site: site(ctx), Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorNot,
				X: call(exitName, []*ctree.Expr{opaqueArg(), excVal, opaqueArg()})},
			Then: &ctree.Stmt{Kind: ctree.StmtThrow, Site: site(ctx)}},
	}}
	none := func() *ctree.Expr {
		return &ctree.Expr{Kind: ctree.ExprLit, Site: site(ctx), Type: unknownType(), Lit: model.LitNil, Text: "None"}
	}
	closing := &ctree.Stmt{Kind: ctree.StmtIf, Site: site(ctx), X: x.useTemp(flag),
		Then: &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(ctx), X: call(exitName, []*ctree.Expr{none(), none(), none()})}}
	inner := &ctree.Stmt{Kind: ctree.StmtTry, Site: at, Body: x.withItems(n, items[1:]),
		Catches: []*ctree.Catch{{Local: exc, Body: handler, Site: site(ctx)}}}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n), List: []*ctree.Stmt{mgr, flag, setUp,
		{Kind: ctree.StmtTry, Site: at, Body: inner, Finally: closing}}}
}

// enterType is the type of what with ... as binds for manager expression ctx: what its class's __enter__ returns (an
// async with's: what __aenter__'s coroutine gives), by the method's declared result — a repository class's
// annotation (callResult), a library class's declared one (libraryMethodResult); not established otherwise.
func (x *fn) enterType(ctx *Node, async bool) *ctree.TypeRef {
	name := "__enter__"
	if async {
		name = "__aenter__"
	}
	if cls := x.classOf(ctx); cls != "" {
		owner, exact := x.u.method(cls, name)
		if !exact || owner == "" {
			return unknownType()
		}
		t := x.u.returnOf(owner + "." + name)
		if async {
			return awaitedType(t)
		}
		return t
	}
	if pkg, cls := libraryClassOf(x.typeOf(ctx)); pkg != "" {
		return libraryMethodResult(pkg, cls, name)
	}
	return unknownType()
}

// awaitedType is what awaiting a value of type t gives: the result of a coroutine (callResult's function of no
// parameters); not established for any other type.
func awaitedType(t *ctree.TypeRef) *ctree.TypeRef {
	if t != nil && t.Kind == ctree.TypeFunc && len(t.Params) == 0 && t.Result != nil {
		return t.Result
	}
	return unknownType()
}

// methodOn calls method name on the manager held by temp mgr: the method of class cls the lookup reaches, else an
// open call that still evaluates the manager and the arguments.
func (x *fn) methodOn(at *Node, mgr *ctree.Stmt, cls, name string, args []*ctree.Expr) *ctree.Expr {
	if cls != "" {
		if owner, exact := x.u.method(cls, name); exact && owner != "" {
			return &ctree.Expr{Kind: ctree.ExprCall, Site: site(at), Type: x.u.returnOf(owner + "." + name), Recv: x.useTemp(mgr),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Name: name, Owner: owner}, Args: args}
		}
	}
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(at), Row: rowDynamicCall, Reason: model.ReasonOutsideCode, Type: unknownType(),
		Args: append([]*ctree.Expr{x.useTemp(mgr)}, args...), Call: true}
}

// tempLocal declares a local the translation adds (a manager, a flag, a subject), initialised with v; key and the
// node's offset name it.
func (x *fn) tempLocal(key string, n *Node, v *ctree.Expr) *ctree.Stmt {
	name := key + "@" + strconv.Itoa(int(n.S))
	return &ctree.Stmt{Kind: ctree.StmtLocal, Site: site(n), Local: &ctree.Local{Name: key, ID: x.id(name), Type: v.Type, Init: v, Site: site(n)}}
}

func (x *fn) useTemp(t *ctree.Stmt) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprLocal, Site: t.Site, Type: t.Local.Type, Local: t.Local.ID}
}

func (x *fn) setTemp(t *ctree.Stmt, v *ctree.Expr) *ctree.Stmt {
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: t.Site, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: t.Site, Target: x.useTemp(t), Y: v}}
}

func (x *fn) boolLit(n *Node, v bool) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprLit, Site: site(n), Type: ctree.Basic(model.BasicBool, 0), Lit: model.LitBool, Text: "False"}
	if v {
		e.Text, e.Bits = "True", 1
	}
	return e
}

// returnOf is the declared result of a function or method, not established when it declares none.
func (u *unit) returnOf(qn string) *ctree.TypeRef {
	if t, ok := u.returnType(qn); ok {
		return t
	}
	return unknownType()
}
