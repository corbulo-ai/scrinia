package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// getterBody synthesizes a public state variable's getter (Solidity documentation, "Getter Functions"), the body the
// compiler writes, every op implicit and anchored at the variable's declaration n: the receiver; one parameter per
// mapping key and array index, in order; the field of this read and each key or index applied (an array index may be
// out of range); the value returned — a struct's members but its arrays and mappings, or a public constant's value.
func (x *bx) getterBody(n treesitter.Node) {
	x.synth = true
	x.receiver(n)
	owner := ckey{x.f, x.tk.contract}
	cf := x.p.contractOf(owner)
	var vf *varFact
	if cf != nil {
		for i := range cf.Vars {
			if cf.Vars[i].Name == x.tk.getter {
				vf = &cf.Vars[i]
			}
		}
	}
	if vf == nil {
		x.fail("getter of %s: %s declares no such variable", x.tk.getter, x.tk.contract)
		return
	}
	if vf.Space == spaceConstant {
		v := x.constRead(n, nameRef{kind: refConst, owner: owner, v: vf})
		x.b.Ops().Return(x.site(n), syn, v)
		return
	}
	var keys []local // the parameters, first: one per mapping key and array index
	for t := x.p.stText(vf.Type, owner.file, owner.name, "storage"); t != nil && (t.k == kMap || t.k == kArray); t = t.elem {
		kt := tUint256
		if t.k == kMap {
			kt = t.key.withLoc("memory")
		}
		l := x.bind("", kt, model.LocalTemp, n)
		x.typedV(x.b.Ops().Param(x.head(n, kt), model.ParamPositional, l.ix, uint32(len(keys))), kt)
		keys = append(keys, l)
	}
	v := x.read(x.statePlace(n, nameRef{kind: refState, owner: owner, v: vf}), n)
	t := x.typeOf(v)
	for _, l := range keys {
		sub := model.ElemIndex
		if t.k == kMap {
			sub = model.ElemMapIndex
		}
		k := x.typedV(x.b.Ops().Use(x.head(n, l.t), l.ix), l.t)
		et := t.elem.withLoc("storage")
		h := x.head(n, et)
		if sub == model.ElemIndex {
			h.Panics = indexPanics(t)
		}
		v, t = x.typedV(x.b.Ops().ElemRead(h, sub, v, k), et), et
	}
	vals := []model.ValIx{v}
	if t != nil && t.k == kUser && t.ref.kind == declStruct {
		vals = nil
		names, ts := x.p.fieldsOf(t)
		for i, nm := range names {
			if ts[i] == nil || ts[i].k == kMap || ts[i].k == kArray {
				continue
			}
			sym := x.b.Sym(translate.SymSpec{Kind: model.SymField, Pkg: x.p.pkg(t.ref.file), Recv: recvOf(t.ref), Name: nm})
			vals = append(vals, x.typedV(x.b.Ops().FieldRead(x.head(n, ts[i]), v, sym), ts[i]))
		}
	}
	x.b.Ops().Return(x.site(n), syn, vals...)
}
