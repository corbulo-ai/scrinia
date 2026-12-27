package link

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// edgeTarget is what a unit edge row reaches: a repository unit, or a dispatch or fallback node (node is its key;
// zero for a unit).
type edgeTarget struct {
	class model.CodeClass
	id    unitID
	node  model.KeyHash
	typ   string // an interface method's node: the interface type's name
}

// importedUnit is the repository unit of package path the unit's build holds: the one unit of the path its view
// names (a record stating its imports), or, for a record stating none (TypeScript and Python), the one repository
// unit of the path in the unit's own configuration that the record of its touched units holds. False when no unit,
// or more than one, answers: a library package, or a path built twice in the view. The view and the record's units
// are each read once per unit, into indexes by path.
func (l *linker) importedUnit(path string) (unitID, bool) {
	if path == "" {
		return unitID{}, false
	}
	if l.viewUnits == nil {
		l.viewUnits = map[string][]unitID{}
		l.lookupRows("imported units", len(l.view))
		for _, u := range l.view {
			l.viewUnits[u.path] = append(l.viewUnits[u.path], u)
		}
	}
	if v := l.viewUnits[path]; len(v) > 0 || len(l.rec.Imports.ImportPath) > 0 {
		return firstOnly(v)
	}
	if l.configUnits == nil {
		l.configUnits = map[string][]unitID{}
		config := l.lk.unitID(l.self).config
		t := &l.lk.r.Units
		l.lookupRows("imported units", len(t.Kind))
		for u := range t.Kind {
			if t.Kind[u] == model.LinkUnitRepo && l.lk.str(t.Config[u]) == config {
				p := l.lk.str(t.Path[u])
				l.configUnits[p] = append(l.configUnits[p], l.lk.unitID(uint32(u)))
			}
		}
	}
	return firstOnly(l.configUnits[path])
}

func firstOnly(v []unitID) (unitID, bool) {
	if len(v) != 1 {
		return unitID{}, false
	}
	return v[0], true
}

// edgeSite is one call op: its callable's unit-wide index and the op.
type edgeSite struct{ callable, op uint32 }

// edgeRow gathers one unit edge row.
type edgeRow struct {
	sites    map[edgeSite]bool // the call ops reaching the target; true when by one exact declaration
	imported bool
}

// unitEdges builds the unit's edge rows from its own call rows and import declarations, by (class of the calling
// or importing file, target), and writes the targets into the portion's unit table ut (after its own unit, in
// canonical order). A static call row to a repository unit is an exact site when it names one declaration exactly,
// and a dispatch site otherwise (several declarations under different conditions, or a unit whose link failed). A
// call through an interface or a function value reaches its node: the row's target is the node, whose candidates
// are stored once with the node, never copied here; the node row's target is the repository unit of the
// interface's package the build holds (importedUnit), as an exact row to that unit names it, and stays the node's
// package where none does (an interface of a library) or that unit is the unit itself (no row names its own unit). A creation row is no call. Calls and imports of packages
// outside the repository place no row; neither does a call inside the unit. A row is imported when a file of its
// class imports the target's package (an import declaration of the file), whatever reaches it.
func (l *linker) unitEdges(classes []model.CodeClass, ut *unitTable) (*model.UnitEdges, *model.EdgeSites, error) {
	rows := map[edgeTarget]*edgeRow{}
	row := func(t edgeTarget) *edgeRow {
		if rows[t] == nil {
			rows[t] = &edgeRow{sites: map[edgeSite]bool{}}
		}
		return rows[t]
	}
	own := l.lk.unitID(l.self)
	nodeType := map[model.KeyHash]string{}
	for i, key := range l.out.Nodes.Key {
		nodeType[key] = optAt(&l.out.Strings, l.out.Nodes.Type[i])
	}
	c := &l.out.Calls
	for i, k := range c.Kind {
		if c.Dst[i].Unit == 0 || c.Aux[i]&model.AuxCreation != 0 || !callKinds[k] {
			continue
		}
		id := unitAt(&l.out.Units, &l.out.Strings, c.Dst[i].Unit)
		t := edgeTarget{id: id}
		exact := false
		switch id.kind {
		case model.LinkUnitRepo, model.LinkUnitFailed:
			exact = k == model.EdgeKStatic && c.Aux[i]&model.AuxAlternative == 0 && c.Prov[i].Compl == model.CompletenessExact
		case model.LinkUnitDispatch, model.LinkUnitFallback:
			t.node = c.Dst[i].Key
			t.typ = nodeType[t.node]
			if id.kind == model.LinkUnitDispatch {
				if u, ok := l.importedUnit(id.path); ok && u != own {
					t.id = u
				}
			}
		case model.LinkUnitInvalid, model.LinkUnitLibrary, model.LinkUnitMissing, model.LinkUnitOpaque:
			continue
		}
		src := c.Src[i]
		f, ok := l.agg.callables[src.Key]
		idx, found := l.callable[src.Key]
		if !ok || !found || int(f.file) >= len(classes) {
			return nil, nil, fmt.Errorf("%w: a call row leaves no callable of the unit's files", store.ErrCorrupt)
		}
		t.class = classes[f.file]
		r, s := row(t), edgeSite{idx, src.Sub}
		r.sites[s] = r.sites[s] || exact
	}
	im := &l.rec.Imports
	importRows := map[string][]int{} // per import path, its rows of im
	l.lookupRows("import rows", len(im.ImportPath))
	for j, p := range im.ImportPath {
		path := l.rec.Strings.At(p)
		importRows[path] = append(importRows[path], j)
	}
	imports := map[model.CodeClass]map[string]bool{} // per file class, the package paths its files import
	for _, fi := range l.agg.imports {
		if int(fi.file) >= len(classes) {
			return nil, nil, fmt.Errorf("%w: an import declaration is in no file of the unit", store.ErrCorrupt)
		}
		cl := classes[fi.file]
		if imports[cl] == nil {
			imports[cl] = map[string]bool{}
		}
		imports[cl][fi.path] = true
		for _, j := range importRows[fi.path] {
			id := unitID{kind: model.LinkUnitRepo, path: fi.path, config: l.rec.Strings.At(im.Config[j]),
				variant: l.rec.Strings.At(im.Variant[j]), dir: l.rec.Strings.At(im.Dir[j])}
			row(edgeTarget{class: cl, id: id})
		}
		// a record that states no import row for the path (TypeScript and Python state none): the repository unit
		// of that path in the unit's own configuration
		if len(importRows[fi.path]) > 0 {
			continue
		}
		if id, ok := l.importedUnit(fi.path); ok && id != own {
			row(edgeTarget{class: cl, id: id})
		}
	}
	for t, r := range rows {
		r.imported = imports[t.class][t.id.path]
	}
	targets := make([]edgeTarget, 0, len(rows))
	ids := map[unitID]bool{}
	for t := range rows {
		targets = append(targets, t)
		ids[t.id] = true
	}
	order := make([]unitID, 0, len(ids))
	for id := range ids {
		order = append(order, id)
	}
	sort.Slice(order, func(i, j int) bool { return idLess(order[i], order[j]) })
	for _, id := range order {
		ut.row(id)
	}
	sort.Slice(targets, func(i, j int) bool {
		a, b := targets[i], targets[j]
		if a.class != b.class {
			return a.class < b.class
		}
		if ra, rb := ut.row(a.id), ut.row(b.id); ra != rb {
			return ra < rb
		}
		return bytes.Compare(a.node[:], b.node[:]) < 0
	})
	e, es := &model.UnitEdges{Off: []uint32{0}}, &model.EdgeSites{}
	for _, t := range targets {
		r := rows[t]
		sites := make([]edgeSite, 0, len(r.sites))
		for s := range r.sites {
			sites = append(sites, s)
		}
		sort.Slice(sites, func(i, j int) bool {
			if sites[i].callable != sites[j].callable {
				return sites[i].callable < sites[j].callable
			}
			return sites[i].op < sites[j].op
		})
		var exact, dispatch uint64
		for _, s := range sites {
			x := uint8(0)
			if r.sites[s] {
				x = 1
				exact++
			} else {
				dispatch++
			}
			es.Callable, es.Op, es.Exact = append(es.Callable, s.callable), append(es.Op, s.op), append(es.Exact, x)
		}
		imported := uint8(0)
		if r.imported {
			imported = 1
		}
		e.Class, e.Target, e.Node = append(e.Class, t.class), append(e.Target, ut.row(t.id)), append(e.Node, t.node)
		e.NodeType = append(e.NodeType, optStr(ut.in, t.typ))
		e.Exact, e.Dispatch, e.Imported = append(e.Exact, exact), append(e.Dispatch, dispatch), append(e.Imported, imported)
		e.Off = append(e.Off, uint32(len(es.Callable)))
	}
	return e, es, nil
}
