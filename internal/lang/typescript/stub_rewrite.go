package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// rewritePool returns a copy of pool with every string that is a file of the stub checkout replaced by that file's
// unpublished module identity (the file paths of headers and of symbols nothing publishes), indices unchanged.
func (h *stubHome) rewritePool(pool *model.Strings) model.Strings {
	var out model.Strings
	for i := range pool.Spans {
		s := pool.At(model.StrIx(i))
		if id, ok := h.files[s]; ok {
			s = id
		}
		out.Spans = append(out.Spans, model.Span{Off: uint32(len(out.Bytes)), N: uint32(len(s))})
		out.Bytes = append(out.Bytes, s...)
	}
	return out
}

// rewriteSyms maps every symbol of a table to its published identity (h.sym), reading the old strings from old
// and interning new ones into in. The columns are copied: a view's columns alias its blob.
func (h *stubHome) rewriteSyms(syms *model.Syms, old *model.Strings, in *model.Interner) {
	at := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return old.At(x)
	}
	opt := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	n := len(syms.Kind)
	pkg, name, recv := make([]model.StrIx, n), make([]model.StrIx, n), make([]model.StrIx, n)
	for i := 0; i < n; i++ {
		s := h.sym(translate.SymSpec{Kind: syms.Kind[i], Pkg: at(syms.Pkg[i]), Name: at(syms.Name[i]), Recv: at(syms.Recv[i]), Ord: syms.Ord[i]})
		pkg[i], name[i], recv[i] = opt(s.Pkg), opt(s.Name), opt(s.Recv)
	}
	syms.Pkg, syms.Name, syms.Recv = pkg, name, recv
	syms.Kind = append([]model.SymKind(nil), syms.Kind...)
	syms.Ord = append([]uint32(nil), syms.Ord...)
}

// rewriteFragment maps a declaration fragment of the stub checkout to published identities: its path and package
// become the file's unpublished identity, its symbols their published ones.
func (h *stubHome) rewriteFragment(f *model.FileFragment) {
	old := f.Strings
	f.Strings = h.rewritePool(&old)
	h.rewriteSyms(&f.Syms, &old, model.NewInterner(&f.Strings))
}

// rewriteSurface maps a type surface of the stub checkout to published identities (an unexported method's
// qualifying module is a pool string: it becomes its file's unpublished identity).
func (h *stubHome) rewriteSurface(s *model.TypeSurface) {
	old := s.Strings
	s.Strings = h.rewritePool(&old)
	h.rewriteSyms(&s.Syms, &old, model.NewInterner(&s.Strings))
}
