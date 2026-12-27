package solidity

import (
	"context"
	"fmt"
	"sort"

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

// config is the build configuration every unit is translated under: the project's own (its remappings and
// libraries are inputs of each file's import outcomes, in the keys).
const config = "project"

// prefix is what every key of unit i holds: the language's own version and limits, and the unit's identity.
func (p *plan) prefix(i int) [][]byte {
	v, cv := p.lang.Version(), capacity.KeyOf(translateLimits...)
	return [][]byte{v[:], cv, []byte(p.stubs.Header.Digest), []byte(p.units[i].name)}
}

// fileKey is the key of a member file's fragment: its path, content and class, and what it reads from outside
// itself (importText, abiText, the test roles and entries other files' contracts give its functions: testText,
// entryText, and the functions its contracts have from bases whose source is not held: unseenText).
func (p *plan) fileKey(i, f int) run.Key {
	file := p.files[f]
	parts := append(p.prefix(i), []byte("decl"), []byte(file.Path), file.Content[:], []byte(file.Class.String()),
		[]byte(p.importText(f)), []byte(p.abiText(f)), []byte(p.testText(f)), []byte(p.entryText(f)),
		[]byte(p.unseenText(f)))
	return run.KeyOf(parts...)
}

// fileKeyBytes is a member file's fragment key, the fragment keys of its unit's other members (an import cycle's
// files read each other's declarations) and the key of every unit its unit follows (key: each covers the units it
// follows in turn, so a body's key holds the declarations of the files its file imports and of what they import, at
// any depth: signatures, state variables and types of bases).
func (p *plan) fileKeyBytes(i, f int) []byte {
	k := p.fileKey(i, f)
	out := append([]byte(nil), k[:]...)
	for _, m := range p.units[i].files {
		if m != f {
			mk := p.fileKey(i, m)
			out = append(out, mk[:]...)
		}
	}
	for _, d := range p.units[i].deps {
		dk := p.key(d)
		out = append(out, dk[:]...)
	}
	return out
}

// key is unit i's key (unitKeys, computed once by the plan).
func (p *plan) key(i int) run.Key { return p.unitKeys[i] }

// computeKeys computes every unit's key (unitKey) once, each after the units it follows, before any unit runs.
func (p *plan) computeKeys() {
	p.unitKeys = make([]run.Key, len(p.units))
	done := make([]bool, len(p.units))
	var visit func(i int)
	visit = func(i int) { // the unit graph is acyclic: an import cycle is one unit
		if done[i] {
			return
		}
		for _, d := range p.units[i].deps {
			visit(d)
		}
		p.unitKeys[i], done[i] = p.unitKey(i), true
	}
	for i := range p.units {
		visit(i)
	}
}

// unitKey is unit i's key: its members' fragment keys, every import outcome of its members (the record lists them),
// its project and that project's configuration files, and the key of each unit it follows. A unit's facts rest on
// the declarations of the units it follows at any depth (a contract's inherited layout, the base members its members
// override, the signatures its calls resolve to): an edit of a base in another file changes the derived unit's key,
// and its stored output is never reused with the base's old declarations.
func (p *plan) unitKey(i int) run.Key {
	u := p.units[i]
	pr := p.projectOf(u.files[0])
	parts := append(p.prefix(i), []byte("unit"), []byte(u.err), []byte(pr.label()+" "+projKindNames[pr.kind]))
	for _, c := range pr.configs {
		parts = append(parts, []byte(p.files[c].Path), p.raw[c])
	}
	for _, f := range u.files {
		k := p.fileKey(i, f)
		parts = append(parts, k[:])
		for k, o := range p.outcomes[f] {
			target := ""
			if o.file >= 0 {
				target = p.files[o.file].Path
			}
			parts = append(parts, []byte(p.headers[f].Imports[k].Spec+" "+target+" "+methodNames[o.via]+" "+o.reason.String()+" "+o.detail))
		}
	}
	for _, d := range u.deps {
		dk := p.unitKeys[d]
		parts = append(parts, []byte(p.units[d].name), dk[:])
	}
	parts = append(parts, []byte(p.outsideText(u.files)))
	return run.KeyOf(parts...)
}

// work builds unit i's output: a declaration fragment of each member file (translate sub-units), and per member
// file a build unit of its own, named by the file's identity (plan.pkg), with its unit fragment and the publication
// record packing it into parts; and the resolve record with the rows the members translated and left pending. An
// import cycle is resolved and translated as a whole (its files read each other's declarations), but each member
// publishes its own build unit, as every symbol names a declaration by its file's identity: a later member's
// declarations are never named under the cycle's first member.
func (p *plan) work(ctx context.Context, ru run.Unit, i int, src lang.Source) ([]byte, error) {
	u := p.units[i]
	if u.err != "" {
		return nil, run.Fail(run.ClassDeterministic, u.why, "%s: %s", u.name, u.err)
	}
	rb := p.record(i)
	var files []*lang.UnitFile
	totals := make([]lang.Counters, len(u.files))
	surfaces := make([]*model.TypeSurface, len(u.files))
	rows, pending := map[uint16]int64{}, map[uint16]int64{}
	bodyRows, bodyPending := map[uint16]int64{}, map[uint16]int64{}
	calls := make([]*libraryCallsRecord, len(u.files))
	unread := int64(0)
	phase := ru.Profile().Phase // its phases
	end := phase("translate")
	for k, f := range u.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		totals[k] = lang.NewCounters()
		total := &totals[k]
		h, file := p.headers[f], p.files[f]
		content, err := src.Read(file.Path)
		if err != nil {
			return nil, &run.ToolError{Err: err}
		}
		lang.AddCounts(rows, h.Rows)
		lang.AddCounts(pending, h.Pending)
		unread += int64(len(h.Unread))
		fw, err := newUnitFile(file, 0, content)
		if err != nil {
			return nil, err
		}
		fw.Dialect = dialectOf(h.Arith)
		files = append(files, fw)
		// The declarations are written first, outside the sub-unit: their callables with bodies (tasks) name the
		// body sub-unit's work, whichever of the two the run reuses.
		var frag []byte
		var tasks []bodyTask
		var fragErr error
		if h.ABI != nil {
			frag, fragErr = p.abiFragment(f, content)
		} else {
			frag, tasks, fragErr = p.fileFragment(ctx, f, content)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if fragErr == nil && h.ABI == nil {
			if surfaces[k], err = p.fragmentSurface(f, frag); err != nil {
				return nil, fmt.Errorf("%s: type surface: %w", file.Path, err)
			}
		}
		id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: file.Path}
		// the declarations read the files the file imports (a contract's inherited layout and overrides): the
		// fragment's key holds their units' keys, as its bodies' does
		dk := run.KeyOf(append(p.prefix(i), []byte("decl"), p.fileKeyBytes(i, f))...)
		res, err := ru.Sub(id, dk, func() ([]byte, error) { return frag, fragErr })
		if err != nil {
			return nil, err
		}
		if res.State == run.StateFailed {
			total.Calls[lang.TranslateFailures]++
			fw.Failed = append(fw.Failed, res)
			continue
		}
		fw.Subs = append(fw.Subs, res)
		if p.explain != nil && p.explain.file == file.Path {
			if err := p.explain.capture(res.Output); err != nil {
				return nil, err
			}
		}
		if len(tasks) == 0 {
			continue
		}
		for _, tk := range tasks {
			fw.Names[tk.row], fw.LineOf[tk.row] = tk.name, tk.line
		}
		bid := run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: file.Path + " bodies"}
		bk := run.KeyOf(append(p.prefix(i), []byte("bodies"), p.fileKeyBytes(i, f))...)
		bres, err := ru.Sub(bid, bk, func() ([]byte, error) { return p.fileBodies(ctx, ru, f, content, tasks) })
		if err != nil {
			return nil, err
		}
		if bres.State == run.StateFailed {
			total.Calls[lang.TranslateFailures]++
			fw.Failed = append(fw.Failed, bres)
			continue
		}
		if calls[k], err = libraryCallsOut(bres.Output); err != nil {
			return nil, err
		}
		st, err := bodyRowsOf(bres.Output)
		if err != nil {
			return nil, err
		}
		if p.explain != nil && p.explain.file == file.Path {
			if err := p.explain.captureBodies(bres.Output, tasks); err != nil {
				return nil, err
			}
		}
		total.Add(&st.Counters)
		total.Calls[lang.TranslateFailures] += st.Truncated // a callable stored Absent at the fuse failed its translation
		lang.AddCounts(bodyRows, st.Rows)
		lang.AddCounts(bodyPending, st.Pending)
		fw.Subs = append(fw.Subs, bres)
	}
	end()
	defer phase("publish")()
	recs := make([]*store.UnitRecord, len(u.files))
	for k, f := range u.files {
		name := p.pkg(f)
		up := lang.NewUnitParts(lang.UnitHead{ID: name, Label: name, Config: config, Name: "", Dir: p.projectOf(f).root, Lang: ID},
			p.lang.stamps(), partCeiling)
		p.importRows(up, i, f)
		ur, in := up.Record()
		p.externalRows(ur, in, []int{f})
		unitKey := run.KeyOf(append(p.prefix(i), []byte("unit fragment"), []byte(name))...)
		unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: name}, unitKey,
			func() ([]byte, error) { return p.unitFragment(name) })
		if err != nil {
			return nil, err
		}
		if unitRes.State == run.StateFailed {
			totals[k].Calls[lang.TranslateFailures]++
		}
		if recs[k], err = up.Publish(ru, files[k:k+1], unitRes, totals[k].Coverage()); err != nil {
			return nil, err
		}
	}
	for _, no := range sortedRows(rows) {
		rb.count(rowKey(countRow, no), rows[no])
	}
	for _, no := range sortedRows(pending) {
		rb.count(rowKey(countPending, no), pending[no])
	}
	for _, no := range sortedRows(bodyRows) {
		rb.count(rowKey(countBodyRow, no), bodyRows[no])
	}
	for _, no := range sortedRows(bodyPending) {
		rb.count(rowKey(countBodyPending, no), bodyPending[no])
	}
	if unread > 0 {
		rb.count(countUnread, unread)
	}
	b := store.NewBuilder(store.KindTypes, p.lang.stamps())
	if err := b.Add(secResolve, 0, 0, rb.r); err != nil {
		return nil, err
	}
	for k, rec := range recs {
		if err := b.Add(store.SecPublish, 0, uint32(k), rec); err != nil {
			return nil, err
		}
		if calls[k] != nil {
			if err := b.Add(secLibraryCalls, 0, uint32(k), calls[k]); err != nil {
				return nil, err
			}
		}
		if surfaces[k] != nil { // each published unit's type surface, keyed as its publication record
			if err := b.Add(store.SecLink, 0, uint32(k), surfaces[k]); err != nil {
				return nil, err
			}
		}
	}
	return b.Bytes()
}

// fragmentSurface is the type surface (typeSurface) of file f's fragment blob frag; nil when it declares no contract.
func (p *plan) fragmentSurface(f int, frag []byte) (*model.TypeSurface, error) {
	b, err := store.Parse(frag)
	if err != nil {
		return nil, err
	}
	i, ok := b.Find(store.SecFile, 0, 0)
	if !ok {
		return nil, fmt.Errorf("its fragment holds no file section")
	}
	var fr model.FileFragment
	if err := b.View(i, store.SecFile, &fr); err != nil {
		return nil, err
	}
	return p.typeSurface(f, &fr)
}

// importRows are the repository build units holding what member file f of unit i names from outside itself (the
// publication record's Imports): the other members of its import cycle, and every member of the units its unit
// imports (each member file is a build unit of its own), sorted by identity.
func (p *plan) importRows(up *lang.UnitParts, i, f int) {
	type row struct{ path, dir string }
	var out []row
	add := func(d int) {
		for _, m := range p.units[d].files {
			if m != f {
				out = append(out, row{p.pkg(m), p.projectOf(m).root})
			}
		}
	}
	add(i)
	for _, d := range p.units[i].deps {
		if d != i {
			add(d)
		}
	}
	sort.Slice(out, func(a, b int) bool {
		return out[a].path < out[b].path || out[a].path == out[b].path && out[a].dir < out[b].dir
	})
	rec, in := up.Record()
	im := &rec.Imports
	for k, r := range out {
		if k > 0 && r == out[k-1] {
			continue
		}
		im.ImportPath, im.Config = append(im.ImportPath, in.Intern(r.path)), append(im.Config, in.Intern(config))
		im.Variant, im.Dir = append(im.Variant, in.Intern("")), append(im.Dir, in.Intern(r.dir))
	}
}

// unitFragment is a build unit's own fragment: its identity (Solidity has no unit initialisation to order).
func (p *plan) unitFragment(name string) ([]byte, error) {
	frag, err := translate.NewUnit(ID, name, "").Finish()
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
