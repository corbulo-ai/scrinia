package gql_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestCohorts_absentArgument: calls that pass no such argument are a cohort of their own, and the others are still answered.
func TestCohorts_absentArgument(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "os"

func F() {
	os.Getwd()
	os.Remove(os.Getenv("A"))
	os.Rename("a", os.Getenv("B"))
}
`})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ ops(callee: ["os.Getwd", "os.Remove", "os.Rename"]) { total
		zero: cohorts(along: Origins, argument: 0, target: {callee: "os.Getenv"}) { key count rows { place } }
		one: cohorts(along: Origins, argument: 1, target: {callee: "os.Getenv"}) { key count rows { place } }
		three: cohorts(along: Origins, argument: 3, target: {callee: "os.Getenv"}) { key count } } }`, gql.JSON)
	require.NoError(t, err)
	require.JSONEq(t, `{"data":{"ops":{"total":3,
		"zero":[{"key":"none","count":1,"rows":[{"place":"m.go:8"}]},{"key":"reached","count":1,"rows":[{"place":"m.go:7"}]},{"key":"absent","count":1,"rows":[{"place":"m.go:6"}]}],
		"one":[{"key":"reached","count":1,"rows":[{"place":"m.go:8"}]},{"key":"absent","count":2,"rows":[{"place":"m.go:6"},{"place":"m.go:7"}]}],
		"three":[{"key":"absent","count":3}]}}}`, out)
}
