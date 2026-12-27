package translate

import "github.com/corbulo-ai/scrinia/internal/model"

// File is one file's declaration fragment under construction.
type File struct {
	*model.FileBuilder
	t *tables
}

// NewFile starts a file fragment.
func NewFile(h model.FileHeader, lineStarts []uint32) *File {
	fb := model.NewFileBuilder(h, lineStarts)
	t := &tables{str: fb.String, addS: fb.AddSym, addT: fb.AddType, addL: fb.AddLit,
		syms: map[SymSpec]model.SymIx{}, types: map[string]model.TypeIx{}, lits: map[string]model.LitIx{}}
	return &File{FileBuilder: fb, t: t}
}

// Sym interns a symbol.
func (f *File) Sym(s SymSpec) model.SymIx { return f.t.sym(s) }

// Type interns a type structurally.
func (f *File) Type(t model.TypeSpec) model.TypeIx { return f.t.typ(t) }

// Lit interns a literal.
func (f *File) Lit(k model.LitKind, bits uint64, text string) model.LitIx {
	return f.t.lit(k, bits, text)
}

// OptString interns s, or returns NoStr for "".
func (f *File) OptString(s string) model.StrIx { return f.t.optStr(s) }
