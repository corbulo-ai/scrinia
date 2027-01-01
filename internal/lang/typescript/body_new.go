package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// classRef is a class a name resolves to: its type's symbol, the constructor a new runs (its own, the one it
// inherits from a base of the file, else named on the class: link follows the declared bases) and how both were
// established.
type classRef struct {
	sym      translate.SymSpec
	ctor     translate.SymSpec
	ctorType model.TypeIx
	prov     model.Provenance
}

// classTarget resolves a constructor expression naming a class: a class of the file whose binding nothing
// rewrites, an import, an environment global (a lib class), a namespace member.
func (f *fn) classTarget(e nid) (classRef, bool) {
	s := f.s
	e = s.unwrapParens(e)
	var sym translate.SymSpec
	p := syntaxExact
	switch s.k(e) {
	case "identifier":
		rf, ok := f.refOf(e)
		if !ok {
			return classRef{}, false
		}
		if rf.kind == refGlobal {
			sym, p = globalSym(rf.name, spType), resolvedExact
			if g, ok := f.g.p.ambientGlobal(f.g.u.config, rf.name, spType); ok {
				sym = g
			}
			break // also in a dynamic scope: an environment global is read as envGlobal reads it (staticCallee)
		}
		if rf.dynamic || rf.kind != refBinding {
			return classRef{}, false
		}
		bd := &f.m.b.binds[rf.binding]
		pl := f.readPlace(rf.binding)
		switch {
		case pl.kind == plImport:
			sym, p = pl.sym, pl.prov
		case pl.kind == plClass:
			sym = pl.sym
		case bd.kind == bClass && !bd.written:
			d, ok := f.m.index().declAt[s.parent[bd.node]]
			if !ok {
				return classRef{}, false
			}
			sym = symOf(f.m.path, &f.m.decls[d])
		default:
			return classRef{}, false
		}
	case "member_expression":
		var ok bool
		if sym, p, ok = f.staticName(s.child(e, "object"), propName(s, e)); !ok {
			if sym, p, ok = f.loadedMember(s.child(e, "object"), propName(s, e)); !ok {
				return classRef{}, false
			}
		}
	default:
		return classRef{}, false
	}
	recv := joinRecv(sym.Recv, sym.Name)
	c := classRef{sym: sym, prov: p, ctorType: f.unknown()}
	c.ctor = translate.SymSpec{Kind: model.SymMethod, Pkg: sym.Pkg, Recv: recv, Name: "constructor"}
	if sym.Pkg == f.m.path {
		if _, owner, d, ok := f.ownMember(recv, "constructor"); ok && d >= 0 {
			c.ctor.Recv, c.ctorType = owner, f.w.declType(d)
		}
	}
	return c, true
}

// newExpr is new C(args) (ECMA-262 EvaluateNew): the constructor and its arguments evaluated, a fresh object of
// the class made and the constructor run on it as receiver; the expression's value is the object. A constructor
// that is no resolvable class name is a function value run on an object of no established type (a constructor may
// return another object: Open).
func (f *fn) newExpr(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	ctorNode, argsNode := s.child(n, "constructor"), s.child(n, "arguments")
	args := func() callArgs {
		if argsNode == noNode {
			return callArgs{}
		}
		f.kindRow(argsNode)
		return f.callArgs(argsNode)
	}
	f.g.st.call("constructor")
	if c, ok := f.classTarget(ctorNode); ok {
		f.kindRow(ctorNode)
		if e := s.unwrapParens(ctorNode); s.k(e) == "member_expression" {
			if _, _, ok := f.loadedMember(s.child(e, "object"), propName(s, e)); ok {
				f.expr(s.child(e, "object")) // new (await import('m')).C(…): the module is loaded
			}
		}
		if fc, rt, ok := f.functionNew(c, n); ok {
			// a function another module declares to return an object, run by new: the function itself runs with a
			// fresh object (of no class) as this, and the object it returns is the value of new
			ctor := f.typed(f.b.Ops().FuncRef(f.head(ctorNode, f.unknown(), fc.prov), model.FuncRefFunction, f.tb.Sym(fc.ctor), model.NoOp), f.unknown())
			a := args()
			obj := f.typed(f.b.Ops().ConstructObject(f.head(n, f.unknown(), syntaxExact), model.ObjectNew), f.unknown())
			res := f.typed(f.b.Ops().Call(f.head(n, rt, fc.prov), model.CallPlain, ctor, obj, a.vals...), rt)
			f.callArgRows(res, a)
			return res
		}
		ctor := f.typed(f.b.Ops().FuncRef(f.head(ctorNode, c.ctorType, c.prov), model.FuncRefMethod, f.tb.Sym(c.ctor), model.NoOp), c.ctorType)
		a := args()
		t := f.named(c.sym)
		prov := syntaxExact
		if c.sym.Pkg == f.m.path && f.baseMayReplaceThis(joinRecv(c.sym.Recv, c.sym.Name)) ||
			c.sym.Pkg != f.m.path && f.importedBaseMayReplaceThis(c.sym) {
			// a derived constructor's this is what super() returned (ECMA-262 [[Construct]], SuperCall's
			// BindThisValue): a base constructor that returns an object makes it the value of new; super()'s
			// result is not translated, so the value is not exactly the fresh object
			prov = syntaxOpen(model.ReasonNotBuilt)
		}
		obj := f.typed(f.b.Ops().ConstructObject(f.head(n, t, prov), model.ObjectNew), t)
		rt, returns := f.ctorResult(c)
		if !returns {
			f.callArgRows(f.typed(f.b.Ops().Call(f.head(n, f.none(), c.prov), model.CallPlain, ctor, obj, a.vals...), f.none()), a)
			return f.orOther(n, unrun(c.sym, c.prov), obj)
		}
		res := f.typed(f.b.Ops().Call(f.head(n, rt, c.prov), model.CallPlain, ctor, obj, a.vals...), rt)
		f.callArgRows(res, a)
		return f.orOther(n, unrun(c.sym, c.prov), f.constructed(n, obj, res))
	}
	v := f.expr(ctorNode)
	a := args()
	t := f.unknown()
	if ft, ok := f.functionClass(ctorNode); ok {
		t = ft // a function of the module used as a class: the object's members are its prototype's
	}
	obj := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectNew), t)
	// the constructor is a value of no established class: which class's constructor runs, and the object's type,
	// are not known
	f.callArgRows(f.typed(f.b.Ops().Call(f.headMarks(n, f.none(), syntaxOpen(model.ReasonMissingType), model.PanicNilDeref), model.CallPlain, v, obj, a.vals...), f.none()), a)
	return obj
}

// baseMayReplaceThis reports whether a class of the module (recv) extends, directly or through classes of the module,
// a class whose constructor may return an object (ctorReturnsObject; a class of another module of the checkout: its
// constructor declares a result, ctorResult), or a base the module cannot follow (a computed base): then super()
// may bind this to another object than the one new made. A class of the environment or a stub declares no
// constructor body (ctorResult): it returns its this.
func (f *fn) baseMayReplaceThis(recv string) bool {
	seen := map[string]bool{}
	for cur := recv; !seen[cur]; {
		seen[cur] = true
		td := f.typeDeclOf(cur)
		if td < 0 {
			return true
		}
		extends := false
		for i := range f.m.decls {
			d := &f.m.decls[i]
			extends = extends || d.kind == model.DeclBase && d.parent == td && d.sub == uint8(model.BaseExtends)
		}
		if !extends {
			return false
		}
		base := f.baseOf(cur)
		if base == "" {
			for _, t := range f.ownBases(td) {
				sp, ok := f.tb.specs[t]
				if !ok || sp.Kind != model.TypeNamed && sp.Kind != model.TypeInstance {
					return true // a base of no established class
				}
				sym := f.tb.syms[sp.Sym]
				bc := classRef{sym: sym, ctor: translate.SymSpec{Kind: model.SymMethod, Pkg: sym.Pkg, Recv: joinRecv(sym.Recv, sym.Name), Name: "constructor"},
					ctorType: f.unknown()}
				if _, returns := f.ctorResult(bc); returns || sym.Pkg != f.m.path && f.importedBaseMayReplaceThis(sym) {
					return true
				}
			}
			if len(f.ownBases(td)) == 0 {
				return true // an extends clause the module does not resolve to a type (a mixin call)
			}
			return false
		}
		if ctor := f.memberDecl(base, "constructor", false); ctor >= 0 && ctorReturnsObject(f.s, f.m.decls[ctor].node) {
			return true
		}
		cur = base
	}
	return true // a cycle of extends clauses: a type error
}

// importedBaseMayReplaceThis is baseMayReplaceThis for class sym of another module, read from its declaration
// fragments (the declarations this module's configuration sees): the class extends, directly or through further
// classes, a class whose constructor declares a result (ctorResult), a class of this module whose constructor may
// return an object (ctorReturnsObject, baseMayReplaceThis), or a base nothing declares. A class sym itself with no
// class declaration (a lib class: an interface and a constructor variable) is ctorResult's alone.
func (f *fn) importedBaseMayReplaceThis(sym translate.SymSpec) bool {
	seen := map[translate.SymSpec]bool{}
	for cur, start := sym, true; !seen[cur]; start = false {
		seen[cur] = true
		if cur.Pkg == f.m.path {
			recv := joinRecv(cur.Recv, cur.Name)
			if ctor := f.memberDecl(recv, "constructor", false); ctor >= 0 && ctorReturnsObject(f.s, f.m.decls[ctor].node) {
				return true
			}
			return f.baseMayReplaceThis(recv)
		}
		if !start {
			ctor := translate.SymSpec{Kind: model.SymMethod, Pkg: cur.Pkg, Recv: joinRecv(cur.Recv, cur.Name), Name: "constructor"}
			if _, returns := f.ctorResult(classRef{sym: cur, ctor: ctor, ctorType: f.unknown()}); returns {
				return true
			}
		}
		var bases []model.TypeIx
		ds := f.env().decls(cur.Pkg, cur.Recv, cur.Name)
		class := false
		for _, l := range ds {
			if l.kind() == model.DeclTypeDecl && model.TypeDeclKind(l.sub()) == model.TypeDeclClass {
				class = true
				for _, t := range l.bases() {
					bases = append(bases, f.ftype(l.fr, t, nil))
				}
			}
		}
		switch {
		case !class:
			// a value the environment declares (a lib class is an interface and a constructor variable): its
			// constructor is ctorResult's; a base nothing declares is no established class
			return !start && len(ds) == 0
		case len(bases) == 0:
			return false
		case len(bases) > 1:
			return true // a class extends one base: more is a type error
		}
		sp, ok := f.tb.specs[bases[0]]
		if !ok || sp.Kind != model.TypeNamed && sp.Kind != model.TypeInstance {
			return true // a base of no established class
		}
		cur = f.tb.syms[sp.Sym]
	}
	return true // a cycle of extends clauses: a type error
}

// ctorResult is the result of the constructor class c's new runs, when it has one (ctorReturnsObject): its type in
// the signature this module holds, or, for a class of another module of the checkout, its declaration fragment's
// result row (its type not established here). A class of the environment or a stub declares no constructor body:
// no result.
func (f *fn) ctorResult(c classRef) (model.TypeIx, bool) {
	if sp, ok := f.tb.specs[c.ctorType]; ok && sp.Kind == model.TypeFunc {
		for _, m := range sp.Members {
			if m.Kind == model.MemberResult {
				return m.Type, true
			}
		}
		return model.NoType, false
	}
	if c.ctor.Pkg == f.m.path {
		return model.NoType, false
	}
	for _, l := range f.g.env.decls(c.ctor.Pkg, c.ctor.Recv, c.ctor.Name) {
		for _, k := range l.fr.children(model.DeclIx(l.row)) {
			if l.fr.f.Decls.Kind[k] == model.DeclResult {
				return f.unknown(), true
			}
		}
	}
	return model.NoType, false
}

// constructed is the value of a new whose constructor returns a value (ECMA-262 [[Construct]]): the returned value
// when it is an object, otherwise the fresh object obj. The test is the run-time type test res is an Object; the
// value is the closed set of the two candidates, merged at the join.
func (f *fn) constructed(n nid, obj, res model.ValIx) model.ValIx {
	ot := f.named(globalType("Object"))
	cond := f.typed(f.b.Ops().TypeAssert(f.head(n, f.boolean(), syntaxExact), model.AssertTest, res, ot), f.boolean())
	from := f.b.Current()
	alt, j := f.block(), f.block()
	f.branch(n, cond, j, alt)
	f.b.Start(alt)
	afrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	t := f.mergeType(res, obj)
	return f.typed(f.b.Ops().Merge(f.head(n, t, model.Prov(model.BasisSyntax, model.CompletenessClosedSet)), model.MergeShortCircuit,
		model.Incoming{From: from, Value: res}, model.Incoming{From: afrom, Value: obj}), t)
}

// orOther is what a call or a new gives, v what the code it names makes: where that code types the callee and is not known
// to be what runs (other: unrun), v or a value of the same type other code makes.
func (f *fn) orOther(n nid, other bool, v model.ValIx) model.ValIx {
	if !other || f.s.k(f.s.parent[n]) == "expression_statement" { // a value nothing reads
		return v
	}
	cond := f.typed(f.opaqueValue(f.rowOf(n), model.ReasonMissingDependency, n), f.boolean())
	from := f.b.Current()
	alt, j := f.block(), f.block()
	f.branch(n, cond, j, alt)
	f.b.Start(alt)
	made := f.typed(f.opaqueValue(f.rowOf(n), model.ReasonMissingDependency, n), f.vt[v])
	afrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	return f.typed(f.b.Ops().Merge(f.head(n, f.vt[v], resolvedOpen(model.ReasonMissingDependency)), model.MergeShortCircuit,
		model.Incoming{From: from, Value: v}, model.Incoming{From: afrom, Value: made}), f.vt[v])
}

// superRef is the member name of the enclosing class's base (super.m, or super's constructor) bound to this: a
// lookup after the enclosing class in the receiver's linearisation (FuncRefSuper).
func (f *fn) superRef(n nid, name string, this model.ValIx) model.ValIx {
	recv := ""
	if c := f.w.enclosingClass(n); c >= 0 {
		recv = joinRecv(f.m.decls[c].recv, f.m.decls[c].name)
	}
	sym := f.tb.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: f.m.path, Recv: recv, Name: name})
	return f.typed(f.b.Ops().FuncRef(f.head(n, f.unknown(), f.superProv(n)), model.FuncRefSuper, sym, this), f.unknown())
}

// superProv is how a super lookup is established: Exact when the enclosing class extends a name (link resolves
// it), Open DynamicCode when its base is computed at run time (extends mixin(B)) or set at run time (an object
// literal's method, whose home object's prototype any code may replace).
func (f *fn) superProv(n nid) model.Provenance {
	m, s := f.m, f.s
	c := f.w.enclosingClass(n)
	if c < 0 {
		return syntaxOpen(model.ReasonDynamicCode)
	}
	for j := c + 1; j < len(m.decls); j++ {
		d := &m.decls[j]
		if d.parent != c || d.kind != model.DeclBase || d.sub != uint8(model.BaseExtends) {
			continue
		}
		v := s.child(d.typeNode, "value")
		if s.k(d.typeNode) == "class_heritage" {
			v = lastChild(s, d.typeNode)
		}
		if _, ok := dotted(s, s.unwrap(v)); ok {
			return syntaxExact
		}
	}
	return syntaxOpen(model.ReasonDynamicCode)
}

// superThis is the receiver a super call or lookup runs on: this callable's own this, or (an arrow) the this it
// captures.
func (f *fn) superThis(n nid) model.ValIx {
	if l, ok := f.locals[localKey{kind: keyThis, id: f.scope}]; ok {
		return f.use(n, l, 0, syntaxExact)
	}
	for _, k := range f.caps {
		if k.kind == keyThis {
			return f.use(n, f.locals[k], 0, syntaxExact)
		}
	}
	return f.opaqueValue(rSuper, model.ReasonUnsupportedConstruct, n)
}

// classValue is the value a class declaration or expression defines: the class (its constructor function, of type
// type[C]), then its static initialisation (classStatics).
func (f *fn) classValue(n nid) model.ValIx {
	f.kindRow(n)
	d, ok := f.m.index().declAt[n]
	if !ok {
		return f.opaqueValue(f.rowOf(n), model.ReasonUnsupportedConstruct, n)
	}
	sym := symOf(f.m.path, &f.m.decls[d])
	pre := f.classDecoratorsBefore(d)
	v := f.funcRef(sym, f.meta(f.named(sym)), syntaxExact, n)
	f.classHeld(n)
	return f.classStatics(n, d, v, pre)
}

// classHeld makes the function objects of class n's methods, accessors and constructor that name variables of the
// enclosing callables (ECMA-262 ClassDefinitionEvaluation: each closes over the environment the class is evaluated
// in): a Closure op holding those variables, which the member receives at its entry. A member naming none is its
// declaration alone (calls of it resolve by its symbol), as every member of a module's class is.
func (f *fn) classHeld(n nid) {
	body := f.s.child(n, "body")
	for i := range f.m.decls {
		d := &f.m.decls[i]
		if d.kind != model.DeclCallable || d.node == noNode {
			continue
		}
		// a member's node is in the class body; a synthesised constructor's is the class itself
		if (f.s.parent[d.node] == body || d.synth && d.node == n) && len(f.m.captures(i)) > 0 {
			f.closure(i)
		}
	}
}

// classDecl defines a class declaration's binding as the class value where the declaration stands (a declare'd
// class has no run-time value).
func (f *fn) classDecl(n nid) {
	s := f.s
	if d, ok := f.m.index().declAt[n]; ok && f.m.decls[d].flags&model.DeclTypeOnly != 0 {
		return
	}
	v := f.classValue(n)
	name := s.child(n, "name")
	if b, ok := f.m.b.bindAt[name]; ok {
		f.writeBinding(b, v, name, true)
		return
	}
	if d, ok := f.m.index().declAt[n]; ok {
		f.b.Ops().GlobalWrite(f.stmtHead(n, syntaxExact), model.AssignReference, f.tb.Sym(symOf(f.m.path, &f.m.decls[d])), v)
	}
}
