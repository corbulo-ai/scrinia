package link

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// dependency is the dependency module an import path belongs to, at the version selected for the unit's module
// (store.ExternalImports); version is "" when no lock entry selects one.
type dependency struct {
	ecosystem, module, version string
}

// dependencyOf is the dependency module of the unit's external import i; false for an import of no dependency (the
// standard library, a repository module no requirement wires, a vendored package).
func dependencyOf(r *store.UnitRecord, i int) (dependency, bool) {
	x := &r.External
	if x.DepKind[i] != model.ModuleDependency || x.DepName[i] == model.NoStr || x.DepEcosystem[i] == model.NoStr {
		return dependency{}, false
	}
	d := dependency{ecosystem: r.Strings.At(x.DepEcosystem[i]), module: r.Strings.At(x.DepName[i])}
	if v := x.DepVersion[i]; v != model.NoStr {
		d.version = r.Strings.At(v)
	}
	return d, true
}

// demandKey is one demanded callee at one dependency version.
type demandKey struct {
	dep    dependency
	callee catalog.Callee
}

// demandSite is a call op that demanded a callee.
type demandSite struct {
	key    demandKey
	caller model.KeyHash
	op     int
}

// demanded records a call op of callee, a library callee the catalogue has no rule of: when its
// package belongs to a dependency module, it is on the unit's demand list. A callee of the standard library or of
// no known module is not (no dependency source of a selected version answers it).
func (l *linker) demanded(f *fn, i int, callee catalog.Callee) {
	d, ok := l.deps[callee.Pkg]
	if !ok {
		return
	}
	k := demandKey{d, callee}
	if st := (demandSite{k, f.key, i}); !l.demandSites[st] {
		l.demandSites[st] = true
		l.demand[k]++
	}
}

// demandRows writes the unit's demand rows (model.Demand) in key order: Unpinned when no version is selected (no
// slice of the dependency can be imported), none otherwise.
func (l *linker) demandRows(p *model.AggregatePortion, in *model.Interner) {
	keys := make([]demandKey, 0, len(l.demand))
	for k := range l.demand {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return demandText(keys[i]) < demandText(keys[j]) })
	t := &p.Demand
	for _, k := range keys {
		reason := model.ReasonInvalid
		if k.dep.version == "" {
			reason = model.ReasonUnpinned
		}
		t.Ecosystem, t.Module, t.Version = append(t.Ecosystem, in.Intern(k.dep.ecosystem)), append(t.Module, in.Intern(k.dep.module)), append(t.Version, in.Intern(k.dep.version))
		t.Pkg, t.Recv, t.Name = append(t.Pkg, in.Intern(k.callee.Pkg)), append(t.Recv, in.Intern(k.callee.Recv)), append(t.Name, in.Intern(k.callee.Name))
		t.Reason, t.Sites = append(t.Reason, reason), append(t.Sites, l.demand[k])
	}
}

// demandText is a demand key's order: the text of its columns, separated by a byte no name holds.
func demandText(k demandKey) string {
	return store.DemandText(k.dep.ecosystem, k.dep.module, k.dep.version, k.callee.Pkg, k.callee.Recv, k.callee.Name)
}
