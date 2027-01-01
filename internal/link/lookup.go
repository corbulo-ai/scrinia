package link

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// lookup answers name, type and signature queries over a RepoRecord by binary search: a link unit's record of the
// units it touches (the summary code reads its member units' the same way).
type lookup struct {
	r    *store.RepoRecord
	repo map[string]bool // module paths of repository units: import paths and member files' (RepoRecord.Modules)
	// modules are per repository unit row its module paths beyond its import path
	modules map[uint32][]string
	units   int             // repository unit rows (the first rows of Units)
	failed  map[string]bool // import paths with a unit whose link scan failed
	byID    map[unitID]uint32
	// touches are the import paths a link unit's scan says it resolves names in (nil: no restriction, for the
	// repository-wide units); a lookup in a package outside them is recorded in outside.
	touches map[string]bool
	outside map[string]bool
	// exported is where the exports of a symbol asked for begin (export): a unit names the same symbol many times
	exported map[symName]int
}

// symName is what an export is found by.
type symName struct{ pkg, recv, name string }

// export is the first row of the exports named s, or the row they would be at.
func (lk *lookup) export(s symName) int {
	if i, ok := lk.exported[s]; ok {
		return i
	}
	e := &lk.r.Exports
	i := sort.Search(len(e.Key), func(i int) bool { return lk.exportCmp(i, s) >= 0 })
	if lk.exported == nil {
		lk.exported = map[symName]int{}
	}
	lk.exported[s] = i
	return i
}

// exportCmp orders export row i against s: by package, receiver, then name.
func (lk *lookup) exportCmp(i int, s symName) int {
	e := &lk.r.Exports
	if c := strings.Compare(lk.str(e.Path[i]), s.pkg); c != 0 {
		return c
	}
	if c := strings.Compare(lk.str(e.Recv[i]), s.recv); c != 0 {
		return c
	}
	return strings.Compare(lk.str(e.Name[i]), s.name)
}

// unitLookup is a link unit's lookup: restricted to its touch paths (touchedOf's).
func unitLookup(r *store.RepoRecord, paths []string) *lookup {
	lk := newLookup(r)
	lk.touches = map[string]bool{}
	for _, id := range paths {
		// a touched package identity carrying its directory (model.PackageID) touches its import path too: a
		// catalogue rule names the import path, and a ruled call is linked under it (ruledStubs)
		lk.touches[id], lk.touches[model.PackageImportPath(id)] = true, true
	}
	return lk
}

// touchPaths are the packages a link unit reads, sorted: touches (the touches its scan lists, and the packages
// declaring the members it resolves through types' method sets: memberPackages), and the packages declaring a method a
// callback of a catalogue rule of a touched package's callee names (Catalog.CallbackPackages), which link resolves
// the callback in (callbackMethods) though the unit's code may name nothing of them.
func touchPaths(touches []string, cat *catalog.Catalog) []string {
	set := map[string]bool{}
	for _, id := range touches {
		set[id] = true
		if cat == nil {
			continue
		}
		for _, q := range cat.CallbackPackages(model.PackageImportPath(id)) {
			set[q] = true
		}
	}
	return sortedKeys(set)
}

// touch records a lookup in package pkg outside the unit's touches. Whether a path is a repository package is known
// only for the touched paths (a link unit's record holds their units only), so a lookup in any other package is
// one: its answer would not be in the unit's key.
func (lk *lookup) touch(pkg string) {
	if lk.touches != nil && pkg != "" && !lk.touches[pkg] {
		if lk.outside == nil {
			lk.outside = map[string]bool{}
		}
		lk.outside[pkg] = true
	}
}

// TouchError is a link unit's lookup in a package its scan's touches do not list: a defect of the
// touches, which the link key would miss.
type TouchError struct {
	Unit  string
	Paths []string
}

func (e *TouchError) Error() string {
	return fmt.Sprintf("%s: link looked up names in %s, outside its touches", e.Unit, strings.Join(e.Paths, ", "))
}

// touched reports whether a lookup in package pkg is inside the unit's touches (always, for a repository-wide lookup).
func (lk *lookup) touched(pkg string) bool {
	return lk.touches == nil || lk.touches[pkg]
}

// touchErr returns the unit's TouchError, or nil when every lookup was inside its touches.
func (lk *lookup) touchErr(unit string) error {
	if len(lk.outside) == 0 {
		return nil
	}
	return &TouchError{Unit: unit, Paths: sortedKeys(lk.outside)}
}

func newLookup(r *store.RepoRecord) *lookup {
	lk := &lookup{r: r, repo: map[string]bool{}, failed: map[string]bool{}, modules: map[uint32][]string{}}
	for i, p := range r.Modules.Path {
		lk.repo[r.Strings.At(p)] = true
		lk.modules[r.Modules.Unit[i]] = append(lk.modules[r.Modules.Unit[i]], r.Strings.At(p))
	}
	for i, k := range r.Units.Kind {
		switch k {
		case model.LinkUnitRepo:
			lk.repo[r.Strings.At(r.Units.Path[i])] = true
			lk.units = i + 1
		case model.LinkUnitFailed:
			lk.failed[r.Strings.At(r.Units.Path[i])] = true
		case model.LinkUnitInvalid, model.LinkUnitLibrary, model.LinkUnitMissing, model.LinkUnitOpaque, model.LinkUnitFallback,
			model.LinkUnitDispatch:
		}
	}
	return lk
}

func (lk *lookup) str(x model.StrIx) string {
	if x == model.NoStr || int(x) >= lk.r.Strings.Len() {
		return ""
	}
	return lk.r.Strings.At(x)
}

// target is a resolved declaration: an export row of a repository unit, or an external declaration.
type target struct {
	repo bool
	unit uint32 // repository unit row (repo), else row added by the caller
	key  model.KeyHash
	row  int // export row (repo)
	ext  unitID
	recv string
	name string
	// overload is the declaration's overload key as the call's symbol states it (model.Syms.Overload); "" when the
	// name is that identity. An external declaration is keyed by it, so overloads of one owner and name are two
	// declarations.
	overload string
}

// callee is t's catalogue identity in package pkg: the overload key when the language states one, else the name.
func (t target) callee(pkg string) catalog.Callee {
	name := t.name
	if t.overload != "" {
		name = t.overload
	}
	return catalog.Callee{Pkg: pkg, Recv: t.recv, Name: name}
}

// resolve returns the declarations symbol s names: every export of its package with its receiver and name (and
// ordinal for a closure) — several under different conditions are alternatives — or one external declaration. A
// package with a unit whose link scan failed also resolves to that package's LinkUnitFailed target, an alternative:
// the failed unit may declare it, and refs to it are Open (ReasonInternalFailure).
func (lk *lookup) resolve(b *repoBuilder, s sym) []target {
	if lk.repo == nil {
		*lk = *newLookup(lk.r)
	}
	lk.touch(s.pkg)
	if !lk.repo[s.pkg] {
		kind := model.LinkUnitLibrary
		if s.kind == model.SymUnknown {
			kind = model.LinkUnitMissing
		}
		t := target{ext: unitID{path: s.pkg, kind: kind}, key: externalKey(s.pkg, s.recv, s.catalogueName()), recv: s.recv, name: s.name,
			overload: s.overload}
		if b != nil {
			t.unit = b.unit(t.ext)
		}
		return []target{t}
	}
	e := &lk.r.Exports
	n, at := len(e.Key), symName{s.pkg, s.recv, s.name}
	i := lk.export(at)
	var out []target
	for ; i < n && lk.exportCmp(i, at) == 0; i++ {
		closure := e.Kind[i] == model.DeclCallable && model.CallableKind(e.Sub[i]) == model.CallableClosure
		if (s.name == "" || closure || s.flags&model.SymOverload != 0) && e.Ord[i] != s.ord {
			continue // a closure (named by its binding or not: two of one maker may share a name), or one overload of the name: the declaration of that ordinal
		}
		out = append(out, target{repo: true, unit: e.Unit[i], key: e.Key[i], row: i, recv: s.recv, name: s.name, overload: s.overload})
	}
	if lk.failed[s.pkg] {
		t := target{ext: unitID{path: s.pkg, kind: model.LinkUnitFailed}, key: externalKey(s.pkg, s.recv, s.catalogueName()), recv: s.recv,
			name: s.name, overload: s.overload}
		if b != nil {
			t.unit = b.unit(t.ext)
		}
		out = append(out, t)
	}
	return out
}

// moduleCallables are the callables module pkg exports under a name (RepoRecord.ExportNames): its namespace object's
// function members, each once, in export row order.
func (lk *lookup) moduleCallables(pkg string) []target {
	lk.touch(pkg)
	e := &lk.r.Exports
	xn := &lk.r.ExportNames
	lo := sort.Search(len(e.Key), func(i int) bool { return lk.str(e.Path[i]) >= pkg })
	var out []target
	r := sort.Search(len(xn.Export), func(j int) bool { return xn.Export[j] >= uint32(lo) })
	for ; r < len(xn.Export) && int(xn.Export[r]) < len(e.Key) && lk.str(e.Path[xn.Export[r]]) == pkg; r++ {
		x := int(xn.Export[r])
		if n := len(out); n > 0 && out[n-1].row == x {
			continue // a second name of the same callable
		}
		out = append(out, target{repo: true, unit: e.Unit[x], key: e.Key[x], row: x, recv: lk.str(e.Recv[x]), name: lk.str(e.Name[x])})
	}
	return out
}

// resolveMethod is the unit and key of the declaration a method set entry names, its first alternative: the method
// table records where the method is declared (its package, through the unit); a method declared once per build
// condition has an alternative per condition, and every reader of a candidate or callback resolves the entry's
// symbol again for all of them (methodPostings, callbackOn, registeredOn).
func (lk *lookup) resolveMethod(b *repoBuilder, s sym) (uint32, model.KeyHash) {
	s.kind = model.SymMethod
	ts := lk.resolve(b, s)
	if len(ts) == 0 {
		return model.NoIndex, model.KeyHash{}
	}
	return ts[0].unit, ts[0].key
}

// typ returns the row of named type (pkg, name).
func (lk *lookup) typ(pkg, name string) (int, bool) {
	if lk.repo == nil {
		*lk = *newLookup(lk.r)
	}
	lk.touch(pkg)
	t := &lk.r.Types
	n := len(t.Pkg)
	less := func(i int) bool {
		p := lk.str(t.Pkg[i])
		return p > pkg || p == pkg && lk.str(t.Name[i]) >= name
	}
	i := sort.Search(n, less)
	if i < n && lk.str(t.Pkg[i]) == pkg && lk.str(t.Name[i]) == name {
		return i, true
	}
	return 0, false
}

// declares reports whether repository unit row u declares under module path pkg: its import path or one of its
// member files' (RepoRecord.Modules).
func (lk *lookup) declares(u uint32, pkg string) bool {
	if lk.repo == nil {
		*lk = *newLookup(lk.r)
	}
	if lk.str(lk.r.Units.Path[u]) == pkg {
		return true
	}
	for _, m := range lk.modules[u] {
		if m == pkg {
			return true
		}
	}
	return false
}

// unitID returns the identity of row u of the record's unit table.
func (lk *lookup) unitID(u uint32) unitID {
	t := &lk.r.Units
	return unitID{path: lk.str(t.Path[u]), config: lk.str(t.Config[u]), variant: lk.str(t.Variant[u]), dir: lk.str(t.Dir[u]), kind: t.Kind[u]}
}
