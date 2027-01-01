package gql

import (
	"context"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// lookedUpTwice answers Query.lookedUpTwice: what query.TwoKeys finds, its calls and its routes as rows.
func (e *Engine) lookedUpTwice(ctx context.Context, a map[string]any) (any, error) {
	in := strArg(a, "in")
	got, err := e.rn.rd.Kept("twoKeys\x00"+in, func() (any, int64, error) {
		ans, err := e.rn.rd.TwoKeys(ctx, in)
		return ans, twoKeysBytes(ans), err
	})
	if err != nil {
		return nil, err
	}
	ans := got.(*query.TwoKeysAnswer)
	var starts []string
	for _, t := range ans.Rows {
		starts = append(starts, t.First.Call)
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
	s, id, err := e.answer(ctx, r, "LookedUpTwice")
	if err != nil {
		return nil, err
	}
	byCall := map[string]*query.Node{}
	for _, n := range s.results() {
		byCall[n.Handle] = n
		byCall[n.ID] = n
	}
	rows, of := []*query.Node{}, map[*query.Node]query.TwoKeys{}
	for _, t := range ans.Rows {
		n, ok := byCall[t.First.Call]
		if !ok {
			return nil, defect("the lookup %s is in no answer", t.First.Call)
		}
		row := *n // a call may look up objects of several kinds: a row for each
		rows, of[&row] = append(rows, &row), t
	}
	o := e.pageOf(&page{id: id, kind: "LookedUpTwice", recipe: r, sec: s, rows: rows, row: func(n *query.Node, _ *section) *obj { return e.twiceRow(n, of[n]) }})
	o.vals["complete"] = false
	o.vals["lookups"], o.vals["sameNames"], o.vals["noRoute"] = ans.Lookups, ans.Single, ans.Unrouted
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return []*obj{notRecorded("a name that is read in one function and looked up in another that gets it by a field, or by a call not known, is not followed")}, nil
	}
	return o, nil
}

// twoKeysBytes is about what a held answer weighs.
func twoKeysBytes(ans *query.TwoKeysAnswer) int64 {
	if ans == nil {
		return 0
	}
	n := int64(64)
	for _, t := range ans.Rows {
		n += 200 + int64(len(t.Others))*160 + int64(len(t.Routes))*40
	}
	return n
}

func (e *Engine) twiceRow(n *query.Node, t query.TwoKeys) *obj {
	o := newObj("LookedUpTwice")
	o.vals["of"], o.vals["otherCount"], o.vals["routeCount"], o.vals["routesInFront"] = t.Kind, len(t.Others), len(t.Routes), t.Front
	o.vals["first"] = e.keyedRow(n, t.First)
	o.lazy["others"] = func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 5)
		if err != nil {
			return nil, err
		}
		of := t.Others[:min(max(first, 0), len(t.Others))]
		out := []*obj{}
		for _, l := range of {
			ns, err := fromEngine(e.rn.rd.Get(ctx, []string{l.Call}))
			if err != nil {
				return nil, err
			}
			if len(ns) != 1 {
				return nil, defect("the lookup %s reads %d nodes", l.Call, len(ns))
			}
			out = append(out, e.keyedRow(&ns[0], l))
		}
		return out, nil
	}
	o.lazy["routes"] = func(ctx context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 5)
		if err != nil {
			return nil, err
		}
		out := []string{}
		for _, id := range t.Routes[:min(max(first, 0), len(t.Routes))] {
			ns, err := fromEngine(e.rn.rd.Get(ctx, []string{id}))
			if err != nil {
				return nil, err
			}
			for i := range ns {
				if ns[i].Kind == query.NodeCallable { // no route is known that names it: it answers a request by its form
					out = append(out, "function at "+place(&ns[i]))
					continue
				}
				path := orDefault(orDefault(attr(&ns[i], "fullPath"), attr(&ns[i], "entryPath")), attr(&ns[i], "pathParts"))
				out = append(out, strings.TrimSpace(orDefault(attr(&ns[i], "entryMethod"), attr(&ns[i], "method"))+" "+orDefault(path, place(&ns[i]))))
			}
		}
		return out, nil
	}
	return o
}

func (e *Engine) keyedRow(n *query.Node, l query.KeyedLookup) *obj {
	o := newObj("KeyedLookup")
	o.vals["at"], o.vals["either"] = e.opRow(n, nil), l.Either
	keys := []*obj{}
	for _, k := range l.Keys {
		r := newObj("RequestKey")
		r.vals["input"], r.vals["name"] = nilIfEmpty(k.Source), k.Name
		if k.Source == "Request" {
			r.vals["input"] = nil // all its parts together
		}
		keys = append(keys, r)
	}
	o.vals["keys"] = keys
	return o
}
