package link

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// unitID is a unit's identity in a link unit table.
type unitID struct {
	path, config, variant, dir string
	kind                       model.LinkUnitKind
}

// repoBuilder assembles the RepoRecord.
type repoBuilder struct {
	r     *store.RepoRecord
	in    *model.Interner
	units map[unitID]uint32
	paths map[string][]uint32 // import path → repository unit rows
}

func (b *repoBuilder) unit(id unitID) uint32 {
	if r, ok := b.units[id]; ok {
		return r
	}
	u := &b.r.Units
	row := uint32(len(u.Path))
	u.Path, u.Config, u.Variant = append(u.Path, b.in.Intern(id.path)), append(u.Config, b.in.Intern(id.config)), append(u.Variant, b.in.Intern(id.variant))
	u.Dir, u.Kind = append(u.Dir, b.in.Intern(id.dir)), append(u.Kind, id.kind)
	b.units[id] = row
	return row
}

// exportRow is one export with its strings, for sorting.
type exportRow struct {
	path, recv, name string
	ord, unit        uint32
	key              model.KeyHash
	kind             model.DeclKind
	sub              uint8
	params, results  uint32
	flags            uint32
	exportNames      []string // the names its module exports it under (a callable's, model.ScanExportNames), sorted
}

func exportLess(a, b *exportRow) bool {
	if a.path != b.path {
		return a.path < b.path
	}
	if a.recv != b.recv {
		return a.recv < b.recv
	}
	if a.name != b.name {
		return a.name < b.name
	}
	if a.ord != b.ord {
		return a.ord < b.ord
	}
	return a.unit < b.unit
}

// namedType is one named type of the surfaces.
type namedType struct {
	pkg, name string
	decl      model.KeyHash
	flags     model.SurfaceFlags
	value     map[string]method // by method key
	pointer   map[string]method
	protocols []protocol // in its scan's order
	base      [2]string  // a class's extends base (import path, owner-qualified name), or none
}

// protocol is one protocol row of a named type (model.ScanProtocols).
type protocol struct {
	op     model.OpKind
	sub    uint8
	member string
	to     model.KeyHash
	decl   sym
}

type method struct {
	qual  string // the match key ("p.m" for an unexported method)
	sig   model.KeyHash
	shape model.MethodShape
	decl  sym
	tree  string // its signature tree (model.ScanMethodSets.Tree); "" when none
}

// newRecord builds a link unit's record over the units it touches (in canonical unit order) and their scans: the
// export table and the named types of their method sets. byFile says per unit whether its language names
// declarations by file (modules): such a unit's member files are module paths of its own (RepoRecord.Modules) and
// each export row is under its declaring file's path. A unit whose scan failed (nil) has no exports: each of its
// module paths gets a LinkUnitFailed row, which references into it resolve to. Two units of different directories
// exporting one key refuse the record (SharedKeyError): their declarations would be one.
func newRecord(units []store.Unit, scans []*model.LinkScan, byFile []bool) (*store.RepoRecord, error) {
	if len(byFile) != len(units) {
		return nil, fmt.Errorf("link record: %d units but %d module statements", len(units), len(byFile))
	}
	b := &repoBuilder{r: &store.RepoRecord{}, units: map[unitID]uint32{}, paths: map[string][]uint32{}}
	b.in = model.NewInterner(&b.r.Strings)
	for i := range units {
		p, c, v, d := units[i].Identity()
		row := b.unit(unitID{path: p, config: c, variant: v, dir: d, kind: model.LinkUnitRepo})
		b.paths[p] = append(b.paths[p], row)
		for _, m := range modulePaths(&units[i], byFile[i])[1:] {
			b.r.Modules.Path, b.r.Modules.Unit = append(b.r.Modules.Path, b.in.Intern(m)), append(b.r.Modules.Unit, row)
		}
	}
	for i := range units {
		if scans[i] == nil {
			for _, p := range modulePaths(&units[i], byFile[i]) {
				b.unit(unitID{path: p, kind: model.LinkUnitFailed})
			}
		}
	}
	var rows []exportRow
	keyDir := map[model.KeyHash]string{}
	for ui, sc := range scans {
		if sc == nil {
			continue
		}
		str := func(x model.StrIx) string { return sc.Strings.At(x) }
		head := str(sc.Head.Path)
		_, _, _, dir := units[ui].Identity()
		files, err := declPaths(&units[ui], byFile[ui])
		if err != nil {
			return nil, err
		}
		named := map[model.KeyHash][]string{} // a callable's export names, by its key
		xn := &sc.ExportNames
		for r, c := range xn.Callable {
			if int(c) >= len(sc.Callables.Key) {
				return nil, fmt.Errorf("%w: %s: export name %q names callable row %d of %d", store.ErrCorrupt, units[ui].Name,
					str(xn.Name[r]), c, len(sc.Callables.Key))
			}
			k := sc.Callables.Key[c]
			named[k] = append(named[k], str(xn.Name[r]))
		}
		e := &sc.Exports
		for i := range e.Key {
			if d, ok := keyDir[e.Key[i]]; ok && d != dir {
				return nil, &SharedKeyError{Unit: units[ui].Name, Name: str(e.Name[i]), Dirs: [2]string{d, dir}}
			}
			keyDir[e.Key[i]] = dir
			path := head
			if files != nil {
				f, ok := files[e.Key[i]]
				if !ok {
					return nil, fmt.Errorf("%w: %s: export %s is no declaration of its record", store.ErrCorrupt, units[ui].Name, str(e.Name[i]))
				}
				path = f
			}
			rows = append(rows, exportRow{path: path, recv: str(e.Recv[i]), name: str(e.Name[i]), ord: e.Ord[i], unit: uint32(ui),
				key: e.Key[i], kind: e.Kind[i], sub: e.Sub[i], params: e.Params[i], results: e.Results[i], flags: e.Flags[i]})
			if ns := named[e.Key[i]]; len(ns) > 0 && e.Kind[i] == model.DeclCallable {
				sort.Strings(ns)
				rows[len(rows)-1].exportNames = ns
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool { return exportLess(&rows[i], &rows[j]) })
	ex := &b.r.Exports
	for r, x := range rows {
		for _, n := range x.exportNames {
			xn := &b.r.ExportNames
			xn.Export, xn.Name = append(xn.Export, uint32(r)), append(xn.Name, b.in.Intern(n))
		}
		ex.Path, ex.Recv, ex.Name = append(ex.Path, b.in.Intern(x.path)), append(ex.Recv, b.in.Intern(x.recv)), append(ex.Name, b.in.Intern(x.name))
		ex.Ord, ex.Unit, ex.Key = append(ex.Ord, x.ord), append(ex.Unit, x.unit), append(ex.Key, x.key)
		ex.Kind, ex.Sub, ex.Params = append(ex.Kind, x.kind), append(ex.Sub, x.sub), append(ex.Params, x.params)
		ex.Results, ex.Flags = append(ex.Results, x.results), append(ex.Flags, x.flags)
	}
	b.types(b.namedTypes(scans), &lookup{r: b.r})
	return b.r, nil
}

// SharedKeyError is two units of different directories exporting one stable key: two declarations with one
// identity, which every row naming the key would join. A package's identity holds its directory wherever two
// directories declare its import path (model.PackageID), so this is a defect of the units' keys; the link unit
// fails rather than link the two as one.
type SharedKeyError struct {
	Unit string    // the unit whose export met an earlier one
	Name string    // the declaration's name
	Dirs [2]string // the two directories
}

func (e *SharedKeyError) Error() string {
	return fmt.Sprintf("%s: declaration %s has the stable key of a declaration of another directory (%s, %s)", e.Unit, e.Name, e.Dirs[0], e.Dirs[1])
}

// namedTypes collects the named types of every unit's method-set rows (from its scan), deduplicated by (package,
// name): the first in unit order. A unit whose scan failed lists none.
func (b *repoBuilder) namedTypes(scans []*model.LinkScan) []*namedType {
	byName := map[[2]string]*namedType{}
	var out []*namedType
	for _, sc := range scans {
		if sc == nil {
			continue
		}
		str := func(x model.StrIx) string { return sc.Strings.At(x) }
		ms := &sc.Methods
		prots := map[uint32][]protocol{} // method-set row → its protocol rows
		sp := &sc.Protocols
		for j, r := range sp.Type {
			prots[r] = append(prots[r], protocol{op: sp.Op[j], sub: sp.Sub[j], member: str(sp.Member[j]), to: sp.To[j],
				decl: sym{kind: model.SymMethod, pkg: str(sp.DeclPkg[j]), recv: str(sp.DeclRecv[j]), name: str(sp.DeclName[j]), ord: sp.DeclOrd[j]}})
		}
		for r := range ms.Pkg {
			k := [2]string{str(ms.Pkg[r]), str(ms.Name[r])}
			if _, dup := byName[k]; dup {
				continue
			}
			nt := &namedType{pkg: k[0], name: k[1], decl: ms.Decl[r], flags: ms.Flags[r], value: map[string]method{}, pointer: map[string]method{},
				protocols: prots[uint32(r)]}
			if r < len(ms.BasePkg) && ms.BasePkg[r] != model.NoStr {
				nt.base = [2]string{str(ms.BasePkg[r]), str(ms.BaseName[r])}
			}
			read := func(first, count uint32, into map[string]method) {
				for j := first; j < first+count; j++ {
					me := method{qual: str(ms.Match[j]), sig: ms.Sig[j], shape: ms.Shape[j], tree: optAt(&sc.Strings, ms.Tree[j]),
						decl: sym{pkg: str(ms.DeclPkg[j]), recv: str(ms.DeclRecv[j]), name: str(ms.DeclName[j])}}
					into[methodKey(me.qual, me.sig)] = me
				}
			}
			read(ms.ValueFirst[r], ms.ValueCount[r], nt.value)
			read(ms.PtrFirst[r], ms.PtrCount[r], nt.pointer)
			byName[k] = nt
			out = append(out, nt)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].pkg < out[j].pkg || out[i].pkg == out[j].pkg && out[i].name < out[j].name
	})
	return out
}

// types computes the method tables of the named types and the closed/open rule of interfaces: an interface's set is closed only when its own method set makes implementation from outside impossible.
// Its implementers are the nodes units'.
func (b *repoBuilder) types(types []*namedType, lk *lookup) {
	r := b.r
	for _, t := range types {
		tt := &r.Types
		tt.Pkg, tt.Name, tt.Flags = append(tt.Pkg, b.in.Intern(t.pkg)), append(tt.Name, b.in.Intern(t.name)), append(tt.Flags, t.flags)
		tt.Decl = append(tt.Decl, t.decl)
		bp, bn := model.NoStr, model.NoStr
		if t.base != ([2]string{}) {
			bp, bn = b.in.Intern(t.base[0]), b.in.Intern(t.base[1])
		}
		tt.BasePkg, tt.BaseName = append(tt.BasePkg, bp), append(tt.BaseName, bn)
		methFirst := uint32(len(r.Methods.Name))
		closed, reason := uint8(0), model.ReasonInvalid
		add := func(m method, ptr uint8) {
			unit, key := lk.resolveMethod(b, m.decl)
			rm := &r.Methods
			rm.Name, rm.Sig, rm.Ptr = append(rm.Name, b.in.Intern(m.qual)), append(rm.Sig, m.sig), append(rm.Ptr, ptr)
			rm.Shape, rm.Tree = append(rm.Shape, m.shape), append(rm.Tree, optStr(b.in, m.tree))
			rm.Unit, rm.Key = append(rm.Unit, unit), append(rm.Key, key)
			rm.Recv, rm.Method = append(rm.Recv, b.in.Intern(m.decl.recv)), append(rm.Method, b.in.Intern(m.decl.name))
		}
		if t.flags&model.SurfaceInterface != 0 {
			keys := make([]string, 0, len(t.value))
			for mk := range t.value {
				keys = append(keys, mk)
			}
			sort.Strings(keys)
			// Closed only when a call through it runs only indexed code (callsSealed): an unexported method of a
			// repository package. An internal or main package does not close it: any
			// value of a library type with the methods (a *net.OpError for interface{ Timeout bool }) may be
			// the dynamic value, and the repository need not mention that type.
			reason = model.ReasonOutsideCode
			if callsSealed(t.flags) {
				closed, reason = 1, model.ReasonInvalid
			}
			for _, mk := range keys {
				add(t.value[mk], 0)
			}
		} else {
			keys := make([]string, 0, len(t.pointer)+len(t.value))
			for mk := range t.value {
				keys = append(keys, mk)
			}
			for mk := range t.pointer {
				if _, ok := t.value[mk]; !ok {
					keys = append(keys, mk)
				}
			}
			sort.Slice(keys, func(i, j int) bool {
				a, c := methodOf(t, keys[i]), methodOf(t, keys[j])
				return a.qual < c.qual || a.qual == c.qual && keys[i] < keys[j]
			})
			for _, mk := range keys {
				if m, ok := t.value[mk]; ok {
					add(m, 0)
				} else {
					add(t.pointer[mk], 1)
				}
			}
		}
		tt.Closed, tt.Reason = append(tt.Closed, closed), append(tt.Reason, reason)
		tt.MethFirst, tt.MethCount = append(tt.MethFirst, methFirst), append(tt.MethCount, uint32(len(r.Methods.Name))-methFirst)
		rp := &r.Protocols
		tt.ProtFirst, tt.ProtCount = append(tt.ProtFirst, uint32(len(rp.Op))), append(tt.ProtCount, uint32(len(t.protocols)))
		for _, p := range t.protocols {
			rp.Op, rp.Sub, rp.Member, rp.To = append(rp.Op, p.op), append(rp.Sub, p.sub), append(rp.Member, b.in.Intern(p.member)), append(rp.To, p.to)
			rp.Pkg, rp.Recv, rp.Name = append(rp.Pkg, b.in.Intern(p.decl.pkg)), append(rp.Recv, b.in.Intern(p.decl.recv)), append(rp.Name, b.in.Intern(p.decl.name))
			rp.Ord = append(rp.Ord, p.decl.ord)
		}
	}
}

func methodOf(t *namedType, mk string) method {
	if m, ok := t.value[mk]; ok {
		return m
	}
	return t.pointer[mk]
}
