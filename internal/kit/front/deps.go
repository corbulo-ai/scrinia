package front

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// externalRows writes the unit's external import rows (store.ExternalImports) for a language reading
// its manifests (Dependencies): one row per library package the unit's code refers to (a reference's Sym, a type's
// library package) that the manifests name a dependency module of, in package order. A package no dependency
// covers has no row (its calls are no demand: no selected version can answer them). answer, when set, is the unit's
// library reading's answer in place of the manifests' (LibraryRead.Dependency).
func (s *steps) externalRows(up *lang.UnitParts, trees []*ctree.File, answer func(pkg string) (Dependency, bool)) {
	d, ok := s.l.h.(Dependencies)
	if !ok || len(s.manifests) == 0 {
		return
	}
	if answer == nil {
		answer = func(pkg string) (Dependency, bool) { return d.Dependency(s.manifests, pkg) }
	}
	pkgs := map[string]bool{}
	for _, f := range trees {
		for _, fn := range f.Funcs {
			ctree.Walk(fn.Body, func(e *ctree.Expr) bool {
				if e.Sym.Pkg != "" {
					pkgs[e.Sym.Pkg] = true
				}
				return true
			})
		}
	}
	paths := make([]string, 0, len(pkgs))
	for p := range pkgs {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	rec, in := up.Record()
	str := func(v string) model.StrIx {
		if v == "" {
			return model.NoStr
		}
		return in.Intern(v)
	}
	x := &rec.External
	for _, p := range paths {
		dep, ok := answer(p)
		if !ok {
			continue
		}
		x.Path, x.Module, x.Exact, x.Required = append(x.Path, in.Intern(p)), append(x.Module, model.NoStr), append(x.Exact, store.StubOther), append(x.Required, str(dep.Version))
		x.DepKind, x.DepManifest, x.DepEcosystem = append(x.DepKind, model.ModuleDependency), append(x.DepManifest, model.NoStr), append(x.DepEcosystem, in.Intern(dep.Ecosystem))
		x.DepName, x.DepVersion, x.DepLocation = append(x.DepName, in.Intern(dep.Name)), append(x.DepVersion, str(dep.Version)), append(x.DepLocation, model.NoStr)
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		switch {
		case dep.Version == "":
			compl, reason = model.CompletenessOpen, model.ReasonUnpinned
		case dep.Reason != model.ReasonInvalid:
			compl, reason = model.CompletenessOpen, dep.Reason
		}
		x.Compl, x.Reason = append(x.Compl, compl), append(x.Reason, reason)
	}
}
