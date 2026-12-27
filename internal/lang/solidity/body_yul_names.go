package solidity

import (
	"encoding/hex"
	"math/big"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// yulBytesLit is a string or hex string literal: its bytes left-aligned in a word (Solidity documentation, "Yul":
// "string literals ... up to 32 bytes ... left-aligned").
func (x *bx) yulBytesLit(e treesitter.Node) model.ValIx {
	var bs []byte
	if x.w.kind(e) == "yul_hex_string_literal" {
		for _, p := range hexParts(x.w.text(e)) {
			b, err := hex.DecodeString(strings.ReplaceAll(p[1:len(p)-1], "_", ""))
			if err != nil {
				x.fail("line %d: hex literal %s: %v", x.w.line(e.Start()), p, err)
				return model.NoOp
			}
			bs = append(bs, b...)
		}
	} else {
		bs = []byte(decodeString(strings.TrimSpace(x.w.text(e))))
	}
	if len(bs) > slotBytes {
		x.fail("line %d: a Yul literal of %d bytes", x.w.line(e.Start()), len(bs))
		return model.NoOp
	}
	word := make([]byte, slotBytes)
	copy(word, bs)
	return x.bigLit(x.head(e, tWord), tWord, new(big.Int).SetBytes(word))
}

// yulName reads a name: a Yul variable or a Solidity local (its type kept), a Solidity constant. A name only a
// missing import or base can declare (the file or the contract's hierarchy is incomplete) is not known to be
// either: it has its unresolved record and is an opaque value, Open for that reason, as the same name read in
// Solidity code is (ident). A name nothing declares in a complete file stays a failure: solc refuses it.
func (x *bx) yulName(e treesitter.Node) model.ValIx {
	name := strings.TrimSpace(x.w.text(e))
	if l, ok := x.lookupLocal(name); ok {
		return x.typedV(x.b.Ops().Use(x.head(e, l.t), l.ix), l.t)
	}
	r := x.lookup(name)
	if r.kind == refConst {
		return x.constRead(e, r)
	}
	if r.kind == refUnknown && r.why != model.ReasonTypeCheckError {
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: r.pkg, Name: name})
		x.b.Unresolved(model.UnresolvedMember, name, r.why, x.site(e), sym, model.NoOp)
		return x.opaqueWhy(e, r.why)
	}
	x.fail("line %d: Yul name %s is no variable or constant", x.w.line(e.Start()), name)
	return model.NoOp
}

// yulSegs are a path's names.
func (x *bx) yulSegs(p treesitter.Node) []string {
	if x.w.kind(p) == "yul_identifier" {
		return []string{x.w.text(p)}
	}
	var out []string
	for _, c := range x.named(p) {
		out = append(out, x.w.text(c))
	}
	return out
}

// deriving contract may lay storage out differently), s.slot of a storage reference (its position), p.offset and
// p.length of a calldata reference (its position, its length).
func (x *bx) yulPath(p treesitter.Node) model.ValIx {
	segs := x.yulSegs(p)
	if len(segs) != 2 {
		return x.opaqueWhy(p, model.ReasonUnsupportedConstruct)
	}
	if l, ok := x.lookupLocal(segs[0]); ok {
		u := x.typedV(x.b.Ops().Use(x.head(p, l.t), l.ix), l.t)
		switch segs[1] {
		case "slot", "offset":
			if segs[1] == "offset" && l.t.loc == "storage" {
				return x.bigLit(x.head(p, tWord), tWord, new(big.Int)) // a storage reference starts a slot
			}
			return x.typedV(x.b.Ops().Convert(x.head(p, tWord), model.ConvertTypeOnly, u), tWord)
		case "length":
			return x.typedV(x.b.Ops().Operator(x.head(p, tWord), model.OperatorLen, u, model.NoOp), tWord)
		}
		return x.opaqueWhy(p, model.ReasonUnsupportedConstruct)
	}
	if e, ok := x.layoutOf(segs[0]); ok && (segs[1] == "slot" || segs[1] == "offset") {
		v := e.slot
		if segs[1] == "offset" {
			v = big.NewInt(int64(e.offset))
		}
		h := x.head(p, tWord)
		h.Prov = open(model.ReasonOutsideCode)
		return x.bigLit(h, tWord, v)
	}
	return x.opaqueWhy(p, model.ReasonUnsupportedConstruct)
}

// layoutOf is state variable name's entry in this contract's layout (the variable the body's name resolves to).
func (x *bx) layoutOf(name string) (slotEntry, bool) {
	r := x.lookup(name)
	if r.kind != refState || x.tk.contract == "" {
		return slotEntry{}, false
	}
	lr := x.p.layout(ckey{x.f, x.tk.contract})
	for _, e := range lr.entries {
		if e.decl == r.owner && e.name == name {
			return e, true
		}
	}
	return slotEntry{}, false
}
