package rust

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// Held crates. A registry dependency's version its package's Cargo.lock selects, held in the run's
// held directory (libfetch: the .crate verified against the lock's checksum), is read from its source: its
// declarations are generated at index time by the same walk the embedded stubs were generated with (crateShape), and
// a unit reads them in place of the stub — real source wins over the stub, which is read only for a version not held.
// The walk reads only what the library's module tree reaches for the target, each file once (walkShapes). Nothing
// of a crate is run: its build script's output and its procedural macros' expansions are not there, and what rests
// on them stays open as the walk leaves it (unexpanded). The run's held crates are the plan's (the repository's own
// registry dependencies held with their lock checksum, what PlannedLibraries lists): a held crate's dependencies
// resolve through the versions the same Cargo.lock selects for it among them; else the stub of that exact version;
// else none (their paths stay Open MissingDependency) — never through whatever else the held directory holds. Each
// crate is generated once per run, when a unit that reads it runs (a unit the run cache serves generates none), in
// dependency order at the run's width under the resolve memory budget. A held crate is declarations only: no library
// unit enters the graph, so an advisory is never placed on Rust library code (AdvisoryLibrary).

// cratesIOSources are the Cargo.lock sources of a crates.io version (the git index and the sparse index).
var cratesIOSources = map[string]bool{
	"registry+https://github.com/rust-lang/crates.io-index": true,
	"sparse+https://index.crates.io/":                       true,
}

// WithLibraries returns the language reading the held crates of libs (lang.LibraryAware).
func (l *Language) WithLibraries(libs *lang.Libraries) lang.Language {
	c := *l
	c.libs = libs
	return &c
}

// AdvisoryLibrary reports no library for any package (lang.LibraryAware): a held crate is read as declarations,
// never as library units, so the generation holds no Rust library code an advisory could be placed on.
func (*Language) AdvisoryLibrary(string, string, string) (lang.Library, bool, bool) {
	return lang.Library{}, false, false
}

// heldDir is the held directory of lock entry sel and whether it holds sel's source verified against its lock
// checksum; "" when the run holds no dependencies or sel is no crates.io version with a checksum. A version held
// with another hash is not sel's source (the plan lists it not fetchable, saying both).
func (p *plan) heldDir(sel *lockPackage) (dir string, held bool, err error) {
	libs := p.lang.libs
	if libs == nil || libs.Held == "" || !cratesIOSources[sel.Source] || sel.Checksum == "" {
		return "", false, nil
	}
	dir, err = lang.HeldDir(libs.Held, ecosystem, sel.Name, sel.Version)
	if err != nil { // it names no directory, so it is held nowhere: the fetch list says why it is not fetched
		return "", false, nil
	}
	hash, ok, err := lang.HeldHash(dir)
	if err != nil {
		return "", false, fmt.Errorf("held crate %s %s: %w", sel.Name, sel.Version, err)
	}
	return dir, ok && hash == sel.Checksum, nil
}

// heldCrate is one held crate of the plan, and its generated shapes once a unit that reads it has run.
type heldCrate struct {
	lock  *lockfile    // the Cargo.lock that selects it
	sel   *lockPackage // its lock entry (sel.Name is its package name: the shapes key a crate by it)
	dir   string       // its held source
	bytes int64        // its .rs bytes: what its generation is charged by
	deps  []*heldCrate // the plan's held crates its lock selects for it, in its lock entry's order
	// closure is the crate and every held crate it depends on, each after its dependencies (closeOver)
	closure []*heldCrate

	once sync.Once
	sc   *shapeCrate
	all  map[string]*shapeCrate // every crate its dependencies resolved through (held or stub), by name
	err  error
}

// id is the held crate's identity in a unit's key: its version and the checksum its source was verified against.
func (h *heldCrate) id() string { return h.sel.Name + "@" + h.sel.Version + " held " + h.sel.Checksum }

// heldKey identifies a held crate of the plan: its version as one Cargo.lock selects it.
func heldKey(lock *lockfile, sel *lockPackage) string {
	return lock.path + "\x00" + sel.Name + "\x00" + sel.Version
}

// heldShapes are the plan's held crates, by heldKey, found once.
type heldShapes struct {
	once  sync.Once
	byKey map[string]*heldCrate
	err   error
}

// heldOf is the plan's held crate of lock entry sel of lock; nil when it is none.
func (p *plan) heldOf(lock *lockfile, sel *lockPackage) (*heldCrate, error) {
	p.held.once.Do(func() { p.held.byKey, p.held.err = p.collectHeld() })
	if p.held.err != nil {
		return nil, p.held.err
	}
	return p.held.byKey[heldKey(lock, sel)], nil
}

// collectHeld finds the plan's held crates: the registry dependency versions its packages' locks select for them
// (PlannedLibraries' fetchable ones) that are held with the lock's checksum, each linked to the held crates among
// them its own lock entry selects.
func (p *plan) collectHeld() (map[string]*heldCrate, error) {
	out := map[string]*heldCrate{}
	if p.lang.libs == nil || p.lang.libs.Held == "" {
		return out, nil
	}
	for _, pk := range p.pkgs {
		if pk.err != "" {
			continue
		}
		for _, d := range pk.deps {
			if d.path != "" || d.patch != nil || !builtByAny(p, pk, d) {
				continue
			}
			sel, _ := pk.selected(d)
			if sel == nil {
				continue
			}
			k := heldKey(pk.lock, sel)
			if _, seen := out[k]; seen {
				continue
			}
			dir, held, err := p.heldDir(sel)
			if err != nil {
				return nil, err
			}
			if !held {
				continue
			}
			n, err := rsBytes(dir)
			if err != nil {
				return nil, fmt.Errorf("held crate %s %s: %w", sel.Name, sel.Version, err)
			}
			out[k] = &heldCrate{lock: pk.lock, sel: sel, dir: dir, bytes: n}
		}
	}
	for _, h := range out {
		for _, d := range h.sel.Dependencies {
			name := strings.Fields(d)[0]
			dsel, ok := h.lock.selected(h.sel, name)
			if !ok {
				return nil, fmt.Errorf("%s: %s %s lists dependency %q, which no entry locks", h.lock.path, h.sel.Name, h.sel.Version, d)
			}
			if dh, ok := out[heldKey(h.lock, dsel)]; ok {
				h.deps = append(h.deps, dh)
			}
		}
	}
	for _, k := range sortedNames(out) {
		if err := out[k].closeOver(map[*heldCrate]bool{}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// closeOver sets h.closure: h and every held crate it depends on, each after its dependencies. visiting are the
// crates whose closure is being found: reaching one again is a cycle, which no lock Cargo writes holds — an error.
func (h *heldCrate) closeOver(visiting map[*heldCrate]bool) error {
	if h.closure != nil {
		return nil
	}
	if visiting[h] {
		return fmt.Errorf("%s: held crates depend on each other in a cycle at %s %s", h.lock.path, h.sel.Name, h.sel.Version)
	}
	visiting[h] = true
	seen := map[*heldCrate]bool{}
	var c []*heldCrate
	for _, d := range h.deps {
		if err := d.closeOver(visiting); err != nil {
			return err
		}
		for _, x := range d.closure {
			if !seen[x] {
				seen[x] = true
				c = append(c, x)
			}
		}
	}
	c = append(c, h)
	h.closure = c
	return nil
}

// rsBytes are the bytes of the .rs files under dir.
func rsBytes(dir string) (int64, error) {
	var n int64
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".rs") {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		n += info.Size()
		return nil
	})
	return n, err
}

// heldClosure is roots and every held crate they depend on, each after its dependencies (the crates' closures,
// merged), with each one's dependencies as indices into the list.
func heldClosure(roots []*heldCrate) (order []*heldCrate, deps [][]int) {
	at := map[*heldCrate]int{}
	for _, r := range roots {
		for _, h := range r.closure {
			if _, seen := at[h]; !seen {
				at[h] = len(order)
				order = append(order, h)
			}
		}
	}
	deps = make([][]int, len(order))
	for i, h := range order {
		for _, d := range h.deps {
			deps[i] = append(deps[i], at[d])
		}
	}
	return order, deps
}

// heldCost is what generating held crate h holds of the resolve memory budget: its source bytes at the resident
// bytes per source byte of a resolve (capacity.ResolveBytesPerSourceByte).
func heldCost(lim *capacity.Limits, h *heldCrate) int64 {
	return h.bytes * lim.Value(capacity.ResolveBytesPerSourceByte)
}

// run generates held crate h once per run: a panic of its generation is the crate's failure (err), as any other.
func (h *heldCrate) run(ctx context.Context, l *Language) {
	h.once.Do(func() {
		defer func() {
			if r := recover(); r != nil {
				h.sc, h.err = nil, fmt.Errorf("held crate %s %s: panic: %v", h.sel.Name, h.sel.Version, r)
			}
		}()
		h.generate(ctx, l)
	})
}

// generate generates held crate h's shapes from its source: its dependencies resolve through the plan's held crates
// its lock selects for it (generated before it), else the stub of the exact version, else nothing. A failure is the
// crate's own (err), never the unit's.
func (h *heldCrate) generate(ctx context.Context, l *Language) {
	deps := map[string]*surface{}
	for name, c := range l.shapes.std {
		deps[name] = c.surface
	}
	h.all = map[string]*shapeCrate{}
	held := map[string]*heldCrate{}
	for _, d := range h.deps {
		held[d.sel.Name] = d
	}
	for _, d := range h.sel.Dependencies {
		name := strings.Fields(d)[0]
		if dh, ok := held[name]; ok {
			if dh.err == nil {
				deps[name], h.all[name] = dh.sc.surface, dh.sc
				for k, c := range dh.all {
					h.all[k] = c
				}
			}
			continue
		}
		dsel, _ := h.lock.selected(h.sel, name)
		for _, v := range l.shapes.stubArt.Versions(name) {
			if dsel == nil || v.Version != dsel.Version {
				continue
			}
			sc, err := l.shapes.stub(v)
			if err != nil {
				h.err = err
				return
			}
			deps[name], h.all[name] = sc.surface, sc
		}
	}
	raw, err := os.ReadFile(filepath.Join(h.dir, manifestName))
	if err != nil {
		h.err = fmt.Errorf("held crate %s %s: %w", h.sel.Name, h.sel.Version, err)
		return
	}
	m := readManifest(manifestName, raw)
	if m.err != "" {
		h.err = fmt.Errorf("held crate %s %s: %s: %s", h.sel.Name, h.sel.Version, manifestName, m.err)
		return
	}
	paths, err := sourceFiles(h.dir, h.dir)
	if err != nil {
		h.err = fmt.Errorf("held crate %s %s: %w", h.sel.Name, h.sel.Version, err)
		return
	}
	if h.sc, err = l.crateShape(ctx, h.dir, m, paths, h.sel.Name, deps); err != nil {
		h.err = fmt.Errorf("held crate %s %s: %w", h.sel.Name, h.sel.Version, err)
	}
}

// addHeld generates the held crates unit us reads (us.held, with the held crates they depend on) under ctx — each
// once per run, in dependency order at the run's width under the resolve memory budget — and adds them, with the
// crates they resolve through, to us and to surfaces (a workspace crate of the same name keeps its own surface). A
// held crate whose source the walk refuses (its manifest, a parse failure) is read as nothing — never as its stub:
// its external row is Open Configuration and the unit's paths into it stay open.
func (p *plan) addHeld(ctx context.Context, u *unit, us *unitShapes, surfaces map[string]*surface) error {
	order, deps := heldClosure(us.held)
	units := make([]capacity.Unit, len(order))
	for i, h := range order {
		units[i] = capacity.Unit{Name: "held crate " + h.sel.Name + "@" + h.sel.Version, Cost: heldCost(p.lim, h)}
	}
	err := capacity.DAG(ctx, p.lim, capacity.ResolveMemory, "rust held crates of "+u.name, units, deps, nil,
		func(ctx context.Context, i int, _ capacity.Memory) error {
			order[i].run(ctx, p.lang)
			return ctx.Err()
		})
	if err != nil {
		return err
	}
	for i, h := range us.held {
		if h.err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			us.direct[us.heldRow[i]].refused = h.err.Error()
			continue
		}
		add := func(name string, sc *shapeCrate) {
			if _, ok := us.surfaces[name]; ok && name != h.sel.Name {
				return // a crate a direct dependency already chose keeps that choice
			}
			us.surfaces[name], us.envs[name] = sc.surface, sc.env
			if _, own := surfaces[name]; !own && name != u.id {
				surfaces[name] = sc.surface
			}
		}
		add(h.sel.Name, h.sc)
		for _, k := range sortedNames(h.all) {
			add(k, h.all[k])
		}
	}
	return nil
}

// heldIDs are the identities of the held crates a unit reads and the held crates they depend on, sorted: what its
// key holds of them.
func heldIDs(us *unitShapes) []byte {
	order, _ := heldClosure(us.held)
	ids := make([]string, 0, len(order))
	for _, h := range order {
		ids = append(ids, h.id())
	}
	sort.Strings(ids)
	return []byte(strings.Join(ids, "\n"))
}

// heldBytes is the charge of generating the held crates unit us reads and those they depend on.
func heldBytes(lim *capacity.Limits, us *unitShapes) int64 {
	order, _ := heldClosure(us.held)
	var n int64
	for _, h := range order {
		n += heldCost(lim, h)
	}
	return n
}
