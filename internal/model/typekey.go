package model

import (
	"crypto/sha256"
	"encoding/binary"
)

// TypeKeys gives the type rows of one set of tables (a body's, a file fragment's or a type surface's) their
// canonical keys: a row's constructor and fields, a named type by its symbol, a literal type by its value, members
// by kind, type and tag, and by name except a function's parameters and results (whose names are not part of the
// type). Identical types of
// different tables have one key, so link compares types across units and derive across keys access paths by them.
type TypeKeys struct {
	syms    *Syms
	types   *Types
	members *TypeMembers
	strs    *Strings
	lits    *Lits
	memo    map[TypeIx]KeyHash
	free    map[TypeIx]KeyHash // LocationFreeKey's
}

// NewTypeKeys returns the type keys of one set of tables.
func NewTypeKeys(syms *Syms, types *Types, members *TypeMembers, strs *Strings, lits *Lits) *TypeKeys {
	return &TypeKeys{syms: syms, types: types, members: members, strs: strs, lits: lits, memo: map[TypeIx]KeyHash{},
		free: map[TypeIx]KeyHash{}}
}

// Memoized is how many keys t holds computed (its two memo tables): what a caller charging t's heap counts.
func (t *TypeKeys) Memoized() int { return len(t.memo) + len(t.free) }

// litText is a literal's identity text: kind, fixed-width value and exact text ("-" outside the table).
func (t *TypeKeys) litText(l LitIx) string {
	if l == NoLit || int(l) >= len(t.lits.Kind) {
		return "-"
	}
	return string(rune('0'+t.lits.Kind[l])) + "\x00" + string(binary.LittleEndian.AppendUint64(nil, t.lits.Bits[l])) + "\x00" +
		t.str(t.lits.Text[l])
}

func (t *TypeKeys) str(i StrIx) string {
	if i == NoStr || int(i) >= t.strs.Len() {
		return ""
	}
	return t.strs.At(i)
}

// SymText is a symbol's identity text: kind, package, receiver or owner, name, ordinal.
func (t *TypeKeys) SymText(s SymIx) string {
	if s == NoSym || int(s) >= len(t.syms.Kind) {
		return "-"
	}
	return string(rune('0'+t.syms.Kind[s])) + "\x00" + t.str(t.syms.Pkg[s]) + "\x00" + t.str(t.syms.Recv[s]) + "\x00" +
		t.str(t.syms.Name[s]) + "\x00" + string(binary.LittleEndian.AppendUint32(nil, t.syms.Ord[s]))
}

// Head is the bytes of type row ix's own fields as its key hashes them, before its children: constructor, basic
// class, width, flags, length, symbol and, for a literal type, its literal. Row ix must be inside the table. It is
// the one definition of a row's head: the signature tree (link) compares heads by it.
func (t *TypeKeys) Head(ix TypeIx) []byte { return t.head(ix, 0) }

// head is Head with the flags in drop left out (LocationFreeKey).
func (t *TypeKeys) head(ix TypeIx, drop TypeFlags) []byte {
	ty := t.types
	lo, hi := LowHigh(uint16(ty.Flags[ix] &^ drop))
	bitsLo, bitsHi := LowHigh(ty.Bits[ix])
	buf := []byte{byte(ty.Kind[ix]), byte(ty.Basic[ix]), bitsLo, lo}
	if hi != 0 {
		buf = append(buf, 0xff, hi) // flags beyond 8 bits; absent when they fit in a byte, so such rows key as before
	}
	if bitsHi != 0 {
		buf = append(buf, 0xfe, bitsHi) // a width beyond 255 bits; absent when it fits in a byte, so such rows key as before
	}
	buf = binary.LittleEndian.AppendUint64(buf, uint64(ty.Len[ix]))
	buf = append(buf, t.SymText(ty.Sym[ix])...)
	if ty.Kind[ix] == TypeLiteral {
		buf = append(buf, "lit\x00"+t.litText(ty.Lit[ix])...) // only literal types: every other row keys as before
	}
	return buf
}

// MemberLabel is the bytes member row m of type row ix is hashed under, before its type's key: its kind, its flags
// and, except for a function's or tuple's parameters and results (whose names are not part of the type), its name
// and tag. It is the one definition of a member's label: the signature tree (link) labels its children by it.
func (t *TypeKeys) MemberLabel(ix TypeIx, m uint32) []byte {
	out := []byte{byte(t.members.Kind[m])}
	if f := t.members.Flags[m]; f != 0 {
		out = append(out, 0xff, byte(f)) // member flags; absent when none, so such members key as before
	}
	if k := t.types.Kind[ix]; k != TypeFunc && k != TypeTuple {
		out = append(out, t.str(t.members.Name[m])+"\x00"+t.str(t.members.Tag[m])+"\x00"...)
	}
	return out
}

// Key is the canonical key of type row ix (NoType and a row outside the table have the key of "none").
func (t *TypeKeys) Key(ix TypeIx) KeyHash {
	return t.key(ix, 0, t.memo)
}

// LocationFreeKey is Key with the data-location flags left out at every level: two types that differ only in where
// their values live (a declaration's calldata parameter, an override's memory one) key alike. A type without
// location flags keys as Key does.
func (t *TypeKeys) LocationFreeKey(ix TypeIx) KeyHash {
	return t.key(ix, TypeLocStorage|TypeLocMemory|TypeLocCalldata, t.free)
}

// key is Key of row ix with the flags in drop left out, memoised in memo.
func (t *TypeKeys) key(ix TypeIx, drop TypeFlags, memo map[TypeIx]KeyHash) KeyHash {
	if k, ok := memo[ix]; ok {
		return k
	}
	h := sha256.New()
	if ix == NoType || int(ix) >= len(t.types.Kind) {
		h.Write([]byte("none"))
	} else {
		ty := t.types
		h.Write(t.head(ix, drop))
		memo[ix] = KeyHash{} // a cycle through an unnamed type cannot occur: named types end recursion
		elem := ty.Elem[ix]
		if ty.Kind[ix] == TypeNamed {
			elem = NoType // a named type is its symbol; its underlying signature is the signature key's
		}
		for _, sub := range []TypeIx{elem, ty.Key[ix]} {
			k := t.key(sub, drop, memo)
			h.Write(k[:])
		}
		sp := ty.Members[ix]
		for m := sp.Off; m < sp.Off+sp.N && int(m) < len(t.members.Kind); m++ {
			h.Write(t.MemberLabel(ix, m))
			k := t.key(t.members.Type[m], drop, memo)
			h.Write(k[:])
		}
	}
	var k KeyHash
	copy(k[:], h.Sum(nil))
	memo[ix] = k
	return k
}
