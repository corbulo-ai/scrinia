package solidity

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// importDecl is one declaration an import directive makes: the name it binds, what it denotes and how sure that is,
// and the unresolved record it carries when the path or the member does not resolve.
type importDecl struct {
	sub        model.ImportKind
	name       string
	target     translate.SymSpec
	prov       model.Provenance
	site       model.Site
	unresolved model.UnresolvedKind // UnresolvedImport, UnresolvedMember, or 0 for none
	reason     model.Reason         // the unresolved record's reason
	written    string               // the unresolved record's name as written
	sought     string               // the one path of the checkout an unresolved import names (outcome.sought)
}

// importDecls are the declarations of file f's imports, in source order. Every Solidity import binds into the
// file's global scope and is visible to the files importing it (solc's global symbols include imported ones), so
// every one is exported. A whole-file import merges the unit's global names into the file scope (ImportDot); an
// alias binds the unit (ImportAlias); a member import binds a declaration of the unit's global names
// (ImportMember), followed to the file declaring it.
func (p *plan) importDecls(f int) []importDecl {
	var out []importDecl
	for k, im := range p.headers[f].Imports {
		o := p.outcomes[f][k]
		site := model.Site{Start: im.Start, End: im.End}
		unitPkg := im.Spec
		prov := model.Prov(model.BasisResolved, model.CompletenessExact)
		if o.file >= 0 {
			unitPkg = p.pkg(o.file)
			if o.via == viaStub && o.stand != store.StubExact {
				prov = model.ProvOpen(model.BasisResolved, model.ReasonStubVersion) // read from a stub of another version than the one selected
			}
		} else {
			prov = model.ProvOpen(model.BasisResolved, o.reason)
		}
		unitSym := translate.SymSpec{Kind: model.SymPackage, Pkg: unitPkg}
		d := importDecl{site: site, target: unitSym, prov: prov}
		if o.file < 0 {
			d.unresolved, d.reason, d.written, d.sought = model.UnresolvedImport, o.reason, im.Spec, o.sought
		}
		switch im.Form {
		case formWhole:
			d.sub, d.name = model.ImportDot, "*"
			out = append(out, d)
		case formAlias:
			d.sub, d.name = model.ImportAlias, im.Alias
			out = append(out, d)
		case formMembers:
			for j, m := range im.Members {
				md := importDecl{sub: model.ImportMember, name: aliasOr(m), site: site, prov: prov,
					target: translate.SymSpec{Kind: model.SymUnknown, Pkg: unitPkg, Name: m.Name}}
				if o.file < 0 {
					if j == 0 {
						md.unresolved, md.reason, md.written, md.sought = d.unresolved, d.reason, d.written, d.sought
					}
				} else {
					p.memberTarget(&md, p.member(o, im.Spec, m.Name), m.Name)
				}
				out = append(out, md)
			}
		}
	}
	return out
}

// memberTarget sets a member import's target from the bindings of its name in the imported unit.
func (p *plan) memberTarget(d *importDecl, bs []binding, written string) {
	if len(bs) > 1 {
		reason := model.ReasonNotBuilt // overloaded free functions: one name, several declarations
		for _, b := range bs {
			if b.kind != declFunction {
				reason = model.ReasonTypeCheckError // two declarations of one name: solc refuses the import
			}
		}
		d.prov = model.ProvOpen(model.BasisResolved, reason)
		if reason == model.ReasonTypeCheckError {
			d.unresolved, d.reason, d.written = model.UnresolvedMember, reason, written
		}
		return
	}
	b := bs[0]
	switch {
	case !b.known():
		d.prov = model.ProvOpen(model.BasisResolved, b.reason)
		if b.reason == model.ReasonTypeCheckError {
			d.unresolved, d.reason, d.written = model.UnresolvedMember, b.reason, written
		}
	case b.unit():
		d.target = translate.SymSpec{Kind: model.SymPackage, Pkg: p.pkg(b.file)}
	default:
		d.target = translate.SymSpec{Kind: symKinds[b.kind], Pkg: p.pkg(b.file), Name: b.name}
	}
}

// writeImport adds one import declaration (keyed by its name and ordinal among the file's imports of that name) and
// its unresolved record.
func (p *plan) writeImport(fb *translate.File, path string, d importDecl, ords map[string]uint32) {
	ord := ords[d.name]
	ords[d.name]++
	ds := model.DeclSpec{Kind: model.DeclImport, Sub: uint8(d.sub), Parent: model.NoDecl, Name: fb.OptString(d.name),
		Recv: model.NoStr, Ord: ord, Type: model.NoType, Site: d.site, Cond: model.NoCond, Flags: model.DeclExported,
		Value: model.NoLit, Target: fb.Sym(d.target), Prov: d.prov}
	ds.Key = model.StableKey{Package: path, Name: d.name, Ordinal: ord}.Hash()
	fb.AddDecl(ds)
	if d.unresolved != 0 {
		fb.AddUnresolvedIn(model.UnresolvedSpec{Kind: d.unresolved, Name: fb.String(d.written), Reason: d.reason,
			Site: d.site, Sym: fb.Sym(d.target), Op: model.NoOp}, fb.OptString(d.sought))
	}
}

// symKinds are the symbol kinds of the declarations a name can bind: types (an error and an event are record
// types), a function, a constant.
var symKinds = map[declKind]model.SymKind{declContract: model.SymType, declAbstract: model.SymType,
	declInterface: model.SymType, declLibrary: model.SymType, declStruct: model.SymType, declEnum: model.SymType,
	declValueType: model.SymType, declFunction: model.SymFunction, declConstant: model.SymConstant,
	declError: model.SymType, declEvent: model.SymType}

// importText is what file f's fragment reads from outside the file: every import declaration's target and
// provenance (the input of its key).
func (p *plan) importText(f int) string {
	var b strings.Builder
	for _, d := range p.importDecls(f) {
		fmt.Fprintf(&b, "%d %s %+v %+v %d %d %s %s\n", d.sub, d.name, d.target, d.prov, d.unresolved, d.reason, d.written, d.sought)
	}
	return b.String()
}

// fileFragment writes file f's fragment: its declarations in source order (imports, pragma directives as
// file-level directive attributes with values as written, every declaration with its members), and its syntax gaps.
// The file is parsed again here (as the header was at the parse step): the walk over its declarations needs the
// tree, and holding every file's tree from the parse step on would hold the whole checkout's syntax.
func (p *plan) fileFragment(ctx context.Context, f int, content []byte) (out []byte, tasks []bodyTask, err error) {
	file, h := p.files[f], p.headers[f]
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, nil, err
	}
	w, err := p.lang.newWalker(content)
	if err != nil {
		return nil, nil, err
	}
	tr, err := treesitter.Parse(ctx, p.lang.grammar, content)
	if err != nil {
		return nil, nil, err
	}
	defer func() { err = errors.Join(err, tr.Close()) }()
	w.t = tr
	fb := translate.NewFile(model.FileHeader{Lang: ID, Semantics: model.UnitRaiseUndoesWrites | model.UnitImportsStated | model.UnitStorageInPlace | model.UnitPlainKeys | model.UnitInheritedStated, Access: model.DeclaredAccessStated, Values: model.DeclaredValuesStated, Signatures: model.DeclaredSignaturesStated, Expansions: model.DeclaredExpansionsStated, Abstracts: model.DeclaredAbstractsStated, Class: file.Class, Size: size, NonBlank: lang.NonBlankLines(content),
		Content: file.Content, Cond: model.NoCond}, lang.LineStarts(content))
	fb.SetPath(file.Path, "")
	dw := &declWriter{p: p, f: f, fb: fb, w: w, path: p.pkg(f), ords: map[[2]string]uint32{}}
	imports := p.importDecls(f)
	importOrds := map[string]uint32{}
	root := tr.Root()
	for i := range root.ChildCount() {
		c, ok := root.Child(i)
		if !ok || !c.IsNamed() || c.IsError() || c.IsMissing() {
			continue
		}
		switch w.kind(c) {
		case "import_directive":
			for _, d := range imports {
				if d.site.Start == c.Start() {
					p.writeImport(fb, file.Path, d, importOrds)
				}
			}
		case "pragma_directive":
			for _, pg := range h.Pragmas {
				if pg.Start == c.Start() {
					fb.AddAttribute(model.NoDecl, model.AttributeDirective, fb.String(pg.Key), fb.OptString(pg.Value),
						model.Site{Start: pg.Start, End: pg.End})
				}
			}
		case "comment":
		default:
			dw.topLevel(c)
		}
	}
	dw.initCallable()
	for _, g := range h.Gaps {
		fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
			Construct: model.ConstructID{Lang: ID, Row: rSyntaxGap}, Open: model.LayerControl | model.LayerValue | model.LayerCall | model.LayerDecl,
			Site: model.Site{Start: g.Start, End: g.End}, Sym: model.NoSym})
	}
	frag, err := fb.Finish()
	if err != nil {
		return nil, nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, nil, err
	}
	out, err = b.Bytes()
	return out, dw.tasks, err
}
