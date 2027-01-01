package typescript

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// how a file belongs to a configuration.
type how uint8

const (
	howInclude how = iota + 1 // the project's files/include select it
	howNearest                // in no project's program: the nearest tsconfig.json or jsconfig.json above it (convention)
	howRoot                   // no config above it: a root of the default configuration
	howImport                 // a file of the configuration's program imports it (TypeScript compiles it too)
)

var howNames = map[how]string{howInclude: "include", howNearest: "nearest", howRoot: "root", howImport: "import"}

// defaultLabel names the default configuration of files with no config above them.
const defaultLabel = "default"

// plan is the resolve plan of one run.
type plan struct {
	lang       *Language
	lim        *capacity.Limits
	files      []lang.File
	byPath     map[string]int
	headers    []*header // nil for a manifest or a file whose parse failed
	failed     []string  // parse failure message per file ("" when it parsed)
	m          *manifests
	configs    []*config // projects in label order, then the default configuration
	resolvers  []*resolver
	members    []map[int]how       // per configuration: file → how it belongs
	res        []map[int][]outcome // per configuration: file → the outcome of each of its facts
	units      []*unit
	unitOf     map[[2]int]int          // (configuration, file) → unit
	declared   map[exportOf][]exportOf // the declarations an export's re-exports lead to (declarersOf)
	typeNames  map[exportOf][]exportOf // the declarations a declaration's types name (namedTypes)
	owner      map[int]int             // file → the configuration whose unit publishes it
	others     []string                // config files that are no project (neither default-named nor referenced)
	explain    *explainTarget          // the -explain target, when the run explains one
	ambient    []*ambientTable         // per configuration: its program's ambient declarations
	std        []stdScope              // per configuration: the Standard types its program sees
	configKeys []run.Key               // per configuration: what its units read of the manifests (configHash)
	mainFile   map[int]bool            // entry modules (their init is RoleMain)
	unimported map[int]map[string]bool // file → what it exports that only code outside can load (findUnimported)
	outside    map[int]map[string]bool // per file: the export names reachable from a published package entry
	requested  map[int]map[string]bool // file → the names it exports that a request calls (remoteDirective); allNames: each
	// Library files (plan_library.go): the files after the first census are library files a resolution reached,
	// each with its package, the byte ranges narrowing overwrites and the digest of its narrowed content.
	src      lang.Source
	census   int
	needs    *libNeeds
	libPkg   map[int]*libPackage
	libWipes map[int][]span
	libHash  map[int][32]byte
	ahead    map[string]*readPieces // library files read ahead and not loaded yet (readAhead)
	repoIDs  map[int][]string       // per repository file, its identifiers, read while library needs settle (repoIdents)
	probed   map[[2]int]bool        // (configuration, library file) whose export * from pieces were resolved (probeStars)
	refOwned []map[int]bool         // per configuration: the include selections of the projects it references
}

// newPlan builds the plan: manifests, configurations, membership with import closures, resolutions, the graph and
// its components.
func newPlan(ctx context.Context, l *Language, files []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (*plan, error) {
	m, err := readManifests(ctx, files, src)
	if err != nil {
		return nil, err
	}
	m.lib = newLibraries(m, src, l.libs, l.checkout)
	// the plan's own copies: library files are appended to them, never to the caller's
	files = append([]lang.File(nil), files...)
	p := &plan{lang: l, lim: lim, files: files, byPath: map[string]int{}, headers: make([]*header, len(files)),
		failed: make([]string, len(files)), m: m, unitOf: map[[2]int]int{}, declared: map[exportOf][]exportOf{}, typeNames: map[exportOf][]exportOf{}, owner: map[int]int{},
		src: src, census: len(files), needs: newLibNeeds(l.libs != nil && l.libs.Whole), libPkg: map[int]*libPackage{},
		libWipes: map[int][]span{}, libHash: map[int][32]byte{}, repoIDs: map[int][]string{}, probed: map[[2]int]bool{}}
	for i, f := range files {
		p.byPath[f.Path] = i
		if r := parsed[i]; r.State == run.StateFailed {
			p.failed[i] = r.Err.Message
			continue
		}
		h, err := viewHeader(parsed[i].Output)
		if err != nil {
			return nil, fmt.Errorf("decoding header of %s: %w", f.Path, err)
		}
		if f.Role == lang.RoleSource {
			p.headers[i] = h
		}
	}
	p.chooseConfigs()
	p.readOutputs()
	if err := p.assign(ctx); err != nil {
		return nil, err
	}
	if err := p.settleLibraries(ctx); err != nil {
		return nil, err
	}
	p.rememberLibraries()
	p.buildAmbients() // before the units: a file's body typing reads the global types the configuration's scripts declare
	p.buildUnits()
	for ci := range p.configs {
		p.std = append(p.std, p.stdScopeOf(ci))
		p.configKeys = append(p.configKeys, p.configHash(ci))
	}
	p.findEntries()
	p.findUnimported()
	p.rootsOfOutputs()
	return p, nil
}

// isProjectName reports a config TypeScript and editors pick up by name.
func isProjectName(p string) bool {
	b := path.Base(p)
	return b == "tsconfig.json" || b == "jsconfig.json"
}

// chooseConfigs selects the projects: every default-named config and every config a project references
// (transitively); the others are bases only extended.
func (p *plan) chooseConfigs() {
	chosen := map[string]bool{}
	var queue []string
	for _, cp := range sortedKeys(p.m.configs) {
		if isProjectName(cp) {
			chosen[cp], queue = true, append(queue, cp)
		}
	}
	for len(queue) > 0 {
		cp := queue[0]
		queue = queue[1:]
		for _, ref := range p.m.configs[cp].references {
			if _, ok := p.m.configs[ref]; ok && !chosen[ref] {
				chosen[ref], queue = true, append(queue, ref)
			}
		}
	}
	for _, cp := range sortedKeys(p.m.configs) {
		if chosen[cp] {
			p.configs = append(p.configs, p.m.configs[cp])
		} else {
			p.others = append(p.others, cp)
		}
	}
	p.configs = append(p.configs, &config{path: "", dir: ".", label: defaultLabel, synthetic: true, opts: map[string]option{}})
	for _, c := range p.configs {
		p.resolvers = append(p.resolvers, p.newResolver(c))
		p.members, p.res = append(p.members, map[int]how{}), append(p.res, map[int][]outcome{})
	}
}

// newResolver derives a configuration's resolution options; an option of the wrong shape makes the configuration
// unreadable.
func (p *plan) newResolver(c *config) *resolver {
	r := &resolver{m: p.m, c: c, alg: c.algorithm(), baseURL: c.dirOpt("baseurl"), stubs: p.lang.stubs}
	var err error
	if r.paths, err = c.pathMappings(); err == nil {
		r.conds, err = c.conditions()
	}
	for _, o := range []struct {
		name string
		v    *option
	}{{"files", c.files}, {"include", c.include}, {"exclude", c.exclude}} {
		if o.v == nil || err != nil {
			continue
		}
		if _, e := o.v.v.Strings(); e != nil {
			err = fmt.Errorf("%q: %w", o.name, e)
		}
	}
	if err != nil && c.err == "" {
		c.err, c.errReason = fmt.Sprintf("%s: %v", c.path, err), model.ReasonConfiguration
	}
	r.out = layoutOf(c)
	return r
}

// included returns a project's files/include selection minus its exclude: source files with a program
// extension (JavaScript only with allowJs), a file dropped when a higher-priority extension of it is selected.
func (p *plan) included(c *config) []int {
	if c.err != "" || c.synthetic {
		return nil
	}
	var inc, exc []glob
	explicit := map[string]bool{}
	if c.files != nil {
		for _, x := range stringList(c.files) {
			explicit[join(c.from(c.files.dir, x))] = true
		}
	}
	switch {
	case c.include != nil:
		for _, x := range stringList(c.include) {
			if g, ok := includeGlob(c.from(c.include.dir, x)); ok {
				inc = append(inc, g)
			}
		}
	case c.files == nil:
		if g, ok := includeGlob(c.dir, "**/*"); ok {
			inc = append(inc, g)
		}
	}
	if c.exclude != nil {
		for _, x := range stringList(c.exclude) {
			if g, ok := excludeGlob(c.from(c.exclude.dir, x)); ok {
				exc = append(exc, g)
			}
		}
	} else if od := c.dirOpt("outdir"); od != "" {
		exc = append(exc, newGlob(od, false))
	}
	sel := map[string]bool{}
	for i, f := range p.files[:p.census] {
		if p.headers[i] == nil || !programExt(f.Path, c.allowJS()) {
			continue
		}
		if explicit[f.Path] {
			sel[f.Path] = true
			continue
		}
		if matchesAny(inc, f.Path) && !excludedBy(exc, f.Path) {
			sel[f.Path] = true
		}
	}
	var out []int
	for _, fp := range sortedKeys(sel) {
		if !lowerPriority(fp, sel) {
			out = append(out, p.byPath[fp])
		}
	}
	return out
}

func matchesAny(gs []glob, p string) bool {
	for _, g := range gs {
		if g.match(p) {
			return true
		}
	}
	return false
}

func excludedBy(gs []glob, p string) bool {
	for _, g := range gs {
		if g.excludes(p) {
			return true
		}
	}
	return false
}

// programExt reports an extension a program's include selects.
func programExt(p string, allowJS bool) bool {
	d, _, ok := dialectOf(p)
	return ok && (d != DialectJavaScript || allowJS)
}

// extGroups are TypeScript's include extension priorities: within a group a file is dropped when one with an
// earlier extension and the same stem is selected.
var extGroups = [][]string{{".ts", ".tsx", ".d.ts", ".js", ".jsx"}, {".cts", ".d.cts", ".cjs"}, {".mts", ".d.mts", ".mjs"}}

func lowerPriority(fp string, sel map[string]bool) bool {
	gi, ei, ext := -1, -1, ""
	for g, exts := range extGroups {
		for e, x := range exts {
			if strings.HasSuffix(fp, x) && len(x) > len(ext) {
				gi, ei, ext = g, e, x
			}
		}
	}
	if gi < 0 {
		return false
	}
	stem := strings.TrimSuffix(fp, ext)
	for _, hi := range extGroups[gi][:ei] {
		if sel[stem+hi] {
			return true
		}
	}
	return false
}

// sortedInts returns a set's members in order.
func sortedInts(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// stringList is a files/include/exclude option's strings (its shape is validated with the configuration).
func stringList(o *option) []string {
	var out []string
	for _, it := range o.v.Items {
		if it.Kind == npm.KindString {
			out = append(out, it.Str)
		}
	}
	return out
}
