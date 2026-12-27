package rust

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

// partCeiling is the part size ceiling (lang.PartCeiling).
var partCeiling = lang.PartCeiling()

// translateLimits are the fixed limits translation reads: the part ceiling (capacity.KeyOf).
var translateLimits = []capacity.LimitID{capacity.PartBytes}

// config is the build configuration every unit is translated under: all cfg variants at once, each fact carrying
// its presence condition.
const config = "all-cfg"

// prefix is what every key of unit i holds: the language's own version and limits, and the unit's identity and edition.
func (p *plan) prefix(i int) [][]byte {
	u := p.units[i]
	v, cv := p.lang.Version(), capacity.KeyOf(translateLimits...)
	return [][]byte{v[:], cv, []byte(u.name), []byte(u.id),
		[]byte(u.pkg.edition)}
}

// table is unit i's crate as name resolution sees it: every member file's modules, items and use leaves under its
// module path, the extern prelude (std out of it for a #![no_std] crate) and the dependencies' surfaces.
func (p *plan) table(i int, surfaces map[string]*surface, ux *unitExp) *crateTable {
	u := p.units[i]
	t := &crateTable{unitID: u.id, edition: u.pkg.edition, containers: map[string]*container{}, prelude: p.prelude(u),
		surfaces: surfaces, memo: map[lookupKey][]entry{}, busy: map[lookupKey]int{}, useMemo: map[*scopedUse][]entry{},
		useBusy: map[*scopedUse]int{}, provisional: map[lookupKey]provisional{},
		useProvisional: map[*scopedUse]provisional{}, target: p.target}
	if root, ok := p.byPath[u.target.root]; ok && p.headers[root] != nil {
		for _, a := range p.headers[root].Attrs {
			if a.Name == "no_std" || a.Name == "no_core" { // core itself (no_core) reads its own prelude
				t.noStd = true
				delete(t.prelude, "std") // #![no_std]: std is not in the extern prelude (Reference, "Preludes")
			}
		}
	}
	for _, m := range u.members {
		if !p.target.holds(m.cond) {
			continue // not compiled for the shape generator's target
		}
		h := p.headers[m.file]
		if fe := ux.files[m.file]; fe != nil {
			h = fe.head // with its expansions' items
		}
		t.addFile(h, m.modPath)
	}
	return t
}

// digest is what every fragment of unit i reads of its crate besides its own file: every member (path, content,
// module path, condition), the extern prelude and the dependencies' surfaces.
func (p *plan) digest(i int, surfaces map[string]*surface) []byte {
	u := p.units[i]
	var b strings.Builder
	for _, m := range u.members {
		f := p.files[m.file]
		b.WriteString(f.Path + "\x00" + string(f.Content[:]) + "\x00" + m.modPath + "\x00" + m.cond.String() + "\n")
	}
	pre := p.prelude(u)
	for _, k := range sortedNames(pre) {
		b.WriteString(k + "=" + pre[k] + ";")
	}
	return append([]byte(b.String()), surfaceDigest(surfaces)...)
}

// fileKey is the key of a member file's fragment: its content and class, its module path and condition, and what it
// reads of its crate (digest).
func (p *plan) fileKey(i int, m member, digest []byte) run.Key {
	f := p.files[m.file]
	parts := append(p.prefix(i), []byte("decl"), []byte(f.Path), f.Content[:], []byte(f.Class.String()),
		[]byte(m.modPath), []byte(m.cond.String()), digest)
	return run.KeyOf(parts...)
}

// key is unit i's key: what its fragments read (digest), its members' ownership, the units it follows, its module
// failures, and the package's manifest and the unreached files its record lists.
func (p *plan) key(i int, deps []run.Result) (run.Key, error) {
	u := p.units[i]
	surfaces, err := depSurfaces(deps)
	if err != nil {
		return run.Key{}, err
	}
	us, err := p.withShapes(u, surfaces)
	if err != nil {
		return run.Key{}, err
	}
	parts := append(p.prefix(i), []byte("unit"), []byte(u.err), u.pkg.m.raw, p.digest(i, surfaces), heldIDs(us))
	if u.pkg.ws != nil {
		parts = append(parts, u.pkg.ws.raw)
	}
	for _, m := range u.members {
		parts = append(parts, []byte(p.files[m.file].Path), []byte{b2u(m.owned)})
	}
	for _, d := range u.deps {
		parts = append(parts, []byte(p.units[d].name))
	}
	for _, f := range u.fails {
		parts = append(parts, []byte(p.files[f.file].Path+" "+f.name+" "+f.reason))
	}
	for _, r := range p.unreached {
		if r.pkg == u.pkg {
			parts = append(parts, []byte(p.files[r.file].Path+" "+r.reason))
		}
	}
	return run.KeyOf(parts...), nil
}

// work builds unit i's output: a declaration fragment of each file it owns (translate sub-units), the unit
// fragment, the publication record packing them into parts, and the resolve record with the rows the unit's owned
// files translated and left pending.
func (p *plan) work(ctx context.Context, ru run.Unit, i int, src lang.Source, deps []run.Result) ([]byte, error) {
	u := p.units[i]
	if u.err != "" {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonConfiguration, "%s: %s", u.name, u.err)
	}
	phase := ru.Profile().Phase // its phases
	end := phase("dependencies")
	surfaces, err := depSurfaces(deps)
	if err != nil {
		return nil, err
	}
	us, err := p.withShapes(u, surfaces)
	if err != nil {
		return nil, err
	}
	if err := p.addHeld(ctx, u, us, surfaces); err != nil {
		return nil, err
	}
	if err := us.addWorkspace(surfaces); err != nil {
		return nil, err
	}
	root, ok := p.byPath[u.target.root]
	if !ok {
		return nil, fmt.Errorf("%s: root %s is not in the checkout", u.name, u.target.root)
	}
	end()
	end = phase("expand")
	ux, err := p.expandUnit(ctx, u, root, surfaces)
	if err != nil {
		return nil, err
	}
	end()
	end = phase("declarations")
	t, digest := p.table(i, surfaces, ux), p.digest(i, surfaces)
	t.assumed = us.assumed
	vis := &visibility{items: map[string]bool{}, mods: map[string]bool{}}
	var surf *surface
	if u.target.kind == kindLib {
		surf, vis.items = t.exportSurface()
		surf.rules = ux.env.exported
		for c := range surf.containers {
			vis.mods[c] = true
		}
	}
	rb := p.record(i)
	up := lang.NewUnitParts(lang.UnitHead{ID: u.id, Label: u.name, Config: config, Variant: u.variant(), Name: u.target.name,
		Dir: u.pkg.m.dir, Lang: ID}, p.lang.stamps(), partCeiling)
	p.importRows(up, u)
	externalRows(up, us)
	var files []*lang.UnitFile
	total := lang.NewCounters()
	rows, pending := map[uint16]int64{}, map[uint16]int64{}
	// Declarations of every member first (owned or not): bodies read the whole crate's signatures (env).
	e := newEnv()
	e.crate, e.recursionLimit = u.id, ux.env.limit
	decls := make([]declOut, len(u.members))
	for k, m := range u.members {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		content, err := src.Read(p.files[m.file].Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		decls[k].content = content
		fe := ux.files[m.file]
		if fe == nil {
			return nil, fmt.Errorf("%s: member %s was not walked", u.name, p.files[m.file].Path)
		}
		decls[k].fe = fe
		decls[k].out, decls[k].tasks, decls[k].err = p.fileFragment(ctx, u, m, content, t, vis, e, fe)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	e.index()
	end()
	end = phase("bodies")
	var settled []*model.FileFragment
	var settledPaths []string
	for k, m := range u.members {
		h := p.headers[m.file]
		if !m.owned {
			continue
		}
		file, content := p.files[m.file], decls[k].content
		d := decls[k]
		lang.AddCounts(rows, h.Rows)
		lang.AddCounts(pending, h.Pending)
		fw, err := newUnitFile(file, len(files), content)
		if err != nil {
			return nil, err
		}
		files = append(files, fw)
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: file.Path + " [" + u.name + "]"}
		res, err := ru.Sub(id, p.fileKey(i, m, digest), func() ([]byte, error) { return d.out, d.err })
		if err != nil {
			return nil, err
		}
		if res.State == run.StateFailed {
			total.Calls[lang.TranslateFailures]++
			fw.Failed = append(fw.Failed, res)
			continue
		}
		fw.Subs = append(fw.Subs, res)
		frag, err := fragmentOf(res.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", file.Path, err)
		}
		settled, settledPaths = append(settled, frag), append(settledPaths, file.Path)
		if p.explain != nil && p.explain.file == file.Path {
			if err := p.explain.capture(res.Output); err != nil {
				return nil, err
			}
		}
		for _, tk := range d.tasks {
			fw.Names[tk.row], fw.LineOf[tk.row] = tk.name, tk.line
		}
		if err := p.settleBodies(ctx, ru, i, m, digest, u, file.Path, content, t, e, us, d.tasks, d.fe, fw, total); err != nil {
			return nil, err
		}
		if len(h.Unread) > 0 {
			rb.count(countUnread, int64(len(h.Unread)))
		}
	}
	// Two declarations of the unit with one stable key are a defect of the key construction (fragment.go checks one
	// file; two files of one module mounted under different conditions, or cfg variants across files, meet only
	// here): the unit is refused, never merged by link (translate.CheckDeclKeys).
	if err := translate.CheckDeclKeys(settled, settledPaths); err != nil {
		return nil, run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: %v", u.name, err)
	}
	end()
	defer phase("fragment")()
	unitKey := run.KeyOf(append(p.prefix(i), []byte("unit fragment"))...)
	unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: u.name}, unitKey,
		func() ([]byte, error) { return p.unitFragment(u) })
	if err != nil {
		return nil, err
	}
	if unitRes.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
	}
	rec, err := up.Publish(ru, files, unitRes, total.Coverage())
	if err != nil {
		return nil, err
	}
	for _, no := range sortedRows(rows) {
		rb.count(rowKey(countRow, no), rows[no])
	}
	for _, no := range sortedRows(pending) {
		rb.count(rowKey(countPending, no), pending[no])
	}
	reasons := map[string]int64{}
	for _, f := range u.fails {
		reasons[f.reason]++
	}
	for _, r := range sortedNames(reasons) {
		rb.count(countModFail+r, reasons[r])
	}
	if len(us.assumed) > 0 {
		rb.count(countStubVersion, int64(len(us.assumed)))
	}
	b := store.NewBuilder(store.KindTypes, p.lang.stamps())
	if err := b.Add(secResolve, 0, 0, rb.r); err != nil {
		return nil, err
	}
	if err := b.Add(store.SecPublish, 0, 0, rec); err != nil {
		return nil, err
	}
	if surf != nil {
		if err := surf.encode(b); err != nil {
			return nil, err
		}
		if err := encodeEnv(b, u.id, u.pkg.version, e); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

// importRows are the package the unit is of (every package has a module row: Modules) and the repository units holding what the unit's code names from outside its own files (the
// publication record's Imports): the units it compiles after, and the owners of the members it does not own.
func (p *plan) importRows(up *lang.UnitParts, u *unit) {
	set := map[int]bool{}
	for _, d := range u.deps {
		set[d] = true
	}
	for _, m := range u.members {
		if o, ok := p.owner[m.file]; ok && !m.owned {
			set[o] = true
		}
	}
	type ident [4]string
	var ids []ident
	for j := range set {
		v := p.units[j]
		ids = append(ids, ident{v.id, config, v.variant(), v.pkg.m.dir})
	}
	sort.Slice(ids, func(a, b int) bool {
		for k := range ids[a] {
			if ids[a][k] != ids[b][k] {
				return ids[a][k] < ids[b][k]
			}
		}
		return false
	})
	rec, in := up.Record()
	rec.Head.Module = in.Intern(u.pkg.m.path)
	for _, id := range ids {
		if id[0] == u.id && id[2] == u.variant() {
			continue
		}
		im := &rec.Imports
		im.ImportPath, im.Config = append(im.ImportPath, in.Intern(id[0])), append(im.Config, in.Intern(id[1]))
		im.Variant, im.Dir = append(im.Variant, in.Intern(id[2])), append(im.Dir, in.Intern(id[3]))
	}
}

// declOut is one member file's declaration fragment (or the error building it), and its callables with bodies.
type declOut struct {
	content []byte
	out     []byte
	tasks   []bodyTask
	err     error
	fe      *fileExp
}

// unitFragment is the unit's own fragment: its identity (Rust has no unit initialisation to order).
func (p *plan) unitFragment(u *unit) ([]byte, error) {
	frag, err := translate.NewUnit(ID, u.id, u.target.name).Finish()
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecUnit, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// newUnitFile is owned file ord of a unit, with its size and line counts, for its publication record.
func newUnitFile(file lang.File, ord int, content []byte) (*lang.UnitFile, error) {
	o, err := lang.Offset32(ord)
	if err != nil {
		return nil, err
	}
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	lines, err := lang.Offset32(len(lang.LineStarts(content)))
	if err != nil {
		return nil, err
	}
	return &lang.UnitFile{File: file, Ord: o, Size: size, Lines: lines, NonBlank: lang.NonBlankLines(content),
		Names: map[uint32]string{}, LineOf: map[uint32]uint32{}}, nil
}

// addWorkspace adds the envs of the unit's workspace dependencies (the surfaces carrying one): their bodies' callees,
// impls, traits and Drop impls are read as std's and the stubs' are.
func (us *unitShapes) addWorkspace(surfaces map[string]*surface) error {
	for _, id := range sortedNames(surfaces) {
		s := surfaces[id]
		if s.envDoc == nil {
			continue
		}
		e, err := s.workspaceEnv()
		if err != nil {
			return err
		}
		us.envs[id] = e
	}
	return nil
}

// withShapes adds to surfaces the shapes unit u reads (std's crates, its dependencies' stubs; a workspace crate of the
// same name keeps its own surface) and returns them.
func (p *plan) withShapes(u *unit, surfaces map[string]*surface) (*unitShapes, error) {
	us, err := p.unitShapes(u)
	if err != nil {
		return nil, err
	}
	for id, s := range us.surfaces {
		if _, own := surfaces[id]; !own && id != u.id {
			surfaces[id] = s
		}
	}
	return us, nil
}
