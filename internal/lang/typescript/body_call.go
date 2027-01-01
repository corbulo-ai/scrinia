package typescript

import (
	"slices"

	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// dynamicImport is the language's dynamic import import(…): the callee its calls name (the catalogue key of the
// builtin).
var dynamicImport = translate.SymSpec{Kind: model.SymFunction, Pkg: "globalThis", Name: "import"}

// importMeta is the module's import.meta object: a global of the module.
func importMeta(path string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymGlobal, Pkg: path, Name: "import.meta"}
}

// callee is a call's callee as resolved: its value, the receiver it runs on, how it was established, the
// declaration it names in the file (its result type and guard), and whether its value is proven a function.
type callee struct {
	v     model.ValIx
	recv  model.ValIx
	prov  model.Provenance
	decl  int
	sure  bool           // the callee is a declaration or a function binding nothing rewrites: no nil check
	unrun bool           // its declaration types it and is not known to be what runs (unrun)
	cls   string         // the call-site class counted (static, method typed, value, …)
	fds   []tloc         // the callee's declarations outside the module (overloads in order), when decl is -1
	sigs  []model.TypeIx // their types as the callee is read (a method's instantiated by its receiver's type arguments)
	// byName: what the call is on is known by the names in the call alone (clientByName)
	byName bool
}

// call translates a call: its callee, its arguments in order, the call; an
// assertion function's call refines its argument afterwards.
func (f *fn) call(n nid) model.ValIx {
	s := f.s
	if f.chained(n) {
		return f.optionalCall(n)
	}
	fnNode, argsNode := s.child(n, "function"), s.child(n, "arguments")
	f.kindRow(n)
	if v, ok := f.requireResolve(n); ok {
		return v
	}
	var c callee
	switch s.k(fnNode) {
	case "super":
		f.row(rSuper)
		this := f.superThis(fnNode)
		c = callee{v: f.superRef(fnNode, "constructor", this), recv: this, prov: f.superProv(fnNode), decl: -1, sure: true,
			cls: "super constructor"}
	case "import":
		f.kindRow(fnNode)
		c = callee{v: f.funcRef(dynamicImport, f.unknown(), resolvedExact, fnNode), recv: model.NoOp, prov: resolvedExact, decl: -1,
			sure: true, cls: "dynamic import"}
		if a := s.children(argsNode); len(a) != 1 || s.k(a[0]) != "string" {
			c.prov = syntaxOpen(model.ReasonDynamicName) // the module is named by a run-time value
		}
	default:
		c = f.calleeOf(fnNode)
	}
	if s.k(argsNode) == "template_string" {
		return f.finishCall(n, c, f.taggedArgs(argsNode))
	}
	f.kindRow(argsNode)
	v := f.finishCall(n, c, f.callArgs(argsNode))
	if c.cls == "super constructor" {
		f.afterSuper() // a derived class's fields are defined when the base constructor returns
	}
	return v
}

// finishCall emits the call of c with args (its spread arguments as CallArgs rows).
func (f *fn) finishCall(n nid, c callee, args callArgs) model.ValIx {
	f.g.st.call(c.cls)
	var t model.TypeIx
	switch {
	case c.cls == "super constructor":
		t = f.none()
	case c.decl >= 0:
		t = f.resultOf(c.decl)
		if len(f.ownTypeParams(c.decl)) > 0 {
			// a generic callable of the file: its result instantiated as an imported one's is (callResult), its
			// declared result where nothing instantiates it
			if r := f.callResult(c, args.vals, f.explicitTypeArgs(n)); f.established(r) {
				t = r
			}
		}
	default:
		t = f.callResult(c, args.vals, f.explicitTypeArgs(n))
	}
	h := f.head(n, t, c.prov)
	if !c.sure {
		h.Panics = model.PanicNilDeref
	}
	vals := args.vals
	sent := f.databaseCall(n, c, f.s.child(n, "arguments"))
	if sent != nil {
		text, values := sent.arguments()
		vals = append(slices.Clone(vals), text, values)
	}
	v := f.typed(f.b.Ops().Call(h, model.CallPlain, c.v, c.recv, vals...), t)
	f.callArgRows(v, args)
	if sent != nil {
		f.b.Ops().AddKeywordArg(v, uint32(len(args.vals)), sendsText)
		f.b.Ops().AddKeywordArg(v, uint32(len(args.vals)+1), sendsValues)
	}
	f.puts(n, c, args)
	f.lastC = lastCall{n: n, c: c, args: args.vals}
	if c.decl >= 0 || len(c.fds) > 0 {
		f.assertion(n, c, args.vals)
	}
	return f.orOther(n, c.unrun, v)
}

// calleeOf resolves a callee expression: a name nothing rewrites bound to a declaration, an import or an
// environment global is static; a method of a value of an established type names the declaring type's member
// (Typed, Open); a method of a value of no established type is the member's value, read by name, called with the
// value as its receiver (an indirect call); any other callee is a function value.
func (f *fn) calleeOf(e nid) callee {
	s := f.s
	e = s.unwrapParens(e)
	switch s.k(e) {
	case "identifier":
		if c, ok := f.staticCallee(e); ok {
			return c
		}
	case "call_expression":
		if pl, _, ok := f.requirePlace(e); ok {
			// require('m')(…): the require call runs (the module loads), and its value — the module's — is called
			// as a call of a binding holding it is
			f.expr(e)
			return f.importCallee(pl, e)
		}
	case "member_expression":
		if s.child(e, "optional_chain") != noNode {
			break
		}
		obj, name := s.child(e, "object"), propName(s, e)
		f.kindRow(e)
		f.kindRow(s.child(e, "property"))
		if s.k(obj) == "super" {
			f.row(rSuper)
			this := f.superThis(obj)
			return callee{v: f.superRef(e, name, this), recv: this, prov: f.superProv(obj), decl: -1, sure: true, cls: "super"}
		}
		if sym, ok := f.heldMember(obj, name); ok {
			// a member of the object literal a const binding holds: the closure the literal made it with, a candidate
			// (code that reaches the object may write the member), called with the object as its receiver
			f.kindRow(obj)
			recv := f.expr(obj)
			t := f.lookup(f.vt[recv], name).typ
			return callee{v: f.funcRef(sym, t, typedOpen, e), recv: recv, prov: typedOpen, decl: -1, cls: "held member"}
		}
		if sym, p, ok := f.staticName(obj, name); ok {
			f.kindRow(obj)
			t, fds := f.staticValue(sym, p)
			if f.codeOf(sym, p) == sym && f.variableOf(sym, p) {
				v := f.typed(f.b.Ops().GlobalRead(f.head(e, t, p), f.tb.Sym(sym)), t)
				return callee{v: v, recv: model.NoOp, prov: p, decl: -1, sure: true, cls: "imported variable", fds: fds}
			}
			return callee{v: f.funcRef(f.codeOf(sym, p), t, p, e), recv: model.NoOp, prov: p, decl: -1, sure: true, unrun: unrun(sym, p), cls: "static", fds: fds}
		}
		if sym, p, call, ok := f.requireStatic(obj, name); ok {
			// require('m').f(…): the require call runs, and the module's export f is called, as through a binding
			f.expr(call)
			t, fds := f.staticValue(sym, p)
			return callee{v: f.funcRef(f.codeOf(sym, p), t, p, e), recv: model.NoOp, prov: p, decl: -1, sure: true, unrun: unrun(sym, p), cls: "static", fds: fds}
		}
		if sym, p, ok := f.loadedMember(obj, name); ok {
			// (await import('m')).f(…): the same, and the promise is awaited
			f.expr(obj)
			t, fds := f.staticValue(sym, p)
			return callee{v: f.funcRef(f.codeOf(sym, p), t, p, e), recv: model.NoOp, prov: p, decl: -1, sure: true, unrun: unrun(sym, p), cls: "static", fds: fds}
		}
		if sym, p, ok := f.unresolvedDefaultMember(obj, name); ok {
			// a member of the default export of a module nothing provides: called with the default export as its
			// receiver; its callee is that member by its module, the export and its name, never a guess at which
			// declaration it is
			f.kindRow(obj)
			recv := f.expr(obj)
			ref := f.typed(f.b.Ops().FuncRef(f.head(e, f.unknown(), p), model.FuncRefMethod, f.tb.Sym(sym), model.NoOp), f.unknown())
			return callee{v: ref, recv: recv, prov: p, decl: -1, cls: "member of an unresolved default import"}
		}
		recv := f.expr(obj)
		if c, ok := f.clientByName(e, recv, obj, name); ok {
			return c
		}
		return f.methodCallee(e, recv, name)
	}
	return callee{v: f.expr(e), recv: model.NoOp, prov: syntaxExact, decl: -1, cls: "value"}
}

// methodCallee is member name of recv as a callee. On a value of no established type no declaration states what
// the member holds: the callee is the member's value, read by name, so the call is
// an indirect call resolved by that value's flow — a value written into the member — or listed by the member's name
// and argument count when the flow breaks (fallback basis name-arity); the value is its receiver, as JavaScript
// binds this at a member call.
func (f *fn) methodCallee(e nid, recv model.ValIx, name string) callee {
	r, private := f.privateLookup(e, name) // a #private name: the enclosing class's member, whatever recv's type
	if !private {
		r = f.lookup(f.vt[recv], name)
	}
	f.g.st.member(r.ok)
	if !r.ok {
		m := f.untypedMember(name)
		if why := f.missingTypeReason(f.vt[recv]); why != model.ReasonMissingType {
			m.prov = syntaxOpen(why) // a type a failed unit declares: which member the read reaches is not established
		}
		return callee{v: f.fieldRead(e, recv, m), recv: recv, prov: m.prov, decl: -1, cls: "method of an untyped value"}
	}
	if r.beyond && len(r.fds) == 0 && r.decl < 0 {
		// a member no declaration in reach declares, of a class whose hierarchy reaches a base the module's reach does
		// not describe: the call names the member on the receiver's type, and link reads which declaration it is
		// through that type's method set, which holds what the type inherits (memberOf); a member no method set
		// holds is linked as no declaration (Open)
		sym := f.tb.Sym(f.symOf(r, model.SymMethod, name))
		ref := f.typed(f.b.Ops().FuncRef(f.head(e, r.typ, typedOpen), model.FuncRefMethod, sym, model.NoOp), r.typ)
		return callee{v: ref, recv: recv, prov: typedOpen, decl: -1, sure: f.nonNullish(recv), cls: "method inherited beyond reach"}
	}
	if !r.method && !r.accessor && (r.pkg == "" || repositoryPkg(r.pkg) && !f.g.p.libraryModule(r.pkg)) {
		// a function-typed property of a repository type (interface Props { onHide: () => void }), or of a type
		// literal no declaration names (props: { onPick: (s: string) => void }), is no method: the call reads the
		// property and calls the value it holds, an indirect call resolved by that value's flow (the function an
		// object literal gives it). A named library type's property stays a member call: a catalogue rule names it
		// so (@types/express declares app.get as a property); no rule names a member of a type literal.
		m := member{sym: f.tb.Sym(f.symOf(r, model.SymField, name)), prov: typedOpen, decl: r.decl, typ: r.typ}
		return callee{v: f.fieldRead(e, recv, m), recv: recv, prov: typedOpen, decl: -1, cls: "property value"}
	}
	sym := f.tb.Sym(f.symOf(r, model.SymMethod, name))
	ref := f.typed(f.b.Ops().FuncRef(f.head(e, r.typ, typedOpen), model.FuncRefMethod, sym, model.NoOp), r.typ)
	return callee{v: ref, recv: recv, prov: typedOpen, decl: r.decl, sure: f.nonNullish(recv), cls: "method typed", fds: r.fds, sigs: r.sigs}
}

// missingTypeReason is why a value of type t has no established member: a type declared by a module of a failed
// dependency unit carries the failure's reason; any other, MissingType.
func (f *fn) missingTypeReason(t model.TypeIx) model.Reason {
	if sp, ok := f.tb.specs[f.reduce(t)]; ok && sp.Sym != model.NoSym {
		if r, failed := f.g.sc.failed[f.tb.syms[sp.Sym].Pkg]; failed {
			return r
		}
	}
	return model.ReasonMissingType
}

// codeOf is what a call of module member sym, established as p, runs: the closure that a constant holds for good
// (export const f = () => …), as for an import of its name (importCallee), else sym.
func (f *fn) codeOf(sym translate.SymSpec, p model.Provenance) translate.SymSpec {
	if c, ok := f.heldBy[sym]; ok && typedBy(sym, p) {
		return c
	}
	return sym
}

// variableOf reports whether sym, established as p, is a variable that a module of the repository declares with its code: a call of it runs
// what the variable holds, which is read from it like any other value (a function that a condition chooses, one assigned later, a call's
// result), and no function of that name.
func (f *fn) variableOf(sym translate.SymSpec, p model.Provenance) bool {
	return sym.Kind == model.SymGlobal && p.Compl == model.CompletenessExact && repositoryPkg(sym.Pkg) && !isDeclarationFile(sym.Pkg) && !f.g.p.libraryModule(sym.Pkg)
}

// heldMember is the closure member name of the object literal a const module binding (of this module or imported)
// holds for good is made by, when obj names such a binding (heldMembers).
func (f *fn) heldMember(obj nid, name string) (translate.SymSpec, bool) {
	s := f.s
	if s.k(obj) != "identifier" {
		return translate.SymSpec{}, false
	}
	rf, ok := f.refOf(obj)
	if !ok || rf.dynamic || rf.kind != refBinding || !f.m.isGlobal(rf.binding) {
		return translate.SymSpec{}, false
	}
	pl := f.globalPlace(rf.binding)
	switch {
	case pl.kind == plImport && typedBy(pl.sym, pl.prov) && name != "":
		c, ok := pl.held[name]
		return c, ok
	case pl.kind == plGlobal && pl.decl >= 0 && !pl.member:
		if cd, ok := f.m.heldMembers(pl.decl)[name]; ok {
			return f.m.closureRef(cd), true
		}
	}
	return translate.SymSpec{}, false
}

// staticCallee is a named callee that is a declaration: a function declaration, a module const bound to a
// function value, an import, an environment global (none rewritten); a local function nothing rewrites is a
// function value proven a function.
func (f *fn) staticCallee(e nid) (callee, bool) {
	rf, ok := f.refOf(e)
	if !ok {
		return callee{}, false
	}
	if rf.kind == refGlobal {
		if rf.name == "undefined" {
			return callee{}, false
		}
		f.row(rIdentifier)
		sym := f.globalValue(rf.name)
		t, fds := f.valueOf(sym)
		sym.Kind = model.SymFunction
		// Also inside a scope a direct eval or a with makes dynamic (eval(x) itself: its own callee reference is in
		// the scope it makes dynamic): an environment global is read there as envGlobal reads it, by its name.
		p := f.globalProv(rf.name)
		return callee{v: f.funcRef(sym, t, p, e), recv: model.NoOp, prov: p, decl: -1, sure: true, unrun: unrun(sym, p), cls: "static", fds: fds}, true
	}
	if rf.dynamic {
		return callee{}, false
	}
	if rf.kind != refBinding {
		return callee{}, false
	}
	bd := &f.m.b.binds[rf.binding]
	pl := f.readPlace(rf.binding)
	switch pl.kind {
	case plImport:
		f.row(rIdentifier)
		return f.importCallee(pl, e), true
	case plGlobal:
		if bd.written {
			return callee{}, false
		}
		d := pl.decl
		if bd.kind == bConst {
			d = f.closureOf(rf.binding)
		}
		if d < 0 || f.m.decls[d].kind != model.DeclCallable {
			return f.destructuredMember(rf.binding, e)
		}
		f.row(rIdentifier)
		sym := symOf(f.m.path, &f.m.decls[d])
		if f.m.decls[d].sub == uint8(model.CallableClosure) {
			sym = f.m.closureRef(d) // a const binding's arrow: the closure it holds, as link names closures
		}
		return callee{v: f.funcRef(sym, f.w.declType(d), syntaxExact, e), recv: model.NoOp,
			prov: syntaxExact, decl: d, sure: true, cls: "static"}, true
	case plLocal, plCapture:
		if bd.written || bd.kind != bFunction && bd.kind != bConst && bd.kind != bParam {
			return callee{}, false
		}
		if bd.kind == bParam || bd.kind == bConst && f.closureOf(rf.binding) < 0 {
			return f.destructuredMember(rf.binding, e)
		}
		v := f.ident(e)
		return callee{v: v, recv: model.NoOp, prov: syntaxExact, decl: -1, sure: true, cls: "function value"}, true
	case plClass:
	}
	return callee{}, false
}

// requireResolve is the value of call n when it is require.resolve('m') of the environment's require (its header
// fact, resolved as a require of m is): the path of the module m names, as a module reference — a read of that
// module's namespace value, typed string — so what is handed the path (a loader: Temporal's workflowsPath) names the
// module, whose exports a registration then reads (link registeredModule). Exact when the specifier resolves to a
// module of the run, Open (MissingDependency) otherwise. ok false for any other call.
func (f *fn) requireResolve(n nid) (model.ValIx, bool) {
	s := f.s
	fn := s.unwrapParens(s.child(n, "function"))
	if s.k(fn) != "member_expression" || s.child(fn, "optional_chain") != noNode {
		return 0, false
	}
	obj := s.child(fn, "object")
	if s.k(obj) != "identifier" || s.text(obj) != "require" || propName(s, fn) != "resolve" {
		return 0, false
	}
	if rf, ok := f.refOf(obj); !ok || rf.kind != refGlobal || rf.dynamic {
		return 0, false // a require the module binds: no fact of the environment's resolution
	}
	for k, fc := range f.m.h.Facts {
		if fc.Form != formRequireResolve || fc.Start != s.start[n] || fc.End != s.end[n] {
			continue
		}
		f.row(rRequireResolve)
		sc := f.g.sc
		p := resolvedExact
		if o := sc.p.res[sc.u.config][f.m.file][k]; len(o.alts) == 0 {
			p = resolvedOpen(model.ReasonMissingDependency)
		}
		t := f.str()
		sym := f.tb.Sym(translate.SymSpec{Kind: model.SymPackage, Pkg: sc.factModule(f.m, k)})
		return f.typed(f.b.Ops().GlobalRead(f.head(n, t, p), sym), t), true
	}
	return 0, false
}

// interfaceMethod reports member r a method an interface declares: which function a value of it is, the objects of the
// interface's shape say.
func (f *fn) interfaceMethod(r mlook) bool {
	if !r.method {
		return false
	}
	if r.decl >= 0 {
		return f.m.decls[r.decl].sub == uint8(model.CallableInterfaceMethod)
	}
	return len(r.fds) > 0 && r.fds[0].kind() == model.DeclCallable && model.CallableKind(r.fds[0].sub()) == model.CallableInterfaceMethod
}

// destructuredMember is the callee of a call of const or parameter binding b, when an object pattern binds it to member
// name of a value of a library's declared type (const { greet } = proxyActivities<…>(…), no default), or, inside a
// function, to a method an interface of the repository declares (const { take } = store): that member of the type, as the member call x.name names it (Typed, Open: the run time does not check the declared
// type), so the library's rule of the member applies; called with no receiver (a destructured member's this is
// undefined). The binding is read where it is bound, never rewritten (a const). Any other binding is no static
// callee: a function value.
func (f *fn) destructuredMember(b int, e nid) (callee, bool) {
	bd := &f.m.b.binds[b]
	if bd.kind != bConst && bd.kind != bParam || bd.written {
		return callee{}, false
	}
	st, pat, ok := f.patternStep(bd.node)
	if !ok || st.member == "" || st.dflt {
		return callee{}, false
	}
	of := f.patternType(pat, &sctx{bodies: !f.m.isGlobal(b)}) // a pattern inside another
	if _, _, nested := f.patternStep(pat); !nested {
		of = f.patternRoot(pat, &sctx{bodies: !f.m.isGlobal(b)})
	}
	r := f.lookup(of, st.member)
	if !r.ok || r.accessor || r.pkg == "" || repositoryPkg(r.pkg) && !f.g.p.libraryModule(r.pkg) && (f.m.isGlobal(b) || !f.interfaceMethod(r)) {
		return callee{}, false
	}
	f.row(rIdentifier)
	sym := f.tb.Sym(f.symOf(r, model.SymMethod, st.member))
	ref := f.typed(f.b.Ops().FuncRef(f.head(e, r.typ, typedOpen), model.FuncRefMethod, sym, model.NoOp), r.typ)
	return callee{v: ref, recv: model.NoOp, prov: typedOpen, decl: r.decl, cls: "destructured member", fds: r.fds, sigs: r.sigs}, true
}

// importCallee is the imported value pl as a callee (an import binding, or a require call in place): its declaring
// identity, or the closure an imported const binding holds.
func (f *fn) importCallee(pl place, e nid) callee {
	if pl.module && pl.sym.Kind == model.SymPackage {
		// a call of what require('m') gives, the module's value, where its declarations establish no function: the
		// module's default export is called (the value a default import of the CommonJS module names), by its
		// identity when established, else as the code spells it with the reason it is not (Open)
		if t, ok := f.g.sc.resolve(pl.sym.Pkg, "default", map[resolveKey]bool{}); ok && t.sym.Kind != model.SymPackage {
			if pl.prov.Compl == model.CompletenessExact || t.outcome != exExact {
				pl.prov = t.prov() // else open as the module is
			}
			pl.sym, pl.held = t.sym, t.held
		}
	}
	t, fds := f.importValue(pl)
	sym := pl.sym
	if c, ok := pl.held[""]; ok && typedBy(pl.sym, pl.prov) {
		sym = c // the closure the imported const binding holds
	} else if f.variableOf(sym, pl.prov) && f.s.k(f.s.unwrapParens(e)) == "identifier" {
		return callee{v: f.ident(e), recv: model.NoOp, prov: pl.prov, decl: -1, sure: true, cls: "imported variable", fds: fds}
	}
	return callee{v: f.funcRef(sym, t, pl.prov, e), recv: model.NoOp, prov: pl.prov, decl: -1, sure: true, unrun: unrun(pl.sym, pl.prov), cls: "static", fds: fds}
}

// requirePlace is the import place of a require call in place (require('m')(…), require('m').f(…),
// createRequire(import.meta.url)('m')): the module's value, as a module-level `const x = require('m')` binds it
// (globalPlace), when n is a require call the header recorded with a literal specifier and the function it calls is
// the module's require — the global require where nothing binds the name, the module's own (ownRequireBinding), a
// const holding the module's own (req('m'), ownRequireBinding), or node:module's createRequire of import.meta.url. k
// is the call's header fact.
func (f *fn) requirePlace(n nid) (place, int, bool) {
	s, m := f.s, f.m
	if s.k(n) != "call_expression" {
		return place{}, -1, false
	}
	k := m.requireFact(n)
	if k < 0 {
		return place{}, -1, false
	}
	fc := m.h.Facts[k]
	id := s.unwrapParens(s.child(n, "function"))
	if fc.Created {
		id = s.child(id, "function")
	}
	rf, ok := f.refOf(id)
	if !ok || (rf.dynamic && rf.kind != refGlobal) { // an environment global is read by its name in a dynamic scope too (staticCallee)
		return place{}, -1, false
	}
	switch {
	case fc.Created:
		b, bound := m.b.moduleBinding(s.text(id), spValue)
		ok = rf.kind == refBinding && bound && rf.binding == b && m.nodeCreateRequire(s.text(id))
	case fc.Maker != "":
		b, bound := m.b.moduleBinding(fc.Maker, spValue)
		ok = rf.kind == refBinding && bound && rf.binding == b && m.ownRequireBinding(b)
	case rf.kind == refGlobal:
		ok = true
	default:
		b, bound := m.b.moduleBinding("require", spValue)
		ok = rf.kind == refBinding && bound && rf.binding == b && m.ownRequire
	}
	if !ok {
		return place{}, -1, false
	}
	t := f.w.importNamed(k, "module")
	return place{kind: plImport, sym: t.sym, prov: t.prov(), decl: -1, held: t.held, module: true}, k, true
}

// closureOf is the closure declaration a const binding's declarator is initialised with (-1: none).
func (f *fn) closureOf(b int) int { return f.m.closureOfBinding(b) }

// resultOf is the type a call of callable declaration d yields: its declared result (a type guard's is a
// boolean, an assertion's void), not established when undeclared.
func (f *fn) resultOf(d int) model.TypeIx {
	for j := d + 1; j < len(f.m.decls) && f.m.decls[j].parent == d; j++ {
		r := &f.m.decls[j]
		if r.kind != model.DeclResult {
			continue
		}
		switch model.ResultKind(r.sub) {
		case model.ResultTypeGuard:
			return f.boolean()
		case model.ResultAssertion:
			return f.basic(model.BasicVoid)
		case model.ResultInvalid, model.ResultUnnamed, model.ResultNamed:
		}
		if r.typ == tyNone {
			return f.unknown()
		}
		return f.w.declType(j)
	}
	if sp, ok := f.tb.specs[f.w.declType(d)]; ok && sp.Kind == model.TypeFunc {
		for _, mem := range sp.Members {
			if mem.Kind == model.MemberResult {
				return mem.Type
			}
		}
	}
	return f.unknown()
}

// libraryModule reports whether module path is a library file of the run: a package's declarations read from its
// source, whose identity is the file's path as a repository module's is.
func (p *plan) libraryModule(path string) bool {
	f, ok := p.byPath[path]
	return ok && p.isLibrary(f)
}

// repositoryPkg reports whether a member's declaring package is one of the run's modules: a named type of a file,
// not the Standard types (globalThis, node:…) or a stub's declarations (npm:…), nor a type literal no declaration
// names (""). A library file is one too (libraryModule tells it from the repository's own).
func repositoryPkg(pkg string) bool {
	return pkg != "" && pkg != "globalThis" && !strings.HasPrefix(pkg, "node:") && !strings.HasPrefix(pkg, "npm:")
}
