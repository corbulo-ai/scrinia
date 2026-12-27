package store

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// FailedRows are the unit's translate sub-units that failed alone: a function's body (with its
// closures), a file's declarations. The unit is published without their sections, so the callables they would have
// stored are absent; publication names each in the failure table with its file and unit, so a reader of that file or
// unit is never complete.
type FailedRows struct {
	Name    []model.StrIx // the sub-unit's run name
	Path    []model.StrIx // the checkout path of the file it translates
	Class   []run.Class
	Reason  []model.Reason
	Message []model.StrIx
}

// checkRecord checks that a record's tables are consistent (column lengths, string and part indices), so the
// merge never indexes past them.
func checkRecord(r *UnitRecord) error {
	n := r.Strings.Len()
	ok := func(xs ...model.StrIx) bool {
		for _, x := range xs {
			if int(x) >= n {
				return false
			}
		}
		return true
	}
	np := len(r.Parts.Addr)
	switch {
	case !ok(r.Head.ImportPath, r.Head.Config, r.Head.Variant, r.Head.Name, r.Head.Dir):
		return corrupt("publication record head names a missing string")
	case !r.Head.Origin.Valid():
		return corrupt("publication record head states no origin")
	case !validLibrary(r.Head, ok):
		return corrupt("publication record head's library reference does not match its origin")
	case len(r.Imports.Config) != len(r.Imports.ImportPath) || len(r.Imports.Variant) != len(r.Imports.ImportPath) ||
		len(r.Imports.Dir) != len(r.Imports.ImportPath):
		return corrupt("publication record import columns differ")
	case !ok(r.Imports.ImportPath...) || !ok(r.Imports.Config...) || !ok(r.Imports.Variant...) || !ok(r.Imports.Dir...):
		return corrupt("publication record imports name a missing string")
	case len(r.Parts.Key) != np || len(r.Parts.Size) != np:
		return corrupt("publication record part columns differ")
	case len(r.Files.Part) != len(r.Files.Path) || len(r.Files.Class) != len(r.Files.Path) || len(r.Files.Size) != len(r.Files.Path) ||
		len(r.Files.Content) != len(r.Files.Path) || len(r.Files.Lines) != len(r.Files.Path) || len(r.Files.NonBlank) != len(r.Files.Path):
		return corrupt("publication record file columns differ")
	case (len(r.Files.Dialect) != 0 && len(r.Files.Dialect) != len(r.Files.Path)) || !ok(r.Files.Dialect...):
		return corrupt("publication record file dialect column differs or names a missing string")
	case len(r.Callables.File) != len(r.Callables.Name) || len(r.Callables.Row) != len(r.Callables.Name) ||
		len(r.Callables.Part) != len(r.Callables.Name) || len(r.Callables.Line) != len(r.Callables.Name):
		return corrupt("publication record callable columns differ")
	case len(r.Decls.File) != len(r.Decls.Key) || len(r.Decls.Decl) != len(r.Decls.Key):
		return corrupt("publication record declaration columns differ")
	case len(r.Coverage.N) != len(r.Coverage.Label) || !ok(r.Coverage.Label...) || !ok(r.Files.Path...) || !ok(r.Callables.Name...):
		return corrupt("publication record names a missing string")
	case len(r.Failed.Path) != len(r.Failed.Name) || len(r.Failed.Class) != len(r.Failed.Name) ||
		len(r.Failed.Reason) != len(r.Failed.Name) || len(r.Failed.Message) != len(r.Failed.Name):
		return corrupt("publication record failed sub-unit columns differ")
	case !ok(r.Failed.Name...) || !ok(r.Failed.Path...) || !ok(r.Failed.Message...):
		return corrupt("publication record failed sub-units name a missing string")
	}
	for _, p := range append(append([]uint32(nil), r.Files.Part...), r.Callables.Part...) {
		if int(p) >= np {
			return corrupt("publication record names part %d of %d", p, np)
		}
	}
	return nil
}

// validLibrary checks a head's library reference against its origin: a library unit names all four strings, a
// repository unit none.
func validLibrary(h UnitHead, ok func(...model.StrIx) bool) bool {
	l := h.Library
	set := []model.StrIx{l.Ecosystem, l.Module, l.Version, l.Hash}
	if h.Origin == model.CodeOriginLibrary {
		return ok(set...)
	}
	for _, x := range set {
		if x != model.NoStr {
			return false
		}
	}
	return true
}
