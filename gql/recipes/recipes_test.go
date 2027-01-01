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

// TestFind_readBeforeCheck: a value read too early, and one that changed since it was checked, are one question of order.
func TestFind_readBeforeCheck(t *testing.T) {
	for _, asked := range []string{"is the data loaded before the permission check", "state read before the check", "toctou"} {
		found, err := recipes.Find(asked)
		require.NoError(t, err)
		require.NotEmpty(t, found, asked)
		require.Equal(t, "read-before-check", found[0].Name, asked)
	}
}

// TestFind: a question in one's own words finds the recipe that answers it first.
func TestFind(t *testing.T) {
	for asked, want := range map[string]string{
		"nested-locks": "nested-locks",
		"who uses this struct and under which lock":  "shared-type",
		"find races in a shared store":               "shared-type",
		"who changes the fields of this cache":       "shared-type",
		"can a request crash the server":             "panics",
		"denial of service":                          "panics",
		"which panic can an attacker reach":          "panics",
		"deadlock with itself":                       "self-lock",
		"same lock taken twice":                      "self-lock",
		"can two locks deadlock":                     "nested-locks",
		"take a mutex while already holding another": "nested-locks",
		"file or network calls while a lock is held": "work-under-lock",
		"reentrancy":                                          "contract-calls",
		"http calls without a timeout":                        "waits",
		"what could hang or get stuck":                        "missing-limits",
		"reliability problems":                                "missing-limits",
		"which tables does deleting a user change":            "table-writes",
		"compare the tables of the three drivers":             "tables-by-function",
		"who calls this":                                      "callers",
		"goroutine leak or panic":                             "goroutines",
		"our own implementation is not passed to the library": "library-default-left",
		"where does the framework still use its default":      "library-default-left",
		"unused code":                                         "unused",
		"is the renamed file synced":                          "durable-files",
		"environment variables":                               "settings",
		"sql injection":                                       "injection",
		"who can call each solidity function as owner":        "contract-callers",
		"grep for a url in the code":                          "text-search",
		"pinned github actions":                               "ci",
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
