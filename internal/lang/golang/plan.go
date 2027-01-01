package golang

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// variant is which package of a directory a unit checks.
type variant uint8

const (
	variantProd   variant = iota + 1 // the package's non-test files
	variantInTest                    // non-test files plus in-package _test.go files (they may add methods)
	variantXTest                     // the external test package (package x_test)
)

var variantNames = map[variant]string{variantProd: "prod", variantInTest: "test", variantXTest: "xtest"}

// importKind is how one import of a unit resolved.
type importKind uint8

const (
	importStd        importKind = iota + 1 // the standard library's declarations (embedded artifact)
	importUnit                             // another unit of the run: the checkout's, or a library slice's (library.go)
	importCgo                              // the cgo pseudo-package "C"
	importUnsafe                           // the unsafe package (built into the type checker)
	importUnresolved                       // nothing provides it
	importStub                             // a third-party package served by the embedded stub artifact
)

var importKindNames = map[importKind]string{importStd: "std", importUnit: "unit", importCgo: "cgo",
	importUnsafe: "unsafe", importUnresolved: "unresolved", importStub: "stub"}

// importRes is the resolution of one import path of a unit.
type importRes struct {
	Path   string             // import path
	Kind   importKind         // how it resolved
	Unit   int                // the unit providing it (importUnit)
	Basis  model.Basis        // evidence: Resolved (module, workspace, replace, vendor) or Convention (S1-9)
	Compl  model.Completeness // Exact, or Open for a checkout copy no manifest wires
	Reason model.Reason       // for importUnresolved
	Detail string             // what was tried
	Stub   []byte             // importStub: the package's export data
	// Sibling: an importStub served by another repository of the project (its published export data), not by the
	// embedded artifact; Detail names the repository, the module and the data's digest.
	Sibling bool
	// importStub: the version the unit's module requires of the stub's module ("" for none) and the stub's own.
	Required, Version string
}

// unit is one type-check: a directory's package variant under one configuration.
type unit struct {
	dir        string
	module     *module
	importPath string
	pkgID      string            // the package's identity in keys and symbols (model.PackageID)
	shared     bool              // another directory declares importPath too
	pkgIDs     map[string]string // import path → identity of each shared package among the units it imports, transitively
	pkgClash   []string          // import paths two of those units declare from different directories
	variant    variant
	config     Config
	files      []int // indices into plan.files, in path order
	owned      []int // the files whose facts come from this unit (first configuration selecting them)
	context    bool  // created only as the context of an importer's configuration
	imports    []importRes
	deps       []int           // units this one imports, sorted
	facts      []int           // units holding the declarations its code names from outside its own files (factUnits)
	cgo        bool            // a file imports "C"
	cost       int64           // bytes of source
	pruned     map[string]bool // a library unit's imports its kept declarations do not use: never resolved (library_imports.go)
	keep       map[string]bool // the names a narrowed library unit's kept declarations declare (library_needs.go); nil: every declaration
	planned    bool            // a library unit whose imports were resolved: resolved again when its package's needs grow
}

// unitAsk is what a unit is asked for by: a directory's variant under a configuration (Config.String).
type unitAsk struct {
	dir     string
	variant variant
	config  string
}

// plan is the resolve plan of one run.
type plan struct {
	lang        *Language
	lim         *capacity.Limits // the run's limits: the width a unit's functions are translated at (settleAll)
	files       []lang.File
	headers     []header
	mods        *modules
	byDir       map[string][]int // Go source files per directory
	units       []*unit
	memo        map[string]int  // the unit of a directory's variant with these files (unitFor)
	asked       map[unitAsk]int // the same by what was asked for, once found
	uncovered   []Uncovered
	outside     []string                   // directories with Go files outside every module
	stated      []tree                     // the trees among them whose own imports state their import path (stated_paths.go)
	vendorOwned map[int]bool               // vendored files already owned by a unit
	explain     *explainTarget             // the -explain target, when the run explains one
	src         lang.Source                // the checkout: whether a generated file's input is in it
	generated   map[int]generatedInput     // per generated file (index into files) its input, once looked up
	apps        map[*module]bool           // application modules (findApplications)
	ctx         context.Context            // the planning run's context (project lookups)
	err         error                      // the first project lookup that failed: planning fails with it
	libMods     map[string]*module         // library module path → its held version as a module (nil: not held)
	planned     lang.LibraryPlan           // every version looked for in the held directory, held or not
	libDirs     map[string]bool            // library directories whose files are loaded
	libFiles    map[string]heldFile        // library file run path → where it is held
	checkout    *checkoutLibraries         // the checkout's third-party files the scope withheld: vendor trees read as libraries
	libUses     map[int]*fileUses          // a file's declaration pieces and what they name, while the plan is built (library_imports.go)
	libNeeds    map[string]map[string]bool // library directory → the names needed of its package (library_needs.go)
	linkNeeds   map[string]map[string]bool // import path → the names the repository's linkname directives bind there
	advised     map[string]map[string]bool // library version and package (advisedKey) → the names the run's advisories name there
	libPlanned  map[string][]int           // library directory → its units whose imports were resolved
	libQueue    []int                      // library units to resolve again: their package's needs grew
	libQueued   map[int]bool               // the units in libQueue
}

func (p *plan) isGo(i int) bool {
	return p.files[i].Role == lang.RoleSource && strings.HasSuffix(p.files[i].Path, ".go")
}

func isTestFile(name string) bool { return strings.HasSuffix(name, "_test.go") }

// build forms every unit: for each directory (not vendored) its configurations, and per configuration its prod,
// in-package test and external test units; then the imports of every unit, creating the units they need.
func (p *plan) build() {
	p.byDir, p.memo, p.asked, p.vendorOwned = map[string][]int{}, map[string]int{}, map[unitAsk]int{}, map[int]bool{}
	for i, f := range p.files {
		if p.isGo(i) {
			p.byDir[path.Dir(f.Path)] = append(p.byDir[path.Dir(f.Path)], i)
		}
	}
	dirs := make([]string, 0, len(p.byDir))
	for d := range p.byDir {
		dirs = append(dirs, d)
	}
	sort.Strings(dirs)
	p.stated = p.statedTrees()
	for _, d := range dirs {
		idx := p.byDir[d]
		if p.files[idx[0]].Class == model.CodeClassVendored {
			continue
		}
		if p.mods.moduleOf(d) == nil {
			p.outside = append(p.outside, d)
		}
		cf := make([]coverFile, len(idx))
		for j, i := range idx {
			cf[j] = coverFile{path: p.files[i].Path, facts: p.headers[i].Facts}
		}
		configs, assign, unc := p.lang.env().cover(cf)
		p.uncovered = append(p.uncovered, unc...)
		for ci, c := range configs {
			var owned []int
			for j, a := range assign {
				if a == ci {
					owned = append(owned, idx[j])
				}
			}
			for _, v := range []variant{variantProd, variantInTest, variantXTest} {
				p.unitFor(d, v, c, owned, false)
			}
		}
	}
	p.resolveAll()
	p.breakCycles()
	p.packageIDs()
	p.factUnits()
}

// packageIDs sets every unit's package identity (model.PackageID): an import path declared by more than one
// directory is shared (the variants and configurations of one directory count once), and each unit learns the
// identity of every shared package its type check can load — the units it imports and, through their export data,
// the units those import. A repository without a shared path keeps every identity equal to the import path.
func (p *plan) packageIDs() {
	dirs := map[string]string{}
	shared := map[string]bool{}
	for _, u := range p.units {
		if d, ok := dirs[u.importPath]; ok && d != u.dir {
			shared[u.importPath] = true
		}
		dirs[u.importPath] = u.dir
	}
	for _, u := range p.units {
		u.shared = shared[u.importPath]
		u.pkgID = model.PackageID(u.importPath, u.dir, u.shared)
	}
	if len(shared) == 0 {
		return
	}
	done := make([]bool, len(p.units))
	var visit func(i int)
	visit = func(i int) {
		if done[i] {
			return
		}
		done[i] = true
		u := p.units[i]
		u.pkgIDs = map[string]string{}
		clash := map[string]bool{}
		// a unit's own imports name their packages first: what an imported unit loaded under the same path from
		// another directory is one package to the type checker, and is reported (pkgClash)
		for _, d := range u.deps {
			if du := p.units[d]; du.shared {
				u.pkgIDs[du.importPath] = du.pkgID
			}
		}
		for _, d := range u.deps { // sorted and acyclic (breakCycles)
			visit(d)
			ids := p.units[d].pkgIDs
			for _, ip := range sortedPaths(ids) {
				have, ok := u.pkgIDs[ip]
				if ip == u.importPath {
					have, ok = u.pkgID, true
				}
				switch {
				case !ok:
					u.pkgIDs[ip] = ids[ip]
				case have != ids[ip]:
					clash[ip] = true
				}
			}
		}
		u.pkgClash = sortedPaths(clash)
	}
	for i := range p.units {
		visit(i)
	}
}

func sortedPaths[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// packageID is the identity symbols of unit u name the package of import path with: u's own, a shared package's
// among the units its type check loads, else the import path (the standard library, a stub, an unshared package).
func (u *unit) packageID(importPath string) string {
	if importPath == u.importPath {
		return u.pkgID
	}
	if id, ok := u.pkgIDs[importPath]; ok {
		return id
	}
	return importPath
}

// factUnits sets each unit's facts: the units owning the files of the units it imports, and the units owning the
// files it selects but does not own, without itself, sorted by identity (store.ImportRows).
func (p *plan) factUnits() {
	owner := map[int]int{}
	for ui, u := range p.units {
		for _, f := range u.owned {
			owner[f] = ui
		}
	}
	for ui, u := range p.units {
		set := map[int]bool{}
		for _, d := range append([]int{ui}, u.deps...) {
			for _, f := range p.units[d].files {
				if o, ok := owner[f]; ok && o != ui {
					set[o] = true
				}
			}
		}
		u.facts = u.facts[:0]
		for o := range set {
			u.facts = append(u.facts, o)
		}
		sort.Slice(u.facts, func(i, j int) bool {
			return identityLess(p.units[u.facts[i]].identity(), p.units[u.facts[j]].identity())
		})
	}
}

// identity is a unit's identity as the unit table sorts it: package identity, configuration, variant, directory.
func (u *unit) identity() [4]string {
	return [4]string{u.pkgID, u.config.String(), variantNames[u.variant], u.dir}
}

func identityLess(a, b [4]string) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// selected returns the files of dir variant v built under c.
func (p *plan) selected(dir string, v variant, c Config) (files []int, pkg string) {
	var prod, intest, xtest []int
	names := map[string]int{}
	for _, i := range p.byDir[dir] {
		h := p.headers[i]
		if !h.Facts.matches(c, p.lang.env().goVersion) {
			continue
		}
		if !isTestFile(p.files[i].Path) {
			prod = append(prod, i)
			names[h.Package]++
		}
	}
	pkg = majority(names)
	for _, i := range p.byDir[dir] {
		h := p.headers[i]
		if !isTestFile(p.files[i].Path) || !h.Facts.matches(c, p.lang.env().goVersion) {
			continue
		}
		switch {
		case pkg != "" && h.Package == pkg+"_test", pkg == "" && strings.HasSuffix(h.Package, "_test"):
			xtest = append(xtest, i)
		default:
			intest = append(intest, i)
		}
	}
	switch v {
	case variantProd:
		return prod, pkg
	case variantInTest:
		if len(intest) == 0 {
			return nil, pkg
		}
		return append(append([]int(nil), prod...), intest...), pkg
	case variantXTest:
		return xtest, pkg
	}
	return nil, pkg
}

func majority(names map[string]int) string {
	best, n := "", 0
	for name, c := range names {
		if c > n || (c == n && name < best) {
			best, n = name, c
		}
	}
	return best
}

// unitFor returns the unit checking dir variant v under c, creating it when no unit with the same files exists.
// It returns -1 when the variant has no files under c.
func (p *plan) unitFor(dir string, v variant, c Config, owned []int, asContext bool) int {
	ask := unitAsk{dir: dir, variant: v, config: c.String()}
	if u, ok := p.asked[ask]; ok {
		return u // every import of the package asks again: the key below names each of its files
	}
	files, _ := p.selected(dir, v, c)
	if len(files) == 0 {
		return -1
	}
	sort.Ints(files)
	var names strings.Builder
	names.WriteString(dir + "\x00" + variantNames[v] + "\x00" + c.GOARCH)
	for _, f := range files {
		names.WriteString("\x00" + p.files[f].Path)
	}
	key := names.String()
	if u, ok := p.memo[key]; ok {
		p.asked[ask] = u
		return u
	}
	mod := p.moduleAt(dir)
	ip := ""
	if mod != nil {
		ip = importPath(mod, dir)
	} else {
		ip = p.statedPath(dir)
	}
	if v == variantXTest {
		ip += "_test"
	}
	u := &unit{dir: dir, module: mod, importPath: ip, variant: v, config: c, files: files, context: asContext}
	keepOwned := map[int]bool{}
	for _, o := range owned {
		// the in-package test variant owns only its _test.go files: the prod unit owns the rest (P7)
		if v != variantInTest || isTestFile(p.files[o].Path) {
			keepOwned[o] = true
		}
	}
	vendored := p.files[files[0]].Class == model.CodeClassVendored
	for _, f := range files {
		// a vendored package has no configuration of its own: the first unit selecting a file owns it
		if vendored && !p.vendorOwned[f] && (v != variantInTest || isTestFile(p.files[f].Path)) {
			p.vendorOwned[f] = true
			keepOwned[f] = true
		}
		if keepOwned[f] {
			u.owned = append(u.owned, f)
		}
		u.cost += p.files[f].Size
		u.cgo = u.cgo || p.headers[f].Facts.Cgo
	}
	p.units = append(p.units, u)
	p.memo[key], p.asked[ask] = len(p.units)-1, len(p.units)-1
	return len(p.units) - 1
}
