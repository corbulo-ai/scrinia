package memgraph

import (
	"context"
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The hand-built graph of a call bound through its dispatch node (Rule.Through): caller A (node 0) hands argument
// a1 (2) at site s1 (4) and argument a2 (3) at site s2 (5) to the argument hub H (1), whose rows go to the
// parameters p1 (7) of candidate K1 (6) and p2 (10) of candidate K2 (9). Each candidate's parameter flows to its
// result slot (r1 8, r2 11); the results go to the result hub R (12), whose rows go back to each site's call value.
// The site is the Slot of the hop on the call's side: a1 → H and R → s1 name s1.
const (
	thA, thH, thA1, thA2, thS1, thS2, thK1, thP1, thR1, thK2, thP2, thR2, thR = 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12
)

type thEdge struct {
	from, to uint32
	fam      graphaccess.Family
	slot     uint32
	flag     uint8
}

// throughGraph builds the graph above; k2 is the decision of K2's candidate rows.
func throughGraph(k2 model.CandidateReach) *Graph {
	return thGraph([]thEdge{
		{thA1, thH, graphaccess.FamOperand, thS1, 0}, {thA2, thH, graphaccess.FamOperand, thS2, 0},
		{thH, thP1, FamArg, 0, uint8(model.CandidateLive)}, {thH, thP2, FamArg, 0, uint8(k2)},
		{thP1, thR1, graphaccess.FamHops, 0, 0}, {thP2, thR2, graphaccess.FamHops, 0, 0},
		{thR1, thR, FamRet, 0, uint8(model.CandidateLive)}, {thR2, thR, FamRet, 0, uint8(k2)},
		{thR, thS1, FamReturn, thS1, 0}, {thR, thS2, FamReturn, thS2, 0},
	})
}

// directGraph is the same calls stored as today's rows, one per site and candidate: an argument row from each
// site's argument to each candidate's parameter, a result row from each candidate's result to each site's call,
// each naming its site.
func directGraph() *Graph {
	live := uint8(model.CandidateLive)
	return thGraph([]thEdge{
		{thA1, thP1, FamArg, thS1, live}, {thA1, thP2, FamArg, thS1, live}, {thA2, thP1, FamArg, thS2, live}, {thA2, thP2, FamArg, thS2, live},
		{thP1, thR1, graphaccess.FamHops, 0, 0}, {thP2, thR2, graphaccess.FamHops, 0, 0},
		{thR1, thS1, FamRet, thS1, live}, {thR1, thS2, FamRet, thS2, live}, {thR2, thS1, FamRet, thS1, live}, {thR2, thS2, FamRet, thS2, live},
	})
}

func thGraph(edges []thEdge) *Graph {
	kinds := []Kind{KindCallable, KindCallable, KindValue, KindValue, KindValue, KindValue, KindCallable, KindValue, KindSlot,
		KindCallable, KindValue, KindSlot, KindCallable}
	owner := []uint32{thA, thH, thA, thA, thA, thA, thK1, thK1, thK1, thK2, thK2, thK2, thR}
	build := func(rev bool) Adj {
		es := slices.Clone(edges)
		if rev {
			for i := range es {
				es[i].from, es[i].to = es[i].to, es[i].from
			}
		}
		slices.SortStableFunc(es, func(x, y thEdge) int {
			if x.from != y.from {
				return int(x.from) - int(y.from)
			}
			return int(x.fam) - int(y.fam)
		})
		a := Adj{Off: make([]uint32, len(kinds)+1)}
		for _, e := range es {
			a.Off[e.from+1]++
			a.To = append(a.To, e.to)
			a.Fam = append(a.Fam, e.fam)
			a.Kind = append(a.Kind, model.EdgeKInterface)
			a.Compl = append(a.Compl, model.CompletenessClosedSet)
			a.Reason = append(a.Reason, model.ReasonInvalid)
			a.Flag = append(a.Flag, e.flag)
			a.Slot = append(a.Slot, e.slot)
			a.Aux = append(a.Aux, 0)
		}
		for i := 1; i < len(a.Off); i++ {
			a.Off[i] += a.Off[i-1]
		}
		return a
	}
	return &Graph{Kinds: kinds, Owner: owner, Op: make([]model.OpKind, len(kinds)), Flags: make([]Flag, len(kinds)), fns: make([]*fnInfo, len(kinds)), Fwd: build(false), Rev: build(true)}
}

// throughDesc follows a value forward through the hubs: into a candidate through the argument hub (a Push naming
// the site on its first hop), through the candidate, and out through the result hub (a Pop naming the site on its
// second hop).
func throughDesc() *Desc {
	return &Desc{Name: "through", Ask: query.AskFollow, Direction: query.Forward, MatchSites: true, Rules: []Rule{
		{Via: "argument → parameter", Fam: graphaccess.FamOperand, Adj: Out, Label: Push, Through: &Hop{Fam: FamArg, Adj: Out, As: FamArg}},
		{Via: "parameter → result", Fam: graphaccess.FamHops, Adj: Out},
		{Via: "result → caller", Fam: FamRet, Adj: Out, Label: Pop, Through: &Hop{Fam: FamReturn, Adj: Out, As: FamRet}},
	}}
}

// directDesc follows the direct rows: today's one-hop rules.
func directDesc() *Desc {
	return &Desc{Name: "through", Ask: query.AskFollow, Direction: query.Forward, MatchSites: true, Rules: []Rule{
		{Via: "argument → parameter", Fam: FamArg, Adj: Out, Label: Push},
		{Via: "parameter → result", Fam: graphaccess.FamHops, Adj: Out},
		{Via: "result → caller", Fam: FamRet, Adj: Out, Label: Pop},
	}}
}

// TestThrough_answersAsTheDirectRows: a step through a hub is one answer edge n → m, the row it stands for:
// asked of the same calls stored through hubs and stored as today's per-site, per-candidate rows, the answers' nodes,
// edges (family, kind, site, candidate) and crossings are equal, from a site's argument, from both, and from a
// candidate's parameter.
func TestThrough_answersAsTheDirectRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, starts := range [][]uint32{{thA1}, {thA1, thA2}, {thP1}} {
		hub, err := throughGraph(model.CandidateLive).RunCode(ctx, throughDesc(), starts, WithTestCode)
		require.NoError(t, err)
		direct, err := directGraph().RunCode(ctx, directDesc(), starts, WithTestCode)
		require.NoError(t, err)
		require.Equal(t, reachedNodes(direct), reachedNodes(hub), "starts %v", starts)
		require.ElementsMatch(t, direct.Edges, hub.Edges, "starts %v", starts)
		require.Equal(t, direct.Crossings, hub.Crossings, "starts %v", starts)
	}
}

func reachedNodes(res *Result) []uint32 {
	out := slices.Clone(res.Nodes)
	slices.Sort(out)
	return out
}

// TestThrough_resultLeavesThroughTheEnteringSite: an argument handed at site s1 enters both candidates
// through the argument hub, and their results leave through the result hub to s1's call alone, never to s2's: the
// site the first hop named is the one the result leaves through. Asked from both arguments, each result leaves
// through each site that entered it (the second entry replays the first's summary through its own site). The hops
// are one answer edge each, the hub never in the answer.
func TestThrough_resultLeavesThroughTheEnteringSite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gr := throughGraph(model.CandidateLive)
	res, err := gr.RunCode(ctx, throughDesc(), []uint32{thA1}, WithTestCode)
	require.NoError(t, err)
	require.Equal(t, []uint32{thA1, thS1, thP1, thR1, thP2, thR2}, reachedNodes(res))
	require.NotContains(t, res.Nodes, uint32(thS2), "the result leaves through s1, the site that entered the candidates")
	require.NotContains(t, res.Nodes, uint32(thH), "the hub is crossed, never a fact")
	var hops [][2]uint32
	for _, e := range res.Edges {
		hops = append(hops, [2]uint32{e.From, e.To})
	}
	require.ElementsMatch(t, [][2]uint32{{thA1, thP1}, {thA1, thP2}, {thP1, thR1}, {thP2, thR2}, {thR1, thS1}, {thR2, thS1}}, hops,
		"each step is one edge, the hub never in the answer")

	res, err = gr.RunCode(ctx, throughDesc(), []uint32{thA1, thA2}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(thS1))
	require.Contains(t, res.Nodes, uint32(thS2), "the second site's entry replays the summary through its own site")

	// control: asked from a candidate's parameter (the start's context, no site entered), the result leaves
	// through every site, each a candidate
	res, err = gr.RunCode(ctx, throughDesc(), []uint32{thP1}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(thS1))
	require.Contains(t, res.Nodes, uint32(thS2))
	for _, e := range res.Edges {
		if e.From == thR1 {
			require.True(t, e.Candidate, "a return from the start's context is one of its candidates: %+v", e)
		}
	}
}

// TestThrough_candidateDecisionOnTheCandidateHop: a test-only candidate's rows are left out of a question on
// production code: the decision is read on the hop naming the candidate (the argument hub's second hop, the result
// hub's first), so only K1 is entered and only its result returns.
func TestThrough_candidateDecisionOnTheCandidateHop(t *testing.T) {
	t.Parallel()
	gr := throughGraph(model.CandidateTestOnly)
	res, err := gr.RunCode(context.Background(), throughDesc(), []uint32{thA1}, ProductionCode)
	require.NoError(t, err)
	require.Equal(t, []uint32{thA1, thS1, thP1, thR1}, reachedNodes(res))
	require.Positive(t, res.TestCodeLeftOut)
}

// TestThrough_notation: a rule's "through" names the hub hop, decoded into Rule.Through and checked (the
// wrong forms are testdata/wrong-queries' s2-through-* and s6-through-*).
func TestThrough_notation(t *testing.T) {
	t.Parallel()
	files, err := embeddedQueryFiles()
	require.NoError(t, err)
	files = maps.Clone(files)
	files["through-ok"] = []byte(`{"name": "through-ok", "ask": "follow", "direction": "forward", "matchSites": true,
		"rules": [{"via": "argument → parameter", "family": "arg", "adj": "out", "label": "push",
			"through": {"family": "arg", "adj": "out", "as": "arg"}}]}`)
	qs, err := DecodeQueries(files)
	require.NoError(t, err)
	require.NoError(t, qs.Check())
	require.Equal(t, &Hop{Fam: FamArg, Adj: Out, As: FamArg}, qs.Descs["through-ok"].Rules[0].Through)
}
