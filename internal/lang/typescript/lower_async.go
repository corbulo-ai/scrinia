package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Async callables and await. An async callable runs eagerly, synchronously up
// to its first await (UnitAsyncLazy is not set). What it returns is a promise: every return resolves the promise
// with the returned value (%Promise%.resolve: a thenable is adopted), and a throw anywhere in the body, its
// parameter initialisers included, rejects it (%Promise%.reject), so calling an async callable never raises in the
// caller. The body is translated so: a protected region whose head is the entry block covers the whole body, its
// handler catches the value in flight and returns a rejected promise; every return returns the promise resolve
// made. An async generator is a generator (its calls run nothing; lower_iter.go) and is not wrapped.

// promiseIntrinsic is the %Promise% intrinsic's static member name: the callee an async return or rejection calls
// (the catalogue key of Promise.resolve and Promise.reject). It is the intrinsic, not
// whatever the global Promise holds, so it is resolved Exact and takes no receiver.
func promiseIntrinsic(name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymMethod, Pkg: "globalThis", Recv: "PromiseConstructor", Name: name}
}

// promiseSym is the global Promise interface.
var promiseSym = translate.SymSpec{Kind: model.SymType, Pkg: "globalThis", Name: "Promise"}

// isAsync reports a callable whose calls return a promise its body settles: async and not a generator.
func (f *fn) isAsync() bool {
	fl := f.m.decls[f.decl].flags
	return f.kind != model.CallablePackageInit && fl&model.DeclAsync != 0 && fl&model.DeclGenerator == 0
}

// asyncBegin opens the async region before the entry block is filled: the entry block is its head, and every block
// reserved while it is pending is protected by it. It returns the region (-1 for a callable that is not async).
func (f *fn) asyncBegin() int {
	if !f.isAsync() {
		return -1
	}
	r := f.newTry(-1, f.node)
	f.tries[r].head, f.tries[r].implicit = f.b.Current(), true
	f.inTry[f.b.Current()] = r
	f.prot = r
	return r
}

// asyncEnd adds the async region's handler: the value a throw raised rejects the promise the call returned.
func (f *fn) asyncEnd(r int) {
	if r < 0 {
		return
	}
	f.prot = -1
	hb := f.blockIn(-1)
	f.tries[r].handler = hb
	f.b.Start(hb)
	x := f.typed(f.b.Ops().Catch(f.head(f.node, f.unknown(), syntaxExact)), f.unknown())
	p := f.settle(f.node, "reject", x, f.unknown())
	f.b.Ops().Return(f.site(f.node), syntaxExact, p)
}

// retValue is the value a return of v returns: v itself, or in an async callable the promise resolved with v.
func (f *fn) retValue(n nid, v model.ValIx) model.ValIx {
	if !f.isAsync() {
		return v
	}
	return f.settle(n, "resolve", v, f.vt[v])
}

// settle calls the %Promise% intrinsic's resolve or reject with v: a promise of elem.
func (f *fn) settle(n nid, name string, v model.ValIx, elem model.TypeIx) model.ValIx {
	pt := f.promiseOf(elem)
	ref := f.typed(f.b.Ops().FuncRef(f.head(n, f.unknown(), resolvedExact), model.FuncRefMethod, f.tb.Sym(promiseIntrinsic(name)), model.NoOp), f.unknown())
	return f.typed(f.b.Ops().Call(f.head(n, pt, resolvedExact), model.CallPlain, ref, model.NoOp, v), pt)
}

// promiseOf is the type Promise<elem>.
func (f *fn) promiseOf(elem model.TypeIx) model.TypeIx {
	t := spec(model.TypeInstance)
	t.Sym = f.tb.Sym(promiseSym)
	t.Members = []model.MemberSpec{f.w.member(model.MemberTypeArg, "", elem, 0)}
	return f.tb.Type(t)
}

// awaited is the type await yields for a value of type t (ECMA-262 Await, TypeScript's Awaited<T>): a promise's
// (Promise or PromiseLike) fulfilled value, unwrapped while it is itself a promise; a primitive itself; ok is false
// when t is neither (a value whose then is not known). Nested promises are unwrapped as deep as they are written: each
// step takes the promise's type argument, a part of the type.
func (f *fn) awaited(t model.TypeIx) (model.TypeIx, bool) {
	unwrapped := false
	for {
		sp, ok := f.tb.specs[t]
		if !ok {
			return f.unknown(), false
		}
		if sp.Kind == model.TypeInstance && len(sp.Members) > 0 {
			if s := f.tb.syms[sp.Sym]; s.Pkg == "globalThis" && s.Recv == "" && (s.Name == "Promise" || s.Name == "PromiseLike") {
				t, unwrapped = sp.Members[0].Type, true
				continue
			}
		}
		if unwrapped {
			return t, f.established(t)
		}
		if sp.Kind == model.TypeBasic {
			return t, primitives[sp.Basic]
		}
		return f.unknown(), false
	}
}

// await is await e (ECMA-262 Await): a suspension point (other code runs meanwhile) that yields the fulfilled
// value and raises the rejection (a may-raise site, stored on the protecting region). Awaiting a value the code
// makes a primitive runs no code of the program; awaiting any other value may call its then (a thenable: Overloadable). A value of a declared promise type yields its element type, resting on that type
// (Typed, Open, UncheckedType); a value of no established type yields a value of none (Open, MissingType).
func (f *fn) await(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	operand := lastChild(s, n)
	v := f.expr(operand)
	if f.nativePromise(operand) {
		t, _ := f.awaited(f.vt[v])
		return f.typed(f.b.Ops().Await(f.head(n, t, syntaxExact), v), t)
	}
	return f.awaitValue(n, v)
}

// awaitValue awaits v at n.
func (f *fn) awaitValue(n nid, v model.ValIx) model.ValIx {
	if f.provenPrimitive(v) {
		return f.typed(f.b.Ops().Await(f.head(n, f.vt[v], syntaxExact), v), f.vt[v])
	}
	t, ok := f.awaited(f.vt[v])
	p := typedOpen // a primitive only by its declared type: a thenable may stand behind it
	if !ok {
		p = syntaxOpen(model.ReasonMissingType) // the operand's type is not established: whether it is a thenable is not
	}
	h := f.head(n, t, p)
	h.Flags = model.OpOverloadable
	return f.typed(f.b.Ops().Await(h, v), t)
}

// nativePromise reports an operand proven a promise of the language's own (awaiting it runs no code of the
// program): a static call of an async callable the file declares, whose body returns the promise it settles.
func (f *fn) nativePromise(operand nid) bool {
	c := f.lastC
	if c.n != f.s.unwrapParens(operand) || c.c.decl < 0 || !c.c.sure || c.c.prov != syntaxExact || c.c.recv != model.NoOp {
		return false
	}
	fl := f.m.decls[c.c.decl].flags
	return fl&model.DeclAsync != 0 && fl&model.DeclGenerator == 0
}
