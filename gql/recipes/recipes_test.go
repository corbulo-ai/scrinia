package recipes_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/recipes"
)

// TestAll: every recipe is a document of the schema, and says how to read its answer.
func TestAll(t *testing.T) {
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	all, err := recipes.All()
	require.NoError(t, err)
	require.Greater(t, len(all), 25)
	for _, r := range all {
		_, errs := gql.LoadDocument(schema, r.Text)
		require.Empty(t, errs, r.Name)
		require.Regexp(t, `\?`, r.Question, r.Name)
		require.Regexp(t, `(?m)^# (read|next|trap): `, r.Text, r.Name)
		require.NotContains(t, r.Text, "# words:", r.Name)
	}
}

// TestFind: a question in one's own words finds the recipe that answers it first.
func TestFind(t *testing.T) {
	for asked, want := range map[string]string{
		"nested-locks":                                 "nested-locks",
		"can two locks deadlock":                       "nested-locks",
		"take a mutex while already holding another":   "nested-locks",
		"file or network calls while a lock is held":   "work-under-lock",
		"reentrancy":                                   "contract-calls",
		"http calls without a timeout":                 "waits",
		"what could hang or get stuck":                 "missing-limits",
		"reliability problems":                         "missing-limits",
		"which tables does deleting a user change":     "table-writes",
		"compare the tables of the three drivers":      "tables-by-function",
		"who calls this":                               "callers",
		"goroutine leak or panic":                      "goroutines",
		"unused code":                                  "unused",
		"is the renamed file synced":                   "durable-files",
		"environment variables":                        "settings",
		"sql injection":                                "injection",
		"who can call each solidity function as owner": "contract-callers",
		"pinned github actions":                        "ci",
	} {
		found, err := recipes.Find(asked)
		require.NoError(t, err)
		require.NotEmpty(t, found, asked)
		require.Equal(t, want, found[0].Name, asked)
	}
	none, err := recipes.Find("zebra")
	require.NoError(t, err)
	require.Empty(t, none)
}
