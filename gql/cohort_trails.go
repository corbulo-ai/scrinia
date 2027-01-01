package gql

import (
	"context"
	"fmt"
	"maps"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/query"
)

type trail struct {
	end    *query.Node
	places []string
	ends   []*query.Node // of a then claim: where each path that shows it ends, in source order
}

// trails runs the cohort's follow (after base, its stopAt answers) from the shown starts and reads, for each start, its trajectory to the nearest end
// it reached (the fewest edges from the start; on a tie the first by place, then by id) and the places on that
// trajectory: the nodes the start reaches that reach that end. A start reaching the target directly and again past a
// call (a field read of its own, and the read a caller's earlier write took its value from) shows its own: the
// evidence is the start's, not another function's.
//
// The engine reads each start's trajectory off its own walk (query.GroupNearestOf): a follow from every shown start
// answers the union of their walks, and a start's reach over the union's edges crosses what only another start's walk
// took (a test it calls, where its own walk stops; an operation another start reached in another lane), so a nearest
// end read there may be none of its own. One trajectory per start: the follow is not grouped by start-end, which
// builds every start's trajectory to every end it reaches, each with its members — on tokio-rs/bytes'
// tests/test_buf.rs (876 tests, every one reaching thousands of ends through Buf's dispatch) past 24 GiB.
//
// places: whether the places are read; without them only the ends are asked, which costs far less where many starts reach one.
func (e *Engine) trails(ctx context.Context, base recipe, q map[string]any, end string, shown []*query.Node, places bool) (map[string]trail, error) {
	pq := maps.Clone(q)
	delete(pq, "startArgument") // the shown rows are already the arguments
	pq["trajectories"] = query.GroupNearestOf + end
	starts := make([]string, len(shown))
	tests := false // as the cohort's own question (cohorts): a test's paths run the test binary's calls
	for i, n := range shown {
		starts[i] = n.Handle
		tests = tests || attr(n, "fileClass") == "Test"
	}
	st, err := queryStep(pq, starts, tests)
	if err != nil {
		return nil, err
	}
	st.In = stopIn(base) // a stopAt narrowing names its answers, the steps before
	st.EndsOnly = !places
	st.GroupsOnly = true // each start's trajectory and its end are read, not the ways of all
	s, err := e.rn.run(ctx, base.then(st))
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	members := map[string][]*query.Node{}
	for _, ed := range s.Edges {
		if ed.Family == query.FamilyMember {
			m, ok := byID[ed.To]
			if !ok {
				return nil, fmt.Errorf("cohort trails: group %s names member %s, which the answer does not hold", ed.From, ed.To)
			}
			members[ed.From] = append(members[ed.From], m)
		}
	}
	out := map[string]trail{}
	for _, g := range s.Result {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		gn, ok := byID[g]
		if !ok || gn.Kind != query.NodeGroup {
			return nil, fmt.Errorf("cohort trails: result %s is no trajectory group of the answer", g)
		}
		start, at := attr(gn, query.TrajAttrStartNode), attr(gn, query.TrajAttrEndNode)
		en, ok := byID[at]
		if start == "" || !ok {
			return nil, fmt.Errorf("cohort trails: trajectory %s names no start or no end the answer holds", g)
		}
		seen := map[string]bool{}
		var places []string
		for _, m := range members[g] {
			if m.Line > 0 && !seen[place(m)] {
				seen[place(m)] = true
				places = append(places, place(m))
			}
		}
		sort.Slice(places, func(i, j int) bool { return placeLess(places[i], places[j]) })
		out[start] = trail{end: en, places: places}
	}
	return out, nil
}
