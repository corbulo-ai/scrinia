package typescript

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// partCeiling is the part size ceiling (lang.PartCeiling); tests lower it to exercise splitting.
var partCeiling = lang.PartCeiling()

// translateLimits are the fixed limits translation reads: the body fuse and the part ceiling (capacity.KeyOf).
var translateLimits = []capacity.LimitID{capacity.MaxOpsPerCallable, capacity.PartBytes}

// outcomeText is an outcome as it enters keys and printed records.
func outcomeText(o outcome) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s %s %s %s %s", outcomeNames[o.kind], o.std, o.reason, o.method, o.locked, o.detail, o.spec)
	for _, a := range o.alts {
		fmt.Fprintf(&b, " %s/%s=%s", viewNames[a.view], a.key, a.path)
	}
	return b.String()
}

// configHash is what a configuration's units read of the manifests: its config file and extends chain (their
// options), its references, its ambient declarations, and the Standard types it sees (its scope and the artifact). A package.json reaches a unit only through what its
// files' resolutions, formats and roles say, which their keys hold themselves.
func (p *plan) configHash(ci int) run.Key {
	c := p.configs[ci]
	parts := [][]byte{[]byte(c.label), []byte(strings.Join(c.references, ",")), p.ambient[ci].hash[:], []byte(p.std[ci].text())}
	if p.lang.std != nil {
		parts = append(parts, []byte(p.lang.std.a.Header.Digest))
	}
	if p.lang.stubs != nil {
		parts = append(parts, []byte(p.lang.stubs.a.Header.Digest)) // body typing reads any stub record's declarations
	}
	for _, sp := range p.m.schemas { // the calls of a database's client name its tables and columns
		parts = append(parts, []byte(sp), p.m.content[sp])
	}
	for _, cp := range append([]string{c.path}, c.chain...) {
		parts = append(parts, []byte(cp), p.m.content[cp])
	}
	return run.KeyOf(parts...)
}

// prefix is what every key of unit i holds: the language's own version and the unit's inputs (inputs).
func (p *plan) prefix(i int) [][]byte {
	v := p.lang.Version()
	return append([][]byte{v[:]}, p.inputs(i)...)
}

// inputs is what every key of unit i holds but the language's version: its limits, its configuration and what it
// reads of the manifests. A callable's body digest is made from it (bodyKeys): the fragment stores that digest, so it
// holds no code version.
func (p *plan) inputs(i int) [][]byte {
	u := p.units[i]
	ch := p.configKeys[u.config]
	return [][]byte{capacity.KeyOf(translateLimits...), []byte(u.importPath), ch[:]}
}

// fileKey is the key of a member file's declaration fragment: its content and class, how it belongs, its format
// and roles, its resolutions, and the export surfaces of the modules it imports (surface gives a module's surface
// hash when this unit can read it).
func (p *plan) fileKey(i, f int, surface func(string) ([32]byte, bool)) run.Key {
	u := p.units[i]
	file := p.files[f]
	parts := append(p.prefix(i), []byte("decl"), []byte(file.Path), file.Content[:], []byte(file.Class.String()),
		[]byte(howNames[p.members[u.config][f]]), []byte(formatNames[p.m.formatOf(file.Path)]), []byte(p.outsideText(f)), p.libraryKey(f))
	for k, o := range p.res[u.config][f] {
		parts = append(parts, []byte(outcomeText(o)))
		if h, ok := surface(moduleOf(file.Path, p.headers[f].Facts[k], o)); ok {
			parts = append(parts, h[:])
		}
		if o.kind == outClosed && len(o.alts) == 2 {
			if h, ok := surface(o.alts[1].path); ok { // the run-time module a call of the import runs (importCode)
				parts = append(parts, []byte("runtime"), h[:])
			}
		}
	}
	return run.KeyOf(parts...)
}

// depSurfaces reads the export surfaces of unit i's dependency units. A failed dependency unit published none: each
// of its member modules gets an open surface listing no name, open for the failure's reason, so what an importer
// reads of it is Open with that reason (never "not exported" or "not in the checkout"); failed holds those modules.
func (p *plan) depSurfaces(i int, deps []run.Result) (out map[string]*surface, failed map[string]model.Reason, err error) {
	u := p.units[i]
	if len(deps) != len(u.deps) {
		return nil, nil, fmt.Errorf("unit %s has %d dependency results for %d dependencies", u.name, len(deps), len(u.deps))
	}
	out, failed = map[string]*surface{}, map[string]model.Reason{}
	for k, d := range deps {
		if d.State == run.StateFailed {
			du := p.units[u.deps[k]]
			if d.ID.Name != du.name {
				return nil, nil, fmt.Errorf("unit %s: dependency result %s is not dependency %s", u.name, d.ID.Name, du.name)
			}
			reason := model.ReasonInternalFailure
			if d.Err != nil && d.Err.Reason != model.ReasonInvalid {
				reason = d.Err.Reason
			}
			for _, f := range du.files {
				path := p.files[f].Path
				sf := &surface{path: path, open: true, reason: reason, names: map[string]exportTarget{}}
				sf.hash = surfaceHash(sf)
				out[path], failed[path] = sf, reason
			}
			continue
		}
		sfs, err := viewSurfaces(d.Output)
		if err != nil {
			return nil, nil, fmt.Errorf("dependency %s: %w", d.ID.Name, err)
		}
		for _, sf := range sfs {
			out[sf.path] = sf
		}
	}
	return out, failed, nil
}

// key is resolve unit i's key: its members' fragment keys (with the export surfaces of the dependency units'
// modules they import) and ownership. A dependency whose export surfaces did not change leaves it unchanged.
func (p *plan) key(i int, deps []run.Result) (run.Key, error) {
	ds, _, err := p.depSurfaces(i, deps)
	if err != nil {
		return run.Key{}, err
	}
	hash := func(path string) ([32]byte, bool) {
		if sf, ok := ds[path]; ok {
			return sf.hash, true
		}
		return [32]byte{}, false
	}
	parts := append(p.prefix(i), []byte("unit"))
	for _, path := range sortedKeys(ds) { // its bodies are typed by every module it depends on, imported or not (declarers)
		parts = append(parts, []byte(path), ds[path].hash[:])
	}
	for _, f := range p.units[i].files {
		k := p.fileKey(i, f, hash)
		parts = append(parts, k[:], []byte(fmt.Sprint(p.owner[f] == p.units[i].config)))
	}
	return run.KeyOf(parts...), nil
}

// work builds unit i's output: the resolve record of its members; phases B-D over every member (bindings, export
// entries, declarations) and the members' export surfaces; a declaration fragment of each file it owns (translate
// sub-units); the unit fragment; the publication record packing them into parts; the export surfaces its
// importers read and the type surface link reads.
func (p *plan) work(ctx context.Context, ru run.Unit, i int, src lang.Source, deps []run.Result) ([]byte, error) {
	u := p.units[i]
	c := p.configs[u.config]
	rb := newRecordBuilder()
	h := &rb.r.Head
	h.Unit, h.ImportPath, h.Config, h.Algorithm = rb.s(u.name), rb.s(u.importPath), rb.s(c.label), rb.s(algorithmNames[c.algorithm()])
	h.ConfigErr, h.ConfigReason = rb.s(c.err), rb.s(reasonName(c.errReason))
	h.Extends, h.References = rb.s(strings.Join(c.chain, ",")), rb.s(strings.Join(c.references, ","))
	names := make([]string, len(u.deps))
	for k, d := range u.deps {
		names[k] = p.units[d].name
	}
	h.Deps = rb.s(strings.Join(names, "\n"))
	phase := ru.Profile().Phase // its phases
	end := phase("analyze")
	ds, failed, err := p.depSurfaces(i, deps)
	if err != nil {
		return nil, err
	}
	sc := &surfaces{p: p, u: u, mods: map[string]*mod{}, deps: ds, failed: failed, out: map[string]*surface{}}
	contents := map[int][]byte{}
	for _, f := range u.files {
		file := p.files[f]
		content, err := src.Read(file.Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		contents[f] = content
		if p.isLibrary(f) {
			content = wipe(content, p.libWipes[f]) // only the pieces the repository's code needs are parsed
		}
		m, err := p.lang.analyzeAs(ctx, file.Path, f, p.headers[f], p.m.formatOf(file.Path), content, p.res[u.config][f], p.isLibrary(f))
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%v", err)
		}
		sc.mods[file.Path] = m
	}
	var members []*surface
	for _, path := range sortedKeys(sc.mods) {
		members = append(members, sc.of(path))
	}
	hash := func(path string) ([32]byte, bool) {
		if sf := sc.of(path); sf != nil {
			return sf.hash, true
		}
		return [32]byte{}, false
	}
	// Each owned file is a build unit of its own, named by its path (D4): the resolve unit (an import cycle, most
	// often one file) is resolved and typed as a whole, and publishes one unit per owned file.
	end()
	end = phase("declarations")
	rows := map[uint16]int64{}
	stats := map[string]int64{}
	ownTypes := &tindex{decls: map[tname][]tloc{}, owners: map[[2]string]bool{}}
	modules, envHash, err := depTypes(deps, sc, ownTypes)
	if err != nil {
		return nil, err
	}
	env := p.envFor(u.config, modules)
	// Two passes over the owned modules: body typing reads every owned module's declarations (env), and a module's
	// fragment names the call ops of the decorator applications its bodies make. The first pass builds each
	// module's declarations into env (its fragment without decorator applications, which body typing never reads);
	// the second translates the bodies and then the fragment.
	type ownedFile struct {
		f     int
		m     *mod
		fw    *lang.UnitFile
		total lang.Counters
		keys  map[int][32]byte
		roles map[int]callableRole
	}
	var frags []*model.FileFragment
	// types adds a module's declaration fragment to what body typing reads: this unit's (env) and its importers'.
	types := func(path string, out []byte) error {
		frag, err := viewFragment(out)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		indexFragment(frag, ownTypes)
		frags = append(frags, frag)
		return nil
	}
	var ofs []ownedFile
	uses := map[libraryUse]bool{}     // the library callables the owned files' bodies name (summary.go)
	var settled []*model.FileFragment // the owned files' settled fragments, for the shared-key check
	var settledPaths []string
	for _, f := range u.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		file, hd := p.files[f], p.headers[f]
		own := p.owner[f] == u.config
		fi := rb.addFile(file.Path, hd, p.m.formatOf(file.Path), p.members[u.config][f], own, p.res[u.config][f])
		m := sc.mods[file.Path]
		if !own {
			// a file another configuration publishes, which this one's program holds too: its importers here type their
			// bodies by its declarations (its importers there read the publishing unit's)
			if out, err := p.fileFragment(u, f, m, sc, contents[f], map[int][32]byte{}, map[int]callableRole{}, nil, nil); err == nil {
				if err := types(file.Path, out); err != nil {
					return nil, err
				}
			}
			continue
		}
		w := &fragWriter{p: p, u: u, m: m, sc: sc}
		for _, dc := range m.decor {
			rb.decorator(fi, uint32(dc.target), m.s.text(dc.expr), w.decoratorRef(dc.expr))
		}
		lang.AddCounts(rows, hd.Rows)
		lang.AddCounts(rows, m.s.countRows())
		declCounts(m, stats)
		surfaceCounts(sc.of(file.Path), stats)
		fw, err := newUnitFile(file, 0, contents[f])
		if err != nil {
			return nil, err
		}
		// A library file has no body to key and no role: nothing starts from library code.
		keys, roles := map[int][32]byte{}, map[int]callableRole{}
		if !p.isLibrary(f) {
			keys, roles = p.bodyKeys(append(p.inputs(i), envHash[:]), m, w), p.callableRoles(f, m)
		}
		roleCounts(roles, stats)
		// A declaration fragment that fails to build fails the file's translate sub-unit below on the same inputs,
		// where the failure is recorded; its declarations are then absent from env (lookups of them stay open).
		if out, err := p.fileFragment(u, f, m, sc, contents[f], keys, roles, nil, nil); err == nil {
			if err := types(file.Path, out); err != nil {
				return nil, err
			}
		}
		ofs = append(ofs, ownedFile{f: f, m: m, fw: fw, total: lang.NewCounters(), keys: keys, roles: roles})
	}
	end()
	end = phase("bodies")
	for k := range ofs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		o := &ofs[k]
		f, m, fw := o.f, o.m, o.fw
		file := p.files[f]
		br := &bodyRun{} // a library file's bodies are never translated
		if !p.isLibrary(f) {
			var err error
			if br, err = p.runBodies(ru, i, m, sc, env, o.keys, fw, &o.total); err != nil {
				return nil, err
			}
		}
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: file.Path + " [" + c.label + "]"}
		// the fragment's key holds every input of the module's bodies (their decorator applications name their
		// ops): the file's, and the declarations their typing reads
		fk := p.fileKey(i, f, hash)
		res, err := ru.Sub(id, run.KeyOf(fk[:], envHash[:]), func() ([]byte, error) {
			return p.fileFragment(u, f, m, sc, contents[f], o.keys, o.roles, br.calls, env)
		})
		if err != nil {
			return nil, err
		}
		if res.State != run.StateFailed {
			if err := fragmentCounts(res.Output, stats); err != nil {
				return nil, err
			}
			frag, err := viewFragment(res.Output)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", file.Path, err)
			}
			settled, settledPaths = append(settled, frag), append(settledPaths, file.Path)
		}
		if settleSub(fw, res, &o.total) && p.explain != nil && p.explain.file == file.Path {
			if err := p.explain.capture(res.Output, p.explainDeps(u.config, f)); err != nil {
				return nil, err
			}
		}
		if err := br.settle(p, m, fw, &o.total, rows, stats); err != nil {
			return nil, err
		}
		if len(p.libPkg) > 0 {
			for _, r := range br.res {
				if r.State == run.StateFailed {
					continue
				}
				if err := p.libraryUses(r.Output, uses); err != nil {
					return nil, fmt.Errorf("%s: %w", file.Path, err)
				}
			}
		}
	}
	// Two declarations of the unit with one stable key are a defect of the key construction (an overload or a
	// merged declaration takes an ordinal): the unit is refused, never merged by link (translate.CheckDeclKeys).
	if err := translate.CheckDeclKeys(settled, settledPaths); err != nil {
		return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: %v", u.name, err)
	}
	end()
	defer phase("publish")()
	var recs []*store.UnitRecord
	for k := range ofs {
		o := &ofs[k]
		path := p.files[o.f].Path
		unitKey := run.KeyOf(append(p.prefix(i), []byte("unit fragment"), []byte(path))...)
		unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: path + " [" + c.label + "]"}, unitKey,
			func() ([]byte, error) { return p.unitFragment(path) })
		if err != nil {
			return nil, err
		}
		if unitRes.State == run.StateFailed {
			o.total.Calls[lang.TranslateFailures]++
		}
		head := lang.UnitHead{ID: path, Label: path, Config: c.label, Name: path, Dir: dirOf(path), Lang: ID}
		lp := p.libPkg[o.f]
		if lp != nil {
			head.Library = &lp.lib
		}
		up := lang.NewUnitParts(head, p.lang.stamps(), partCeiling)
		if lp != nil && lp.runtime {
			// the package's run-time code is never read: what it imports is not known to the run
			ur, in := up.Record()
			ur.NotImported = append(ur.NotImported, in.Intern(lp.root))
		}
		rec, err := up.Publish(ru, []*lang.UnitFile{o.fw}, unitRes, o.total.Coverage())
		if err != nil {
			return nil, err
		}
		recs = append(recs, rec)
	}
	for _, no := range sortedRows(rows) {
		rb.count(rowKey(no), rows[no])
	}
	for _, k := range sortedKeys(stats) {
		rb.count(k, stats[k])
	}
	b := store.NewBuilder(store.KindTypes, p.lang.stamps())
	if err := b.Add(secResolve, 0, 0, rb.r); err != nil {
		return nil, err
	}
	for k, rec := range recs {
		if err := b.Add(store.SecPublish, 0, uint32(k), rec); err != nil {
			return nil, err
		}
	}
	sort.Slice(members, func(a, b int) bool { return members[a].path < members[b].path })
	if err := addSurfaces(b, members); err != nil {
		return nil, err
	}
	if err := addDemand(b, uses); err != nil {
		return nil, err
	}
	for k := range ofs { // each published unit's type surface, keyed as its publication record
		ts, err := p.typeSurface(u, []*mod{ofs[k].m}, sc, env)
		if err != nil {
			return nil, err
		}
		if err := b.Add(store.SecLink, 0, uint32(k), ts); err != nil {
			return nil, err
		}
	}
	for k, f := range frags {
		if err := b.Add(secUnitTypes, uint32(k), 0, f); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}
