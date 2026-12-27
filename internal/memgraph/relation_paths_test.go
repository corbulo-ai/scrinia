package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCtxSteps(t *testing.T) {
	t.Parallel()
	push := ResEdge{From: 1, To: 2, Via: "push"}
	pop := ResEdge{From: 3, To: 4, Via: "pop"}
	plain := ResEdge{From: 5, To: 6, Via: "plain"}
	res := &Result{Crossings: map[ResEdge]*Crossing{push: {Sites: []uint32{10, 11}}, pop: {Pop: true, Sites: []uint32{10, 12}}}}
	require.Equal(t, [][]uint32{{9}}, ctxSteps(res, &plain, []uint32{9}))
	require.Equal(t, [][]uint32{{10}, {11}}, ctxSteps(res, &push, nil))
	require.Equal(t, [][]uint32{{}}, ctxSteps(res, &pop, []uint32{10}), "a pop through the entered site")
	require.Empty(t, ctxSteps(res, &pop, []uint32{11}), "a pop through another site than the entered one")
	require.Empty(t, ctxSteps(res, &pop, nil), "no pop from the start's own callable")
}
