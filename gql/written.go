package gql

import (
	"context"
	"encoding/json"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// written answers a query in the reader's own notation (Query.written): one step after those of the answers it is
// given, so its rows are an answer the session replays as any other. The reader decodes and checks the query; what it
// refuses is the field's error.
func (e *Engine) written(ctx context.Context, a map[string]any) (any, error) {
	r, err := e.writtenRecipe(a)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	w := e.rn.wrap(s)
	count := map[query.NodeKind]int{}
	for _, n := range w.results() {
		count[n.Kind]++
	}
	o := newObj("WrittenAnswer")
	o.vals["others"] = len(w.results()) - count[query.NodeValue] - count[query.NodeCallable]
	rows := func(kind string, of query.NodeKind, row rowFunc) resolver {
		return func(ctx context.Context, _ call) (any, error) {
			only, err := ofKind(r, of, count[of] == len(w.results()))
			if err != nil {
				return nil, err
			}
			return e.list(ctx, only, kind, row)
		}
	}
	o.lazy["ops"] = rows("Op", query.NodeValue, e.opRow)
	o.lazy["functions"] = rows("Function", query.NodeCallable, e.functionRow)
	o.lazy["verdict"] = func(ctx context.Context, _ call) (any, error) {
		if s.Verdict == nil {
			return (*obj)(nil), nil
		}
		sec, id, err := e.answer(ctx, r, "Verdict")
		if err != nil {
			return nil, err
		}
		return e.claimed(r, sec, id)
	}
	return o, nil
}

// writtenRecipe is the steps of the answers the query is given (from, in), then the query.
func (e *Engine) writtenRecipe(a map[string]any) (recipe, error) {
	text := strArg(a, "query")
	var object map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &object); err != nil || object == nil {
		return nil, refuse("written: the query is no JSON object: give one query of the reader's notation")
	}
	var r recipe
	given := func(id string) (int, error) {
		held, err := e.sess.get(id)
		if err != nil {
			return 0, refuse("%v", err)
		}
		r = joined(r, held.Recipe)
		return len(r) - 1, nil
	}
	s := step{Do: doQuery, Text: json.RawMessage(text), TestCode: boolArg(a, "tests")}
	if id := strArg(a, "from"); id != "" {
		k, err := given(id)
		if err != nil {
			return nil, err
		}
		s.Do, s.Args = doFrom, []int{k}
	}
	named, _ := a["in"].([]any)
	if one, ok := a["in"].(map[string]any); ok { // a single value given for a list
		named = []any{one}
	}
	for _, v := range named {
		m, _ := v.(map[string]any)
		name := strArg(m, "name")
		if _, twice := s.In[name]; twice {
			return nil, refuse("written: in: %q names two answers", name)
		}
		k, err := given(strArg(m, "answer"))
		if err != nil {
			return nil, err
		}
		if s.In == nil {
			s.In = map[string]int{}
		}
		s.In[name] = k
	}
	return r.then(s), nil
}

// ofKind is recipe r with only the rows of kind: r itself when they are all of it.
func ofKind(r recipe, kind query.NodeKind, all bool) (recipe, error) {
	if all {
		return r, nil
	}
	on, err := findStep([]string{string(kind)}, when{})
	if err != nil {
		return nil, err
	}
	on.Do, on.Args = doOn, []int{len(r) - 1}
	return r.then(on, step{Do: string(query.AskIntersect), Args: []int{len(r) - 1, len(r)}}), nil
}
