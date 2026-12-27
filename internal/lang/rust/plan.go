package rust

import (
	"context"
	"fmt"
	"path"
	"sort"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// pkg is one package of the checkout (a Cargo.toml with [package]), or a manifest Cargo refuses.
type pkg struct {
	m       *manifest
	ws      *manifest // the workspace root it is a member of; nil when it is its own
	name    string    // the package name ("" for a manifest that does not read)
	base    string    // the prefix of its units' names: the name, or name@dir when two packages share it
	version string
	edition string
	err     string // why Cargo refuses it: its one unit fails with ReasonConfiguration
	deps    []dep
	targets []target
	units   []int // its units, in plan order
	lib     int   // its library unit; -1 when it has none
	lock    *lockfile
}

// plan is the resolve plan of one run.
type plan struct {
	lang       *Language
	files      []lang.File
	byPath     map[string]int
	headers    []*header // nil for a manifest or a file whose parse failed
	failed     []string  // parse failure message per file ("" when it parsed)
	manifests  []*manifest
	workspaces []*workspaceBuild    // how each is built (readProfiles); none for the shape generator
	configs    map[string]*buildDoc // the configuration files read for that, by the directory they count for; nil: it has none
	pkgs       []*pkg
	pkgByDir   map[string]*pkg
	locks      map[string]*lockfile // by directory
	units      []*unit
	owner      map[int]int // file → the unit that publishes it
	unreached  []unreached
	explain    *explainTarget
	target     *cfgTarget       // the shape generator's target (nil when indexing: every variant is kept)
	src        lang.Source      // the checkout (expansions read the text of files that define or invoke macros)
	held       heldShapes       // the held crates' shapes the units read, generated once per run (library_held.go)
	ctx        context.Context  // while planning only: the module-tree walk parses expansions
	lazy       *lazyHeaders     // the shape generator's: source files parsed when a module tree reaches them; nil: all parsed
	lim        *capacity.Limits // the run's limits: the held crates' generation runs at its width under its budget
}

// lazyHeaders parses a source file's header when a module tree first reaches it (header), for the shape generator:
// a crate's files no module tree of its library reaches for the target (another platform's modules, its tests,
// benches and examples) are never parsed.
type lazyHeaders struct {
	parse func(i int) ([]byte, error) // file i's header blob (parseFile)
	mu    sync.Mutex
	tried []bool
	err   error // the first parse that failed
}

// failure is the first failed parse of a file a module tree reached; nil when none failed.
func (lz *lazyHeaders) failure() error {
	lz.mu.Lock()
	defer lz.mu.Unlock()
	return lz.err
}

// header is file i's header: nil for a manifest or a file whose parse failed (failed holds why). With lazy headers,
// a source file is parsed on its first ask.
func (p *plan) header(i int) *header {
	lz := p.lazy
	if lz == nil {
		return p.headers[i]
	}
	lz.mu.Lock()
	defer lz.mu.Unlock()
	if !lz.tried[i] && p.isSourceIx(i) {
		lz.tried[i] = true
		out, err := lz.parse(i)
		if err == nil {
			p.headers[i], err = viewHeader(out)
		}
		if err != nil {
			p.headers[i], p.failed[i] = nil, err.Error()
			if lz.err == nil {
				lz.err = err
			}
		}
	}
	return p.headers[i]
}

// unreached is a source file no target's module tree reaches, with why.
type unreached struct {
	file   int
	pkg    *pkg // the package whose directory holds it; nil when none does
	reason string
}

// newPlan reads the manifests, the packages and their targets, builds one unit per target with its module tree,
// orders the units and assigns each file its owner.
func newPlan(ctx context.Context, l *Language, fs []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (*plan, error) {
	return newTargetPlan(ctx, l, fs, parsed, src, nil, nil, lim)
}

// newTargetPlan is newPlan for one target (the shape generator's): a module whose condition does not hold for it
// is not in the module tree. lim bounds the module-tree walks (buildUnits). With lazy, a source file whose parse
// result is not given is parsed by lazy when a module tree reaches it.
func newTargetPlan(ctx context.Context, l *Language, fs []lang.File, parsed []run.Result, src lang.Source, tg *cfgTarget,
	lazy func(i int) ([]byte, error), lim *capacity.Limits) (*plan, error) {
	p := &plan{lang: l, files: fs, byPath: map[string]int{}, headers: make([]*header, len(fs)), failed: make([]string, len(fs)),
		pkgByDir: map[string]*pkg{}, locks: map[string]*lockfile{}, owner: map[int]int{}, target: tg, src: src, ctx: ctx, lim: lim}
	if lazy != nil {
		p.lazy = &lazyHeaders{parse: lazy, tried: make([]bool, len(fs))}
	}
	for i, f := range fs {
		p.byPath[f.Path] = i
		if p.lazy != nil && f.Role == lang.RoleSource {
			continue // parsed when a module tree reaches it (header)
		}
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
	if err := p.readManifests(ctx, src); err != nil {
		return nil, err
	}
	p.readPackages()
	if tg == nil {
		if err := p.readProfiles(); err != nil {
			return nil, err
		}
	}
	if err := p.buildUnits(lim); err != nil {
		return nil, err
	}
	p.ctx = nil // the planning context ends here; work and translation take their own
	p.order()
	p.assignOwners()
	return p, nil
}

// isSourceIx reports a source file (not a manifest).
func (p *plan) isSourceIx(i int) bool { return p.files[i].Role == lang.RoleSource }

// readManifests reads every Cargo.toml and Cargo.lock.
func (p *plan) readManifests(ctx context.Context, src lang.Source) error {
	for _, f := range p.files {
		if err := ctx.Err(); err != nil {
			return err
		}
		base := path.Base(f.Path)
		if base != manifestName && base != "Cargo.lock" {
			continue
		}
		raw, err := src.Read(f.Path)
		if err != nil {
			return &run.ToolError{Err: err}
		}
		if base == manifestName {
			p.manifests = append(p.manifests, readManifest(f.Path, raw))
		} else {
			p.locks[dirOf(f.Path)] = readLock(f.Path, raw)
		}
	}
	sort.Slice(p.manifests, func(i, j int) bool { return p.manifests[i].path < p.manifests[j].path })
	return nil
}

// readPackages makes a package of every manifest with [package] (and of every manifest that does not read), finds
// its workspace, and reads its edition, version, dependencies and targets; an error is the package's. Then the
// workspace roots' patches join the dependencies they replace to the checkout's packages (applyPatches).
func (p *plan) readPackages() {
	sources := files{}
	for i, f := range p.files {
		if p.isSourceIx(i) {
			sources[f.Path] = true
		}
	}
	names := map[string]int{}
	for _, m := range p.manifests {
		if m.err != "" || m.pkg != nil {
			pk := &pkg{m: m, lib: -1, err: m.err}
			if m.pkg != nil {
				pk.name = m.pkg.Name
				names[pk.name]++
			}
			p.pkgs = append(p.pkgs, pk)
			p.pkgByDir[m.dir] = pk
		}
	}
	for _, pk := range p.pkgs {
		pk.base = pk.name
		if names[pk.name] > 1 {
			pk.base = pk.name + "@" + pk.m.dir
		}
		if pk.err != "" {
			continue
		}
		pk.ws = p.workspaceOf(pk)
		lockDir := pk.m.dir
		if pk.ws != nil {
			lockDir = pk.ws.dir
		}
		pk.lock = p.locks[lockDir]
		var err error
		if pk.edition, err = pk.m.edition(pk.ws); err == nil {
			if pk.version, err = pk.m.version(pk.ws); err == nil {
				if pk.deps, err = pk.m.deps(pk.ws); err == nil {
					pk.targets, err = pk.m.targets(pk.edition, sources, p.unread(sources), p.target != nil)
				}
			}
		}
		if err != nil {
			pk.err = err.Error()
		}
	}
	p.applyPatches()
}

// unread is whether the checkout holds a file at a path that is none of sources: it reads there (a symbolic link the
// discovery did not follow reads as the file it names; a path the checkout does not hold does not read).
func (p *plan) unread(sources files) unread {
	return func(path string) bool {
		if sources[path] || p.src == nil {
			return false
		}
		_, err := p.src.Read(path)
		return err == nil
	}
}

// workspaceOf is the workspace root a package is a member of (Cargo book, "Workspaces"): the manifest its
// package.workspace names, else the nearest manifest at or above it with [workspace] whose members (globs) or path
// dependencies of members include it and whose exclude does not; nil when none.
func (p *plan) workspaceOf(pk *pkg) *manifest {
	if w := pk.m.pkg.Workspace; w != "" {
		dir, _ := join(pk.m.dir, w)
		for _, m := range p.manifests {
			if m.dir == dir && m.file.Workspace != nil {
				return m
			}
		}
		return nil
	}
	for dir := pk.m.dir; ; dir = dirOf(dir) {
		for _, m := range p.manifests {
			if m.dir == dir && m.err == "" && m.file.Workspace != nil {
				if p.members(m)[pk.m.dir] {
					return m
				}
				return nil
			}
		}
		if dir == "" {
			return nil
		}
	}
}

// members are a workspace's member package directories: the root's own package, the members globs, and the path
// dependencies of members inside the root directory, less exclude. A directory at or under a members entry read as
// a path (no glob expanded) is never excluded (Cargo's WorkspaceRootConfig::is_excluded: an explicit member wins over
// an exclude above it).
func (p *plan) members(ws *manifest) map[string]bool {
	w := ws.file.Workspace
	excluded := func(dir string) bool {
		for _, mem := range w.Members {
			if d, _ := join(ws.dir, mem); under(dir, d) {
				return false
			}
		}
		for _, x := range w.Exclude {
			if d, _ := join(ws.dir, x); under(dir, d) {
				return true
			}
		}
		return false
	}
	out := map[string]bool{}
	var queue []string
	add := func(dir string) {
		if pk, ok := p.pkgByDir[dir]; ok && !out[dir] && !excluded(dir) && pk.m.pkg != nil {
			out[dir] = true
			queue = append(queue, dir)
		}
	}
	if ws.pkg != nil {
		add(ws.dir)
	}
	for _, g := range w.Members {
		pat, _ := join(ws.dir, g)
		for _, dir := range sortedNames(p.pkgByDir) {
			if globMatch(pat, dir) {
				add(dir)
			}
		}
	}
	for len(queue) > 0 {
		pk := p.pkgByDir[queue[0]]
		queue = queue[1:]
		for _, d := range rawPathDeps(pk.m, ws) {
			if under(d, ws.dir) {
				add(d)
			}
		}
	}
	return out
}

// rawPathDeps are the directories a manifest's path dependencies name (inherited ones through ws). A manifest whose
// dependencies do not read names none: its own package records that error when its dependencies are read.
func rawPathDeps(m, ws *manifest) []string {
	ds, err := m.deps(ws)
	if err != nil {
		return nil
	}
	var out []string
	for _, d := range ds {
		if d.path != "" && !d.outside {
			out = append(out, d.path)
		}
	}
	return out
}
