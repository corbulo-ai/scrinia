package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestFunctionThen_before: the paths of a function's then begin at its entry, and before ends each at the first operation it
// names. What acts on the same object is refused there: the paths start at no operation.
func TestFunctionThen_before(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "a.go": `package main

func ask()    {}
func change() {}

func bare()             { change() }
func asked()            { ask(); change() }
func perhaps(sure bool) {
	if !sure {
		ask()
	}
	change()
}

func main() { bare(); asked(); perhaps(true) }
`})
	for fn, want := range map[string]string{"bare": "Holds", "asked": "Refuted", "perhaps": "Holds"} {
		var d struct {
			Functions gqlRows[struct {
				Then struct {
					Result string `json:"result"`
				} `json:"then"`
			}] `json:"functions"`
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ functions(named: "`+fn+`", match: EndsWith) { rows {
			then(callee: ["change"], claim: SomePath, before: {callee: ["ask"]}) { result } } } }`, &d)
		require.Len(t, d.Functions.Rows, 1)
		require.Equal(t, want, d.Functions.Rows[0].Then.Result, fn)
	}
	out, err := gql.Run(t.Context(), gql.Config{Reader: rd, Session: newSession(t)},
		`{ functions(named: "asked") { rows { then(callee: ["change"], claim: SomePath, before: {callee: ["ask"], same: Subject}) { result } } } }`, gql.JSON)
	require.NoError(t, err)
	require.Contains(t, out, "a function's paths start at none")
}
