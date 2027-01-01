package typescript

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Published names of library declarations (lang.Publisher). A library unit declares under its file's path; the
// catalogue's rules name a package's callee as a consumer imports it: the entry module (npm:<specifier>) and the
// name the entry exports, with its members below it. The mapping is the stub artifact's own (stubHome), computed from the run: every specifier a file of the run imports that resolves into
// a package's library file is an entry of that package (its root first, then the others in order), and what the
// entry's surface exports, declared in a file of the same package, is published as that entry's member — an export
// assignment's value as default, its members as the entry's own; a declare global block's members as globals; an
// ambient module's as that module's. So a rule keyed on the stub's identity binds on the declaration read from the
// package's real source.

// publishedEntry is one entry of a library package the run imports: the specifier and the declaration file its type
// view reaches.
type publishedEntry struct {
	pkg  *libPackage
	spec string
	file string
}

// PublishedNames are the published identities of the run's library declarations, sorted by declaration.
func (s *steps) PublishedNames(resolved []run.Result) ([]lang.PublishedName, error) {
	p := s.plan
	if p == nil {
		return nil, fmt.Errorf("published names: the resolve step was not planned")
	}
	if len(p.libPkg) == 0 {
		return nil, nil
	}
	if len(resolved) != len(p.units) {
		return nil, fmt.Errorf("published names: %d resolve results for %d units", len(resolved), len(p.units))
	}
	h := newStubHome()
	surfaces := map[string]*surface{}
	for i, r := range resolved {
		u := p.units[i]
		if r.State == run.StateFailed || r.Output == nil || !p.isLibrary(u.files[0]) {
			continue
		}
		sfs, err := viewSurfaces(r.Output)
		if err != nil {
			return nil, fmt.Errorf("published names: %s: %w", u.name, err)
		}
		for _, sf := range sfs {
			surfaces[sf.path] = sf
		}
		b, err := store.Parse(r.Output)
		if err != nil {
			return nil, fmt.Errorf("published names: %s: %w", u.name, err)
		}
		for k, e := range b.Entries() {
			if e.Kind != secUnitTypes {
				continue
			}
			var f model.FileFragment
			if err := b.View(k, secUnitTypes, &f); err != nil {
				return nil, fmt.Errorf("published names: %s: %w", u.name, err)
			}
			path := f.Strings.At(f.Header.Package)
			lf, ok := p.byPath[path]
			if ok && p.owner[lf] != u.config {
				continue // another configuration's unit publishes it: read once, there
			}
			if ok && p.isScript(lf) {
				h.script(path, &f)
			}
			h.global(path, &f)
			h.classDecls(path, &f)
			h.baseDecls(path, &f)
			ambientModules(h, path, &f)
		}
	}
	for _, e := range p.publishedEntries() {
		sf := surfaces[e.file]
		if sf == nil {
			continue
		}
		own := func(x string) bool {
			f, ok := p.byPath[x]
			return ok && p.libPkg[f] == e.pkg
		}
		h.publish("npm:"+e.spec, sf, own)
	}
	h.inherited(func(a, b string) bool {
		x, okA := p.byPath[a]
		y, okB := p.byPath[b]
		return okA && okB && p.libPkg[x] != nil && p.libPkg[x] == p.libPkg[y]
	})
	out := make([]lang.PublishedName, 0, len(h.prefixes))
	for k, to := range h.prefixes {
		out = append(out, lang.PublishedName{Pkg: k[0], Path: k[1], Module: to.module, Base: to.base, Name: to.name})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Pkg < out[j].Pkg || out[i].Pkg == out[j].Pkg && out[i].Path < out[j].Path
	})
	return out, nil
}

// publishedEntries are the entries of the run's library packages of the package ecosystem: per package (by name
// and version) its root specifier first, then its other specifiers, shallower first, in order.
func (p *plan) publishedEntries() []publishedEntry {
	seen := map[[2]string]bool{}
	var out []publishedEntry
	for ci := range p.configs {
		for f, outs := range p.res[ci] {
			for k, o := range outs {
				fc := p.headers[f].Facts[k]
				spec := fc.Spec
				if fc.Form == formJSXRuntime || fc.Form == formJSXRuntimePragma {
					spec = o.spec // the module a file's JSX imports without a word of it
				}
				if fc.Dynamic || !isBare(spec) || len(o.alts) == 0 {
					continue
				}
				t, ok := p.byPath[o.alts[0].path]
				lp := p.libPkg[t]
				if !ok || lp == nil || lp.lib.Ecosystem != npm.Ecosystem || seen[[2]string{spec, o.alts[0].path}] {
					continue
				}
				seen[[2]string{spec, o.alts[0].path}] = true
				out = append(out, publishedEntry{pkg: lp, spec: spec, file: o.alts[0].path})
			}
		}
	}
	rank := func(e publishedEntry) string {
		root := "1"
		if name, sub := splitPackage(e.spec); sub == "" && name == e.spec {
			root = "0"
		}
		return strings.Join([]string{e.pkg.lib.Module, e.pkg.lib.Version, root, fmt.Sprintf("%04d", strings.Count(e.spec, "/")), e.spec, e.file}, "\x00")
	}
	sort.Slice(out, func(i, j int) bool { return rank(out[i]) < rank(out[j]) })
	return out
}
