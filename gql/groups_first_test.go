package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGroups_first: the largest groups alone, and the text says of how many.
func TestGroups_first(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module app\n\ngo 1.22\n", "a.go": `package app

func one()   {}
func two()   {}
func three() {}

func run() {
	three()
	three()
	three()
	two()
	two()
	one()
}
`})
	type group struct {
		Key   string
		Count int
	}
	var got struct{ Some, All struct{ Groups []group } }
	askHeld(t, h, `{ some: ops(op: [Call]) { groups(by: callee, first: 2) { key count } } all: ops(op: [Call]) { groups(by: callee) { key count } } }`, &got)
	require.Len(t, got.All.Groups, 3)
	require.Equal(t, got.All.Groups[:2], got.Some.Groups)
	require.Equal(t, []int{3, 2}, []int{got.Some.Groups[0].Count, got.Some.Groups[1].Count})
	out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: newSession(t)}, `{ ops(op: [Call]) { groups(by: callee, first: 2) { key count } } }`, gql.Text)
	require.NoError(t, err)
	require.Contains(t, out, "by callee (the largest 2 of 3): ")
}
