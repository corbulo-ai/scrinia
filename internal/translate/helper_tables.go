package translate

import (
	"fmt"
	"strings"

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
	lits  map[string]model.LitIx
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

// typeKey is the structural identity of a type row.
func typeKey(s model.TypeSpec) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d/%d/%d/%d/%d/%d/%d/%d", s.Kind, s.Basic, s.Bits, s.Flags, s.Elem, s.Key, s.Sym, s.Len)
	if s.Kind == model.TypeLiteral {
		fmt.Fprintf(&b, "/lit%d", s.Lit) // two literal types of one base are two types
	}
	for _, m := range s.Members {
		fmt.Fprintf(&b, "|%d/%d/%d/%d", m.Kind, m.Name, m.Type, m.Tag)
		if m.Flags != 0 {
			fmt.Fprintf(&b, "/%d", m.Flags) // an optional or read-only member is another member
		}
	}
	return b.String()
}

func (t *tables) typ(s model.TypeSpec) model.TypeIx {
	k := typeKey(s)
	if ix, ok := t.types[k]; ok {
		return ix
	}
	ix := t.addT(s)
	t.types[k] = ix
	return ix
}

func (t *tables) lit(k model.LitKind, bits uint64, text string) model.LitIx {
	key := fmt.Sprintf("%d/%d/%s", k, bits, text)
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
