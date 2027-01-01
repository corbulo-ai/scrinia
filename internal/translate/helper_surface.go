package translate

import "github.com/corbulo-ai/scrinia/internal/model"

// Surface is a build unit's type surface under construction (model.TypeSurface): the language writes the method
// sets of its named types and the interfaces it dispatches on through the same type mapping as its fragments.
type Surface struct {
	*model.SurfaceBuilder
	t *tables
}

// NewSurface starts a type surface.
func NewSurface() *Surface {
	sb := model.NewSurfaceBuilder()
	t := &tables{str: sb.String, addS: sb.AddSym, addT: sb.AddType, addL: sb.AddLit,
		syms: map[SymSpec]model.SymIx{}, types: map[string]model.TypeIx{}, lits: map[litKey]model.LitIx{}}
	return &Surface{SurfaceBuilder: sb, t: t}
}

// Sym interns a symbol.
func (s *Surface) Sym(x SymSpec) model.SymIx { return s.t.sym(x) }

// Type interns a type structurally.
func (s *Surface) Type(x model.TypeSpec) model.TypeIx { return s.t.typ(x) }

// Lit interns a literal.
func (s *Surface) Lit(k model.LitKind, bits uint64, text string) model.LitIx {
	return s.t.lit(k, bits, text)
}
