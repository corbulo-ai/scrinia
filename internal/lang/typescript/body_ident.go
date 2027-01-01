package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// ident reads identifier n through phase B's binding table: a slot of this callable
// or a capture (Use; a read before the binding's initialisation throws: Uninitialized, Exact in the same function,
// Open from a closure), a module binding (GlobalRead, or the declaration itself for a function nothing rewrites),
// an import (the declaring module's member), an environment global (globalThis's member; undefined unless bound).
func (f *fn) ident(n nid) model.ValIx {
	f.row(rIdentifier)
	rf, ok := f.refOf(n)
	if !ok {
		f.fail("%s: identifier %s has no reference", f.s.at(n), f.s.text(n))
		return f.undefined(n)
	}
	switch rf.kind {
	case refThis:
		return f.this(n)
	case refArguments:
		return f.use(n, f.slot(localKey{kind: keyArguments, id: rf.scope}, n), 0, syntaxExact)
	case refGlobal:
		return f.envGlobal(n, rf.name)
	case refBinding:
	}
	if f.m.b.binds[rf.binding].kind == bMember {
		return f.enumMember(n, rf.binding)
	}
	var marks model.MayPanic
	p := syntaxExact
	if rf.tdz || rf.tdzOpen {
		marks = model.PanicUninitialized
	}
	if rf.tdzOpen {
		// whether the closure runs before the declaration is decided by the calls reaching it, which this body does
		// not bound
		p = syntaxOpen(model.ReasonOpenDispatch)
	}
	if rf.dynamic {
		p = syntaxOpen(model.ReasonDynamicName) // a direct eval or a with may bind the name at run time
	}
	pl := f.readPlace(rf.binding)
	switch pl.kind {
	case plLocal, plCapture:
		if f.m.objectless(rf.binding) {
			return f.opaqueValue(rEnumDeclaration, model.ReasonTypeCheckError, n)
		}
		return f.use(n, f.slot(pl.key, n), marks, p)
	case plClass:
		return f.funcRef(pl.sym, f.meta(f.named(pl.sym)), p, n)
	case plImport:
		t, _ := f.importValue(pl)
		if pl.sym.Kind == model.SymFunction {
			return f.funcRef(pl.sym, t, pl.prov, n)
		}
		s := pl.sym
		s.Flags |= model.SymImported // an import binding: this module cannot write it
		return f.typed(f.b.Ops().GlobalRead(f.headMarks(n, t, pl.prov, marks), f.tb.Sym(s)), t)
	case plGlobal:
	}
	if pl.member {
		return f.nsMemberRead(n, pl, f.bindingType(rf.binding)) // N.a: no TDZ (tsc reads the member, undefined before it is written)
	}
	bd := &f.m.b.binds[rf.binding]
	if bd.kind == bFunction && !bd.written && pl.decl >= 0 && f.m.decls[pl.decl].kind == model.DeclCallable {
		return f.funcRef(pl.sym, f.w.declType(pl.decl), p, n)
	}
	t := f.bindingType(rf.binding)
	return f.typed(f.b.Ops().GlobalRead(f.headMarks(n, t, p, marks), f.tb.Sym(pl.sym)), t)
}

// refOf is phase B's reference at identifier n.
func (f *fn) refOf(n nid) (ref, bool) {
	i, ok := f.m.b.refAt[n]
	if !ok {
		return ref{}, false
	}
	return f.m.b.refs[i], true
}

// headMarks is head with implicit-failure marks.
func (f *fn) headMarks(n nid, t model.TypeIx, p model.Provenance, marks model.MayPanic) model.OpHead {
	h := f.head(n, t, p)
	h.Panics = marks
	return h
}

// use reads slot l.
func (f *fn) use(n nid, l model.LocalIx, marks model.MayPanic, p model.Provenance) model.ValIx {
	t := f.ltype[l]
	return f.typed(f.b.Ops().Use(f.headMarks(n, t, p, marks), l), t)
}

// envGlobal reads an environment global (nothing in the file binds the name): undefined is the undefined value;
// any other name is the configuration's ambient declaration or globalThis's member, of the type its declaration
// in scope states.
func (f *fn) envGlobal(n nid, name string) model.ValIx {
	if name == "undefined" {
		f.row(rUndefined)
		return f.undefined(n)
	}
	sym := f.globalValue(name)
	t, _ := f.valueOf(sym)
	return f.typed(f.b.Ops().GlobalRead(f.head(n, t, f.globalProv(name)), f.tb.Sym(sym)), t)
}

// globalProv is how environment global name is established: resolved to the configuration's ambient declaration or
// to a declaration of the Standard types in its scope (Exact); else nothing in scope declares it (an injected
// global such as a test runner's, or a lib the configuration does not load): Open, MissingDependency (Configuration
// when the configuration's lib or types cannot be read).
func (f *fn) globalProv(name string) model.Provenance {
	if _, ok := f.g.p.ambientGlobal(f.g.u.config, name, spValue); ok || f.g.p.stdDeclares(f.g.u.config, name, spValue) {
		return resolvedExact
	}
	return resolvedOpen(f.g.p.globalReason(f.g.u.config))
}

// globalValue is the symbol of environment global name: an ambient declaration of the configuration, else
// globalThis's member.
func (f *fn) globalValue(name string) translate.SymSpec {
	if g, ok := f.g.p.ambientGlobal(f.g.u.config, name, spValue); ok {
		return g
	}
	return globalSym(name, spValue)
}

// funcRef is a reference to the declaration sym names, as a value.
func (f *fn) funcRef(sym translate.SymSpec, t model.TypeIx, p model.Provenance, n nid) model.ValIx {
	return f.typed(f.b.Ops().FuncRef(f.head(n, t, p), model.FuncRefFunction, f.tb.Sym(sym), model.NoOp), t)
}

// undefined is the undefined value.
func (f *fn) undefined(n nid) model.ValIx {
	t := f.basic(model.BasicUndefined)
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitUndefined, 0, ""), model.NoSym), t)
}

// this is the value of this at n: the receiver, a capture of an enclosing function's (an arrow's lexical this), or
// at module level undefined in an ES module and not modeled elsewhere (the global object or module.exports).
func (f *fn) this(n nid) model.ValIx {
	f.row(rThis)
	rf, ok := f.refOf(n)
	if !ok {
		return f.opaqueValue(rThis, model.ReasonDynamicCode, n)
	}
	sc := f.m.b.scopes[rf.scope]
	if sc.kind == scModule || sc.kind == scNamespace {
		if !f.m.script && !f.m.cjs {
			return f.undefined(n)
		}
		return f.opaqueValue(rThis, model.ReasonDynamicCode, n)
	}
	k := localKey{kind: keyThis, id: rf.scope}
	if _, ok := f.locals[k]; !ok {
		return f.opaqueValue(rThis, model.ReasonDynamicCode, n)
	}
	return f.use(n, f.locals[k], 0, syntaxExact)
}

// writeBinding stores v into binding b at n: a slot (Define when it declares the binding, else Assign), a
// capture, or a module binding's global. A binding the language makes read-only (a const, an import) throws a
// TypeError when assigned: not modeled (TypeCheckError, tsc TS2588/TS2632).
func (f *fn) writeBinding(b int, v model.ValIx, n nid, define bool) {
	bd := &f.m.b.binds[b]
	if !define && (bd.kind == bConst || bd.kind == bImport || bd.kind == bUsing) {
		f.opaqueStmt(rAssignment, model.ReasonTypeCheckError, n, v)
		return
	}
	pl := f.placeOf(b)
	switch pl.kind {
	case plLocal, plCapture:
		l := f.slot(pl.key, n)
		if define && pl.kind == plLocal {
			f.b.Ops().Define(f.stmtHead(n, syntaxExact), model.AssignReference, l, v)
			return
		}
		f.b.Ops().Assign(f.stmtHead(n, syntaxExact), model.AssignReference, l, v)
	case plGlobal, plImport:
		if pl.member {
			f.nsMemberWrite(n, pl, v)
			return
		}
		f.b.Ops().GlobalWrite(f.stmtHead(n, pl.prov), model.AssignReference, f.tb.Sym(pl.sym), v)
	case plClass:
		f.opaqueStmt(rAssignment, model.ReasonTypeCheckError, n, v)
	}
}

// assignIdent writes v to the identifier n names (an assignment's target).
func (f *fn) assignIdent(n nid, v model.ValIx) {
	f.row(rIdentifier)
	rf, ok := f.refOf(n)
	switch {
	case !ok:
		f.fail("%s: assigned identifier %s has no reference", f.s.at(n), f.s.text(n))
	case rf.kind == refBinding:
		f.writeBinding(rf.binding, v, n, false)
	default:
		f.b.Ops().GlobalWrite(f.stmtHead(n, resolvedExact), model.AssignReference, f.tb.Sym(f.globalValue(rf.name)), v)
	}
}

// closure makes the value of closure declaration d: a Closure op with the slots it captures (each marked
// captured, and written when the closure writes it).
func (f *fn) closure(d int) model.ValIx {
	m := f.m
	var slots []model.LocalIx
	for _, k := range m.captures(d) {
		l := f.slot(k, m.decls[d].node)
		f.capturedFrom(l, k.kind == keyBinding && m.writes(d, k.id))
		slots = append(slots, l)
	}
	t := f.w.funcType(m.decls[d].node, false)
	v := f.typed(f.b.Ops().Closure(f.head(m.decls[d].node, t, syntaxExact), f.tb.Sym(symOf(m.path, &m.decls[d])), slots...), t)
	f.closures[v] = d
	return v
}
