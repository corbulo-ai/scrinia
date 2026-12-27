package rust

import (
	"context"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// LibraryEcosystems is crates.io: every version the plan names is a crate of it (lang.LibraryPlanner).
func (s *steps) LibraryEcosystems() []string { return []string{ecosystem} }

// PlannedLibraries are the registry dependency versions the packages' Cargo.lock files select for the targets of
// each package of the checkout (lang.LibraryPlanner), each with the lock's checksum: what a unit looks for in the
// held directory. A dependency the lock takes from git or from another registry is listed not fetchable, saying
// so; one the lock selects no version of has none (Unpinned); a path dependency into the checkout, or one a
// workspace root's patch replaces by a package of the checkout, plans nothing.
func (s *steps) PlannedLibraries(context.Context) ([]lang.PlannedLibrary, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("rust: libraries planned before the resolve step was planned")
	}
	var plan lang.LibraryPlan
	add := func(pl lang.PlannedLibrary) {
		plan.Record(pl)
		plan.Direct(pl.Ecosystem, pl.Module, pl.Version)
	}
	for _, pk := range p.pkgs {
		if pk.err != "" {
			continue // Cargo refuses the package: none of its units reads a dependency
		}
		for _, d := range pk.deps {
			if d.patch != nil || !builtByAny(p, pk, d) {
				continue
			}
			if d.spec.Path != "" {
				if d.outside {
					add(lang.PlannedLibrary{Library: lang.Library{Ecosystem: ecosystem, Module: d.pkgName},
						NotFetchable: "a path dependency outside the checkout (" + d.spec.Path + ") is no registry version"})
				}
				continue
			}
			pl, err := p.plannedDep(pk, d)
			if err != nil {
				return nil, err
			}
			add(pl)
		}
	}
	return plan.Sorted(), nil
}

// builtByAny reports whether some unit of package pk builds against dependency d (a build dependency only for the
// build script, a dev dependency only for tests, benches and examples).
func builtByAny(p *plan, pk *pkg, d dep) bool {
	for _, i := range pk.units {
		if builds(p.units[i].target.kind, d.group) {
			return true
		}
	}
	return false
}

// plannedDep is dependency d of package pk as a planned library: the version pk's Cargo.lock selects for it, with
// the lock's checksum and whether it is held, or why it cannot be fetched.
func (p *plan) plannedDep(pk *pkg, d dep) (lang.PlannedLibrary, error) {
	pl := lang.PlannedLibrary{Library: lang.Library{Ecosystem: ecosystem, Module: d.pkgName}}
	sel, _ := pk.selected(d)
	switch {
	case sel == nil && d.spec.Git != "":
		pl.NotFetchable = "a git dependency (" + d.spec.Git + ") is no registry version: a git commit is not fetched"
		return pl, nil
	case sel == nil && pk.lock != nil && pk.lock.err != "":
		pl.NotFetchable = "its Cargo.lock does not read: " + pk.lock.err
		return pl, nil
	case sel == nil:
		return pl, nil // no version selected (Unpinned): the fetch plan says so
	}
	pl.Module, pl.Version = sel.Name, sel.Version
	switch {
	case strings.HasPrefix(sel.Source, "git+"):
		pl.NotFetchable = "its lock entry takes it from " + sel.Source + ", which is no registry: a git commit is not fetched"
		return pl, nil
	case !cratesIOSources[sel.Source]:
		pl.NotFetchable = "its lock entry takes it from " + sel.Source + ", which is not crates.io"
		return pl, nil
	}
	pl.Hash = sel.Checksum
	dir, held, err := p.heldDir(sel)
	if err != nil {
		return pl, err
	}
	pl.Held = dir != "" && held
	return pl, nil
}
