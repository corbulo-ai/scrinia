package memgraph

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The hand-built graph of a raise that arrives at a call with no stored route (cflow.go, FamCflowRet): the callee's
// exit block holds, for that call site, a row that ends at the call itself.
//
//   - D raises on one side (block dRaise, whose row goes to D's exit block) and returns on the other (dRet).
//   - R calls D inside a protected region: D's raise goes to R's catcher. U calls D where no row routes the raise:
//     D's exit block's row for that site ends at U's call.
//   - N never raises: no row enters its exit block. Q calls N where no row would route a raise: N's exit block
//     holds the row to Q's call all the same (the rows are written per call site, not per raise).
//   - F calls D inside a protected region, and from its catcher calls D again where no row routes the raise: the
//     second site enters D after D's exit block was left through the first.
//   - G calls D where no row routes the raise, and after D's return calls it again inside a protected region: the
//     two sites the other way round.
//   - E raises on the side eStart is on and returns on the other; V calls E where no row routes the raise.
const (
	abR, abRCall, abRCatch, abRNext                 = 0, 1, 2, 3
	abU, abUCall, abUNext                           = 4, 5, 6
	abD, abDEntry, abDRaise, abDRet, abDExit        = 7, 8, 9, 10, 11
	abQ, abQCall, abQNext                           = 12, 13, 14
	abN, abNEntry, abNRet, abNExit                  = 15, 16, 17, 18
	abF, abFCall, abFCatch, abFAgain, abFNext       = 19, 20, 21, 22, 23
	abG, abGCall, abGNext, abGAgain, abGCatch       = 24, 25, 26, 27, 28
	abGEnd                                          = 29
	abV, abVCall, abVNext                           = 30, 31, 32
	abE, abEEntry, abEStart, abERaise, abERet, abEX = 33, 34, 35, 36, 37, 38
	abNodes                                         = 39
)

func arrivalBreakGraph() *Graph {
	rets := cflowRets()
	ret, raise, out, unrouted := cflowRetReturn, cflowRetRaise, rets["raise-out"], rets["raise-unrouted"]
	edges := []rxEdge{
		// D
		{abDEntry, abDRaise, FamCflow, 0, cflowLeave}, {abDEntry, abDRet, FamCflow, 0, cflowLeave},
		{abDRaise, abDExit, FamCflowRet, 0, out},
		// R → D, routed
		{abRCall, abDEntry, FamCflowCall, abRCall, 0},
		{abDRet, abRNext, FamCflowRet, abRCall, ret}, {abDExit, abRCatch, FamCflowRet, abRCall, raise},
		// U → D, no route
		{abUCall, abDEntry, FamCflowCall, abUCall, 0},
		{abDRet, abUNext, FamCflowRet, abUCall, ret}, {abDExit, abUCall, FamCflowRet, abUCall, unrouted},
		// Q → N, no route, and N never raises
		{abQCall, abNEntry, FamCflowCall, abQCall, 0}, {abNEntry, abNRet, FamCflow, 0, cflowLeave},
		{abNRet, abQNext, FamCflowRet, abQCall, ret}, {abNExit, abQCall, FamCflowRet, abQCall, unrouted},
		// F → D routed, then from the catcher F → D with no route
		{abFCall, abDEntry, FamCflowCall, abFCall, 0},
		{abDRet, abFNext, FamCflowRet, abFCall, ret}, {abDExit, abFCatch, FamCflowRet, abFCall, raise},
		{abFCatch, abFAgain, FamCflow, 0, cflowNextOp}, {abFAgain, abDEntry, FamCflowCall, abFAgain, 0},
		{abDRet, abFNext, FamCflowRet, abFAgain, ret}, {abDExit, abFAgain, FamCflowRet, abFAgain, unrouted},
		// G → D with no route, then after the return G → D routed
		{abGCall, abDEntry, FamCflowCall, abGCall, 0},
		{abDRet, abGNext, FamCflowRet, abGCall, ret}, {abDExit, abGCall, FamCflowRet, abGCall, unrouted},
		{abGNext, abGAgain, FamCflow, 0, cflowNextOp}, {abGAgain, abDEntry, FamCflowCall, abGAgain, 0},
		{abDRet, abGEnd, FamCflowRet, abGAgain, ret}, {abDExit, abGCatch, FamCflowRet, abGAgain, raise},
		// V → E, no route
		{abVCall, abEEntry, FamCflowCall, abVCall, 0},
		{abEEntry, abEStart, FamCflow, 0, cflowNextOp}, {abEStart, abERaise, FamCflow, 0, cflowLeave},
		{abEEntry, abERet, FamCflow, 0, cflowLeave}, {abERaise, abEX, FamCflowRet, 0, out},
		{abERet, abVNext, FamCflowRet, abVCall, ret}, {abEX, abVCall, FamCflowRet, abVCall, unrouted},
	}
	return handGraph(abNodes, []uint32{abR, abU, abD, abQ, abN, abF, abG, abV, abE},
		[]uint32{abRCatch, abDRaise, abDRet, abDExit, abNRet, abNExit, abFCatch, abGCatch, abERaise, abERet, abEX}, edges)
}

// arrivalBreakDesc follows control flow forward into callees and back out of them by the return rules of
// queries/common.json, with no break rule of its own: every break of an answer is one a return rule records.
func arrivalBreakDesc(t *testing.T) *Desc {
	t.Helper()
	d, err := UserQuery([]byte(`{"name": "test-arrival-break", "ask": "follow", "direction": "forward", "matchSites": true,
		"rules": [{"via": "control flow", "family": "cflow", "adj": "out"},
			{"via": "call", "family": "cflow-call", "adj": "out", "label": "push"},
			{"use": "cflow-return"}]}`))
	require.NoError(t, err)
	return d
}

// noRoute is the break a raise leaves at a call it arrives at with no stored route.
func noRoute(at uint32) ResBreak {
	return ResBreak{At: at, Kind: "not_modelled", Reason: model.ReasonNotBuilt, Paths: 1, Far: at, NoneStored: true,
		Detail: "a raise of the callee at this call goes where no stored row says: this function runs deferred code on a raise, its derived facts are absent, or the callee is a function handed to other code that runs it: the path does not follow the raise"}
}

// nodeSet is ns sorted.
func nodeSet(ns ...uint32) []uint32 {
	slices.Sort(ns)
	return ns
}

// arrivalBreakRun is the answer from starts: the nodes reached, sorted, and the breaks, by node.
func arrivalBreakRun(t *testing.T, starts ...uint32) ([]uint32, []ResBreak) {
	t.Helper()
	res, err := arrivalBreakGraph().RunCode(context.Background(), arrivalBreakDesc(t), starts, WithTestCode)
	require.NoError(t, err)
	nodes, breaks := slices.Clone(res.Nodes), slices.Clone(res.Breaks)
	slices.Sort(nodes)
	slices.SortFunc(breaks, func(x, y ResBreak) int { return int(x.At) - int(y.At) })
	return nodes, breaks
}

// TestArrivalBreak_onlyWhereARaiseArrives: Q's call of N has the row of a raise with no route, and N never raises:
// no path arrives over the row, and the answer has no break. The path enters N and returns to Q.
func TestArrivalBreak_onlyWhereARaiseArrives(t *testing.T) {
	t.Parallel()
	nodes, breaks := arrivalBreakRun(t, abQCall)
	require.Empty(t, breaks)
	require.Equal(t, nodeSet(abQCall, abQNext, abNEntry, abNRet), nodes)
}

// TestArrivalBreak_perSite: D's raise leaves through the site that entered D. Through R's call it goes to R's
// catcher and no break stands; through U's call it arrives at the call with no route, the break stands there, and
// the path goes on only where D returns. Asked from both calls at once, the break is U's call's alone.
func TestArrivalBreak_perSite(t *testing.T) {
	t.Parallel()
	nodes, breaks := arrivalBreakRun(t, abRCall)
	require.Empty(t, breaks)
	require.Equal(t, nodeSet(abRCall, abRCatch, abRNext, abDEntry, abDRaise, abDRet, abDExit), nodes)

	nodes, breaks = arrivalBreakRun(t, abUCall)
	require.Equal(t, []ResBreak{noRoute(abUCall)}, breaks)
	require.Equal(t, nodeSet(abUCall, abUNext, abDEntry, abDRaise, abDRet, abDExit), nodes)

	nodes, breaks = arrivalBreakRun(t, abRCall, abUCall)
	require.Equal(t, []ResBreak{noRoute(abUCall)}, breaks)
	require.Equal(t, nodeSet(abRCall, abRCatch, abRNext, abUCall, abUNext, abDEntry, abDRaise, abDRet, abDExit), nodes)
}

// TestArrivalBreak_siteEnteredAfterTheExit: F's second call of D is reached only from the catcher of its first, so
// it enters D after D's exit block was left: the raise's rows are taken again for the new site, and the break
// stands at the second call. G has the two sites the other way round: the break stands at its first call, and the
// raise through its second goes to the catcher.
func TestArrivalBreak_siteEnteredAfterTheExit(t *testing.T) {
	t.Parallel()
	nodes, breaks := arrivalBreakRun(t, abFCall)
	require.Equal(t, []ResBreak{noRoute(abFAgain)}, breaks)
	require.Equal(t, nodeSet(abDEntry, abDRaise, abDRet, abDExit, abFCall, abFCatch, abFAgain, abFNext), nodes)

	nodes, breaks = arrivalBreakRun(t, abGCall)
	require.Equal(t, []ResBreak{noRoute(abGCall)}, breaks)
	require.Equal(t, nodeSet(abDEntry, abDRaise, abDRet, abDExit, abGCall, abGNext, abGAgain, abGCatch, abGEnd), nodes)
}

// TestArrivalBreak_anyOrderOfSites: the answer from the calls of D and N is the same whatever order they are
// entered in: the breaks at the three calls a raise of D arrives at with no route (U's, F's second, G's first),
// none at Q's call, none at a routed one.
func TestArrivalBreak_anyOrderOfSites(t *testing.T) {
	t.Parallel()
	starts := []uint32{abRCall, abUCall, abQCall, abFCall, abGCall}
	wantBreaks := []ResBreak{noRoute(abUCall), noRoute(abFAgain), noRoute(abGCall)} // by node
	wantNodes := nodeSet(abRCall, abRCatch, abRNext, abUCall, abUNext, abDEntry, abDRaise, abDRet, abDExit, abQCall, abQNext,
		abNEntry, abNRet, abFCall, abFCatch, abFAgain, abFNext, abGCall, abGNext, abGAgain, abGCatch, abGEnd)
	orders := 0
	var each func(k int)
	each = func(k int) {
		if k == len(starts) {
			orders++
			nodes, breaks := arrivalBreakRun(t, starts...)
			require.Equal(t, wantBreaks, breaks, "starts in order %v", starts)
			require.Equal(t, wantNodes, nodes, "starts in order %v", starts)
			return
		}
		for i := k; i < len(starts); i++ {
			starts[k], starts[i] = starts[i], starts[k]
			each(k + 1)
			starts[k], starts[i] = starts[i], starts[k]
		}
	}
	each(0)
	require.Equal(t, 120, orders)
}

// TestArrivalBreak_fromTheStartsOwnFunction: the path starts inside E, on the side that raises. The raise leaves E
// into its caller V, where no row routes it: the break stands at V's call and the path stops there. It does not go
// on from the call as a return would: V's op after the call, which only E's return reaches, is not in the answer.
func TestArrivalBreak_fromTheStartsOwnFunction(t *testing.T) {
	t.Parallel()
	nodes, breaks := arrivalBreakRun(t, abEStart)
	require.Equal(t, []ResBreak{noRoute(abVCall)}, breaks)
	require.Equal(t, nodeSet(abVCall, abEStart, abERaise, abEX), nodes)
}

// ownBreakQuery is a follow whose return rule over the rows of a raise with no route states brk as its break.
func ownBreakQuery(brk string) []byte {
	return []byte(`{"name": "test-own-arrival-break", "ask": "follow", "direction": "forward", "matchSites": true,
		"rules": [{"via": "control flow", "family": "cflow", "adj": "out"},
			{"via": "call", "family": "cflow-call", "adj": "out", "label": "push"},
			{"via": "return", "family": "cflow-ret", "adj": "out", "edge": {"aux": ["raise-out"]}},
			{"via": "return", "family": "cflow-ret", "adj": "out", "edge": {"aux": ["return", "raise"]}, "label": "pop"},
			{"via": "no route", "family": "cflow-ret", "adj": "out", "edge": {"aux": ["raise-unrouted"]}, "label": "pop", "break": ` + brk + `}]}`)
}

// TestArrivalBreak_theRuleStatesIt: the break a rule's step records where it arrives is the rule's own: its kind,
// reason and detail, at the node arrived at, with nothing stored past it. A rule's break states its kind, a reason
// of the vocabulary if any, and nothing a break rule tests a node by.
func TestArrivalBreak_theRuleStatesIt(t *testing.T) {
	t.Parallel()
	d, err := UserQuery(ownBreakQuery(`{"kind": "open_caller_set", "reason": "OutsideCode", "detail": "stated by the rule"}`))
	require.NoError(t, err)
	res, err := arrivalBreakGraph().RunCode(context.Background(), d, []uint32{abUCall}, WithTestCode)
	require.NoError(t, err)
	require.Equal(t, []ResBreak{{At: abUCall, Kind: "open_caller_set", Reason: model.ReasonOutsideCode, Detail: "stated by the rule",
		Paths: 1, Far: abUCall, NoneStored: true}}, res.Breaks)

	for _, bad := range []struct{ brk, why string }{
		{`{"reason": "OutsideCode"}`, `rule "no route" break: kind is required`},
		{`{"kind": "open_caller_set", "reason": "NoSuchReason"}`, `rule "no route" break: unknown reason "NoSuchReason"`},
		{`{"kind": "open_caller_set", "when": {"kinds": ["value"]}}`, `unknown field "when"`},
	} {
		_, err := UserQuery(ownBreakQuery(bad.brk))
		require.ErrorContains(t, err, bad.why, bad.brk)
	}
}

// TestArrivalBreak_tabulatedPerSite: one tabulation of the question from R's call and from U's call, each start's
// answer the answer its own run gives. D's facts are expanded once for both, and the break of D's raise at U's
// call is U's call's alone: R's answer, which reaches the same facts of D, has no break, whichever of the two is
// tabulated first (the first to enter D leaves its exit block; the second takes the rows again for its own site).
func TestArrivalBreak_tabulatedPerSite(t *testing.T) {
	t.Parallel()
	for _, starts := range [][][]uint32{{{abRCall}, {abUCall}}, {{abUCall}, {abRCall}}} {
		answers, _, _, err := arrivalBreakGraph().wholeTab(context.Background(), arrivalBreakDesc(t), starts, func(ResBreak) bool { return true }, nil)
		require.NoError(t, err)
		for i, ss := range starts {
			want := map[uint32]bool{}
			if ss[0] == abUCall {
				want[abUCall] = true
			}
			require.Equal(t, want, answers[i].ruled.m, "the breaks from %v, tabulated in order %v", ss, starts)
			require.False(t, answers[i].open.open)
			require.False(t, answers[i].pend)
		}
	}
}
