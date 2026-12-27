package python

import (
	"fmt"
	"net/url"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The planned libraries of a run (lang.LibraryPlanner): the distributions the repository's own import
// statements name, at the version the lockfiles select, with the hash and archive URL the lock states. An import is
// a distribution's by its top-level name: the held distribution whose files provide it (the import-name table the
// unit's resolution uses), else the locked distribution of that name (PEP 503). A lock states no import names of a
// distribution, so an import under another name (yaml for PyYAML) is matched only once the distribution is held,
// never guessed from its name. A production requirement the project declares is planned whether or not an import
// names it: its held files state its import names, so the next plan matches the import under another name; held, it
// stays planned (a prune keeps it, no round fetches it again).

// defaultIndex is the index uv.lock names for a package from PyPI itself.
const defaultIndex = "https://pypi.org/simple"

// PlannedLibraries are the distributions the unit's imports look for in the held directory (front.Libraries), and the
// production requirements the project declares. A module of the repository, of the checkout's library files, or of
// no locked distribution (the standard library's) plans nothing.
func (l *Language) PlannedLibraries(outs []front.Output, failed []string, r *front.LibraryRun) ([]lang.PlannedLibrary, error) {
	src, err := l.read(outs, failed, r.Manifests)
	if err != nil {
		return nil, err
	}
	m, _ := l.manifests.read(r.Manifests)
	if m == nil || !m.readable {
		return nil, nil // no lock selects a version: the unit's dependencies are open (Modules)
	}
	reg, err := newRegistry(r, m)
	if err != nil {
		return nil, err
	}
	u := &unit{l: l, mods: src.alias, failed: src.failed, order: src.mods, own: src.own}
	tops := map[string]bool{}
	u.eachImport(func(s importSpec) {
		top := firstPart(s.base)
		if _, ours := u.mods[top]; top == "" || s.open || ours || u.failed[top] || u.packageOf(top) {
			return // a module of the repository
		}
		tops[top] = true
	})
	var plan lang.LibraryPlan
	add := func(p lang.PlannedLibrary) {
		plan.Record(p)
		plan.Direct(p.Ecosystem, p.Module, p.Version)
	}
	named := map[string]bool{} // the distributions an import names, by PEP 503 name
	for _, top := range sortedKeys(tops) {
		lm, _ := reg.locate(top)
		switch {
		case lm != nil && lm.held:
			named[lm.lib.lib.Module] = true
			add(lockPlanned(lm.lib.dep, true))
			continue
		case lm != nil:
			continue // the checkout's library code: nothing is fetched for it
		}
		n := NormalizedName(top)
		versions := m.byName[n]
		switch len(versions) {
		case 0:
			if from, ok := m.remote[n]; ok {
				named[n] = true
				add(lang.PlannedLibrary{Library: lang.Library{Ecosystem: ecosystem, Module: n},
					NotFetchable: "its lock entry installs it from " + from + ", which is no registry"})
			}
			continue // no distribution of the name is locked: the standard library's, or an undeclared one
		case 1:
			held, err := isHeld(r.Libs, versions[0])
			if err != nil {
				return nil, err
			}
			add(lockPlanned(versions[0], held))
		default:
			add(lang.PlannedLibrary{Library: lang.Library{Ecosystem: ecosystem, Module: n},
				NotFetchable: fmt.Sprintf("the lockfiles select %d versions of it: which one is installed is the environment's", len(versions))})
		}
		named[n] = true
	}
	if reg.err != nil {
		return nil, reg.err
	}
	for _, d := range m.declared {
		n := NormalizedName(requirementName(d.req))
		versions := m.byName[n]
		if d.groups&model.GroupProduction == 0 || named[n] || len(versions) != 1 {
			continue
		}
		held, err := isHeld(r.Libs, versions[0])
		if err != nil {
			return nil, err
		}
		add(lockPlanned(versions[0], held))
	}
	return plan.Sorted(), nil
}

// LibraryEcosystem is pypi: every version the plan names is a distribution of it (front.Libraries).
func (l *Language) LibraryEcosystem() string { return ecosystem }

// lockPlanned is lock entry v as a planned library: its version with the hash and archive URL its entry states, and
// the index it comes from when that is not PyPI (by the archive URL's scheme and host: where the fetch takes it). An
// entry of another index whose lock names no archive URL there (a poetry.lock legacy source) is not fetchable: the
// fetch looks an archive up by hash on the configured index only.
func lockPlanned(v locked, held bool) lang.PlannedLibrary {
	p := lang.PlannedLibrary{Library: lang.Library{Ecosystem: ecosystem, Module: NormalizedName(v.name), Version: v.version, Hash: v.integrity},
		Held: held, URL: v.url}
	if v.index != "" && v.index != defaultIndex {
		if v.url == "" {
			p.NotFetchable = "its lock takes it from the index " + v.index + " and names no archive there"
		} else if u, err := url.Parse(v.url); err == nil && u.Host != "" {
			p.Registry = u.Scheme + "://" + u.Host
		}
	}
	return p
}

// isHeld reports whether the held directory of libs holds a finished fetch of lock entry v.
func isHeld(libs *lang.Libraries, v locked) (bool, error) {
	if libs == nil || libs.Held == "" {
		return false, nil
	}
	disk, named := heldPath(libs.Held, v)
	if !named {
		return false, nil
	}
	_, ok, err := lang.HeldHash(disk)
	if err != nil {
		return false, fmt.Errorf("library %s %s: %w", v.name, v.version, err)
	}
	return ok, nil
}
