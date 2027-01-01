package typescript

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
)

// isLibrary reports whether file f is a library file of the run.
func (p *plan) isLibrary(f int) bool { return f >= p.census }

// loadLibrary adds library file path, which a resolution of configuration ci reached, to the plan: its syntax is
// cut into pieces, the pieces what needs it reach are kept (needs: what the resolution's importer needs of it,
// planDemand), and its header is read from the narrowed content. The first configuration reaching a library file
// publishes it. ok is false when path is no library file. A file that does not parse is kept with its failure (its
// importers' outcome names it; nothing of it is declared).
func (p *plan) loadLibrary(ctx context.Context, ci int, path string, needs func(t int) error) (f int, ok bool, err error) {
	lib := p.m.lib
	if lib.files[path] == nil {
		return 0, false, nil
	}
	if !p.needs.seeded {
		p.needs.seeded = true
		if err := p.seedNeeds(); err != nil {
			return 0, false, err
		}
		if err := p.readAhead(ctx); err != nil {
			return 0, false, err
		}
	}
	rp := p.ahead[path]
	delete(p.ahead, path)
	if rp == nil {
		if rp, err = p.readPieces(ctx, path); err != nil {
			return 0, false, err
		}
	}
	data := rp.data
	f = len(p.files)
	p.files, p.headers, p.failed = append(p.files, lib.file(path, data)), append(p.headers, nil), append(p.failed, "")
	p.byPath[path], p.owner[f], p.libPkg[f] = f, ci, lib.packageOf(path)
	if lib.err != nil {
		return 0, false, lib.err
	}
	if rp.failed != "" {
		p.failed[f] = rp.failed
		return f, true, nil
	}
	ofFile(rp.pieces, f)
	p.needs.add(f, rp.pieces)
	if err := needs(f); err != nil {
		return 0, false, err
	}
	delete(p.needs.dirty, f) // narrowed here, with every piece kept so far
	n, err := p.narrow(ctx, f, data)
	if err != nil {
		return 0, false, err
	}
	p.narrowed(f, n)
	return f, true, nil
}

// demand passes to library file t what file f's dependency k, resolved to t, needs of it (library_needs.go): the
// names its bindings select; for a binding of the whole module value (a namespace import, a require, import x =
// require), the identifiers the importer holds (a repository file's; a library file's kept pieces' and, since the
// namespace may be re-exported, the repository's); for a
// re-export of the whole module (export * from, a bare require), what f's importers need of f and f does not declare
// (a repository file's: every identifier of the repository).
func (p *plan) demand(f, k, t int) error {
	n := p.needs
	fc := p.headers[f].Facts[k]
	lib := p.isLibrary(f)
	reexport := func() {
		if lib {
			n.star(f, t)
			return
		}
		n.wantSelects(t)
	}
	wantAll := func() error {
		if lib {
			// a library's namespace binding may be re-exported (import * as U; export { U }): what the repository
			// selects from it is needed too
			for _, x := range n.keptIdents(f) {
				n.wantExport(t, x)
			}
			n.wantSelects(t)
			return nil
		}
		return n.wantIdents(f, t, p.repoIdents)
	}
	for _, b := range fc.Bindings {
		switch b.Imported {
		case "*", "module", "...":
			switch {
			case b.Local == "": // export * from
				reexport()
			case fc.Form == formExport || fc.Form == formExportType: // export * as ns from: its importers select from ns
				n.wantSelects(t)
			default:
				if err := wantAll(); err != nil {
					return err
				}
			}
		default:
			n.wantExport(t, b.Imported)
		}
	}
	if len(fc.Bindings) == 0 {
		switch fc.Form {
		case formImport, formImportType, formReferencePath, formReferenceTypes:
			// a side-effect import or a reference binds nothing: what it declares is global (the global scope's needs)
		case formJSXRuntime, formJSXRuntimePragma:
			for _, x := range jsxRuntimeNames {
				n.wantExport(t, x)
			}
		default: // a require or import() whose value is used whole, or re-exported
			reexport()
			if err := wantAll(); err != nil {
				return err
			}
		}
	}
	n.settle()
	return nil
}

// probeStars resolves, under configuration ci, the specifiers of library file f's export * from pieces its narrowed
// content leaves out (kept, a piece's specifier is a dependency of the file, resolved as any): the module each names
// is read (its own such pieces in turn) without joining the configuration, so the names needed of f reach it; the
// piece is kept, and the module joins, once it provides one (libNeeds.provide).
func (p *plan) probeStars(ctx context.Context, ci, f int) error {
	if p.probed[[2]int{ci, f}] {
		return nil
	}
	p.probed[[2]int{ci, f}] = true
	for _, sp := range p.needs.pieces[f] {
		if sp.star == "" || sp.kept {
			continue
		}
		o := p.resolvers[ci].resolve(p.files[f].Path, fact{Form: formExport, Spec: sp.star, Bindings: []binding{{Imported: "*"}}})
		if len(o.alts) == 0 || o.alts[0].view != viewTypes {
			continue
		}
		star := func(t int) error {
			p.needs.starPiece(sp, t)
			p.needs.settle()
			return nil
		}
		t, ok := p.byPath[o.alts[0].path]
		switch {
		case !ok:
			var err error
			if t, ok, err = p.loadLibrary(ctx, ci, o.alts[0].path, star); err != nil {
				return err
			}
		case p.isLibrary(t):
			if err := star(t); err != nil {
				return err
			}
		default:
			continue
		}
		if ok && p.isLibrary(t) && p.headers[t] != nil {
			if err := p.probeStars(ctx, ci, t); err != nil {
				return err
			}
		}
	}
	return nil
}

// jsxRuntimeNames are the exports of a JSX runtime module the code TypeScript emits for JSX calls.
var jsxRuntimeNames = []string{"jsx", "jsxs", "jsxDEV", "Fragment"}

// repoIdents are the identifiers of repository file f (identifiers: what its code may select from a module value it
// imports whole).
func (p *plan) repoIdents(f int) ([]string, error) {
	if ids, ok := p.repoIDs[f]; ok {
		return ids, nil
	}
	data, err := p.src.Read(p.files[f].Path)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ids []string
	identifiers(data, func(x string) {
		if !seen[x] {
			seen[x] = true
			ids = append(ids, x)
		}
	})
	p.repoIDs[f] = ids
	return ids, nil
}

// libraryKey is what a library file's unit keys hold beyond its content: its library and the digest of its narrowed
// content (the pieces kept).
func (p *plan) libraryKey(f int) []byte {
	lp := p.libPkg[f]
	if lp == nil {
		return nil
	}
	h := p.libHash[f]
	return []byte(fmt.Sprintf("library %s %s %s %s %x %t", lp.lib.Ecosystem, lp.lib.Module, lp.lib.Version, lp.lib.Hash, h, lp.runtime))
}

// seedNeeds reads the identifiers of the repository's own source files (library_needs.go): the members it may select
// of a kept class, interface or namespace, and the names needed of the global scope.
func (p *plan) seedNeeds() error {
	for f := 0; f < p.census; f++ {
		if p.headers[f] == nil {
			continue
		}
		data, err := p.src.Read(p.files[f].Path)
		if err != nil {
			return err
		}
		identifiers(data, func(x string) { p.needs.selects[x] = true })
	}
	for x := range p.needs.selects {
		p.needs.wantGlobal(x)
	}
	p.needs.settle()
	return nil
}

// narrowing is what narrowing a library file gives: what was overwritten, the narrowed content's digest, and its header
// or its failure.
type narrowing struct {
	spans  []span
	hash   [32]byte
	header *header
	failed string
}

// narrow reads library file f's header from its content with every piece it does not keep overwritten (wipe). A
// narrowed file that does not parse is the file's failure. It changes nothing of the plan (narrowed does): files are
// narrowed side by side.
func (p *plan) narrow(ctx context.Context, f int, data []byte) (*narrowing, error) {
	path := p.files[f].Path
	spans := wipeSpans(data, p.needs.pieces[f])
	content := wipe(data, spans)
	n := &narrowing{spans: spans, hash: sha256.Sum256(content)}
	if h, known := p.libHash[f]; known && h == n.hash {
		n.header, n.failed = p.headers[f], p.failed[f]
		return n, nil
	}
	d, _, _ := dialectOf(path)
	h, err := p.lang.readHeader(ctx, d, content)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		n.failed = fmt.Sprintf("parsing %s: %v", path, err)
		if np := (*noProgramError)(nil); errors.As(err, &np) {
			n.failed = fmt.Sprintf("%s %v", path, np)
		}
		return n, nil
	}
	n.header = h
	return n, nil
}

// narrowed records n of library file f.
func (p *plan) narrowed(f int, n *narrowing) {
	p.libWipes[f], p.libHash[f], p.headers[f], p.failed[f] = n.spans, n.hash, n.header, n.failed
}

// settleLibraries narrows again every library file whose kept pieces grew after it was loaded (a name a later file
// needs), resolves its dependencies again under each configuration holding it, and loads the library files those
// reach — until nothing grows.
func (p *plan) settleLibraries(ctx context.Context) error {
	for {
		p.needs.settle()
		dirty := p.needs.takeDirty()
		if len(dirty) == 0 {
			p.pruneReferenced()
			p.m.lib.settleRuntime()
			p.needs.release()
			p.repoIDs = nil
			return p.m.lib.err
		}
		again, narrowings := make([][]int, len(p.configs)), make([]*narrowing, len(dirty))
		units := make([]capacity.Unit, len(dirty))
		for i, f := range dirty {
			units[i] = p.parseUnit(p.files[f].Path, p.files[f].Size)
		}
		err := capacity.Ordered(ctx, p.lim, capacity.ResolveMemory, "library files narrowed again", units, nil,
			func(ctx context.Context, i int) (*narrowing, error) {
				path := p.files[dirty[i]].Path
				data, err := p.m.lib.read(path)
				if err != nil {
					return nil, fmt.Errorf("library file %s: %w", path, err)
				}
				return p.narrow(ctx, dirty[i], data)
			},
			func(i int, n *narrowing) error {
				narrowings[i] = n
				return nil
			})
		if err != nil {
			return err
		}
		for i, f := range dirty {
			before := p.libHash[f]
			p.narrowed(f, narrowings[i])
			if p.libHash[f] == before {
				continue
			}
			for ci := range p.configs {
				if _, member := p.members[ci][f]; member {
					delete(p.res[ci], f)
					again[ci] = append(again[ci], f)
				}
			}
		}
		for ci := range p.configs {
			if err := p.close(ctx, ci, again[ci], p.refOwned[ci]); err != nil {
				return err
			}
		}
	}
}

// pruneReferenced takes out of every configuration the library files only library references reach (/// <reference
// path> or types, as a package's entry declaration file lists its files) and that provide nothing needed: what such a
// file holds is global, and none of it is kept. A file only pruned files reached is pruned in turn.
func (p *plan) pruneReferenced() {
	for {
		reached, other := map[int]bool{}, map[int]bool{}
		for ci := range p.configs {
			for f, outs := range p.res[ci] {
				h := p.headers[f]
				for k, o := range outs {
					ref := h != nil && k < len(h.Facts) && p.isLibrary(f) &&
						(h.Facts[k].Form == formReferencePath || h.Facts[k].Form == formReferenceTypes)
					for _, a := range o.alts {
						t, ok := p.byPath[a.path]
						if !ok || !p.isLibrary(t) {
							continue
						}
						if ref {
							reached[t] = true
						} else {
							other[t] = true
						}
					}
				}
			}
		}
		pruned := false
		for _, t := range sortedInts(reached) {
			if other[t] || p.needs.provides[t] || !p.planned(t) {
				continue
			}
			for ci := range p.configs {
				delete(p.members[ci], t)
				delete(p.res[ci], t)
			}
			pruned = true
		}
		if !pruned {
			return
		}
	}
}

// planned reports whether file f is a member of a configuration (a library file read only to find what an export *
// from it provides is none).
func (p *plan) planned(f int) bool {
	for ci := range p.configs {
		if _, ok := p.members[ci][f]; ok {
			return true
		}
	}
	return false
}

// librarySource is src reading the run's library files from where they are.
func (p *plan) librarySource(src lang.Source) lang.Source {
	return librarySource{Source: src, lib: p.m.lib}
}

// libraryCoverage counts the run's library code for the run report: the library files declared and those that do
// not parse, the packages read from the held directory and from the checkout, and the package versions a lockfile
// pins that the run does not hold (what a fetch for this repository is missing).
func (p *plan) libraryCoverage(add func(string, int64)) {
	for f := p.census; f < len(p.files); f++ {
		if !p.planned(f) {
			add("library files read and not declared (an export * from them or a reference to them provides nothing needed)", 1)
			continue
		}
		if p.headers[f] == nil {
			add("library files that do not parse", 1)
			continue
		}
		add("library files declared", 1)
		add("library source bytes of the declared files", p.files[f].Size)
		for _, sp := range p.libWipes[f] {
			add("library source bytes not parsed (statements and bodies the repository does not need)", int64(sp.end-sp.start))
		}
		for _, pc := range p.needs.pieces[f] {
			add("library top-level statements of the declared files", 1)
			if pc.kept {
				add("library top-level statements kept", 1)
			}
		}
	}
	lib := p.m.lib
	for _, lp := range lib.heldAt {
		if lp == nil {
			add("library packages pinned by a lockfile and not held", 1)
			continue
		}
		add("library packages read from the held directory", 1)
	}
	for _, lp := range lib.roots {
		if lp != nil && !lp.held {
			add("library packages read from the checkout", 1)
		}
	}
	add("library directories of third-party files read from the checkout", int64(len(lib.dirs)))
}
