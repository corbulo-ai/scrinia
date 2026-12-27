package solidity

import (
	"math/big"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// slotEntry is one state variable's place in a contract's layout.
type slotEntry struct {
	decl      ckey   // the contract declaring the variable
	name      string // the variable
	slot      *big.Int
	offset    int
	transient bool
}

// layoutResult is a contract's storage and transient layout, or why it is not known.
type layoutResult struct {
	entries []slotEntry
	why     model.Reason
}

// itemSize is what a type occupies (Solidity documentation, "Layout of State Variables in Storage"): a value type
// its bytes within a slot (packed); any other type whole slots, starting a new slot and making the next item start
// a new one.
type itemSize struct {
	value bool
	bytes int      // value: bytes
	slots *big.Int // otherwise: slots
}

// layout computes contract k's layouts: the variables of the linearisation's contracts from the most base on, each
// space packed from its base slot (storage from `layout at`, transient from 0); constants and immutables have no
// slot.
func (p *plan) layout(k ckey) layoutResult {
	if r, ok := p.layouts[k]; ok {
		return r
	}
	if p.frozen {
		return layoutResult{why: model.ReasonInternalFailure} // every contract's layout was computed in newPlan
	}
	r := p.layoutOnce(k)
	p.layouts[k] = r
	return r
}

func (p *plan) layoutOnce(k ckey) layoutResult {
	lin := p.linearize(k)
	switch {
	case lin.fail != "":
		return layoutResult{why: model.ReasonTypeCheckError}
	case lin.why != model.ReasonInvalid:
		return layoutResult{why: lin.why}
	}
	base := new(big.Int)
	if c := p.contractOf(k); c.Layout != "" {
		v, ok := new(big.Int).SetString(literalLength(c.Layout), 10)
		if !ok {
			return layoutResult{why: model.ReasonNotBuilt} // a constant expression: evaluated by S13
		}
		base = v
	}
	packers := map[bool]*packer{false: {slot: base}, true: {slot: new(big.Int)}}
	var out []slotEntry
	for i := len(lin.list) - 1; i >= 0; i-- {
		c := lin.list[i]
		for _, v := range p.contractOf(c).Vars {
			if v.Space == spaceNone || v.Space == spaceConstant {
				continue
			}
			sz, why := p.sizeOf(c.file, c.name, v.Type, map[*typeFact]bool{})
			if why != model.ReasonInvalid {
				return layoutResult{why: why}
			}
			tr := v.Space == spaceTransient
			slot, off := packers[tr].place(sz)
			out = append(out, slotEntry{decl: c, name: v.Name, slot: slot, offset: off, transient: tr})
		}
	}
	return layoutResult{entries: out}
}

// packer places items in one space.
type packer struct {
	slot   *big.Int
	offset int
}

// place returns where an item goes and advances past it.
func (pk *packer) place(sz itemSize) (slot *big.Int, offset int) {
	if sz.value {
		if pk.offset+sz.bytes > slotBytes {
			pk.slot, pk.offset = new(big.Int).Add(pk.slot, big.NewInt(1)), 0
		}
		at, off := new(big.Int).Set(pk.slot), pk.offset
		pk.offset += sz.bytes
		return at, off
	}
	if pk.offset > 0 {
		pk.slot, pk.offset = new(big.Int).Add(pk.slot, big.NewInt(1)), 0
	}
	at := new(big.Int).Set(pk.slot)
	pk.slot = new(big.Int).Add(pk.slot, sz.slots)
	return at, 0
}

var one = big.NewInt(1)

// The EVM's storage word: a slot holds 32 bytes; one byte holds 256 values (an enum's size counts its members in
// bytes of 256). Language facts, not limits.
const (
	slotBytes   = 32
	byteValues  = 256
	wordBits    = 256
	minIntBits  = 8
	maxBytesLen = 32
)

// sizeOf sizes a type written in file inside contract (or at top level): elementary types by their width (bool
// 1, address and contracts 20, an enum the bytes of its member count), function types 8 (internal) or 24
// (external), user value types by their underlying type, mappings, dynamic arrays, bytes and string one slot,
// structs by packing their members from a fresh slot, static arrays by packing their elements.
func (p *plan) sizeOf(file int, contract, text string, seen map[*typeFact]bool) (itemSize, model.Reason) {
	if text == "" {
		return itemSize{}, model.ReasonParseRecovery
	}
	t, err := parseType(text)
	if err != nil {
		return itemSize{}, model.ReasonInternalFailure
	}
	return p.sizeOfExpr(file, contract, t, seen)
}

func (p *plan) sizeOfExpr(file int, contract string, t *typeExpr, seen map[*typeFact]bool) (itemSize, model.Reason) {
	switch t.kind {
	case tMapping:
		return itemSize{slots: one}, model.ReasonInvalid
	case tFunc:
		if t.external {
			return itemSize{value: true, bytes: 24}, model.ReasonInvalid
		}
		return itemSize{value: true, bytes: 8}, model.ReasonInvalid
	case tArray:
		if t.length == "" {
			return itemSize{slots: one}, model.ReasonInvalid
		}
		n, ok := new(big.Int).SetString(t.length, 10)
		if !ok {
			return itemSize{}, model.ReasonNotBuilt // a constant length: evaluated by S13
		}
		el, why := p.sizeOfExpr(file, contract, t.elem, seen)
		if why != model.ReasonInvalid {
			return itemSize{}, why
		}
		if !el.value {
			return itemSize{slots: new(big.Int).Mul(n, el.slots)}, model.ReasonInvalid
		}
		per := big.NewInt(int64(slotBytes / el.bytes))
		slots := new(big.Int).Div(new(big.Int).Add(n, new(big.Int).Sub(per, one)), per)
		return itemSize{slots: slots}, model.ReasonInvalid
	case tElementary:
		switch t.name {
		case "bool":
			return itemSize{value: true, bytes: 1}, model.ReasonInvalid
		case "address", "address payable":
			return itemSize{value: true, bytes: 20}, model.ReasonInvalid
		case "string", "bytes":
			return itemSize{slots: one}, model.ReasonInvalid
		}
		if s, ok := elementaryBits(t.name); ok {
			return itemSize{value: true, bytes: s.bits / minIntBits}, model.ReasonInvalid
		}
		return itemSize{}, model.ReasonTypeCheckError
	case tUser:
	}
	ref, why := p.lookupType(file, contract, t.name)
	if why != model.ReasonInvalid {
		return itemSize{}, why
	}
	switch ref.kind {
	case declContract, declAbstract, declInterface:
		return itemSize{value: true, bytes: 20}, model.ReasonInvalid
	case declEnum:
		tf := p.typeOfName(ref.file, ref.owner, ref.name)
		b := 1
		for n := tf.Count - 1; n >= byteValues; n /= byteValues {
			b++
		}
		return itemSize{value: true, bytes: b}, model.ReasonInvalid
	case declValueType:
		tf := p.typeOfName(ref.file, ref.owner, ref.name)
		return p.sizeOf(ref.file, ref.owner, tf.Under, seen)
	case declStruct:
		tf := p.typeOfName(ref.file, ref.owner, ref.name)
		if seen[tf] {
			return itemSize{}, model.ReasonTypeCheckError // a struct containing itself by value: solc refuses it
		}
		seen[tf] = true
		defer delete(seen, tf)
		pk := &packer{slot: new(big.Int)}
		for _, f := range tf.Fields {
			sz, why := p.sizeOf(ref.file, ref.owner, f.Type, seen)
			if why != model.ReasonInvalid {
				return itemSize{}, why
			}
			pk.place(sz)
		}
		slots := new(big.Int).Set(pk.slot)
		if pk.offset > 0 || len(tf.Fields) == 0 {
			slots.Add(slots, one)
		}
		return itemSize{slots: slots}, model.ReasonInvalid
	case declLibrary, declError, declEvent, declFunction, declConstant:
	}
	return itemSize{}, model.ReasonTypeCheckError
}
