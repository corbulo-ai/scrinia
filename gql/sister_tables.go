package gql

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// sisterTables answers Query.sisterTables: what query.SisterTables finds, its reads as operations.
func (e *Engine) sisterTables(ctx context.Context) (any, error) {
	got, err := e.rn.rd.Kept("sisterTables", func() (any, int64, error) {
		ans, err := e.rn.rd.SisterTables(ctx)
		n := int64(64)
		if ans != nil {
			for _, r := range ans.Rows {
				n += 200 + int64(len(r.Shared)+len(r.Unread))*24
				for _, t := range r.Tables {
					n += 100 + int64(len(t.Only)+len(t.Lacks))*24
					for _, a := range t.Asks {
						n += 80 + int64(len(a.Calls))*40
					}
				}
			}
		}
		return ans, n, err
	})
	if err != nil {
		return nil, err
	}
	ans := got.(*query.SisterTablesAnswer)
	first := func(r query.SisterTables) string {
		i := slices.IndexFunc(r.Tables, func(t query.SisterTable) bool { return len(t.Asks) > 0 })
		return r.Tables[i].Asks[0].Calls[0]
	}
	var starts []string
	for _, r := range ans.Rows {
		starts = append(starts, first(r))
	}
	slices.Sort(starts)
	r := recipe{}
	if len(starts) == 0 {
		none, err := findStep([]string{"value"}, map[string]any{"ownCode": []string{"yes"}, "labels": []string{"Log"}, "ops": []string{"Literal"}})
		if err != nil {
			return nil, err
		}
		r = recipe{none}
	} else {
		self, err := selfStep(slices.Compact(starts), "value")
		if err != nil {
			return nil, err
		}
		r = recipe{self}
	}
	s, id, err := e.answer(ctx, r, "SisterTables")
	if err != nil {
		return nil, err
	}
	byCall := map[string]*query.Node{}
	for _, n := range s.results() {
		byCall[n.Handle], byCall[n.ID] = n, n
	}
	nodes, of := []*query.Node{}, map[*query.Node]query.SisterTables{}
	for _, t := range ans.Rows {
		n, ok := byCall[first(t)]
		if !ok {
			return nil, defect("the store call %s is in no answer", first(t))
		}
		row := *n // one read may be of several groups
		nodes, of[&row] = append(nodes, &row), t
	}
	o := e.pageOf(&page{id: id, kind: "SisterTables", recipe: r, sec: s, rows: nodes, row: func(n *query.Node, _ *section) *obj { return e.sisterRow(of[n]) }})
	o.vals["complete"] = false
	o.vals["groups"], o.vals["notCompared"] = ans.Groups, ans.Unread
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return []*obj{notRecorded("a condition that the program checks in its own code before or after the read, and one in a statement that is not wholly read, are not told")}, nil
	}
	return o, nil
}

func (e *Engine) sisterRow(t query.SisterTables) *obj {
	o := newObj("SisterTables")
	o.vals["shared"], o.vals["neverRead"] = orEmpty(t.Shared), orEmpty(t.Unread)
	tables := []*obj{}
	for _, t := range t.Tables {
		x := newObj("SisterTable")
		x.vals["name"], x.vals["only"], x.vals["reads"], x.vals["asksNot"] = t.Name, orEmpty(t.Only), t.Reads, orEmpty(t.Lacks)
		asks := []*obj{}
		for _, a := range t.Asks {
			y := newObj("SisterAsk")
			y.vals["column"], y.vals["opCount"] = a.Column, len(a.Calls)
			y.lazy["ops"] = e.opsByPlace(a.Calls)
			asks = append(asks, y)
		}
		x.vals["asks"] = asks
		tables = append(tables, x)
	}
	o.vals["tables"] = tables
	return o
}

// opsByPlace is a list of the first operations of hs by place, three unless the document says more.
func (e *Engine) opsByPlace(hs []string) func(context.Context, call) (any, error) {
	return func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 3)
		if err != nil {
			return nil, err
		}
		out := []*obj{}
		if len(hs) == 0 || first <= 0 {
			return out, nil
		}
		ns, err := fromEngine(e.rn.rd.Get(ctx, hs))
		if err != nil {
			return nil, err
		}
		if len(ns) != len(hs) {
			return nil, defect("%d operations read as %d nodes", len(hs), len(ns))
		}
		slices.SortStableFunc(ns, func(a, b query.Node) int {
			switch p, q := place(&a), place(&b); {
			case placeLess(p, q):
				return -1
			case placeLess(q, p):
				return 1
			}
			return 0
		})
		for i := range ns[:min(first, len(ns))] {
			out = append(out, e.opRow(&ns[i], nil))
		}
		return out, nil
	}
}
