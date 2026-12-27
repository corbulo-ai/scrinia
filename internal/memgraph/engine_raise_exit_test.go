package memgraph

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The hand-built graph of a raise that leaves through exit blocks (cflow.go, FamCflowRet): deep D raises at its
// block rb, whose row goes to D's exit block; each call of D holds one row from D's exit block, naming the site.
// Middle M calls D outside every protected region (the row goes on to M's exit block), and is called by guarded G
// inside one (the row goes to G's catcher) and by open O outside every one (the row goes to O's exit block). Top T
// calls G's sibling W, a second middle frame over M, inside a protected region: three frames. Recursive R calls
// itself outside every protected region and raises; caller Q calls R inside a protected region.
const (
	rxG, rxGCall, rxGCatch                    = 0, 1, 2
	rxO, rxOCall, rxOExit                     = 3, 4, 5
	rxM, rxMEntry, rxMCall, rxMExit           = 6, 7, 8, 9
	rxD, rxDEntry, rxDRaise, rxDExit          = 10, 11, 12, 13
	rxT, rxTCall, rxTCatch                    = 14, 15, 16
	rxW, rxWEntry, rxWCall, rxWExit           = 17, 18, 19, 20
	rxQ, rxQCall, rxQCatch                    = 21, 22, 23
	rxR, rxREntry, rxRCall, rxRRaise, rxRExit = 24, 25, 26, 27, 28
	rxNodes                                   = 29
)

type rxEdge struct {
	from, to uint32
	fam      graphaccess.Family
	slot     uint32
	aux      uint32
}

func raiseExitGraph() *Graph {
	out, through, raise := cflowRets()["raise-out"], cflowRets()["raise-through"], cflowRetRaise
	edges := []rxEdge{
		// G → M → D, and O → M
		{rxGCall, rxMEntry, FamCflowCall, rxGCall, 0}, {rxOCall, rxMEntry, FamCflowCall, rxOCall, 0},
		{rxMEntry, rxMCall, FamCflow, 0, cflowNextOp}, {rxMCall, rxDEntry, FamCflowCall, rxMCall, 0},
		{rxDEntry, rxDRaise, FamCflow, 0, cflowLeave},
		{rxDRaise, rxDExit, FamCflowRet, 0, out},
		{rxDExit, rxMExit, FamCflowRet, rxMCall, through}, {rxDExit, rxWExit, FamCflowRet, rxWCall, through},
		{rxMExit, rxGCatch, FamCflowRet, rxGCall, raise}, {rxMExit, rxOExit, FamCflowRet, rxOCall, through},
		// T → W → D
		{rxTCall, rxWEntry, FamCflowCall, rxTCall, 0}, {rxWEntry, rxWCall, FamCflow, 0, cflowNextOp},
		{rxWCall, rxDEntry, FamCflowCall, rxWCall, 0},
		{rxWExit, rxTCatch, FamCflowRet, rxTCall, raise},
		// Q → R → R
		{rxQCall, rxREntry, FamCflowCall, rxQCall, 0}, {rxREntry, rxRCall, FamCflow, 0, cflowNextOp},
		{rxRCall, rxREntry, FamCflowCall, rxRCall, 0}, {rxRCall, rxRRaise, FamCflow, 0, cflowLeave},
		{rxRRaise, rxRExit, FamCflowRet, 0, out},
		{rxRExit, rxRExit, FamCflowRet, rxRCall, through}, {rxRExit, rxQCatch, FamCflowRet, rxQCall, raise},
	}
	return handGraph(rxNodes, []uint32{rxG, rxO, rxM, rxD, rxT, rxW, rxQ, rxR},
		[]uint32{rxGCatch, rxOExit, rxMExit, rxDRaise, rxDExit, rxTCatch, rxWExit, rxQCatch, rxRRaise, rxRExit}, edges)
}

// handGraph is a graph of nodes nodes holding edges: callables are its callables, each owning the nodes after it up
// to the next one; blocks are its blocks; every other node is a value.
func handGraph(nodes int, callables, blocks []uint32, edges []rxEdge) *Graph {
	kinds := make([]Kind, nodes)
	owner := make([]uint32, nodes)
	fn := uint32(0)
	for n := range kinds {
		kinds[n] = KindValue
		switch {
		case slices.Contains(callables, uint32(n)):
			kinds[n], fn = KindCallable, uint32(n)
		case slices.Contains(blocks, uint32(n)):
			kinds[n] = KindBlock
		}
		owner[n] = fn
	}
	build := func(rev bool) Adj {
		es := slices.Clone(edges)
		if rev {
			for i := range es {
				es[i].from, es[i].to = es[i].to, es[i].from
			}
		}
		slices.SortStableFunc(es, func(x, y rxEdge) int {
			if x.from != y.from {
				return int(x.from) - int(y.from)
			}
			return int(x.fam) - int(y.fam)
		})
		a := Adj{Off: make([]uint32, nodes+1)}
		for _, e := range es {
			a.Off[e.from+1]++
			a.To = append(a.To, e.to)
			a.Fam = append(a.Fam, e.fam)
			a.Kind = append(a.Kind, model.EdgeKStatic)
			a.Compl = append(a.Compl, model.CompletenessExact)
			a.Reason = append(a.Reason, model.ReasonInvalid)
			a.Flag = append(a.Flag, 0)
			a.Slot = append(a.Slot, e.slot)
			a.Aux = append(a.Aux, e.aux)
		}
		for i := 1; i < len(a.Off); i++ {
			a.Off[i] += a.Off[i-1]
		}
		return a
	}
	return &Graph{Kinds: kinds, Owner: owner, Op: make([]model.OpKind, nodes), Flags: make([]Flag, nodes), fns: make([]*fnInfo, nodes),
		Fwd: build(false), Rev: build(true)}
}

// raiseExitDesc follows control flow forward as the cflow-return rules of queries/common.json do under an entered
// site: a raising block steps to its function's exit block inside the callee, and the exit block's row leaves
// through the site that entered.
func raiseExitDesc() *Desc {
	rets := cflowRets()
	return &Desc{Name: "raise-exit", Ask: query.AskFollow, Direction: query.Forward, MatchSites: true, Rules: []Rule{
		{Via: "control flow", Fam: FamCflow, Adj: Out},
		{Via: "call", Fam: FamCflowCall, Adj: Out, Label: Push},
		{Via: "return", Fam: FamCflowRet, Adj: Out, Edge: EdgePred{Aux: []uint32{rets["raise-out"]}}, Context: EnteredContext},
		{Via: "return", Fam: FamCflowRet, Adj: Out, Edge: EdgePred{Aux: []uint32{cflowRetReturn, cflowRetRaise, rets["raise-through"]}},
			Label: Pop, Context: EnteredContext},
	}}
}

// TestRaiseExit_leavesThroughTheEnteringSite: a raise two frames below the start arrives where the start's own site
// sends it, never where another caller of the middle function sends it. From G's call (protected) it reaches G's
// catcher and not O's exit block; from O's call (unprotected) it reaches O's exit block, the start function's, and
// goes no further.
func TestRaiseExit_leavesThroughTheEnteringSite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	gr := raiseExitGraph()
	res, err := gr.RunCode(ctx, raiseExitDesc(), []uint32{rxGCall}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(rxGCatch))
	require.NotContains(t, res.Nodes, uint32(rxOExit))
	require.NotContains(t, res.Nodes, uint32(rxWExit))

	res, err = gr.RunCode(ctx, raiseExitDesc(), []uint32{rxOCall}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(rxOExit))
	require.NotContains(t, res.Nodes, uint32(rxGCatch))
}

// TestRaiseExit_threeFrames: T's protected call of W, W's unprotected call of D, D's raise: one exit block per
// frame, and the raise arrives at T's catcher only.
func TestRaiseExit_threeFrames(t *testing.T) {
	t.Parallel()
	res, err := raiseExitGraph().RunCode(context.Background(), raiseExitDesc(), []uint32{rxTCall}, WithTestCode)
	require.NoError(t, err)
	for _, n := range []uint32{rxDRaise, rxDExit, rxWExit, rxTCatch} {
		require.Contains(t, res.Nodes, n)
	}
	require.NotContains(t, res.Nodes, uint32(rxMExit))
	require.NotContains(t, res.Nodes, uint32(rxGCatch))
}

// TestRaiseExit_recursion: R calls itself outside every protected region; its exit block's row for that site
// returns to the exit block. The answer ends, and the raise leaves the outermost R through Q's site to Q's catcher.
func TestRaiseExit_recursion(t *testing.T) {
	t.Parallel()
	res, err := raiseExitGraph().RunCode(context.Background(), raiseExitDesc(), []uint32{rxQCall}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(rxRExit))
	require.Contains(t, res.Nodes, uint32(rxQCatch))
}

// TestRaiseExit_startFunctionsOwnRaise: started inside D, its raising block takes no step (the step to the exit
// block is taken only inside a function the path entered): it stays the node no rule leaves, the escape end of a
// path question.
func TestRaiseExit_startFunctionsOwnRaise(t *testing.T) {
	t.Parallel()
	res, err := raiseExitGraph().RunCode(context.Background(), raiseExitDesc(), []uint32{rxDEntry}, WithTestCode)
	require.NoError(t, err)
	require.Contains(t, res.Nodes, uint32(rxDRaise))
	require.NotContains(t, res.Nodes, uint32(rxDExit))
}
