package gql

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// fileImports is one hop from files to the unit each is in and to the repository files their imports name.
var fileImports = map[string]any{"ask": "follow", "direction": "forward",
	"rules": []any{
		map[string]any{"via": "imports", "family": "file-import", "adj": "out", "from": map[string]any{"kinds": []string{"file"}},
			"to": map[string]any{"kinds": []string{"file"}}, "stop": true},
		map[string]any{"via": "in unit", "family": "in-unit", "adj": "out", "from": map[string]any{"kinds": []string{"file"}},
			"to": map[string]any{"kinds": []string{"unit"}}, "stop": true}},
	"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"file", "unit"}}}}}

// cycles answers the cycles among units: the engine's cycles (an answer operation) over the aggregate of every unit's
// edge rows; over imports, with every file's imports (one written follow from the files), whose files of one unit
// importing one another are a cycle of that unit.
func (e *Engine) cycles(ctx context.Context, a map[string]any) (any, error) {
	spec := &query.CycleSpec{Imports: strArg(a, "basis") == "Imports"}
	if !boolArg(a, "tests") {
		spec.Classes = []string{"Source"}
	}
	agg := &query.AggregateSpec{Table: query.AggEdges}
	r := recipe{{Do: doAggregate, Agg: agg}}
	if spec.Imports {
		files, err := findStep([]string{"file"}, when{})
		if err != nil {
			return nil, err
		}
		hop, err := queryStep(fileImports, nil, true)
		if err != nil {
			return nil, err
		}
		hop.Do, hop.Args = doFrom, []int{1}
		r = r.then(files, hop, step{Do: doCycles, Args: []int{0, 2}, Cycles: spec})
	} else {
		r = r.then(step{Do: doCycles, Args: []int{0}, Cycles: spec})
	}
	return e.list(ctx, r, "UnitCycle", func(n *query.Node, s *section) *obj { return e.unitCycleRow(n, s, *agg) })
}

// unitCycleRow is one cycle: its member units (and, for a cycle inside one unit, its member files) and the edge rows
// forming it, read off the answer's own edges; each row's sites are its members in the aggregate it was read from
// (agg).
func (e *Engine) unitCycleRow(n *query.Node, s *section, agg query.AggregateSpec) *obj {
	o := newObj("UnitCycle")
	units, files, rows := []string{}, []string{}, []*obj{}
	rowsOf := *s
	q := s.Query
	q.Aggregate = &agg
	rowsOf.Section = &query.Section{Query: q, Nodes: s.Nodes, Edges: s.Edges}
	for _, ed := range s.Edges {
		m, ok := s.byID[ed.To]
		if ed.From != n.ID || !ok {
			continue
		}
		switch ed.Family {
		case query.FamilyMember:
			if m.Kind == "file" {
				files = append(files, m.Name)
			} else {
				units = append(units, e.short(m.Name))
			}
		case query.FamilyTarget:
			rows = append(rows, e.unitEdgeRow(m, &rowsOf))
		}
	}
	count := len(units)
	if len(files) > 0 {
		count = len(files)
	}
	o.vals["units"], o.vals["files"], o.vals["count"], o.vals["edges"] = units, files, count, rows
	return o
}
