package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// family is std's Result or Option.
type family uint8

const (
	familyNone family = iota
	familyResult
	familyOption
)

// familyOf is the std family a type is.
func (x *bx) familyOf(t *rt) family {
	switch s := t.symOfT(); {
	case x.isItem(s, "result::Result"):
		return familyResult
	case x.isItem(s, "option::Option"):
		return familyOption
	}
	return familyNone
}

// try is e?: e's Err (or None) variant is tested; on it, the payload is converted by From::from — the impl of
// From<E> for the callable's error type, found among the impls the unit reads (the program's, std's identity
// impl<T> From<T> for T) — and returned as Err (None is returned as None); otherwise the expression's value is the
// Ok (Some) payload. Which family e is comes from e's type, else from the callable's declared result; neither
// known: the operator's control is opaque (MissingType).
func (x *bx) try(n treesitter.Node) model.ValIx {
	c := x.nth(n, 0)
	v := x.expr(c)
	vt := x.expand(x.typeOf(v))
	res := x.expand(x.result)
	fam := x.familyOf(vt)
	if fam == familyNone {
		fam = x.familyOf(res)
		vt = nil
	}
	fail, good := "result::Result::Err", "result::Result::Ok"
	if fam == familyOption {
		fail, good = "option::Option::None", "option::Option::Some"
	}
	fe, okF := x.item(fail)
	ge, okG := x.item(good)
	if fam == familyNone || !okF || !okG {
		return x.opaque(n, model.ReasonMissingType, x.rowOfNode(n))
	}
	errB, okB := x.b.Block(), x.b.Block()
	bt := basicT(model.BasicBool, 0)
	fo, _ := x.ownerOf(fe, vt)
	test := x.typedV(x.b.Ops().TypeAssert(x.headP(n, bt, fo.prov), model.AssertTest, v, intern(fo.t, x.b)), bt)
	x.b.Ops().Branch(x.site(n), syn, test, errB, okB)
	x.start(errB)
	ro, _ := x.ownerOf(fe, res)
	out := x.typedV(x.b.Ops().ConstructObject(x.headP(n, ro.t, ro.prov), model.ObjectValue), ro.t)
	if fam == familyResult {
		bind := x.typedV(x.b.Ops().TypeAssert(x.headP(n, fo.t, fo.prov), model.AssertCaseBind, v, intern(fo.t, x.b)), fo.t)
		et := x.fieldTypeOf(fo, "0", fo.t)
		e := x.typedV(x.b.Ops().FieldRead(x.headP(n, et, fo.prov), bind, x.b.Sym(fieldSym(fo.crate, fo.key, "0"))), et)
		target := x.fieldTypeOf(ro, "0", ro.t)
		conv := x.fromCall(n, e, et, target)
		x.b.Ops().FieldWrite(x.stmt(n, ro.prov), x.semantics(target), out, x.b.Sym(fieldSym(ro.crate, ro.key, "0")), conv)
	}
	x.dropsFrom(0, n)
	x.b.Ops().Return(x.site(n), syn, out)
	x.start(okB)
	g, _ := x.ownerOf(ge, vt)
	bind := x.typedV(x.b.Ops().TypeAssert(x.headP(n, g.t, g.prov), model.AssertCaseBind, v, intern(g.t, x.b)), g.t)
	pt := x.fieldTypeOf(g, "0", g.t)
	return x.typedV(x.b.Ops().FieldRead(x.headP(n, pt, g.prov), bind, x.b.Sym(fieldSym(g.crate, g.key, "0"))), pt)
}

// fromCall is `?`'s conversion of the error e (of type from) to the callable's error type to: an implicit call of
// the From<from> impl for to that the unit reads (Exact; through a stub at an assumed version Open StubVersion);
// when no impl is found (an unknown type, a std impl the shapes do not state), a conversion stored Open MissingType
// (the impl that runs is not known).
func (x *bx) fromCall(n treesitter.Node, e model.ValIx, from, to *rt) model.ValIx {
	if from != nil && to != nil {
		for _, r := range x.implsOf(x.langTrait("convert::From")) {
			b := newBinding(r.vars)
			sig, ok := r.methods["from"]
			if !ok || len(r.targs) != 1 || !b.unify(r.pat, to) || !b.unify(r.targs[0], from) || b.unknown {
				continue
			}
			if met, known := x.blanketMet(r, b); !met || !known {
				continue
			}
			p := x.stubProv(r.crate, typed)
			fh := x.headP(n, nil, p)
			callee := x.b.Ops().FuncRef(fh, model.FuncRefFunction, x.b.Sym(sig.sym), model.NoOp)
			ch := x.headP(n, to, p)
			ch.Flags = model.OpImplicit
			return x.typedV(x.b.Ops().Call(ch, model.CallPlain, callee, model.NoOp, e), to)
		}
	}
	h := x.headP(n, to, open(model.ReasonMissingType))
	h.Flags = model.OpOverloadable | model.OpImplicit
	return x.typedV(x.b.Ops().Convert(h, model.ConvertValue, e), to)
}
