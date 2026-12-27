package solidity

import (
	"math/big"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// metaMember is type(T).m (Solidity documentation, "Type Information"): the smallest and largest value of an integer
// or enum type (min, max), a contract's name and an interface's EIP-165 identifier (interfaceId: "the XOR of all
// function selectors defined within the interface itself - excluding all inherited functions") are constants, each
// one Literal (the identifier an integer converted to bytes4, as a selector is). A contract's creationCode and
// runtimeCode are the compiler's output, which the checkout does not hold: opaque, GeneratedCodeAbsent.
func (x *bx) metaMember(n, meta treesitter.Node, name string) model.ValIx {
	tn, ok := meta.NamedChild(0)
	if !ok {
		return x.opaqueWhy(n, model.ReasonParseRecovery)
	}
	te, err := x.w.typeOf(tn)
	if err != nil {
		return x.opaqueWhy(n, model.ReasonParseRecovery)
	}
	t := x.p.stOf(te, x.f, x.tk.contract, "")
	if t.k == kUnres {
		return x.opaqueWhy(n, t.why)
	}
	x.ctxRow(n, rMetaType)
	switch name {
	case "min", "max":
		if v, ok := x.bound(t, name == "max"); ok {
			return x.bigLit(x.head(n, t), t, v)
		}
	case "name":
		if t.k == kUser {
			st := tString.withLoc("memory")
			return x.typedV(x.b.Ops().Literal(x.head(n, st), x.b.Lit(model.LitString, 0, t.ref.name), model.NoSym), st)
		}
	case "interfaceId":
		if t.k == kUser && t.ref.kind == declInterface {
			if v, ok := x.interfaceID(t.ref); ok {
				it, bt := elemT("uint32"), elemT("bytes4")
				h := x.head(n, it)
				h.Flags |= model.OpImplicit
				lit := x.bigLit(h, it, v)
				ch := x.head(n, bt)
				ch.Flags |= model.OpImplicit
				return x.typedV(x.b.Ops().Convert(ch, model.ConvertValue, lit), bt)
			}
		}
	case "creationCode", "runtimeCode":
		bt := elemT("bytes").withLoc("memory")
		return x.typedV(x.b.OpaqueValue(translate.OpaqueSpec{Row: translate.Row{No: rMetaType}, Kind: model.OpaqueValue,
			Reason: model.ReasonGeneratedCodeAbsent, Open: model.LayerValue, Site: x.site(n), Sym: model.NoSym,
			Type: x.p.intern(bt, x.b)}, open(model.ReasonGeneratedCodeAbsent)), bt)
	}
	return x.opaqueWhy(n, model.ReasonUnsupportedConstruct)
}

// bound is the smallest or largest value of an integer type (Solidity documentation, "Integers": -2**(N-1) …
// 2**(N-1)-1 for intN, 0 … 2**N-1 for uintN) or of an enum (its first and last member's ordinal, "Enums").
func (x *bx) bound(t *st, largest bool) (*big.Int, bool) {
	if signed, ok := t.isInt(); ok {
		sz, ok := elementaryBits(t.name)
		if !ok {
			return nil, false
		}
		bits := uint(sz.bits)
		if signed {
			bits--
		}
		if !largest {
			if !signed {
				return new(big.Int), true
			}
			return new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), bits)), true
		}
		return new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), bits), big.NewInt(1)), true
	}
	if t.k == kUser && t.ref.kind == declEnum {
		tf := x.p.typeOfName(t.ref.file, t.ref.owner, t.ref.name)
		if tf == nil || tf.Count == 0 {
			return nil, false
		}
		if largest {
			return big.NewInt(int64(tf.Count - 1)), true
		}
		return new(big.Int), true
	}
	return nil, false
}

// interfaceID is the XOR of the selectors of the functions interface ref declares itself.
func (x *bx) interfaceID(ref typeRef) (*big.Int, bool) {
	var id [4]byte
	h := x.p.headers[ref.file]
	if h == nil {
		return nil, false
	}
	for i := range h.Funcs {
		f := &h.Funcs[i]
		if f.Owner != ref.name || f.Kind != fnFunction {
			continue
		}
		ps, _ := x.sigOf(fnRef{owner: ckey{ref.file, ref.name}, kind: declInterface, f: f})
		sig, ok := x.p.signature(f.Name, ps)
		if !ok {
			return nil, false
		}
		for k, b := range keccak256(sig)[:4] {
			id[k] ^= b
		}
	}
	return new(big.Int).SetBytes(id[:]), true
}

// bigLit is the integer constant v of type t with head h (its bits when v fits 64 bits, as a number literal's).
func (x *bx) bigLit(h model.OpHead, t *st, v *big.Int) model.ValIx {
	var bits uint64
	switch {
	case v.IsUint64():
		bits = v.Uint64()
	case v.IsInt64():
		bits = uint64(v.Int64())
	}
	return x.typedV(x.b.Ops().Literal(h, x.b.Lit(model.LitInt, bits, v.String()), model.NoSym), t)
}
