package gql

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// units answers the units: a find over unit nodes, narrowed by package (its import path) and language.
func (e *Engine) units(ctx context.Context, a map[string]any) (any, error) {
	w := when{}
	if s := strArg(a, "package"); s != "" {
		w["package"] = []string{s}
	}
	if s := strArg(a, "language"); s != "" {
		w["language"] = []string{s}
	}
	if s := strArg(a, "origin"); s != "" {
		w["codeOrigin"] = []string{s}
	}
	s, err := findStep([]string{"unit"}, w)
	if err != nil {
		return nil, err
	}
	l, err := e.list(ctx, recipe{s}, "Unit", e.unitRow)
	if err != nil {
		return nil, err
	}
	pkg, lang := strArg(a, "package"), strArg(a, "language")
	l.lazy["totals"] = func(context.Context, call) (any, error) {
		if lang != "" {
			return nil, refuse("totals: the stored totals are per package or the whole repository, not per language; ask units(package:) or units")
		}
		return e.totals(pkg), nil
	}
	return l, nil
}

// totals are the stored per-unit tables summed over the units of package pkg ("": every unit): each the aggregate's
// fold, its generation groups as the rows (one construct per table).
func (e *Engine) totals(pkg string) *obj {
	o := newObj("UnitTotals")
	for field, t := range map[string]struct {
		table, kind string
		row         rowFunc
	}{
		"files":        {query.AggFiles, "UnitFile", e.unitFileRow},
		"calls":        {query.AggCalls, "UnitCall", e.unitCallRow},
		"effects":      {query.AggEffects, "UnitEffect", e.totalEffectRow},
		"unclassified": {query.AggUnclassified, "UnitLibrary", e.unitLibraryRow},
		"counts":       {query.AggCounts, "UnitCount", e.unitCountRow},
	} {
		o.lazy[field] = func(ctx context.Context, _ call) (any, error) {
			r := recipe{{Do: doAggregate, Agg: &query.AggregateSpec{Table: t.table, Unit: pkg, Fold: true, Totals: true}}}
			return e.list(ctx, r, t.kind, t.row)
		}
	}
	return o
}

// totalEffectRow is a summed effect row: its members are the units' rows, so its call sites are theirs, the union of
// the engine's members of each unit's row in the same tables read unit by unit.
func (e *Engine) totalEffectRow(n *query.Node, s *section) *obj {
	o := e.unitEffectRow(n, s)
	agg := s.Query.Aggregate
	var keys []string
	for _, m := range members(n, s) {
		keys = append(keys, attr(m, query.GroupAttrKey))
	}
	o.lazy["ops"] = func(ctx context.Context, _ call) (any, error) {
		if agg == nil || len(keys) == 0 {
			return nil, defect("total row %s names no unit row", n.Name)
		}
		// the units' rows are the groups of the same read without its sums
		spec := query.AggregateSpec{Table: agg.Table, Unit: agg.Unit}
		r := recipe{{Do: doAggregate, Agg: &spec}}
		last := 0
		for _, k := range keys {
			r = append(r, step{Do: doMembers, Args: []int{0}, Key: k})
			if last > 0 {
				r = append(r, step{Do: string(query.AskUnion), Args: []int{last, len(r) - 1}})
			}
			last = len(r) - 1
		}
		return e.list(ctx, r, "Op", e.opRow)
	}
	return o
}

// unitCountRow is a unit's fixed counts (summed, in a total).
func (e *Engine) unitCountRow(n *query.Node, _ *section) *obj {
	o := newObj("UnitCount")
	numCols(o, n, map[string]string{"exported": "unitExported", "testCases": "unitTestCases", "testFiles": "unitTestFiles",
		"testFilesWithoutCase": "unitTestFilesWithoutCase"})
	return o
}

// unitRow is one unit: its held counts (memgraph held_agg.go) and, per stored per-unit table, the aggregate read of
// that table narrowed to the unit (one construct each).
func (e *Engine) unitRow(n *query.Node, _ *section) *obj {
	o := newObj("Unit")
	o.vals["name"] = e.short(n.Name)
	o.lazy["package"] = func(context.Context, call) (any, error) {
		if p := attr(n, "package"); p != "" {
			return p, nil
		}
		return nil, defect("unit %s shows no package", n.ID)
	}
	o.vals["language"] = nilIfEmpty(attr(n, "language"))
	moduleLanguageFields(o, n)
	originField(o, n)
	for _, f := range []string{"exported", "testCases", "testFiles", "testFilesWithoutCase"} {
		o.lazy[f] = func(context.Context, call) (any, error) { return numAttr(n, f) }
	}
	h := n.Handle
	for field, t := range map[string]struct {
		table, kind string
		row         rowFunc
	}{
		"files":        {query.AggFiles, "UnitFile", e.unitFileRow},
		"calls":        {query.AggCalls, "UnitCall", e.unitCallRow},
		"edges":        {query.AggEdges, "UnitEdge", e.unitEdgeRow},
		"effects":      {query.AggEffects, "UnitEffect", e.unitEffectRow},
		"unclassified": {query.AggUnclassified, "UnitLibrary", e.unitLibraryRow},
		"keyReads":     {query.AggKeyReads, "KeyRead", e.keyReadRow},
		"tagKeys":      {query.AggTagKeys, "TagKey", e.tagKeyRow},
	} {
		o.lazy[field] = func(ctx context.Context, _ call) (any, error) {
			return e.list(ctx, aggregateRecipe(t.table, h), t.kind, t.row)
		}
	}
	return o
}

// originField serves a unit's or file's origin (the held codeOrigin attribute, the unit table's stored column): a
// node that shows none is a defect of the generation, and fails the field alone.
func originField(o *obj, n *query.Node) {
	o.lazy["origin"] = func(context.Context, call) (any, error) {
		if v := attr(n, "codeOrigin"); v != "" {
			return v, nil
		}
		return nil, defect("%s shows no origin", n.Name)
	}
}

// aggregateRecipe reads stored table of the one unit h names.
func aggregateRecipe(table, h string) recipe {
	return recipe{{Do: doAggregate, Agg: &query.AggregateSpec{Table: table, UnitNode: h}}}
}

// A row of an aggregate is one stored row: a group node whose attributes are the row's columns (memgraph
// aggregate.go), read as stored. Every row of a table has every column: a column the row does not show is a defect
// of the stored row, and fails the field that reads it alone (errors.go, defect).

// col is group node n's column name: a key column's text (nil when empty).
func col(n *query.Node, name string) any { return nilIfEmpty(attr(n, name)) }

// numCols sets the numeric columns of n on o (field → column), each a defect when the row shows none.
func numCols(o *obj, n *query.Node, cols map[string]string) {
	for field, name := range cols {
		o.lazy[field] = func(context.Context, call) (any, error) {
			v, err := numAttr(n, name)
			if err == nil && v == nil {
				return nil, defect("aggregate row %s shows no column %s", n.Name, name)
			}
			return v, err
		}
	}
}

// classCol is the row's file class (CodeClass names, as stored).
func classCol(o *obj, n *query.Node) {
	o.lazy["class"] = func(context.Context, call) (any, error) {
		if c := attr(n, "codeClass"); c != "" {
			return c, nil
		}
		return nil, defect("aggregate row %s shows no class", n.Name)
	}
}

func (e *Engine) unitFileRow(n *query.Node, _ *section) *obj {
	o := newObj("UnitFile")
	o.vals["language"] = col(n, "fileLanguage")
	classCol(o, n)
	numCols(o, n, map[string]string{"files": "files", "lines": "fileLines", "nonBlank": "fileNonBlank"})
	return o
}

// keyAttr sets field of o to the aggregate row's key attribute name: every row of its table is keyed by it, so a
// row without one is a defect of the stored rows, answered as such for that field, never "".
func keyAttr(o *obj, field string, n *query.Node, name string) {
	v := attr(n, name)
	if v != "" {
		o.vals[field] = v
		return
	}
	o.lazy[field] = func(context.Context, call) (any, error) {
		return nil, defect("%s row %s: no %s", o.typ, n.Name, name)
	}
}

func (e *Engine) unitCallRow(n *query.Node, _ *section) *obj {
	o := newObj("UnitCall")
	o.vals["language"] = col(n, "fileLanguage")
	keyAttr(o, "kind", n, "callKind")
	classCol(o, n)
	numCols(o, n, map[string]string{"calls": "calls", "sites": "sites"})
	return o
}

// unitEdgeRow: a unit edge row; its call sites are the members of its group (the engine's members of one group).
func (e *Engine) unitEdgeRow(n *query.Node, s *section) *obj {
	o := newObj("UnitEdge")
	classCol(o, n)
	o.vals["target"] = nilIfEmpty(e.short(attr(n, "target")))
	o.vals["interfaceType"] = col(n, "targetType")
	o.vals["dispatchNode"] = col(n, "targetNode")
	numCols(o, n, map[string]string{"exactSites": "exactSites", "dispatchSites": "dispatchSites"})
	o.lazy["imported"] = func(context.Context, call) (any, error) {
		switch v := attr(n, "imported"); v {
		case "0":
			return false, nil
		case "1":
			return true, nil
		default:
			return nil, defect("unit edge row %s: imported is %q", n.Name, v)
		}
	}
	e.rowOps(o, n, s)
	return o
}

func (e *Engine) unitEffectRow(n *query.Node, s *section) *obj {
	o := newObj("UnitEffect")
	classCol(o, n)
	keyAttr(o, "effect", n, "label")
	o.vals["library"] = col(n, "library")
	numCols(o, n, map[string]string{"sites": "sites", "callables": "callables", "openSites": "openSites"})
	e.rowOps(o, n, s)
	return o
}

func (e *Engine) unitLibraryRow(n *query.Node, _ *section) *obj {
	o := newObj("UnitLibrary")
	classCol(o, n)
	keyAttr(o, "library", n, "library")
	numCols(o, n, map[string]string{"sites": "sites"})
	return o
}

func (e *Engine) keyReadRow(n *query.Node, s *section) *obj {
	o := newObj("KeyRead")
	classCol(o, n)
	keyAttr(o, "state", n, "keyState")
	o.vals["key"] = col(n, "keyText")
	o.vals["library"] = col(n, "library")
	o.lazy["param"] = func(context.Context, call) (any, error) {
		p := attr(n, "keyParam")
		if p == "" {
			return nil, nil
		}
		i, err := strconv.Atoi(strings.TrimPrefix(p, "param "))
		if err != nil || !strings.HasPrefix(p, "param ") {
			return nil, defect("key read row %s: keyParam is %q", n.Name, p)
		}
		return i, nil
	}
	numCols(o, n, map[string]string{"openSites": "openSites"})
	o.vals["site"] = (*obj)(nil)
	if ms := members(n, s); len(ms) > 0 {
		o.vals["site"] = e.opRow(ms[0], s)
	}
	return o
}

func (e *Engine) tagKeyRow(n *query.Node, s *section) *obj {
	o := newObj("TagKey")
	classCol(o, n)
	keyAttr(o, "key", n, "tagText")
	o.vals["field"] = (*obj)(nil)
	if ms := members(n, s); len(ms) > 0 {
		o.vals["field"] = e.fieldRow(ms[0], s)
	}
	return o
}

// members are group node g's member nodes, read off the answer's own member edges.
func members(g *query.Node, s *section) []*query.Node {
	var out []*query.Node
	for _, ed := range s.Edges {
		if ed.From == g.ID && ed.Family == "member" {
			if m, ok := s.byID[ed.To]; ok {
				out = append(out, m)
			}
		}
	}
	return out
}

// rowOps serves a row's call sites as an answer: the engine's members of the row's group in the aggregate the row
// was read from.
func (e *Engine) rowOps(o *obj, n *query.Node, s *section) {
	key := attr(n, query.GroupAttrKey)
	agg := s.Query.Aggregate
	o.lazy["ops"] = func(ctx context.Context, _ call) (any, error) {
		if agg == nil {
			return nil, fmt.Errorf("gql: row %s is no row of an aggregate", n.Name)
		}
		spec := *agg
		return e.list(ctx, recipe{{Do: doAggregate, Agg: &spec}, {Do: doMembers, Args: []int{0}, Key: key}}, "Op", e.opRow)
	}
}

// fileCalls is one hop from files to the calls of the functions declared in them.
var fileCalls = map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value"},
	"rules": []any{
		map[string]any{"via": "declared in", "family": "in-file", "adj": "in", "from": map[string]any{"kinds": []string{"file"}},
			"to": map[string]any{"kinds": []string{"callable"}}},
		map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}}, "stop": true}},
	"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}}}}}

// relations are a file list's call relations: the calls of the functions its files declare (one written follow from
// the list), grouped by the engine's call-files key (caller file → callee file), largest first.
func (e *Engine) relations(ctx context.Context, p *page) (any, error) {
	if p.kind != "File" {
		return nil, refuse("relations is served on a list of files")
	}
	hop, err := queryStep(fileCalls, nil, true)
	if err != nil {
		return nil, err
	}
	hop.Do, hop.Args = doFrom, []int{len(p.recipe) - 1}
	r := p.recipe.then(hop)
	r = r.then(step{Do: doGroup, Args: []int{len(r) - 1}, Group: groupSpec(query.GroupCallFiles)})
	shared := &relationCalls{batch: &calleeBatch{}}
	return e.list(ctx, r, "FileRelation", func(n *query.Node, s *section) *obj { return e.relationRow(n, s, r, shared) })
}

// relationCalls are the calls of a relations list's rows, read together: when the first row's calls are asked, the
// calls of every row made so far (a page's rows are all made before any row's fields are) join one calleeBatch that
// all their Op rows read their callees with, so the callees of a page's calls are read in one pass, not a pass per
// pair of files. Only the calls' handles are kept: each row's list is made when its own calls are asked, and is
// dropped once answered (a page answering one list per row holds the rows it is answering, exec.go out.list).
type relationCalls struct {
	rows  []*relationCallsRow
	batch *calleeBatch
}

// relationCallsRow is one relation row's calls: the recipe of its members, and whether they joined the batch.
type relationCallsRow struct {
	members recipe
	joined  bool
}

// calls is the calls list of row rr, its calls and those of every row not joined yet joining the batch first.
func (rc *relationCalls) calls(ctx context.Context, e *Engine, rr *relationCallsRow) (*obj, error) {
	if !rr.joined {
		for _, x := range rc.rows {
			if x.joined {
				continue
			}
			s, err := e.rn.run(ctx, x.members)
			if err != nil {
				if x == rr {
					return nil, err
				}
				continue // another row's own error, answered at its own calls field
			}
			x.joined = true
			for _, n := range wrap(s).results() {
				rc.batch.add(n.Handle)
			}
		}
	}
	l, err := e.list(ctx, rr.members, "Op", e.opRow)
	if err != nil {
		return nil, err
	}
	l.page.callees = rc.batch
	return l, nil
}

// relationRow is one pair of files: the group's keyed-by file and target file (none for the group of calls reaching
// no repository function), its count, and its calls as the engine's members of the group, with the gaps at those
// calls only: a call whose callees are open and that joins no pair is a gap of the relations list, not of every pair
// (ninja: 324 such gaps repeated on each of 402 pairs answered 47 MB).
func (e *Engine) relationRow(n *query.Node, s *section, r recipe, shared *relationCalls) *obj {
	o := newObj("FileRelation")
	o.vals["from"], o.vals["to"] = nil, nil
	for _, ed := range s.edgesFrom(n.ID) {
		m, ok := s.byID[ed.To]
		if !ok {
			continue
		}
		switch ed.Family {
		case query.FamilyKeyedBy:
			o.vals["from"] = m.Name
		case query.FamilyTarget:
			o.vals["to"] = m.Name
		}
	}
	o.lazy["count"] = func(context.Context, call) (any, error) { return groupCount(n) }
	key := attr(n, query.GroupAttrKey)
	o.vals["via"] = "Call"
	if strings.HasSuffix(key, query.CallFilesDispatch) {
		o.vals["via"] = "Dispatch"
	}
	rr := &relationCallsRow{members: r.then(step{Do: doMembers, Args: []int{len(r) - 1}, Key: key, Own: true})}
	shared.rows = append(shared.rows, rr)
	o.lazy["calls"] = func(ctx context.Context, _ call) (any, error) { return shared.calls(ctx, e, rr) }
	return o
}
