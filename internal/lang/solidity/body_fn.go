package solidity

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// translate builds the task's body: a callable's receiver, parameters and zeroed named results, a constructor's
// prologue (its contract's state-variable initialisers), its block and the return its end falls into; the
// file's initialiser (each constant's value stored to it).
func (x *bx) translate() (*model.Body, error) {
	x.push()
	x.b.Start(x.b.Block())
	tk := x.tk
	switch tk.kind {
	case taskInit:
		for _, in := range tk.inits {
			x.initialise(in)
		}
		x.b.Ops().Return(model.Site{}, syn)
	case taskBases:
		n, ok := x.node(tk.start, tk.end)
		if !ok {
			return nil, fmt.Errorf("no syntax at offset %d", tk.start)
		}
		x.receiver(n)
		x.b.Ops().Return(x.site(n), syn, x.isArgValues(n)...)
	case taskGetter:
		n, ok := x.node(tk.start, tk.end)
		if !ok {
			return nil, fmt.Errorf("no syntax at offset %d", tk.start)
		}
		x.getterBody(n)
	case taskInits, taskCtor:
		n, ok := x.node(tk.start, tk.end)
		if !ok {
			return nil, fmt.Errorf("no syntax at offset %d", tk.start)
		}
		x.receiver(n)
		for _, in := range tk.inits {
			x.initialise(in)
		}
		if tk.callSuper {
			x.callSuper(n)
		}
		if tk.callInits {
			x.callInits(n)
		}
		x.b.Ops().Return(x.site(n), syn)
	case taskCallable:
		n, ok := x.node(tk.start, tk.end)
		if !ok {
			return nil, fmt.Errorf("no syntax at offset %d", tk.start)
		}
		x.receiver(n)
		x.params(n)
		if tk.callSuper {
			x.callSuper(n)
		}
		if tk.callInits {
			x.callInits(n)
		}
		body, ok := n.Field(x.fl.body)
		if !ok {
			return nil, fmt.Errorf("no body at offset %d", tk.start)
		}
		if tk.steps > 0 {
			x.runModifier(0) // the chain: modifier 1, whose `_` runs the rest
		} else {
			x.roots = append(x.roots, body)
			x.block(body)
		}
		if x.b.Live() {
			x.returnResults(x.closing(body))
		}
	}
	x.pop()
	if x.err != nil {
		return nil, x.err
	}
	return x.b.Finish()
}

// closing is a block's closing brace: the anchor of the return its end falls into.
func (x *bx) closing(n treesitter.Node) treesitter.Node {
	for i := n.ChildCount() - 1; i >= 0; i-- {
		if c, ok := n.Child(i); ok && !c.IsNamed() && x.w.kind(c) == "}" {
			return c
		}
	}
	return n
}

// callInits calls the contract's <init> on this (its state-variable initialisers), before the constructor's own code:
// a call the language makes (implicit), resolved Exact.
func (x *bx) callInits(n treesitter.Node) {
	this := x.typedV(x.b.Ops().Use(x.head(n, x.this.t), x.this.ix), x.this.t)
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(x.f), Recv: x.tk.contract, Name: initName})
	fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(n), Prov: resolved, Type: x.p.intern(&st{k: kFunc}, x.b)},
		model.FuncRefMethod, sym, model.NoOp)
	h := x.head(n, tVoid)
	h.Prov, h.Flags = resolved, model.OpImplicit
	x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, this), tVoid)
}

// receiver defines `this`, a reference to the instance a contract's member runs on (the declarations' Param.Receiver):
// the instance's storage persists across calls, so entering a member writes none of it, and address(this) is the
// reference's value, never a read of the storage.
func (x *bx) receiver(n treesitter.Node) {
	if x.tk.ckind != declContract && x.tk.ckind != declAbstract {
		return
	}
	t := &st{k: kUser, ref: typeRef{file: x.f, name: x.tk.contract, kind: x.tk.ckind}, inst: true}
	l := x.bind("this", t, model.LocalReceiver, n)
	x.this = &l
	h := x.head(n, t)
	h.Flags |= model.OpInstance // the contract's one storage instance every member and constructor runs on
	x.typedV(x.b.Ops().Param(h, model.ParamReceiver, l.ix, 0), t)
}

// params defines the parameters (each a Param op defining its slot; an unnamed one a temporary) and the results:
// a named result is a variable that starts at zero (Solidity documentation, "Return Variables").
func (x *bx) params(n treesitter.Node) {
	pos := 0
	for _, c := range x.named(n) {
		switch x.w.kind(c) {
		case "parameter":
			t := x.declType(c)
			name := ""
			if nm, ok := c.Field(x.fl.name); ok {
				name = x.w.text(nm)
			}
			role := model.LocalParam
			if name == "" {
				role = model.LocalTemp
			}
			l := x.bind(name, t, role, c)
			x.typedV(x.b.Ops().Param(x.head(c, t), model.ParamPositional, l.ix, uint32(pos)), t)
			pos++
		case "return_type_definition":
			for _, r := range x.named(c) {
				if x.w.kind(r) != "parameter" {
					continue
				}
				t := x.declType(r)
				x.result = append(x.result, t)
				nm, ok := r.Field(x.fl.name)
				if !ok && x.tk.steps == 0 {
					x.res = append(x.res, nil)
					continue
				}
				var l local
				if ok {
					l = x.bind(x.w.text(nm), t, model.LocalResult, r)
					x.resKeys = append(x.resKeys, x.w.text(nm))
				} else { // a modified callable's unnamed result: a cell its body proper writes
					l = local{ix: x.b.Local(nil, "", x.p.intern(t, x.b), model.LocalTemp, x.site(r)), t: t}
					key := resultKey(len(x.result) - 1)
					x.scopes[len(x.scopes)-1][key] = l
					x.resKeys = append(x.resKeys, key)
				}
				z := x.fresh(r, t)
				x.b.Ops().Define(x.stmt(r, syn), model.AssignCopy, l.ix, z)
				x.res = append(x.res, &l)
			}
		}
	}
	if x.tk.fn == fnModifier && x.tk.kind == taskCallable { // the continuation: what its `_` calls
		l := x.bind(placeholder, tCont, model.LocalParam, n)
		x.typedV(x.b.Ops().Param(x.head(n, tCont), model.ParamPositional, l.ix, uint32(pos)), tCont)
	}
}

// declType is the type a parameter or variable declaration writes, with its data location.
func (x *bx) declType(n treesitter.Node) *st {
	loc := ""
	for i := range n.ChildCount() {
		if c, _ := n.Child(i); !c.IsNamed() && locations[x.w.kind(c)] != 0 {
			loc = x.w.kind(c)
		}
	}
	tn, ok := n.Field(x.fl.typ)
	if !ok {
		return &st{k: kUnres, name: "?", why: model.ReasonParseRecovery}
	}
	return x.typeNode(tn, loc, n)
}

// typeNode resolves a written type in the body's scope; a name that does not resolve gets its unresolved record.
func (x *bx) typeNode(tn treesitter.Node, loc string, at treesitter.Node) *st {
	te, err := x.w.typeOf(tn)
	if err != nil {
		return &st{k: kUnres, name: x.w.text(tn), why: model.ReasonParseRecovery}
	}
	t := x.p.stOf(te, x.f, x.tk.contract, loc)
	x.noteUnresolved(t, at)
	return t
}

// noteUnresolved writes the unresolved record of a type that does not resolve (once per type node).
func (x *bx) noteUnresolved(t *st, at treesitter.Node) {
	if t == nil || t.k != kUnres || t.why == model.ReasonParseRecovery {
		return
	}
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: t.unres, Name: t.name})
	x.b.Unresolved(model.UnresolvedType, t.name, t.why, x.site(at), sym, model.NoOp)
}

// returnResults returns the named results' values (a bare return, or the end of the body): a named result's
// variable, an unnamed one's zero.
func (x *bx) returnResults(at treesitter.Node) {
	vals := make([]model.ValIx, len(x.result))
	for i, t := range x.result {
		if l := x.res[i]; l != nil {
			vals[i] = x.typedV(x.b.Ops().Use(x.head(at, t), l.ix), t)
		} else {
			vals[i] = x.typedV(x.b.Ops().Zero(x.head(at, t)), t)
		}
	}
	x.b.Ops().Return(x.site(at), syn, vals...)
}

// initialise translates one initialiser: a state variable's value stored to its field of the instance (the
// constructor's prologue), or a constant's value stored to the constant (the file's initialiser).
func (x *bx) initialise(in initSrc) {
	n, ok := x.node(in.start, in.end)
	if !ok {
		x.fail("no syntax for the initialiser of %s", in.name)
		return
	}
	if in.zero {
		// a state variable with no initialiser starts as its type's zero: the write that states the instance's
		// initial value of it, at its declaration
		t := x.declType(n).withLoc("storage")
		tv := x.typedV(x.b.Ops().Use(x.head(n, x.this.t), x.this.ix), x.this.t)
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(x.f), Recv: in.owner, Name: in.name})
		zero := x.typedV(x.b.Ops().Zero(x.head(n, t)), t)
		x.b.Ops().FieldWrite(x.stmt(n, syn), semantics(t, t, false), tv, sym, zero)
		return
	}
	val, ok := n.Field(x.fl.value)
	if !ok {
		return
	}
	x.roots = append(x.roots, val)
	t := x.declType(n)
	if val.HasError() {
		x.gapValue(val) // an initialiser the parser could not read: nothing is stored
		return
	}
	if in.constant {
		v := x.exprWant(val, t)
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymConstant, Pkg: x.p.pkg(x.f), Recv: in.owner, Name: in.name})
		x.b.Ops().GlobalWrite(x.stmt(n, syn), semantics(t, nil, false), sym, v)
		return
	}
	t = t.withLoc("storage")
	v := x.exprWant(val, t)
	tv := x.typedV(x.b.Ops().Use(x.head(n, x.this.t), x.this.ix), x.this.t)
	sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(x.f), Recv: in.owner, Name: in.name})
	x.b.Ops().FieldWrite(x.stmt(n, syn), semantics(t, x.typeOf(v), false), tv, sym, v)
}
