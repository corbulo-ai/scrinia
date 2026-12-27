package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// isUsing reports a using or await using declaration (using_declaration in every grammar).
func (f *fn) isUsing(n nid) bool { return f.s.k(n) == "using_declaration" }

// usingRest translates a using declaration and the rest of its statement list: each name is defined, and the rest
// is protected by a finaliser region whose cleanup disposes the names in reverse order (ECMA-262
// DisposeResources): inline before every normal exit, and in the finaliser block on the exceptional path.
func (f *fn) usingRest(n nid, rest []nid) {
	s := f.s
	f.ensure()
	var binds []int
	async := false
	f.kindRow(n)
	async = s.token(n, "await")
	for _, d := range s.children(n) {
		if s.k(d) != "variable_declarator" {
			continue
		}
		f.kindRow(d)
		v := f.expr(s.child(d, "value"))
		binds = append(binds, f.defineName(s.child(d, "name"), v)...)
	}
	outer := f.prot
	r := f.newTry(outer, n)
	head, fb := f.blockIn(r), f.blockIn(outer)
	f.tries[r].head, f.tries[r].finally = head, fb
	cleanup := func() {
		for i := len(binds) - 1; i >= 0; i-- {
			f.dispose(n, binds[i], async)
		}
	}
	f.push(frame{kind: frCleanup, cleanup: cleanup})
	f.frames[len(f.frames)-1].prot = outer
	f.jump(n, model.EdgeCNext, head)
	f.prot = r
	f.b.Start(head)
	f.stmts(rest)
	after := model.NoBlock
	if f.b.Live() {
		after = f.blockIn(outer)
		f.jump(n, model.EdgeCNext, after)
	}
	f.frames = f.frames[:len(f.frames)-1]
	f.prot = outer
	f.b.Start(fb)
	x := f.typed(f.b.Ops().Catch(f.head(n, f.unknown(), syntaxExact)), f.unknown())
	cleanup()
	f.b.Ops().Panic(f.site(n), syntaxExact, x)
	f.tries[r].after = after
	if after != model.NoBlock {
		f.b.Start(after)
		cleanup()
	}
}

// defineName defines the names a using declaration binds to v (one identifier, or a pattern's names) and returns
// their bindings.
func (f *fn) defineName(name nid, v model.ValIx) []int {
	s := f.s
	if b, ok := f.m.b.bindAt[name]; ok && s.k(name) == "identifier" {
		f.writeBinding(b, v, name, true)
		return []int{b}
	}
	f.bindPattern(name, v, bindDefine)
	var out []int
	for _, id := range (&binder{s: s}).patternNames(name) {
		if b, ok := f.m.b.bindAt[id]; ok {
			out = append(out, b)
		}
	}
	return out
}

// dispose calls binding b's [Symbol.dispose]() (or awaits its [Symbol.asyncDispose]()) unless it holds null or
// undefined. The member read is the language's own (Implicit); its declaring type is the lib interface
// Disposable (AsyncDisposable), which the using declaration requires of the value (Typed, Open).
func (f *fn) dispose(n nid, b int, async bool) {
	v := f.readBinding(b, n)
	null := f.nullLit(n)
	t := f.typed(f.b.Ops().Operator(f.head(n, f.boolean(), syntaxExact), model.OperatorLooseEq, v, null), f.boolean())
	disp, cont := f.block(), f.block()
	f.branch(n, t, cont, disp)
	f.b.Start(disp)
	iface, member := "Disposable", "[Symbol.dispose]"
	if async {
		iface, member = "AsyncDisposable", "[Symbol.asyncDispose]"
	}
	sym := f.tb.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: "globalThis", Recv: iface, Name: member})
	h := f.head(n, f.unknown(), typedOpen)
	h.Flags = model.OpImplicit
	m := f.typed(f.b.Ops().FieldRead(h, v, sym), f.unknown())
	call := f.typed(f.b.Ops().Call(f.headMarks(n, f.unknown(), typedOpen, model.PanicNilDeref), model.CallPlain, m, v), f.unknown())
	if async {
		f.awaitValue(n, call)
	}
	f.jump(n, model.EdgeCNext, cont)
	f.b.Start(cont)
}

// readBinding reads binding b (a using declaration's name) at n.
func (f *fn) readBinding(b int, n nid) model.ValIx {
	pl := f.placeOf(b)
	switch pl.kind {
	case plLocal, plCapture:
		if f.m.objectless(b) {
			return f.opaqueValue(rEnumDeclaration, model.ReasonTypeCheckError, n)
		}
		return f.use(n, f.slot(pl.key, n), 0, syntaxExact)
	case plGlobal, plImport, plClass:
	}
	t := f.bindingType(b)
	if pl.member {
		return f.nsMemberRead(n, pl, t)
	}
	return f.typed(f.b.Ops().GlobalRead(f.head(n, t, pl.prov), f.tb.Sym(pl.sym)), t)
}

// nullLit is the null value.
func (f *fn) nullLit(n nid) model.ValIx {
	t := f.basic(model.BasicUntypedNil)
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitNil, 0, ""), model.NoSym), t)
}
