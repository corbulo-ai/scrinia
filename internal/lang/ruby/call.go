package ruby

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// recv is a call's receiver: its value and what the source fixes of its class: instances of a namespace of the
// program (a singleton class: the class object), or of a library class by name (a singleton class's name: the class
// object; an object constant's own name: that object).
type recv struct {
	e      *ctree.Expr
	c      *ns
	lib    string
	self   bool
	nonNil bool // the value cannot be nil
	only   bool // the value is of no class below c, or none of them has another method of the name that is called
	exact  bool // the value is the namespace c names (a constant): its singleton is c, no subclass's
}

// recvOf is receiver node r (nil: self, the call written with no receiver).
func (x *fn) recvOf(r *Node) recv {
	if r == nil || r.T == "SelfNode" {
		at := ctree.Site{}
		if r != nil {
			at = site(r)
		}
		return recv{e: x.selfExpr(at), c: x.selfType(), self: true, nonNil: true}
	}
	if r.T == "ConstantReadNode" || r.T == "ConstantPathNode" {
		e := x.constValue(r)
		t := x.u.resolve(x.lex, r)
		switch {
		case t.ns != nil:
			return recv{e: e, c: t.ns.meta, nonNil: true, exact: true}
		case t.lib != "":
			if _, ok := x.u.l.core.values[t.lib]; ok {
				return recv{e: e, lib: t.lib, nonNil: true}
			}
			return recv{e: e, lib: metaName(t.lib), nonNil: true}
		}
		rv := x.recvExpr(e)
		rv.nonNil = rv.nonNil || t.c != nil && t.c.typ != nil
		return rv
	}
	return x.recvExpr(x.value(r))
}

// recvExpr is a receiver of value e, its class by e's type. It cannot be nil only where e makes its value (made):
// a local or an instance variable of a class holds nil until it is first assigned, whatever class its assignments
// give it.
func (x *fn) recvExpr(e *ctree.Expr) recv {
	rv := recv{e: e}
	t := e.Type
	lib, name := classOf(t)
	if name == "" {
		return rv
	}
	rv.nonNil = made(e) && (!lib || name != "NilClass")
	if lib {
		rv.lib = name
		return rv
	}
	if c := x.u.nss[name]; c != nil {
		rv.c = c
		// staticType has the class of a local or an instance variable from C.new, or from a query, which alone may give a record of a class below
		rv.only = constructed(e) || (e.Kind == ctree.ExprLocal || e.Kind == ctree.ExprField) && !x.u.isModel(c)
	} else if strings.HasPrefix(name, "#<Class:") {
		if c := x.u.nss[strings.TrimSuffix(strings.TrimPrefix(name, "#<Class:"), ">")]; c != nil {
			rv.c = c.meta
		}
	}
	return rv
}

// selfLookup is method name called with no receiver here.
func (x *fn) selfLookup(name string) found {
	c := x.selfType()
	if x.u.kernelWord(c, name) {
		return found{lib: "Kernel"}
	}
	if c != nil {
		return x.u.lookup(c, name, 0, true)
	}
	return x.u.objectMethod(name, true, false)
}

// kernelWords are the functions of Kernel (private methods of every object) that hardly a class gives another meaning:
// control flow, blocks made values, references by name, processes. In a class of a library's superclass they are
// Kernel's, though that superclass isn't read; a name that is often a class's own (open, select, puts, format) isn't
// here. With each stand the classes of Ruby 3.4's core and standard library that do define it (counted over every class
// they load): in a class below one of these it is that class's.
var kernelWords = map[string][]string{"raise": {"Thread", "Fiber"}, "fail": nil, "loop": nil, "lambda": nil, "proc": nil,
	"method": nil, "instance_variable_get": nil, "instance_variable_set": nil, "block_given?": nil, "catch": nil, "throw": nil,
	"caller": nil, "caller_locations": nil, "at_exit": nil, "sprintf": nil, "require": nil, "require_relative": nil,
	"system": nil, "spawn": nil, "fork": {"#<Class:Thread>"}, "sleep": {"Thread::Mutex"}, "exit": {"Monitor", "Thread", "#<Class:Thread>"},
	"exit!": nil, "abort": {"OptionParser", "PStore"}, "exec": {"Net::HTTPGenericRequest"}}

// kernelWord reports that name called with no receiver on an instance of c (nil: of no class the source fixes) is
// Kernel's (kernelWords).
func (u *unit) kernelWord(c *ns, name string) bool {
	own, ok := kernelWords[name]
	if !ok || u.defines(c, name) {
		return false
	}
	if c != nil {
		for _, a := range u.ancestors(c) {
			if a.ns == nil && slices.Contains(own, a.lib) {
				return false
			}
		}
	}
	return true
}

// defines reports that the program defines method name where a receiverless call on an instance of c (nil: of no class
// the source fixes) may find it.
func (u *unit) defines(c *ns, name string) bool {
	if len(u.top[name]) > 0 {
		return true
	}
	if c == nil {
		return false
	}
	for _, a := range u.ancestors(c) {
		if a.ns != nil && (a.ns.loose[name] || len(a.ns.methods[name]) > 0) {
			return true
		}
	}
	b := u.definedBelow(c)
	return b != nil && b.names[name]
}

// declarations are the calls of a class body that declare (decls.go): their methods, ancestors and visibility are
// the program's declarations; the call itself is not translated again.
var declarations = map[string]bool{"attr_reader": true, "attr_writer": true, "attr_accessor": true, "attr": true, "include": true,
	"extend": true, "prepend": true, "private": true, "public": true, "protected": true, "module_function": true,
	"private_class_method": true, "public_class_method": true, "alias_method": true}

// call is a method call.
func (x *fn) call(n *Node) *ctree.Expr {
	if e := x.webCallAt(n); e != nil {
		return e
	}
	if e := x.jobCall(n); e != nil {
		return e
	}
	if e := x.recordCall(n); e != nil {
		return e
	}
	at := site(n)
	name := n.Str("name")
	r := n.N("receiver")
	args := callArgs(n)
	self := r == nil || r.T == "SelfNode"
	if self && (x.self == selfClass || x.sclass) && declarations[name] && n.N("block") == nil {
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Row: rowAttr, Type: libType("NilClass"), Lit: model.LitNil, Text: "nil"}
	}
	if self && (x.self == selfClass || x.sclass) && name == "define_method" && len(args) >= 1 && literalName(args[0]) != "" {
		if b := n.N("block"); b != nil && b.T == "BlockNode" {
			return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Row: rowDefineMethod, Type: libType("Symbol"), Lit: model.LitString, Text: literalName(args[0])}
		}
	}
	if r == nil {
		switch name {
		case "lambda", "proc":
			if b := n.N("block"); b != nil && b.T == "BlockNode" && len(args) == 0 && x.selfLookup(name).lib == "Kernel" {
				e, _ := x.closureOf(b, name == "lambda")
				return e
			}
		case "method":
			if len(args) == 1 && literalName(args[0]) != "" && x.selfLookup(name).lib == "Kernel" {
				return x.methodValue(at, literalName(args[0]))
			}
		}
	}
	if self {
		switch name {
		case "send", "__send__", "public_send":
			if x.selfLookup(name).lib != "" && len(args) >= 1 {
				if lit := literalName(args[0]); lit != "" {
					return x.sendCall(n, x.recvOf(r), r == nil && name != "public_send", lit, args[1:])
				}
				return x.dynamic(n, x.recvOf(r))
			}
		case "instance_variable_get", "instance_variable_set":
			if x.selfLookup(name).lib == "Kernel" && len(args) >= 1 && strings.HasPrefix(literalName(args[0]), "@") {
				if f := x.field(at, literalName(args[0])); f != nil {
					if name == "instance_variable_get" && len(args) == 1 {
						return f
					}
					if name == "instance_variable_set" && len(args) == 2 {
						return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown(), Target: f, Y: x.value(args[1])}
					}
				}
			}
		}
	}
	rv := x.recvOf(r)
	if of := x.runsText(rv, r, name, args, n.N("block") != nil); of != "" {
		pos, kws := x.arguments(args)
		return x.libCall(at, rv.e, of, name, append([]*ctree.Expr{nilLit(at)}, pos...), kws, unknown())
	}
	if !self && rv.c == nil && rv.lib == "" {
		if rv.c = x.recordReceiver(r, name); rv.c != nil {
			// the value has no type of its own, so the class is stated here: without it a method of a module would be any class's that has the module
			rv.only = !x.u.overriddenBelow(rv.c, name) && !x.u.remade(rv.c, name)
			if !rv.only && rv.c.of == nil && rv.e.Kind == ctree.ExprCall {
				rv.e.Type = ctree.PointerTo(ctree.Named(rv.c.qn))
			}
		}
	}
	// send on a receiver of a class of the program that defines no send of its own, of a library class, or of no class
	// the source fixes: the call of the method it names
	if !self && (name == "send" || name == "__send__" || name == "public_send") && len(args) >= 1 && (rv.c == nil || x.u.lookup(rv.c, name, 0, false).lib != "") {
		if lit := literalName(args[0]); lit != "" {
			return x.sendCall(n, rv, false, lit, args[1:])
		}
		return x.dynamic(n, rv)
	}
	if n.Has("safe_navigation") {
		t, tv := x.temp(at, rv.e)
		rv.e, rv.nonNil = tv(), true
		inner := x.plainCall(n, rv, self && r == nil, name, args)
		nonNil := &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: libType("TrueClass"), Op: model.OperatorNe, X: tv(), Y: nilLit(at)}
		return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: t,
			X: &ctree.Expr{Kind: ctree.ExprCond, Site: at, Type: unknown(), X: nonNil, Then: inner, Else: nilLit(at)}}
	}
	return x.plainCall(n, rv, self && r == nil, name, args)
}

// textRunners are the methods that run a text they are given as Ruby, each by the class that has it.
var textRunners = map[string]string{"eval": "Kernel", "instance_eval": "BasicObject", "class_eval": "Module", "module_eval": "Module"}

// runsText is the library class whose method the call of name on rv (receiver node r) is, where it makes code of a text: a runner given one
// and no block, and constantize, which Active Support gives to String alone, on a value of no known class. "" for any other call, and where the
// program defines a method of that name that may be meant.
func (x *fn) runsText(rv recv, r *Node, name string, args []*Node, block bool) string {
	of := textRunners[name]
	switch {
	case of != "" && len(args) > 0 && !block:
		if r != nil && r.T != "SelfNode" && name == "eval" { // another class's eval, but for that of a binding
			if r.T != "CallNode" || r.Str("name") != "binding" || r.N("receiver") != nil {
				return ""
			}
			of = "Binding"
		}
	case (name == "constantize" || name == "safe_constantize") && r != nil && len(args) == 0 && rv.c == nil && rv.lib == "":
		of = "String"
	default:
		return ""
	}
	if rv.c != nil && x.u.lookup(rv.c, name, 0, r == nil).m != nil || x.u.objectMethod(name, true, false).m != nil {
		return ""
	}
	return of
}

// plainCall is call n of method name on rv with argument nodes args and n's block.
func (x *fn) plainCall(n *Node, rv recv, receiverless bool, name string, args []*Node) *ctree.Expr {
	at := site(n)
	if of := fileResults[rv.lib][name]; of != "" && opens[name] {
		x.yields = libType(of)
	}
	blk, bfn := x.blockArg(n.N("block"))
	x.yields = nil
	if blk == nil {
		blk = nilLit(at)
	}
	if bfn != nil && receiverless && rspecExamples[name] && strings.HasSuffix(x.f.path, "_spec.rb") {
		bfn.fnc.Role = model.RoleTestEntry
	}
	pos, kws := x.arguments(args)
	switch {
	case name == "call" && !rv.self && rv.c == nil && (rv.lib == "" || rv.lib == "Proc" || rv.lib == "Method") && rv.e.Kind == ctree.ExprLocal:
		// a block or proc held by a variable, called: by what reaches it
		return x.nonLocal(at, &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: unknown(), X: rv.e, Args: append([]*ctree.Expr{blk}, pos...),
			Keywords: kws, Panics: model.PanicNilDeref}, bfn)
	case name == "[]" && len(pos) == 1 && !pos[0].Spread && len(kws) == 0 && n.N("block") == nil:
		if e := x.index(at, x.row(n), rv, pos[0]); e != nil {
			return e
		}
	case name == "[]=" && len(pos) == 2 && !pos[0].Spread && !pos[1].Spread && len(kws) == 0 && n.N("block") == nil:
		if e := x.indexWrite(at, x.row(n), rv, pos[:1], pos[1]); e != nil {
			return e
		}
	case len(pos) == 1 && !pos[0].Spread && len(kws) == 0 && n.N("block") == nil && binaryOps[name] != model.OperatorInvalid:
		return x.binary(at, rv, name, pos[0])
	case len(pos) == 0 && len(kws) == 0 && n.N("block") == nil && unaryOps[name] != model.OperatorInvalid:
		if op := x.operator(rv, name); op {
			return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: unaryType(name, rv), Op: unaryOps[name], X: rv.e}
		}
	}
	return x.nonLocal(at, x.callOn(at, rv, receiverless, name, append([]*ctree.Expr{blk}, pos...), kws), bfn)
}

// sendCall is send(:name, args) with a written name: the call of that method (send also reaches a private one).
func (x *fn) sendCall(n *Node, rv recv, receiverless bool, name string, args []*Node) *ctree.Expr {
	return x.plainCall(n, rv, receiverless, name, args)
}

// dynamic is a call whose method the source does not name (send with a computed name, eval of a string): open, its
// operands evaluated.
func (x *fn) dynamic(n *Node, rv recv) *ctree.Expr {
	at := site(n)
	blk, _ := x.blockArg(n.N("block"))
	pos, kws := x.arguments(callArgs(n))
	if blk != nil {
		pos = append(pos, blk)
	}
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowDynamicSend, Reason: model.ReasonDynamicName, Type: unknown(), Call: true,
		Recv: rv.e, Args: pos, Keywords: kws}
}

// methodValue is method(:name): self's method of that name as a value, bound to self.
func (x *fn) methodValue(at ctree.Site, name string) *ctree.Expr {
	if fd := x.selfLookup(name); fd.m != nil && fd.m.owner != nil {
		return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: libType("Method"), Sym: methodSym(fd.m), X: x.selfExpr(at)}
	} else if fd.m != nil {
		return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: libType("Method"), Sym: methodSym(fd.m)}
	}
	return x.opaqueValue(at, rowDynamicSend, model.ReasonReflection)
}

// methodSym is the reference to method m.
func methodSym(m *method) ctree.Sym {
	if m.owner == nil {
		return ctree.Sym{Kind: ctree.SymFunction, Name: "Object#" + m.name, Ord: m.ord}
	}
	return ctree.Sym{Kind: ctree.SymMethod, Owner: m.owner.qn, Name: m.name, Ord: m.ord}
}

// blockArg is a call's block: a block written with it (a closure, and its translation), &value, &:name (a block
// calling method name of its argument), & (the method's own block forwarded); nil for none.
func (x *fn) blockArg(b *Node) (*ctree.Expr, *fn) {
	if b == nil {
		return nil, nil
	}
	if b.T == "BlockNode" {
		return x.closureOf(b, false)
	}
	at := site(b)
	e := b.N("expression")
	switch {
	case e == nil:
		if v := x.blockValue(at); v != nil {
			return v, nil
		}
		return x.opaqueValue(at, x.row(b), model.ReasonUnsupportedConstruct), nil
	case e.T == "SymbolNode" && !e.Lossy:
		return x.symbolProc(at, e.Str("unescaped")), nil
	}
	return x.value(e), nil
}

// symbolProc is &:name: a block whose one parameter's method name it calls.
func (x *fn) symbolProc(at ctree.Site, name string) *ctree.Expr {
	fc := &ctree.Func{Kind: model.CallableClosure, Site: at, Result: unknown()}
	c := &fn{u: x.u, f: x.f, fnc: fc, parent: x, lex: x.lex, caps: map[capKey]int{}, sent: map[*Node]bool{}, kept: map[*Node]func() *ctree.Expr{}, labels: x.labels, closure: true,
		destructured: map[*Node]ctree.LocalID{}, sigParams: map[*Node]*ctree.Param{}}
	bp := &ctree.Param{Name: "&", Local: c.id(), Type: unknown(), Site: at}
	arg := &ctree.Param{Name: "x", Local: c.id(), Type: unknown(), Site: at}
	fc.Params = []*ctree.Param{bp, arg}
	rv := recv{e: &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: unknown(), Local: arg.Local}}
	call := c.callOn(at, rv, false, name, []*ctree.Expr{nilLit(at)}, nil)
	call.Row = rowSymbolProc
	fc.Body = block(at, &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, X: call})
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: at, Row: rowSymbolProc, Type: libType("Proc"), Func: fc}
}

// arguments are a call's positional arguments (a splat's elements spread) and its keyword arguments (a **h's
// spread), after the block.
func (x *fn) arguments(args []*Node) (pos, kws []*ctree.Expr) {
	for _, a := range args {
		switch a.T {
		case "SplatNode":
			v := x.opaqueValue(site(a), x.row(a), model.ReasonUnsupportedConstruct)
			if e := a.N("expression"); e != nil {
				v = x.value(e)
			}
			v.Spread = true
			pos = append(pos, v)
		case "KeywordHashNode":
			for _, el := range a.L("elements") {
				switch {
				case el.T == "AssocNode" && el.N("key").T == "SymbolNode" && !el.N("key").Lossy:
					v := x.value(el.N("value"))
					v.Keyword = el.N("key").Str("unescaped")
					kws = append(kws, v)
				case el.T == "AssocSplatNode":
					v := x.opaqueValue(site(el), x.row(el), model.ReasonUnsupportedConstruct)
					if e := el.N("value"); e != nil {
						v = x.value(e)
					}
					v.Spread = true
					pos = append(pos, v)
				default: // a key no symbol literal: the arguments end with a hash of them
					pos = append(pos, x.hash(site(a), []*Node{el}))
				}
			}
		case "ForwardingArgumentsNode": // f(...): the method's arguments, forwarded
			v := x.opaqueValue(site(a), x.row(a), model.ReasonUnsupportedConstruct)
			v.Spread = true
			pos = append(pos, v)
		case "BlockArgumentNode":
		default:
			pos = append(pos, x.value(a))
		}
	}
	return pos, kws
}

// nonLocal is call e passing block c: a return in the block ends the method here (or, in a block, the method that
// block is written in), and a break in it gives the call a value the index does not fix.
func (x *fn) nonLocal(at ctree.Site, e *ctree.Expr, c *fn) *ctree.Expr {
	if c == nil {
		return e
	}
	if c.nonLocalBreak {
		e = &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: unknown(), X: e, Y: x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct)}
	}
	if !c.nonLocalReturn {
		return e
	}
	t, tv := x.temp(at, e)
	ret := &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, Row: rowNonLocal}
	switch {
	case x.closure && !x.lambda:
		x.nonLocalReturn = true
		ret.X = x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct)
	case !x.fnc.Result.IsVoid():
		ret.X = x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct)
	}
	s := block(at, t, &ctree.Stmt{Kind: ctree.StmtIf, Site: at, Row: rowNonLocal, X: x.opaqueValue(at, rowNonLocal, model.ReasonUnsupportedConstruct),
		Then: ret})
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: at, Type: unknown(), Stmt: s, X: tv()}
}

// callOn is the call of method name on rv with args (the block first) and keyword arguments kws, written at node n
// (nil: made by the translation): resolved through the receiver's class where the source fixes it, else open by the
// method's name.
func (x *fn) callOn(at ctree.Site, rv recv, receiverless bool, name string, args, kws []*ctree.Expr) *ctree.Expr {
	switch {
	case rv.c != nil && rv.c.of != nil && name == "new" && !rv.exact && x.u.definedBelow(rv.c) != nil:
		// self.new in a class method: self may be a subclass, which new constructs and initialises
		return x.dispatch(at, rv, found{}, name, args, kws)
	case rv.c != nil && rv.c.of != nil && name == "new" && len(rv.c.methods["new"]) == 0 && !rv.c.loose["new"] && !x.u.definesNew(rv.c):
		return x.construct(at, rv, args, kws)
	case rv.c != nil:
		fd := x.u.lookup(rv.c, name, 0, receiverless)
		if receiverless && x.u.kernelWord(rv.c, name) {
			fd = found{lib: "Kernel"}
		}
		if fd.m == nil && !rv.c.loose[name] && fileResults[rv.c.qn][name] != "" {
			fd = found{lib: rv.c.qn} // the library's own, of a class or module that the program opens again
		}
		// a block may run with another self (a library's instance_eval or instance_exec: a DSL's block): a
		// receiverless call there that only a library ancestor of the written self answers is open, unless every
		// object answers it (Kernel's, Object's), or it is known to be the ancestor's (libMethods: params in a block of an action)
		if receiverless && x.closure && fd.m == nil && fd.lib != "" && !everyObject[fd.lib] && libOwner(x.u.ancestors(rv.c), name) == "" {
			fd = found{}
		}
		// a top-level def or a library method is called by its own identity, never dispatched: where a class of
		// the program below the receiver's defines the name, the receiver may be one of its instances, and the call
		// is open (a method found on a class of the program is dispatched over its overrides)
		if !rv.exact && (fd.m != nil && fd.m.owner == nil || fd.lib != "") && x.u.overriddenBelow(rv.c, name) {
			fd = found{}
		}
		if !rv.exact && !rv.only && fd != (found{}) && x.u.remade(rv.c, name) {
			fd.other = true // the object may be of a class made while the program runs, which has its own
		}
		if rv.self && fd == (found{}) {
			if fd = x.u.byIncluders(rv.c, name); x.closure && fd.lib != "" && !everyObject[fd.lib] && !libKnown(fd.lib, name) {
				fd = found{}
			}
		}
		return x.dispatch(at, rv, fd, name, args, kws)
	case rv.lib != "":
		t := unknown()
		if name == "new" && strings.HasPrefix(rv.lib, "#<Class:") {
			t = libType(strings.TrimSuffix(strings.TrimPrefix(rv.lib, "#<Class:"), ">"))
		}
		if of := requestValues[rv.lib][name]; of != "" {
			t = libType(of)
		} else if of := givenBy(rv.lib, name, args); of != "" {
			t = libType(of)
		}
		return x.mayNil(rv, receiverless, x.libCall(at, rv.e, rv.lib, name, args, kws, t))
	case rv.self && receiverless:
		return x.dispatch(at, rv, x.u.objectMethod(name, true, false), name, args, kws)
	}
	return x.dispatch(at, rv, found{}, name, args, kws)
}

// rspecExamples are the calls registering an RSpec example in a spec file: their block is the example, which the
// runner runs as a test (RSpec::Core::ExampleGroup's example methods; `its` is rspec-its').
var rspecExamples = map[string]bool{"it": true, "specify": true, "example": true, "scenario": true, "its": true}

// everyObject are the library owners whose methods every object answers.
var everyObject = map[string]bool{"Kernel": true, "Object": true, "BasicObject": true}

// definesNew reports a class of the program, or one of its program superclasses, whose singleton defines new.
func (u *unit) definesNew(meta *ns) bool {
	for _, a := range u.ancestors(meta) {
		if a.ns != nil && (len(a.ns.methods["new"]) > 0 || a.ns.loose["new"]) {
			return true
		}
	}
	return false
}

// dispatch is the call of what lookup found for name on rv: a method of the program, a library class's method by
// name, or an open call by the method's name.
func (x *fn) dispatch(at ctree.Site, rv recv, fd found, name string, args, kws []*ctree.Expr) *ctree.Expr {
	switch {
	case fd.m != nil && fd.m.owner == nil:
		return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknown(), Sym: methodSym(fd.m), Args: args, Keywords: kws}
	case fd.m != nil:
		e := &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: givenParameters(fd.m), Recv: rv.e, Sym: methodSym(fd.m), Args: args, Keywords: kws, Static: rv.exact || rv.only}
		if fd.other {
			e.Other, e.Static = model.ReasonDynamicName, rv.only || rv.c == nil || !x.u.overriddenBelow(rv.c, name)
		}
		return x.mayNil(rv, false, e)
	case fd.lib != "":
		t := unknown()
		if of := requestValues[fd.lib][name]; of != "" {
			t = libType(of)
		} else if of := givenBy(fd.lib, name, args); of != "" {
			t = libType(of)
		}
		e := x.libCall(at, rv.e, fd.lib, name, args, kws, t)
		if fd.other {
			e.Other = model.ReasonDynamicName
		}
		return x.mayNil(rv, false, e)
	}
	// an open call may raise anything already: it carries no mark
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowOpenCall, Reason: model.ReasonOutsideCode,
		Type: unknown(), Call: true, Recv: rv.e, Sym: ctree.Sym{Kind: ctree.SymMethod, Name: name}, Args: args, Keywords: kws}
}

// mayNil marks call e NoMethodError on nil where its receiver may be nil: not self, a
// literal, a constant, a value of a class the source fixes, a safe-navigation call's tested receiver.
func (x *fn) mayNil(rv recv, receiverless bool, e *ctree.Expr) *ctree.Expr {
	if !rv.nonNil && !rv.self && !receiverless {
		e.Panics |= model.PanicNilDeref
	}
	return e
}

// libCall is the call of library method owner#name.
func (x *fn) libCall(at ctree.Site, r *ctree.Expr, owner, name string, args, kws []*ctree.Expr, t *ctree.TypeRef) *ctree.Expr {
	if note := runsNote(at, owner, name); note != nil {
		kws = append(clip(kws), note)
	}
	return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: t, Recv: r, Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: Lib, Owner: owner, Name: name},
		Args: args, Keywords: kws}
}

// construct is C.new for a class of the program whose singleton defines no new: a new instance, initialised by
// the initialize its ancestors give it (a library class's by its name; Object's and BasicObject's run nothing of
// the program). An initialize the source does not fix leaves the call open.
func (x *fn) construct(at ctree.Site, rv recv, args, kws []*ctree.Expr) *ctree.Expr {
	c := rv.c.of
	t := ctree.PointerTo(ctree.Named(c.qn))
	if c.module {
		return x.dispatch(at, rv, found{}, "new", args, kws)
	}
	e := &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: t, Heap: true, Args: args, Keywords: kws}
	switch fd := x.u.lookup(c, "initialize", 0, false); {
	case fd.m != nil:
		e.Sym = methodSym(fd.m)
	case fd.lib == "BasicObject" || fd.lib == "Object" || fd.lib == "Kernel":
	case fd.lib != "":
		e.Sym = ctree.Sym{Kind: ctree.SymMethod, Pkg: Lib, Owner: fd.lib, Name: "initialize"}
	default:
		o := x.dispatch(at, rv, found{}, "new", args, kws)
		o.Type = t
		return o
	}
	return e
}

// binaryOps are the methods operator syntax calls that are the kit's operators on the core's numbers and strings.
var binaryOps = map[string]model.OperatorKind{"+": model.OperatorAdd, "-": model.OperatorSub, "*": model.OperatorMul,
	"/": model.OperatorQuo, "%": model.OperatorRem, "**": model.OperatorExp, "&": model.OperatorAnd, "|": model.OperatorOr,
	"^": model.OperatorXor, "<<": model.OperatorShl, ">>": model.OperatorShr, "==": model.OperatorEq, "!=": model.OperatorNe,
	"<": model.OperatorLt, "<=": model.OperatorLe, ">": model.OperatorGt, ">=": model.OperatorGe}

var unaryOps = map[string]model.OperatorKind{"!": model.OperatorNot, "-@": model.OperatorNeg, "+@": model.OperatorPlus, "~": model.OperatorBitNot}

// numeric are the core classes whose operator methods are the kit's operators.
var numeric = map[string]bool{"Integer": true, "Float": true}

// operator reports that method name on rv is the kit's operator: rv is a core number (or, for the comparisons and +,
// a string), or of no class the source fixes while no class of the program defines name (a class of the program
// defining it may be the receiver's, and is then called).
func (x *fn) operator(rv recv, name string) bool {
	switch {
	case rv.c != nil:
		return false
	case numeric[rv.lib]:
		return true
	case rv.lib == "String" || rv.lib == "Symbol":
		switch name {
		case "+", "==", "!=", "<", "<=", ">", ">=", "!":
			return true
		}
		return false
	case rv.lib == "TrueClass" || rv.lib == "FalseClass" || rv.lib == "NilClass":
		return name == "!" || name == "==" || name == "!="
	case rv.lib != "":
		return name == "!" || name == "!=" && !x.u.opDefined["=="]
	}
	switch name {
	case "<<", ">>", "&", "|", "^", "%", "*": // an array's, a set's, an IO's, a string's format: no operator of numbers alone
		return false
	}
	return !x.u.opDefined[name] && (name != "!=" || !x.u.opDefined["=="])
}

// binary is l op r, an operator method called with one argument.
func (x *fn) binary(at ctree.Site, l recv, op string, r *ctree.Expr) *ctree.Expr {
	if !x.operator(l, op) {
		return x.callOn(at, l, false, op, []*ctree.Expr{nilLit(at), r}, nil)
	}
	e := &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: binaryType(op, l), Op: binaryOps[op], X: l.e, Y: r}
	// an operand of no class the source fixes may be an integer: its division may raise as an integer's does
	if (l.lib == "Integer" || l.lib == "" && l.c == nil) && (op == "/" || op == "%") {
		e.Panics = model.PanicDivideByZero
	}
	return e
}

// binaryType is the class of l op r's value: a comparison's a boolean, an arithmetic of a core number or string
// that class.
func binaryType(op string, l recv) *ctree.TypeRef {
	switch op {
	case "==", "!=", "<", "<=", ">", ">=":
		return libType("TrueClass")
	}
	if l.lib == "Integer" && op != "/" && op != "**" || l.lib == "Float" || l.lib == "String" && op == "+" {
		return libType(l.lib)
	}
	return unknown()
}

func unaryType(op string, l recv) *ctree.TypeRef {
	if op == "!" {
		return libType("TrueClass")
	}
	if numeric[l.lib] {
		return libType(l.lib)
	}
	return unknown()
}

// index is rv[i]: an element of an array or a hash; of a receiver of no class the source fixes, the element read
// and the call of its [] (Dunder, under construct row); a class of the program's [] is called. nil: a call.
func (x *fn) index(at ctree.Site, row uint16, rv recv, i *ctree.Expr) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprIndex, Site: at, Row: row, Type: unknown(), X: rv.e, Y: i}
	switch {
	case rv.lib == "Array" || rv.lib == "Hash":
	case rv.c == nil && rv.lib == "" && !x.u.opDefined["[]"]:
		e.Dunder = "[]"
	default:
		return nil
	}
	if !rv.nonNil {
		e.Panics = model.PanicNilDeref
	}
	return e
}

// indexWrite is rv[idx] = v, written by a node of construct row.
func (x *fn) indexWrite(at ctree.Site, row uint16, rv recv, idx []*ctree.Expr, v *ctree.Expr) *ctree.Expr {
	if len(idx) == 1 && !idx[0].Spread {
		t := &ctree.Expr{Kind: ctree.ExprIndex, Site: at, Row: row, Type: unknown(), X: rv.e, Y: idx[0]}
		switch {
		case rv.lib == "Array" || rv.lib == "Hash":
			return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: v.Type, Target: t, Y: v}
		case rv.c == nil && rv.lib == "" && !x.u.opDefined["[]="]:
			t.Dunder = "[]="
			return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: v.Type, Target: t, Y: v}
		}
	}
	args := append([]*ctree.Expr{nilLit(at)}, idx...)
	return x.callOn(at, rv, false, "[]=", append(args, v), nil)
}

// constructed is whether e is C.new, or an assignment of it: an object of C itself.
func constructed(e *ctree.Expr) bool {
	switch e.Kind {
	case ctree.ExprConstruct:
		return true
	case ctree.ExprAssign:
		return constructed(e.Y)
	case ctree.ExprBlock:
		return e.X != nil && constructed(e.X)
	}
	return false
}

// made is whether e makes the value it evaluates to (a literal, an object constructed, a collection, an operator's
// result, a closure, self), so the value is never a nil some other code left: an assignment's value is its right
// side's.
func made(e *ctree.Expr) bool {
	switch e.Kind {
	case ctree.ExprLit, ctree.ExprConstruct, ctree.ExprCollection, ctree.ExprOperator, ctree.ExprClosure, ctree.ExprFuncRef,
		ctree.ExprThis:
		return true
	case ctree.ExprAssign:
		return made(e.Y)
	case ctree.ExprBlock:
		return e.X != nil && made(e.X)
	}
	return false
}
