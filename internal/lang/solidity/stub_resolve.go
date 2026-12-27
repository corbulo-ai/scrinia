package solidity

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Package stubs at index time. An import with no file in the checkout whose path names
// a source unit of a stubbed package resolves to that unit of the stub (Known tier): a stub source unit is a file of
// the plan beside the checkout's, with its header from the artifact and its own imports resolved inside the stubs,
// whose declarations bodies read as they read any imported file's. It is never a unit of the repository: what
// names its declarations names a package outside the repository (its source unit name, @openzeppelin/contracts/…),
// which link resolves as a library, where the catalogue's rules apply. A vendored copy of a stubbed package's
// source unit (lib/<repo>/…, node_modules/<package>/…) carries the same package identity.

var (
	stubOnce sync.Once
	stubArt  *stubs.Artifact
	stubErr  error
	stubHdrs stubHeaders
)

// stubArtifact is the embedded stub artifact, decoded once per process. Its header blobs are read by the names it
// records (Header.Names), whatever model shape or store layout this build has; an artifact whose record framing
// (stubRecordFormat, the varint pairs decodeStubRecord reads) is not this build's is refused, naming the regeneration.
func stubArtifact() (*stubs.Artifact, error) {
	stubOnce.Do(func() {
		stubArt, stubErr = stubs.Load()
		if stubErr == nil && !strings.HasSuffix(stubArt.Header.Records, " "+stubRecordFormat) {
			stubErr = fmt.Errorf("solidity stub artifact's records are framed as %q, this build reads %s: regenerate it with solstubgen",
				stubArt.Header.Records, stubRecordFormat)
		}
	})
	return stubArt, stubErr
}

// The standings of a stub's version against the version the project selects (store.ExternalImports.Exact).
var standNames = map[uint8]string{store.StubExact: "exact", store.StubSameMajor: "same-major", store.StubOther: "other"}

// stubFile is a stub source unit of the plan: its package version, its path below the package's root, the project
// whose import reached it (its cross-package imports select versions by that project's manifests), and how the
// version stands to the one that project selects.
//
// A file of a held library (held.go) is one too: from is the library and at the checkout path it stands at, pkg is nil.
type stubFile struct {
	pkg      *stubs.Package
	rel      string
	proj     *project
	stand    uint8
	required string
	from     *mount
	at       string
	mounts   []*mount // a stub's: the libraries left unfetched that imports were looked for in before it was read
}

// module is the version the file is of: its package or library, and the version or commit.
func (sf *stubFile) module() string {
	if sf.from != nil {
		return sf.from.name()
	}
	return sf.pkg.Name + "@" + sf.pkg.Version
}

// lookedIn are the libraries a stub was read in the place of, "" for none.
func (sf *stubFile) lookedIn() string {
	names := make([]string, len(sf.mounts))
	for i, m := range sf.mounts {
		names[i] = m.name()
	}
	return strings.Join(names, " or ")
}

// readFor notes library m, and what it stands for of the package's other files, as one the stub unit i was read in the
// place of.
func (p *plan) readFor(i int, ms ...*mount) {
	sf, added := p.stubOf[i], false
	for _, m := range ms {
		if m != nil && !slices.Contains(sf.mounts, m) {
			sf.mounts, added = append(sf.mounts, m), true
		}
	}
	if !added {
		return
	}
	for _, o := range p.outcomes[i] {
		if o.file >= 0 && p.stubOf[o.file].pkg == sf.pkg {
			p.readFor(o.file, ms...)
		}
	}
}

// packageUnit is a source unit of a package a path may name: its path below the package's root, and the library
// directory (from the project's root) the path has it in, "" for a path that names the npm package.
type packageUnit struct{ pkg, rel, dir string }

// packageCandidates are the (package, path below its root) pairs an import path may name, by the stubs' recorded
// layouts, exactly: the package's import name (@openzeppelin/contracts/…), a library directory of the package's
// repository (lib/openzeppelin-contracts/contracts/…, at any depth of nested libraries), a node_modules directory
// of the package (node_modules/@openzeppelin/contracts/…), or Foundry's derived remapping of the repository's
// directory name (forge-std/… for lib/forge-std/src/…). A name that matches no layout is no candidate.
func (p *plan) packageCandidates(pr *project, name string, direct bool) []packageUnit {
	var out []packageUnit
	seen := map[string]bool{}
	add := func(pkg, rel, dir string) {
		if rel != "" && !seen[pkg+"\x00"+rel] {
			seen[pkg+"\x00"+rel] = true
			out = append(out, packageUnit{pkg: pkg, rel: rel, dir: dir})
		}
	}
	segs := strings.Split(name, "/")
	for _, pk := range p.stubPackages {
		if direct && strings.HasPrefix(name, pk.Name+"/") {
			dir := ""
			if pk.Name == pk.Repo {
				dir = pr.libraryDir(pk.Repo)
			}
			add(pk.Name, strings.TrimPrefix(name, pk.Name+"/"), dir)
		}
		nameSegs := strings.Count(pk.Name, "/") + 1
		for i := len(segs) - 2; i >= 0; i-- { // innermost library first
			switch segs[i] {
			case "lib":
				if i+1 < len(segs) && segs[i+1] == pk.Repo {
					if rel, ok := belowRoot(strings.Join(segs[i+2:], "/"), pk.Root); ok {
						add(pk.Name, rel, strings.Join(segs[:i+2], "/"))
					}
				}
			case "node_modules":
				if i+nameSegs < len(segs) && strings.Join(segs[i+1:i+1+nameSegs], "/") == pk.Name {
					add(pk.Name, strings.Join(segs[i+1+nameSegs:], "/"), "")
				}
			}
		}
		if direct && len(segs) > 1 && segs[0] == pk.Repo {
			r := strings.Join(segs[1:], "/")
			if pk.Src {
				r = "src/" + r
			}
			if rel, ok := belowRoot(r, pk.Root); ok {
				add(pk.Name, rel, pr.libraryDir(pk.Repo))
			}
		}
	}
	return out
}

// belowRoot is a repository path's path below the package's root, if it is below it.
func belowRoot(r, root string) (string, bool) {
	if root == "" {
		return r, r != ""
	}
	if !strings.HasPrefix(r, root+"/") {
		return "", false
	}
	return strings.TrimPrefix(r, root+"/"), true
}

// stubbed resolves an import path nothing in the checkout provides to a stub source unit, when it names one: the
// version is the project's selection's when the artifact holds it, else the nearest of its major line, else the
// newest (with the standing that says so). A path naming no stubbed layout, or a unit the selected version lacks,
// stays unresolved (MissingDependency), the detail naming the stub.
func (p *plan) stubbed(pr *project, name string, direct bool, o outcome) outcome {
	for _, c := range p.packageCandidates(pr, name, direct) {
		pk, stand, sel := p.selectStub(pr, c.pkg, c.dir, o.mount)
		if pk == nil {
			continue
		}
		if !p.stubHas[pk][c.rel] {
			o.detail = joinDetail(o.detail, fmt.Sprintf("the stub of %s@%s has no %s", pk.Name, pk.Version, c.rel))
			continue
		}
		vf, err := p.stubUnit(pr, pk, c.rel, stand, sel.version)
		if err != nil {
			p.fail(err)
			return o
		}
		p.readFor(vf, o.mount)
		return outcome{file: vf, via: viaStub, stand: stand, detail: fmt.Sprintf("stub %s@%s %s", pk.Name, pk.Version, standNames[stand]), mount: o.mount}
	}
	return o
}

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}

// stubUnit is the plan's file of a stub source unit (added once per project, package version, path and version required), its own
// imports resolved inside the stubs.
func (p *plan) stubUnit(pr *project, pk *stubs.Package, rel string, stand uint8, required string) (int, error) {
	key := fmt.Sprintf("%s\x00%s@%s\x00%s\x00%d %s", pr.root, pk.Name, pk.Version, rel, stand, required)
	if i, ok := p.stubAt[key]; ok {
		return i, nil
	}
	hs, err := stubHdrs.of(p.stubs.SHA(pk), p.stubs.Data(pk), []byte(p.stubs.Header.Names))
	if err != nil {
		return 0, fmt.Errorf("stub %s@%s: %w", pk.Name, pk.Version, err)
	}
	h, ok := hs[rel]
	if !ok {
		return 0, fmt.Errorf("stub %s@%s lists %s but its record has no header of it", pk.Name, pk.Version, rel)
	}
	i := len(p.files)
	f := file(pk.Name + "/" + rel)
	p.files = append(p.files, f)
	p.headers = append(p.headers, h)
	p.failed = append(p.failed, "")
	p.outcomes = append(p.outcomes, nil)
	p.stubOf[i] = &stubFile{pkg: pk, rel: rel, proj: pr, stand: stand, required: required}
	p.stubAt[key] = i
	var outs []outcome
	for _, im := range h.Imports {
		outs = append(outs, p.resolveInStub(i, im.Spec))
	}
	p.outcomes[i] = outs
	return i, nil
}

// file is the plan's file of a stub source unit: its path is its source unit name, the package identity.
func file(identity string) lang.File {
	return lang.File{Path: identity, Class: model.CodeClassVendored, Role: lang.RoleSource}
}

// resolveInStub resolves an import of stub source unit i: a relative path inside its package version, any other
// path as the project's own direct imports (another package's stub).
func (p *plan) resolveInStub(i int, spec string) outcome {
	sf := p.stubOf[i]
	relative := spec == "." || spec == ".." || strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../")
	o := outcome{file: -1, reason: model.ReasonMissingDependency, detail: "not in the stubs"}
	if relative {
		rel := cleanJoin(dirOf(sf.rel), spec)
		if !p.stubHas[sf.pkg][rel] {
			return o
		}
		vf, err := p.stubUnit(sf.proj, sf.pkg, rel, sf.stand, sf.required)
		if err != nil {
			p.fail(err)
			return o
		}
		p.readFor(vf, sf.mounts...)
		return outcome{file: vf, via: viaRelative}
	}
	if strings.HasPrefix(spec, sf.pkg.Name+"/") { // the package's own name: its own version
		rel := strings.TrimPrefix(spec, sf.pkg.Name+"/")
		if p.stubHas[sf.pkg][rel] {
			vf, err := p.stubUnit(sf.proj, sf.pkg, rel, sf.stand, sf.required)
			if err != nil {
				p.fail(err)
				return o
			}
			p.readFor(vf, sf.mounts...)
			return outcome{file: vf, via: viaStub, stand: sf.stand}
		}
	}
	return p.stubbed(sf.proj, spec, true, o)
}

// cleanJoin joins a relative path to a directory and collapses . and ..; a path leaving the package is "".
func cleanJoin(dir, spec string) string {
	var out []string
	for _, s := range strings.Split(joinPath(dir, spec), "/") {
		switch s {
		case "", ".":
		case "..":
			if len(out) == 0 {
				return ""
			}
			out = out[:len(out)-1]
		default:
			out = append(out, s)
		}
	}
	return strings.Join(out, "/")
}

// initStubs makes the plan's stub index: the artifact's packages and their file sets.
func (p *plan) initStubs() error {
	a, err := stubArtifact()
	if err != nil {
		return err
	}
	p.stubs, p.stubOf, p.stubAt, p.heldUnits = a, map[int]*stubFile{}, map[string]int{}, map[string]int{}
	p.stubHas, p.selections = map[*stubs.Package]map[string]bool{}, map[string]selection{}
	p.manifests = map[string][]byte{}
	p.packages, p.npmLocks, p.npmManifests = map[string]*mount{}, map[string]npm.Lockfiles{}, map[string]*npmManifest{}
	p.stubVer = map[*stubs.Package]semver{}
	byName := map[string]bool{}
	for i := range a.Header.Packages {
		pk := &a.Header.Packages[i]
		v, ok := parseVersion(pk.Version)
		if !ok {
			return fmt.Errorf("solidity stub artifact: %s's version %q is not a version written as numbers", pk.Name, pk.Version)
		}
		p.stubVer[pk] = v
		set := map[string]bool{}
		for _, f := range pk.Files {
			set[f.Path] = true
		}
		p.stubHas[pk] = set
		if !byName[pk.Name] {
			byName[pk.Name] = true
			p.stubPackages = append(p.stubPackages, pk)
		}
	}
	return nil
}

// vendoredIdentities gives each vendored source file that is a copy of a stubbed package's source unit (by its
// path, as packageCandidates reads it, naming a unit some stubbed version holds) that unit's source unit name as
// its package identity. Two copies of one unit keep their checkout paths, as an identity names one declaration set; the
// unit's name is published beside each (PublishedNames).
func (p *plan) vendoredIdentities() {
	p.ident, p.copyOf = make([]string, len(p.files)), map[int]string{}
	owners := map[string][]int{}
	for i, f := range p.files {
		p.ident[i] = f.Path
		if f.Class != model.CodeClassVendored || !p.declares(i) {
			continue
		}
		if id, ok := p.unitNamed(nil, f.Path, false); ok {
			owners[id], p.copyOf[i] = append(owners[id], i), id
		}
	}
	ids := make([]string, 0, len(owners))
	for id := range owners {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if copies := owners[id]; len(copies) == 1 {
			p.ident[copies[0]] = id
		} else {
			p.sharedIdentity += len(copies)
		}
	}
}

func (p *plan) heldByAnyVersion(name, rel string) bool {
	for _, v := range p.stubs.Versions(name) {
		if p.stubHas[v][rel] {
			return true
		}
	}
	return false
}

// pkg is file f's package identity: the path its declarations are named by (a vendored copy of a stubbed package's
// unit, and a stub unit, by the package's source unit name; any other file by its checkout path).
func (p *plan) pkg(f int) string {
	if f < len(p.ident) {
		return p.ident[f]
	}
	return p.files[f].Path
}

// isStub reports a source unit of the plan from outside the checkout: a stub's, or a held library's (held.go).
func (p *plan) isStub(f int) bool { return f >= p.nReal }

// outside are the source units from outside the checkout the imports of files reach, directly or through each other, by
// path.
func (p *plan) outside(files []int) []int {
	seen := map[int]bool{}
	var queue, reached []int
	for _, f := range files {
		for _, o := range p.outcomes[f] {
			if o.file >= 0 && p.isStub(o.file) {
				queue = append(queue, o.file)
			}
		}
	}
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		if seen[f] {
			continue
		}
		seen[f] = true
		reached = append(reached, f)
		for _, o := range p.outcomes[f] {
			if o.file >= 0 && p.isStub(o.file) {
				queue = append(queue, o.file)
			}
		}
	}
	sort.Slice(reached, func(a, b int) bool {
		x, y := reached[a], reached[b]
		if p.files[x].Path != p.files[y].Path {
			return p.files[x].Path < p.files[y].Path
		}
		return p.stubOf[x].module() < p.stubOf[y].module()
	})
	return reached
}

// externalRows are a build unit's rows of what it reads from outside the checkout (store.ExternalImports): every source
// unit the imports of its files reach (outside), with its package or library version and standing.
func (p *plan) externalRows(rec *store.UnitRecord, in *model.Interner, files []int) {
	str := func(s string) model.StrIx {
		if s == "" {
			return model.NoStr
		}
		return in.Intern(s)
	}
	for _, f := range p.outside(files) {
		sf := p.stubOf[f]
		x := &rec.External
		x.Path, x.Module = append(x.Path, in.Intern(p.files[f].Path)), append(x.Module, in.Intern(sf.module()))
		x.Exact, x.Required = append(x.Exact, sf.stand), append(x.Required, str(sf.required))
		x.DepKind, x.DepManifest, x.DepEcosystem = append(x.DepKind, model.ModuleInvalid), append(x.DepManifest, model.NoStr), append(x.DepEcosystem, model.NoStr)
		x.DepName, x.DepVersion, x.DepLocation = append(x.DepName, model.NoStr), append(x.DepVersion, model.NoStr), append(x.DepLocation, model.NoStr)
		compl, reason := model.CompletenessExact, model.ReasonInvalid
		if sf.stand != store.StubExact {
			compl, reason = model.CompletenessOpen, model.ReasonStubVersion
		}
		x.Compl, x.Reason = append(x.Compl, compl), append(x.Reason, reason)
	}
}

func sortedKeys(m map[string]int64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
