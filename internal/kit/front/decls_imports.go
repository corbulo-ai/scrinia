package front

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// imports writes a DeclImport row per import declaration of the file, keyed under the file (a program unit's files
// import the same names) by its position: its target is the module or file it imports (a package symbol of that
// path), or the member it binds, named under the module it is imported from.
func (dw *declWriter) imports(ims []ctree.Import) {
	for i, im := range ims {
		target := translate.SymSpec{Kind: model.SymPackage, Pkg: im.Path}
		if im.Member.Kind != model.SymInvalid {
			target = translate.SymSpec{Kind: im.Member.Kind, Pkg: im.Member.Pkg, Name: im.Member.Name}
		}
		dw.fb.AddDecl(model.DeclSpec{Kind: model.DeclImport, Sub: uint8(im.Kind), Parent: model.NoDecl, Name: dw.fb.OptString(im.Name),
			Recv: model.NoStr, Key: model.StableKey{Package: dw.pkg, Name: im.Name, Receiver: "imports of " + dw.file.Path, Ordinal: uint32(i)}.Hash(),
			Ord: uint32(i), Type: model.NoType, Site: model.Site{Start: im.Site.Start, End: im.Site.End}, Cond: model.NoCond, Value: model.NoLit,
			Target: dw.fb.Sym(target), Prov: declared})
	}
}
