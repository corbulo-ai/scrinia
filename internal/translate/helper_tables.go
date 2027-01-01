package translate

import (
	"encoding/binary"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// tables interns the symbols, types and literals of one fragment.
type tables struct {
	str   func(string) model.StrIx
	addS  func(model.SymKind, model.StrIx, model.StrIx, model.StrIx, uint32, model.StrIx, model.StrIx, model.StrIx, model.SymFlags) model.SymIx
	addT  func(model.TypeSpec) model.TypeIx
	addL  func(model.LitKind, uint64, model.StrIx) model.LitIx
	syms  map[SymSpec]model.SymIx
	types map[string]model.TypeIx
	lits  map[litKey]model.LitIx
	key   []byte // the last type's key (typ)
}

func (t *tables) optStr(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return t.str(s)
}

func (t *tables) sym(s SymSpec) model.SymIx {
	if ix, ok := t.syms[s]; ok {
		return ix
	}
	ix := t.addS(s.Kind, t.str(s.Pkg), t.optStr(s.Name), t.optStr(s.Recv), s.Ord, t.optStr(s.Match), t.optStr(s.Seal), t.optStr(s.Overload), s.Flags)
	t.syms[s] = ix
	return ix
}

// typeKey appends the structural identity of a type row to b: its columns, each ending where it ends (uvarints).
func typeKey(b []byte, s *model.TypeSpec) []byte {
	add := func(v uint64) { b = binary.AppendUvarint(b, v) }
	add(uint64(s.Kind))
	add(uint64(s.Basic))
	add(uint64(s.Bits))
	add(uint64(s.Flags))
	add(uint64(s.Elem))
	add(uint64(s.Key))
	add(uint64(s.Sym))
	add(uint64(s.Len))
	if s.Kind == model.TypeLiteral {
		add(uint64(s.Lit)) // two literal types of one base are two types
	}
	for i := range s.Members {
		m := &s.Members[i]
		add(uint64(m.Kind))
		add(uint64(m.Name))
		add(uint64(m.Type))
		add(uint64(m.Tag))
		add(uint64(m.Flags)) // an optional or read-only member is another member
	}
	return b
}

func (t *tables) typ(s model.TypeSpec) model.TypeIx {
	t.key = typeKey(t.key[:0], &s)
	if ix, ok := t.types[string(t.key)]; ok {
		return ix
	}
	ix := t.addT(s)
	t.types[string(t.key)] = ix
	return ix
}

// litKey is the identity of a literal.
type litKey struct {
	kind model.LitKind
	bits uint64
	text string
}

func (t *tables) lit(k model.LitKind, bits uint64, text string) model.LitIx {
	key := litKey{k, bits, text}
	if ix, ok := t.lits[key]; ok {
		return ix
	}
	txt := t.optStr(text)
	if k == model.LitString {
		txt = t.str(text) // a string's text is its value: the empty string is a value too, never "no text"
	}
	ix := t.addL(k, bits, txt)
	t.lits[key] = ix
	return ix
}

// Tables is what both builders offer for interning: the language's type and symbol mapping writes through it.
type Tables interface {
	String(s string) model.StrIx
	Sym(s SymSpec) model.SymIx
	Type(t model.TypeSpec) model.TypeIx
	Lit(k model.LitKind, bits uint64, text string) model.LitIx
}
