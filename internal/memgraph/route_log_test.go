package memgraph

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestRouteCountLeavesRange: a state whose count of steps does not fit its number is not told, whichever step takes it
// past, and neither is any state reached from it: a wrapped count added into a later return would read as a length.
func TestRouteCountLeavesRange(t *testing.T) {
	t.Parallel()
	inner := entryKey{node: 7}
	// a caller's state of callerSteps, a callee entered from it, and a state in there of calleeSteps
	entered := func(callerSteps, calleeSteps int64) *routeLog {
		l := newRouteLog()
		l.add(&run{}, rootEntry, 1)
		l.steps[0].Steps = callerSteps
		l.cur, l.entry, l.edge, l.push = 0, rootEntry, 0, true
		l.last = l.add(&run{}, inner, 2)
		l.enter(rootEntry, 9)
		l.push, l.cur, l.entry, l.edge = false, 1, inner, 1
		l.add(&run{}, inner, 3)
		l.steps[2].Steps = calleeSteps
		return l
	}
	step := func(l *routeLog, from uint32, e entryKey) query.RouteStep {
		l.cur, l.entry, l.edge, l.ret = from, e, 2, nil
		return l.steps[l.add(&run{}, e, 4)]
	}
	leave := func(l *routeLog, from uint32) query.RouteStep {
		l.cur, l.entry, l.edge = from, inner, 3
		l.ret = &returning{exit: from, entry: rootEntry, site: 9}
		return l.steps[l.add(&run{}, rootEntry, 5)]
	}

	l := entered(4, 3)
	require.Equal(t, int64(4), step(l, 2, inner).Steps)
	s := leave(l, 3)
	require.Zero(t, s.Untold)
	require.Equal(t, int64(4+4+2), s.Steps)

	l = entered(4, math.MaxInt64-1)
	require.Zero(t, step(l, 2, inner).Untold, "the largest number")
	require.Equal(t, query.UntoldLength, step(l, 3, inner).Untold, "a plain step past it")
	require.Equal(t, query.UntoldLength, leave(l, 4).Untold, "a return from there")

	require.Equal(t, int64(math.MaxInt64), leave(entered(math.MaxInt64-5, 3), 2).Steps, "a return to the largest number")
	require.Equal(t, query.UntoldLength, leave(entered(math.MaxInt64-4, 3), 2).Untold, "a return past it")
	require.Equal(t, query.UntoldLength, leave(entered(math.MaxInt64, math.MaxInt64), 2).Untold, "a sum that wraps to 0")
}
