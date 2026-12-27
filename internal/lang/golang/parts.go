package golang

import (
	"fmt"
	"go/version"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// partCeiling is the part size ceiling (lang.PartCeiling); tests lower it to exercise splitting.
var partCeiling = lang.PartCeiling()

// publishRecord is the unit's publication record: Go's own rows — the units it imports, the stub rows of
// declarations whose facts are of another version, the generated-from rows — then the packing of its files'
// settled sub-units into parts and the rows of its files, callables, declarations and coverage (lang.UnitParts). A
// production unit's export data is published with it: another repository of the project types its imports of the
// package by it.
func (t *unitTrans) publishRecord(files []*fileWork, unitRes run.Result, total *stats, export []byte) (*store.UnitRecord, error) {
	up := lang.NewUnitParts(lang.UnitHead{ID: t.u.pkgID, Label: t.u.label(), Config: t.u.config.String(),
		Variant: variantNames[t.u.variant], Name: t.pkg.Name(), Dir: t.u.dir, Lang: ID, Library: t.library}, t.p.lang.stamps(), partCeiling)
	rec, in := up.Record()
	for _, o := range t.u.facts {
		id := t.p.units[o].identity()
		im := &rec.Imports
		im.ImportPath, im.Config = append(im.ImportPath, in.Intern(id[0])), append(im.Config, in.Intern(id[1]))
		im.Variant, im.Dir = append(im.Variant, in.Intern(id[2])), append(im.Dir, in.Intern(id[3]))
	}
	if mod := t.u.module; mod != nil && mod.Library == nil {
		rec.Head.Module = in.Intern(mod.File)
	}
	for _, ip := range sortedPaths(t.u.pruned) {
		rec.NotImported = append(rec.NotImported, in.Intern(ip))
	}
	ext := externalRows{rec: rec, in: in}
	for _, r := range t.u.imports { // imports are sorted by path
		if x, ok := t.p.external(t.u, r); ok {
			ext.add(r.Path, x)
		}
	}
	byPath := map[string]int{}
	for _, fi := range t.u.owned {
		byPath[t.p.files[fi].Path] = fi
	}
	for _, fw := range files { // a generated file's input (EdgeDGeneratedFrom)
		fi, owned := byPath[fw.path]
		if !owned {
			continue
		}
		g := t.p.generatedFrom(fi)
		if !g.ok {
			continue
		}
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		if !g.present {
			compl, reason = model.CompletenessOpen, model.ReasonMissingDependency
		}
		addGenerated(&rec.Generated, fw.ord, in.Intern(g.path), g.basis, compl, reason)
	}
	owned := make([]*lang.UnitFile, len(files))
	for k, fw := range files {
		fi, ok := byPath[fw.path]
		if !ok {
			return nil, fmt.Errorf("%s: translated file %s is not owned by the unit", t.u.label(), fw.path)
		}
		lines, err := lang.Offset32(len(lang.LineStarts(fw.content)))
		if err != nil {
			return nil, err
		}
		size, err := lang.Offset32(len(fw.content))
		if err != nil {
			return nil, err
		}
		owned[k] = &lang.UnitFile{File: t.p.files[fi], Ord: fw.ord, Size: size, Lines: lines, NonBlank: lang.NonBlankLines(fw.content),
			Names: fw.names, LineOf: fw.lines, Subs: fw.subs, Failed: fw.failed}
	}
	if t.u.variant == variantProd && len(export) > 0 {
		if err := up.Export(t.ru, export); err != nil {
			return nil, err
		}
	}
	return up.Publish(t.ru, owned, unitRes, total.Coverage())
}

// depOf is the module an external import belongs to: a repository module (manifest) or a dependency
// (name, version, location), none (kind ModuleInvalid), and the selection's completeness.
type depOf struct {
	kind                              model.ModuleKind
	manifest, name, version, location string
	compl                             model.Completeness
	reason                            model.Reason
}

// dependencyOf is the module the build of un takes import path ip from: the target of the unit module's require
// line covering ip; none, Open UndeclaredDependency, when no require covers it (the go command refuses the build);
// none, Open Configuration, when the unit's go.mod does not parse.
func (p *plan) dependencyOf(un *unit, ip string) depOf {
	mod := un.module
	switch {
	case mod == nil:
		return depOf{compl: model.CompletenessOpen, reason: model.ReasonUndeclaredDependency}
	case mod.Err != "":
		return depOf{compl: model.CompletenessOpen, reason: model.ReasonConfiguration}
	}
	rq, ok := covering(mod, ip)
	if !ok {
		return depOf{compl: model.CompletenessOpen, reason: model.ReasonUndeclaredDependency}
	}
	tg := p.mods.target(mod, rq)
	if tg.Repo {
		return depOf{kind: model.ModuleRepository, manifest: p.mods.byDir[tg.Dir].File, compl: tg.Compl, reason: tg.Reason}
	}
	return depOf{kind: model.ModuleDependency, name: tg.Name, version: tg.Version, location: tg.Location, compl: tg.Compl, reason: tg.Reason}
}

// conventionDependency is the module of an import resolved by convention to a checkout directory no requirement of
// the unit's module wires: the requirement's target when one covers the path (the build takes that code, not the
// checkout copy); else the repository module owning the directory when its module path names the import path
// (none when the directory lies in a module the path does not name), Open UndeclaredDependency.
func (p *plan) conventionDependency(un *unit, r importRes) depOf {
	if un.module != nil && un.module.Err == "" {
		if _, ok := covering(un.module, r.Path); ok {
			return p.dependencyOf(un, r.Path)
		}
	}
	d := depOf{compl: model.CompletenessOpen, reason: model.ReasonUndeclaredDependency}
	if owner := p.moduleAt(p.units[r.Unit].dir); owner != nil && owner.Path != "" && (r.Path == owner.Path || strings.HasPrefix(r.Path, owner.Path+"/")) {
		d.kind, d.manifest = model.ModuleRepository, owner.File
	}
	return d
}

// externalImport is the external import row of one import: its stub ("" when no stub serves it), how the stub's
// version stands to the required one, the required version, and the module the build takes the import from.
type externalImport struct {
	stub     string
	exact    uint8
	required string
	dep      depOf
}

// external is the external import row of import r of unit u (ok false: the import has none). The unit's record
// stores it and the unit's key hashes it: a go.mod that requires another version of a module changes the
// row, so a unit reused from another checkout never names a dependency this checkout's module portion lacks.
func (p *plan) external(u *unit, r importRes) (externalImport, bool) {
	tool := p.lang.env().goVersion
	newer := u.module != nil && u.module.GoVersion != "" && version.Compare(u.module.GoVersion, tool) > 0
	// stand is how a version read stands to the one required: the same, another of its major line, or neither.
	stand := func(read, required string) uint8 {
		switch {
		case read == required:
			return store.StubExact
		case majorLine(read) != "" && majorLine(read) == majorLine(required):
			return store.StubSameMajor
		}
		return store.StubOther
	}
	switch {
	case r.Kind == importStd && newer:
		// The module asks for a newer standard library than the artifact's: its declarations' facts (the
		// computed summaries) are of another version. No dependency row: the toolchain's.
		return externalImport{stub: "std@" + tool, exact: stand(tool, u.module.GoVersion), required: u.module.GoVersion,
			dep: depOf{compl: model.CompletenessExact}}, true
	case r.Kind == importStub:
		return externalImport{stub: r.Detail, exact: stand(r.Version, r.Required), required: r.Required, dep: p.dependencyOf(u, r.Path)}, true
	case r.Kind == importUnresolved && (r.Reason == model.ReasonMissingDependency || r.Reason == model.ReasonConfiguration ||
		r.Reason == model.ReasonProviderAmbiguous):
		// MissingDependency: nothing provides it; Configuration: two copies of its module and nothing chooses;
		// ProviderAmbiguous: two repositories of the project declare its module
		return externalImport{dep: p.dependencyOf(u, r.Path)}, true
	case r.Kind == importUnit && u.module != nil && u.module.Vendor && u.module.VendorPkgs[r.Path]:
		return externalImport{dep: p.dependencyOf(u, r.Path)}, true
	case r.Kind == importUnit && r.Basis == model.BasisConvention:
		return externalImport{dep: p.conventionDependency(u, r)}, true
	}
	return externalImport{}, false
}

// externalRows appends a unit record's external import rows (store.ExternalImports).
type externalRows struct {
	rec *store.UnitRecord
	in  *model.Interner
}

func (e externalRows) str(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return e.in.Intern(s)
}

// add appends the row of import path ip: its stub standing and its module.
func (e externalRows) add(ip string, xi externalImport) {
	x := &e.rec.External
	d := xi.dep
	x.Path, x.Module, x.Exact, x.Required = append(x.Path, e.in.Intern(ip)), append(x.Module, e.str(xi.stub)), append(x.Exact, xi.exact), append(x.Required, e.str(xi.required))
	eco := ""
	if d.kind == model.ModuleDependency {
		eco = ecosystem
	}
	x.DepKind, x.DepManifest, x.DepEcosystem = append(x.DepKind, d.kind), append(x.DepManifest, e.str(d.manifest)), append(x.DepEcosystem, e.str(eco))
	x.DepName, x.DepVersion, x.DepLocation = append(x.DepName, e.str(d.name)), append(x.DepVersion, e.str(d.version)), append(x.DepLocation, e.str(d.location))
	x.Compl, x.Reason = append(x.Compl, d.compl), append(x.Reason, d.reason)
}

// majorLine is the major line of a version as modules and Go releases spell them: its text before the first dot
// ("v1" of "v1.6.0", "go1" of "go1.26.0"); "" for a version without one.
func majorLine(v string) string {
	i := strings.IndexByte(v, '.')
	if i < 0 {
		return ""
	}
	return v[:i]
}
