package solidity

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/solidity/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// plan is the resolve plan of one run.
type plan struct {
	hardhats []*hardhatProject // the Hardhat projects, by directory
	lang     *Language
	files    []lang.File
	byPath   map[string]int
	headers  []*header // nil for a manifest or a file whose parse failed
	failed   []string  // parse failure message per file ("" when it parsed)
	raw      map[int][]byte
	projects []*project
	records  lang.Records      // the rules of the records of deployed contracts
	chains   map[string]string // by directory of records: the text of its chain file (chainName)
	dflt     *project
	// dependencyConfigs counts configuration files inside dependencies (vendored code compiles in the enclosing
	// project); unreadRemappings counts remappings.txt files below a project root, which no tool reads.
	dependencyConfigs, unreadRemappings int
	outcomes                            [][]outcome // per file: per import, where it leads
	units                               []*unit
	unitOf                              map[int]int // file → its unit
	globals                             []globals   // per file: its global names
	incomplete                          []model.Reason
	lin                                 map[ckey]linResult                     // every contract's linearisation (filled in newPlan; read only after)
	linBusy                             map[ckey]bool                          // linearisations in progress (an inheritance cycle)
	layouts                             map[ckey]layoutResult                  // every contract's layout (filled in newPlan; read only after)
	abiSrc                              map[int]abiMatch                       // per ABI file the source contract it describes (abi_decls.go)
	abiImpl                             map[ckey][]int                         // per source contract the ABI files whose interfaces it implements
	tests                               map[int]map[testKey]model.CallableRole // per file the test roles of its functions (roles.go)
	unitKeys                            []run.Key                              // per unit its key (computeKeys)
	entries                             map[int]map[testKey]bool               // per file its abstract contracts' members a deployable heir runs as entries (roles.go)
	unseen                              map[ckey][]unseenMember                // per deployable contract what it has from bases whose source is not held (unseen.go)
	headerReads                         atomic.Int64                           // the header facts the per-name lookups read (the work the header index saves; units read concurrently)
	hx                                  map[int]*headerIndex                   // each file's header index (indexOf)
	frozen                              bool                                   // newPlan is done: the maps above are only read (units run concurrently)
	explain                             *explainTarget
	// The package stubs (stub_resolve.go): files from nReal on are stub source units (stubOf), never units of the
	// repository; ident is each checkout file's package identity.
	nReal        int
	stubs        *stubs.Artifact
	stubPackages []*stubs.Package // one per package name, for the layouts (every version records the same)
	stubHas      map[*stubs.Package]map[string]bool
	stubVer      map[*stubs.Package]semver // each stub's version, parsed
	stubOf       map[int]*stubFile
	stubAt       map[string]int
	heldUnits    map[string]int   // the files of held libraries read, by the checkout path they stand at
	heldPkg      map[string][]int // the same by source unit, several where two versions are held
	selections   map[string]selection
	manifests    map[string][]byte // the unclaimed files of the checkout read (nil: absent)
	// The libraries the checkout left unfetched (mounts.go) and the source the run holds of them (held.go).
	gitmodules      map[string]*gitmodulesFile // by directory (nil: it has none)
	mounts          []*mount                   // by directory
	packages        map[string]*mount          // the npm packages looked for, by the directory they stand at (npm.go; nil: none)
	npmLocks        map[string]npm.Lockfiles   // by directory
	npmManifests    map[string]*npmManifest    // by directory (nil: it has none)
	planned         lang.LibraryPlan
	toRead          []heldFile // found and not read yet (readHeldSources)
	readHeld        func(context.Context, []byte) (*header, error)
	order           [][]int // the import graph's strongly connected components, stub and held units included, each after those it reaches
	unreadManifests []string
	ident           []string
	sharedIdentity  int            // vendored copies of one stub unit, kept at their checkout paths
	copyOf          map[int]string // each vendored copy of a stub unit → the unit's source unit name
	copyReads       int            // the remappings and the files below them remappedCopies reads (the work its ranges save)
	src             lang.Source
	err             error
}

// unit is one resolve unit: a strongly connected component of the import graph (a source unit, or the source
// units of an import cycle, which solc compiles together).
type unit struct {
	name  string       // its first member's path: the unit's identity and label
	files []int        // members in path order
	deps  []int        // units its members import, in order
	cost  int64        // bytes of its members' source
	err   string       // why it fails: a member's project configuration does not read, or solc refuses a hierarchy
	why   model.Reason // the failure's reason
}

// newPlan reads the projects, resolves every import, finds the units in dependency order and computes the global
// names each file binds.
func newPlan(ctx context.Context, l *Language, fs []lang.File, parsed []run.Result, src lang.Source, records lang.Records, lim *capacity.Limits) (*plan, error) {
	p := &plan{lang: l, records: records, chains: map[string]string{}, files: fs, byPath: map[string]int{}, headers: make([]*header, len(fs)), failed: make([]string, len(fs)),
		raw: map[int][]byte{}, outcomes: make([][]outcome, len(fs)), unitOf: map[int]int{}, lin: map[ckey]linResult{},
		linBusy: map[ckey]bool{}, layouts: map[ckey]layoutResult{}}
	for i, f := range fs {
		p.byPath[f.Path] = i
		if r := parsed[i]; r.State == run.StateFailed {
			p.failed[i] = r.Err.Message
			continue
		}
		if f.Role != lang.RoleSource {
			continue
		}
		h, err := viewHeader(parsed[i].Output)
		if err != nil {
			return nil, fmt.Errorf("decoding header of %s: %w", f.Path, err)
		}
		p.headers[i] = h
	}
	for _, f := range fs {
		if !chainFile(f.Path) {
			continue
		}
		b, err := src.Read(f.Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		p.chains[dirOf(f.Path)] = string(b)
	}
	p.nReal, p.src = len(fs), src
	if err := p.initStubs(); err != nil {
		return nil, err
	}
	p.gitmodules = map[string]*gitmodulesFile{}
	p.readHeld = l.readHeader
	p.readMounts()
	if err := p.openMounts(); err != nil {
		return nil, &run.ToolError{Err: err}
	}
	if err := p.readProjects(ctx, src); err != nil {
		return nil, err
	}
	p.readLibraries()
	p.readHardhats()
	p.vendoredIdentities()
	for i := range fs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.headers[i] == nil {
			continue
		}
		for _, im := range p.headers[i].Imports {
			p.outcomes[i] = append(p.outcomes[i], p.resolvePath(i, im.Spec))
		}
	}
	if err := p.readHeldSources(ctx, lim); err != nil {
		return nil, err
	}
	if p.err != nil {
		return nil, p.err
	}
	p.src, p.readHeld = nil, nil
	p.buildUnits()
	p.computeGlobals()
	p.contracts()
	p.testRoles()
	p.inheritedLibraries()
	p.inheritedEntries()
	p.unseenInherited()
	p.matchABIs()
	p.computeKeys() // last: a unit's key reads every fact above
	for i := range p.headers {
		p.indexOf(i) // every file's header index, before units read the plan concurrently
	}
	p.heldPkg = map[string][]int{}
	for i := p.nReal; i < len(p.files); i++ {
		if sf := p.stubOf[i]; sf != nil && sf.from != nil && p.headers[i] != nil {
			p.heldPkg[p.pkg(i)] = append(p.heldPkg[p.pkg(i)], i)
		}
	}
	p.frozen = true
	return p, nil
}

// contracts computes every contract's linearisation and layout once, before any unit runs (the units read them
// concurrently); a unit holding a contract solc refuses to linearise fails (TypeCheckError).
func (p *plan) contracts() {
	all := p.sources()
	for i := p.nReal; i < len(p.files); i++ {
		all = append(all, i)
	}
	for _, i := range all {
		if p.headers[i] == nil {
			continue // a held library's file that does not parse
		}
		for _, c := range p.headers[i].Contracts {
			k := ckey{i, c.Name}
			r := p.linearize(k)
			if c.Kind != declLibrary && c.Kind != declInterface {
				p.layout(k)
			}
			if p.isStub(i) {
				continue // a stub unit's hierarchy is the package's; its users' units read the result
			}
			if u := p.units[p.unitOf[i]]; r.fail != "" && u.err == "" {
				u.err, u.why = p.files[i].Path+": "+r.fail, model.ReasonTypeCheckError
			}
		}
	}
}

// sources are the checkout's source files that parsed (the vertices of the import graph), in path order.
func (p *plan) sources() []int {
	var out []int
	for i := range p.files[:p.nReal] {
		if p.headers[i] != nil {
			out = append(out, i)
		}
	}
	sort.Slice(out, func(a, b int) bool { return p.files[out[a]].Path < p.files[out[b]].Path })
	return out
}

// edges are the checkout files a file's imports lead to, in order, once each. A stub or held unit is no vertex: what it
// imports of the checkout in turn (a held library's file finds one the checkout holds) is the importer's.
func (p *plan) edges(f int) []int {
	var out []int
	seen := map[int]bool{}
	for next := []int{f}; len(next) > 0; next = next[1:] {
		for _, w := range p.allEdges(next[0]) {
			switch {
			case seen[w]:
			case p.isStub(w):
				next = append(next, w)
			case w != f:
				out = append(out, w)
			}
			seen[w] = true
		}
	}
	sort.Ints(out)
	return out
}

// allEdges are the files, stub units included, a file's imports lead to, in order, once each.
func (p *plan) allEdges(f int) []int {
	seen := map[int]bool{}
	var out []int
	for _, o := range p.outcomes[f] {
		if o.file >= 0 && p.headers[o.file] != nil && !seen[o.file] {
			seen[o.file] = true
			out = append(out, o.file)
		}
	}
	sort.Ints(out)
	return out
}

// buildUnits finds the strongly connected components (Tarjan, from the files in path order) and makes each one a
// unit; Tarjan completes a component after every component it reaches, so units come in dependency order.
func (p *plan) buildUnits() {
	index, low := map[int]int{}, map[int]int{}
	onStack := map[int]bool{}
	var stack []int
	next := 0
	var strong func(v int)
	strong = func(v int) {
		index[v], low[v] = next, next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range p.allEdges(v) {
			if _, seen := index[w]; !seen {
				strong(w)
				low[v] = min(low[v], low[w])
			} else if onStack[w] {
				low[v] = min(low[v], index[w])
			}
		}
		if low[v] != index[v] {
			return
		}
		var comp []int
		for {
			w := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			onStack[w] = false
			comp = append(comp, w)
			if w == v {
				break
			}
		}
		p.addUnit(comp)
	}
	for _, v := range p.sources() {
		if _, seen := index[v]; !seen {
			strong(v)
		}
	}
	for i, u := range p.units {
		deps := map[int]bool{}
		for _, f := range u.files {
			for _, w := range p.edges(f) {
				if d := p.unitOf[w]; d != i {
					deps[d] = true
				}
			}
		}
		for d := range deps {
			u.deps = append(u.deps, d)
		}
		sort.Ints(u.deps)
	}
}

func (p *plan) addUnit(comp []int) {
	u := &unit{}
	var rest []int
	for _, f := range comp {
		if p.isStub(f) {
			rest = append(rest, f)
		} else {
			u.files = append(u.files, f)
		}
	}
	sort.Slice(u.files, func(i, j int) bool { return p.files[u.files[i]].Path < p.files[u.files[j]].Path })
	p.order = append(p.order, append(slices.Clone(u.files), rest...)) // the checkout's in path order (computeGlobals)
	if len(u.files) == 0 {
		return // of stub or held units alone
	}
	u.name = p.pkg(u.files[0])
	for _, f := range u.files {
		u.cost += p.files[f].Size
		p.unitOf[f] = len(p.units)
		if pr := p.projectOf(f); pr.err != "" && u.err == "" {
			u.err, u.why = "project "+pr.label()+": "+pr.err, model.ReasonConfiguration
		}
	}
	p.units = append(p.units, u)
}

// fail records the plan's first error (newPlan returns it).
func (p *plan) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}
