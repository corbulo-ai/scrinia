package golang

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// resolveImports resolves every import of unit u, creating the units its imports need under u's configuration. A
// library unit's are those its kept declarations use (closeNeeds), and each import of a library package adds what
// the unit needs of it to that package's needs (demand); it is resolved again, from nothing, when its own grow.
func (p *plan) resolveImports(u int) {
	un := p.units[u]
	un.imports, un.deps, un.pruned = nil, nil, nil
	var nd *unitNeeds
	if un.isLibrary() {
		nd = p.closeNeeds(u)
		un.keep = nd.keep
		if !un.planned {
			un.planned = true
			p.libPlanned[un.dir] = append(p.libPlanned[un.dir], u)
		}
	}
	seen := map[string]bool{}
	var paths []string
	for _, f := range un.files {
		for _, im := range p.headers[f].Imports {
			if !seen[im] {
				seen[im] = true
				paths = append(paths, im)
			}
		}
	}
	sort.Strings(paths)
	deps := map[int]bool{}
	for _, ip := range paths {
		if nd != nil && p.libraryImportUnused(un, nd, ip) {
			if un.pruned == nil {
				un.pruned = map[string]bool{}
			}
			un.pruned[ip] = true // used only by what the slice does not import (library_imports.go)
			continue
		}
		r := p.resolve(un, ip)
		if r.Kind == importUnit {
			deps[r.Unit] = true
			p.demand(un, nd, ip, r.Unit)
		}
		un.imports = append(un.imports, r)
	}
	for d := range deps {
		un.deps = append(un.deps, d)
	}
	sort.Ints(un.deps)
}

// resolve resolves one import path of un: cgo, unsafe, the standard library, the module's vendor tree, the module,
// its workspace and local replacements (exact), the held library of a module it requires, another module of the
// checkout no manifest wires (S1-9: convention, open; unresolved when two directories declare its module), a tree
// outside every module whose imports state its path (stated_paths.go: convention, open), or nothing.
func (p *plan) resolve(un *unit, ip string) importRes {
	switch {
	case ip == "C":
		return importRes{Path: ip, Kind: importCgo, Basis: model.BasisSyntax, Compl: model.CompletenessOpen,
			Reason: model.ReasonForeignCode, Detail: "cgo: C declarations are not modeled"}
	case ip == "unsafe":
		return importRes{Path: ip, Kind: importUnsafe, Basis: model.BasisResolved, Compl: model.CompletenessExact}
	case p.lang.std.IsStd(ip) && (un.module == nil || un.module.Path != stdModule):
		return importRes{Path: ip, Kind: importStd, Basis: model.BasisResolved, Compl: model.CompletenessExact}
	case un.module != nil && un.module.Library != nil:
		return p.resolveInLibrary(un, ip)
	}
	if p.vendorWithheld(un.module, ip) {
		// the module's vendor tree provides ip and the run's scope withheld the tree as third-party code: it is a
		// library, its held source the checkout
		if r, ok := p.library(un, ip); ok {
			return r
		}
	}
	dir, basis, compl, ok, amb := p.locate(un.module, ip)
	if amb != nil || (ok && basis == model.BasisConvention) {
		// A checkout copy no manifest wires (a library's source held as a test fixture, a sibling module): when the
		// unit's module requires the import's module, the go command builds the required version, not the copy.
		if r, ok := p.library(un, ip); ok {
			return r
		}
	}
	if amb != nil {
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonConfiguration,
			Detail: "module " + amb.module + " is declared by " + strings.Join(amb.dirs, ", ") + " and no go.mod replace or go.work chooses one"}
	}
	if !ok {
		if r, ok := p.library(un, ip); ok {
			return r
		}
		if r, ok := p.sibling(un, ip); ok {
			return r
		}
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
			Detail: "not in the standard library, the checkout or a vendor tree; dependencies are never downloaded"}
	}
	target := -1
	if un.variant == variantXTest && dir == un.dir {
		target = p.unitFor(dir, variantInTest, un.config, nil, true)
	}
	if target < 0 {
		target = p.unitFor(dir, variantProd, un.config, nil, true)
	}
	if target < 0 {
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
			Detail: "resolves to " + dir + ", which has no Go files under configuration " + un.config.String()}
	}
	r := importRes{Path: ip, Kind: importUnit, Unit: target, Basis: basis, Compl: compl}
	if !un.config.Cgo && p.cgoExcluded(dir, target) {
		// The package declares part of its API in cgo files, which this configuration (cgo off) leaves out: a name
		// they declare is missing here because of the build mode, not because the package is missing.
		r.Compl, r.Reason = model.CompletenessOpen, model.ReasonBuildModeDependent
		r.Detail = "cgo files of " + dir + " are excluded under " + un.config.String()
	}
	return r
}

// cgoExcluded reports whether dir has non-test cgo files the target unit does not include.
func (p *plan) cgoExcluded(dir string, target int) bool {
	in := map[int]bool{}
	for _, f := range p.units[target].files {
		in[f] = true
	}
	for _, f := range p.byDir[dir] {
		if p.headers[f].Facts.Cgo && !in[f] && !isTestFile(p.files[f].Path) {
			return true
		}
	}
	return false
}

// locate maps an import path to a checkout directory.
func (p *plan) locate(mod *module, ip string) (dir string, basis model.Basis, compl model.Completeness, ok bool, amb *ambiguousCopy) {
	if mod != nil && mod.Path == stdModule {
		// the standard library's packages have import paths with no module prefix
		if d := path.Join(mod.Dir, ip); len(p.byDir[d]) > 0 {
			return d, model.BasisResolved, model.CompletenessExact, true, nil
		}
	}
	if mod != nil && mod.Vendor && mod.VendorPkgs[ip] {
		return path.Join(mod.Dir, "vendor", ip), model.BasisResolved, model.CompletenessExact, true, nil
	}
	if mod != nil {
		roots := map[string]string{}
		if mod.Path != "" {
			roots[mod.Path] = mod.Dir
		}
		for mp, d := range mod.Replaces {
			roots[mp] = d
		}
		if w := mod.Workspace; w != nil {
			for _, use := range w.Uses {
				if m := p.mods.byDir[use]; m != nil && m.Path != "" {
					roots[m.Path] = m.Dir
				}
			}
			for mp, d := range w.Replaces {
				roots[mp] = d
			}
		}
		if d, ok := longestPrefix(roots, ip); ok {
			// Below a nested go.mod the matched module's path names no package: the
			// directory belongs to another module, which nothing here wires: the checkout copy by convention.
			if owner := p.mods.moduleOf(d); owner != nil && !isRoot(roots, owner.Dir) {
				return d, model.BasisConvention, model.CompletenessOpen, true, nil
			}
			return d, model.BasisResolved, model.CompletenessExact, true, nil
		}
	}
	roots := map[string]string{}
	declared := map[string][]string{} // module path → every directory of the checkout declaring it
	for _, m := range p.mods.byDir {
		if m.Path != "" {
			roots[m.Path] = m.Dir
			declared[m.Path] = append(declared[m.Path], m.Dir)
		}
	}
	if mp, ok := longestModule(roots, ip); ok {
		if dirs := declared[mp]; len(dirs) > 1 {
			// Two copies of one module path and no manifest choosing: neither is the copy by convention.
			sort.Strings(dirs)
			return "", model.BasisInvalid, model.CompletenessInvalid, false, &ambiguousCopy{module: mp, dirs: dirs}
		}
		d, _ := longestPrefix(roots, ip)
		return d, model.BasisConvention, model.CompletenessOpen, true, nil
	}
	if d, ok := p.inStatedTree(ip); ok {
		return d, model.BasisConvention, model.CompletenessOpen, true, nil
	}
	return "", model.BasisInvalid, model.CompletenessInvalid, false, nil
}

// ambiguousCopy is an import whose module the checkout holds in several directories that no go.mod replace or
// go.work chooses between.
type ambiguousCopy struct {
	module string
	dirs   []string
}

// longestModule is the module path of roots that is the longest prefix of ip.
func longestModule(roots map[string]string, ip string) (string, bool) {
	best := ""
	for mp := range roots {
		if (ip == mp || strings.HasPrefix(ip, mp+"/")) && len(mp) > len(best) {
			best = mp
		}
	}
	return best, best != ""
}

// longestPrefix finds the module path that is the longest prefix of ip and joins the rest to its directory.
func longestPrefix(roots map[string]string, ip string) (string, bool) {
	best := ""
	for mp := range roots {
		if (ip == mp || strings.HasPrefix(ip, mp+"/")) && len(mp) > len(best) {
			best = mp
		}
	}
	if best == "" {
		return "", false
	}
	rest := strings.TrimPrefix(strings.TrimPrefix(ip, best), "/")
	d := roots[best]
	if rest == "" {
		return d, true
	}
	if d == "." {
		return rest, true
	}
	return d + "/" + rest, true
}

// breakCycles removes import edges that close a cycle (the go command rejects import cycles) and records each as
// an unresolved import of the importer, so the dependency graph the run schedules is acyclic.
func (p *plan) breakCycles() {
	const (
		white = iota
		grey
		black
	)
	color := make([]int, len(p.units))
	var visit func(u int)
	visit = func(u int) {
		color[u] = grey
		kept := p.units[u].deps[:0]
		for _, d := range p.units[u].deps {
			if color[d] == grey {
				p.markCycle(u, d)
				continue
			}
			if color[d] == white {
				visit(d)
			}
			kept = append(kept, d)
		}
		p.units[u].deps = kept
		color[u] = black
	}
	for u := range p.units {
		if color[u] == white {
			visit(u)
		}
	}
}

func (p *plan) markCycle(u, d int) {
	for i, r := range p.units[u].imports {
		if r.Kind == importUnit && r.Unit == d {
			p.units[u].imports[i] = importRes{Path: r.Path, Kind: importUnresolved, Unit: -1,
				Reason: model.ReasonTypeCheckError, Detail: "import cycle: " + p.units[d].importPath}
		}
	}
}

// stdModule is the module path of the standard library's own go.mod: a checkout that is the standard library
// resolves its imports from its own source (the stdsum tool indexes it so), never from the artifact of itself.
const stdModule = "std"

// sibling resolves an import no checkout directory provides to another repository of the run's project: the module providing the import path declared by exactly one other repository, whose latest generation
// publishes the package's export data, serves it as a stub would — only when that is the code the unit's build uses.
// A commit is not a version until tags are read, so the sibling is the required version only when the version the
// unit's go.mod selects (after its replace directives) is a pseudo-version naming the sibling's commit: the import is
// then exact. When the unit's module requires no version of the module (no go.mod, or no require line), nothing
// states the version and the sibling serves it Open (StubVersion). When the go.mod selects another version (a tag,
// another commit's pseudo-version, another module, a directory), the sibling's code is not the code that builds and
// typing the importer against it would state another version's API: the import is unresolved (MissingDependency),
// and the generation does not depend on which repositories were published before it. A module two other
// repositories declare has no provider: the import is unresolved (ProviderAmbiguous). Otherwise the embedded stubs
// are tried as before. Detail (which the unit's keys hash) names the provider repository, the module and the export
// data's digest, not the generation: a re-index of the provider that leaves its exports unchanged leaves the
// importer's keys unchanged.
func (p *plan) sibling(un *unit, ip string) (importRes, bool) {
	if p.lang.project == nil {
		return importRes{}, false
	}
	s, err := p.lang.project.Lookup(p.ctx, ecosystem, ip, un.config.String())
	if err != nil {
		if p.err == nil {
			p.err = fmt.Errorf("looking up %s among the project's repositories: %w", ip, err)
		}
		return importRes{}, false
	}
	switch s.Find {
	case store.SiblingAmbiguous:
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonProviderAmbiguous,
			Detail: "module " + s.Module + " is declared by " + strings.Join(s.Providers, ", ") + " of the project: none is its provider"}, true
	case store.SiblingFound:
		r := importRes{Path: ip, Kind: importStub, Sibling: true, Basis: model.BasisResolved, Compl: model.CompletenessOpen,
			Reason: model.ReasonStubVersion, Stub: s.Data}
		if un.module != nil {
			if importer, mod, ver := p.providing(un, ip); mod != "" {
				sel := importer.selects(mod, ver)
				if !sel.atCommit(s.Module, s.Commit) {
					return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
						Detail: fmt.Sprintf("%s is not held, and the project's repository %s declares %s at commit %s, not known to be that version",
							sel.text(), s.Repository, s.Module, s.Commit)}, true
				}
				r.Compl, r.Reason, r.Required, r.Version = model.CompletenessExact, model.ReasonInvalid, sel.SrcVersion, sel.SrcVersion
			}
		}
		r.Detail = fmt.Sprintf("sibling %s %s %s (required %s)", s.Repository, s.Module, s.Digest, r.Required)
		return r, true
	case store.SiblingNone:
	}
	return importRes{}, false
}

// isRoot reports whether dir is the root directory of one of the module roots a resolution matched against.
func isRoot(roots map[string]string, dir string) bool {
	for _, d := range roots {
		if d == dir {
			return true
		}
	}
	return false
}

// vendorWithheld reports whether mod's vendor tree lists import path ip and none of the package's files is among the
// repository's source: the run's scope withheld the tree.
func (p *plan) vendorWithheld(mod *module, ip string) bool {
	if mod == nil || !mod.Vendor || !mod.VendorPkgs[ip] {
		return false
	}
	dir := path.Join(mod.Dir, "vendor", ip)
	return len(p.byDir[dir]) == 0 && len(p.checkout.byDir[dir]) > 0
}
