package gql

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// changeablePointers answers Query.changeablePointers: what query.ChangeablePointers finds, its store calls as operations.
func (e *Engine) changeablePointers(ctx context.Context, a map[string]any) (any, error) {
	in := strArg(a, "in")
	got, err := e.rn.rd.Kept("changeablePointers\x00"+in, func() (any, int64, error) {
		ans, err := e.rn.rd.ChangeablePointers(ctx, in)
		n := int64(64)
		if ans != nil {
			for _, r := range ans.Rows {
				n += 200 + int64(len(r.Movers)+len(r.Setters)+len(r.Possible))*40
				for _, h := range r.Hanging {
					n += 100 + int64(len(h.Reads))*80 + int64(len(h.Enqueued))*40
				}
			}
		}
		return ans, n, err
	})
	if err != nil {
		return nil, err
	}
	ans := got.(*query.ChangeablePointersAnswer)
	first := func(r query.ChangeablePointer) string { return r.Hanging[0].Reads[0].Second }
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
	s, id, err := e.answer(ctx, r, "ChangeablePointer")
	if err != nil {
		return nil, err
	}
	byCall := map[string]*query.Node{}
	for _, n := range s.results() {
		byCall[n.Handle], byCall[n.ID] = n, n
	}
	nodes, of := []*query.Node{}, map[*query.Node]query.ChangeablePointer{}
	for _, t := range ans.Rows {
		n, ok := byCall[first(t)]
		if !ok {
			return nil, defect("the store call %s is in no answer", first(t))
		}
		row := *n // one statement may go through several pointers
		nodes, of[&row] = append(nodes, &row), t
	}
	o := e.pageOf(&page{id: id, kind: "ChangeablePointer", recipe: r, sec: s, rows: nodes, row: func(n *query.Node, _ *section) *obj { return e.changeableRow(of[n]) }})
	o.vals["complete"] = false
	o.vals["references"], o.vals["followed"] = ans.References, ans.Followed
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return []*obj{notRecorded("a row that is kept in a field between its load and its use, a pointer that the schema does not declare as a reference, and who changes a pointer by a statement that is not read, are not followed")}, nil
	}
	return o, nil
}

func (e *Engine) changeableRow(t query.ChangeablePointer) *obj {
	o := newObj("ChangeablePointer")
	o.vals["column"], o.vals["namesakes"], o.vals["possibleLeftOut"] = t.Column, t.Namesakes, t.PossibleLeftOut
	o.vals["moverCount"], o.vals["possibleCount"], o.vals["hangingCount"] = len(t.Movers), len(t.Possible), len(t.Hanging)
	o.vals["setterCount"], o.vals["changed"] = len(t.Setters), "No"
	if len(t.Movers)+len(t.Setters) > 0 {
		o.vals["changed"] = "Yes"
	} else if len(t.Possible)+t.PossibleLeftOut > 0 {
		o.vals["changed"] = "Perhaps"
	}
	o.lazy["movers"], o.lazy["setters"], o.lazy["possibleMovers"] = e.opsByPlace(t.Movers), e.opsByPlace(t.Setters), e.opsByPlace(t.Possible)
	o.lazy["hanging"] = func(_ context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 5)
		if err != nil {
			return nil, err
		}
		out := []*obj{}
		for _, h := range t.Hanging[:min(max(first, 0), len(t.Hanging))] {
			out = append(out, e.hangingRow(h))
		}
		return out, nil
	}
	return o
}

func (e *Engine) hangingRow(h query.HangingPointer) *obj {
	o := newObj("HangingPointer")
	o.vals["column"], o.vals["from"], o.vals["readCount"] = h.Column, string(h.From), len(h.Reads)
	o.vals["enqueuedCount"], o.vals["unseenByMovers"] = len(h.Enqueued), h.Unseen
	o.lazy["enqueuedBy"] = e.opsByPlace(h.Enqueued)
	o.lazy["reads"] = func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 3)
		if err != nil {
			return nil, err
		}
		out := []*obj{}
		for _, r := range h.Reads[:min(max(first, 0), len(h.Reads))] {
			p := newObj("PointerRead")
			if p.vals["first"], err = e.opAt(ctx, r.First); err != nil {
				return nil, err
			}
			if p.vals["second"], err = e.opAt(ctx, r.Second); err != nil {
				return nil, err
			}
			out = append(out, p)
		}
		return out, nil
	}
	return o
}

// opAt is the operation with handle h.
func (e *Engine) opAt(ctx context.Context, h string) (*obj, error) {
	ns, err := fromEngine(e.rn.rd.Get(ctx, []string{h}))
	if err != nil {
		return nil, err
	}
	if len(ns) != 1 {
		return nil, defect("the operation %s reads %d nodes", h, len(ns))
	}
	return e.opRow(&ns[0], nil), nil
}
