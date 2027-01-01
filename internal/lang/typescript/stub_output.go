package typescript

import (
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// viewFragment reads the declaration fragment a file's sub-unit stored.
func viewFragment(data []byte) (*model.FileFragment, error) {
	b, err := store.Parse(data)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return nil, fmt.Errorf("%w: no file section", store.ErrCorrupt)
	}
	var f model.FileFragment
	if err := b.View(i, store.SecFile, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// viewTypeSurface reads a resolve unit's type surface (nil when it has none).
func viewTypeSurface(out []byte) (*model.TypeSurface, error) {
	b, err := store.Parse(out)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecLink)
	if !ok {
		return nil, nil
	}
	var s model.TypeSurface
	if err := b.View(i, store.SecLink, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

// ambientModules publishes a fragment's ambient module declarations of packages (declare module 'x' augmenting or
// declaring the package x): their members are members of npm:x (node:x for a Node built-in). A relative or quoted
// module name nothing resolves keeps the file's unpublished identity.
func ambientModules(h *stubHome, path string, f *model.FileFragment) {
	d := &f.Decls
	for i := range d.Kind {
		if d.Kind[i] != model.DeclNamespace || d.Parent[i] != model.NoDecl || d.Name[i] == model.NoStr {
			continue
		}
		name := f.Strings.At(d.Name[i])
		if len(name) < 2 || name[0] != '"' {
			continue
		}
		spec := name[1 : len(name)-1]
		module := ""
		if std, ok := builtin(spec); ok {
			module = std
		} else if isBare(spec) && !strings.HasPrefix(spec, "node:") {
			module = "npm:" + spec
		}
		if module != "" {
			h.ambient[path] = true
			h.prefixes[[2]string{path, name}] = homeTarget{module: module, base: "", name: name}
		}
	}
}

// outputs publishes every package's entries and writes each package's record.
func (b *stubBuild) outputs(r *memRun, reach map[string]bool, missing map[string]map[string]bool) ([]StubOutput, error) {
	h := newStubHome()
	frags := map[string]*model.FileFragment{}
	for path := range reach {
		pkg := b.owner(path)
		h.files[path] = "npm:" + pkg + "//" + strings.TrimPrefix(path, pkg+"/")
		data, ok := r.fragments[path]
		if !ok {
			return nil, fmt.Errorf("%s was translated without a fragment", path)
		}
		f, err := viewFragment(data)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		frags[path] = f
	}
	surfaces := map[string]*surface{}
	for _, out := range r.units {
		sfs, err := viewSurfaces(out)
		if err != nil {
			return nil, err
		}
		for _, sf := range sfs {
			surfaces[sf.path] = sf
		}
	}
	for _, path := range sortedKeys(frags) {
		h.global(path, frags[path])
		h.classDecls(path, frags[path])
		ambientModules(h, path, frags[path])
		if r.plan.isScript(r.plan.byPath[path]) {
			h.scripts[path] = true
		}
	}
	for _, p := range b.pkgs {
		own := func(x string) bool { return b.owner(x) == p.Name }
		for _, e := range b.entries[p.Name] {
			sf, ok := surfaces[e.file]
			if !ok {
				return nil, fmt.Errorf("entry %s: %s has no export surface", e.spec, e.file)
			}
			h.publish("npm:"+e.spec, sf, own)
		}
	}
	var outs []StubOutput
	for _, p := range b.pkgs {
		o, err := b.output(r, p.Name, h, frags, surfaces, missing[p.Name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", p.Name, err)
		}
		outs = append(outs, o)
	}
	return outs, nil
}

// output writes one package's record.
func (b *stubBuild) output(r *memRun, name string, h *stubHome, frags map[string]*model.FileFragment, surfaces map[string]*surface,
	missing map[string]bool) (StubOutput, error) {
	o := StubOutput{Name: name, Files: []string{"package.json"}, Dropped: b.dropped[name]}
	rec := &stubRecord{}
	gaps := map[[2]string]int{}
	for _, e := range b.entries[name] {
		sf := h.mapSurface("npm:"+e.spec, surfaces[e.file])
		rec.surfaces = append(rec.surfaces, sf)
		o.Entries = append(o.Entries, stubs.Entry{Module: "npm:" + e.spec, File: strings.TrimPrefix(e.file, name+"/"), Via: e.via})
		for _, a := range r.plan.headers[r.plan.byPath[e.file]].Ambients {
			if a.Kind == "umd" {
				o.Globals = append(o.Globals, a.Name+" npm:"+e.spec)
			}
		}
		for _, t := range sf.names {
			if t.outcome != exExact && t.outcome != exNamespace {
				gaps[[2]string{"export " + exportOutcomeNames[t.outcome], t.reason.String()}]++
			}
		}
	}
	var paths []string
	for path := range frags {
		if b.owner(path) == name {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	for fi, path := range paths {
		f := frags[path]
		o.Files = append(o.Files, strings.TrimPrefix(path, name+"/"))
		rec.decls = append(rec.decls, indexDecls(fi, f, path, h)...)
		o.Decls += len(f.Decls.Kind)
		for k := range f.Unresolveds.Kind {
			gaps[[2]string{"unresolved " + f.Unresolveds.Kind[k].String(), f.Unresolveds.Reason[k].String()}]++
		}
		for k := range f.Opaques.Kind {
			gaps[[2]string{"opaque " + f.Opaques.Kind[k].String(), f.Opaques.Reason[k].String()}]++
		}
		h.rewriteFragment(f)
		rec.frags = append(rec.frags, f)
	}
	p := r.plan
	for ui, u := range p.units {
		owners := map[string]bool{}
		for _, fi := range u.files {
			if p.owner[fi] == u.config {
				owners[b.owner(p.files[fi].Path)] = true
			}
		}
		if !owners[name] {
			continue
		}
		if len(owners) > 1 {
			return o, fmt.Errorf("resolve unit %s spans packages %v: a declaration import cycle across packages is not translated", u.name, sortedKeys(owners))
		}
		ts, err := viewTypeSurface(r.units[ui])
		if err != nil {
			return o, err
		}
		if ts != nil {
			h.rewriteSurface(ts)
			rec.types = append(rec.types, ts)
		}
	}
	for _, s := range h.shared {
		if strings.HasPrefix(s, name+"/") {
			o.Shared = append(o.Shared, s)
		}
	}
	for _, k := range sortedGapKeys(gaps) {
		o.Gaps = append(o.Gaps, stubs.Gap{Kind: k[0], Reason: k[1], N: gaps[k]})
	}
	o.Deps, o.Missing = b.deps(r, name, missing)
	data, err := rec.encode()
	if err != nil {
		return o, err
	}
	o.Record = data
	return o, nil
}

func sortedGapKeys(m map[[2]string]int) [][2]string {
	out := make([][2]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}
