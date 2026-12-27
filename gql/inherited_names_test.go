package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// inheritedCallers answers which functions call a get of a type named …Kid, among n such types, and how many reader
// queries that took. Each NKid has get and getAll from a type of its own: from NBase, two types up, or where N is even
// from NMid between them, which declares get again.
func inheritedCallers(t *testing.T, n int) (callers []string, queries int) {
	t.Helper()
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		again := ""
		if i%2 == 0 {
			again = fmt.Sprintf("func (K%dMid) get() int { return 2 }\n", i)
		}
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

type K%[1]dBase struct{}
type K%[1]dMid struct{ K%[1]dBase }
type K%[1]dKid struct{ K%[1]dMid }

func (K%[1]dBase) get() int    { return 1 }
func (K%[1]dBase) getAll() int { return 1 }
%[2]s
func ofKid%[1]d(k K%[1]dKid) int    { return k.get() }
func allOfKid%[1]d(k K%[1]dKid) int { return k.getAll() }
func ofBase%[1]d(b K%[1]dBase) int  { return b.get() }
`, i, again)
	}
	rd := &countingReader{Reader: pinned(t, files).Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ functions(calls: ["Kid.get"], match: Contains) { complete rows(first: 1000) { name } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Functions struct {
				Complete bool
				Rows     []struct{ Name string }
			}
		}
		Errors []json.RawMessage
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.True(t, answer.Data.Functions.Complete, out)
	for _, r := range answer.Data.Functions.Rows {
		callers = append(callers, r.Name[strings.LastIndex(r.Name, ".")+1:])
	}
	slices.Sort(callers)
	return callers, rd.queries
}

// TestInheritedNames_queriesDoNotGrowWithTypes: a name that many types have from a base is resolved in the same reader
// queries however many types those are, and each type has the function of the first type up its own bases that declares
// it: a call of the base's own is one of the function asked only where no type between them declares it again.
func TestInheritedNames_queriesDoNotGrowWithTypes(t *testing.T) {
	t.Parallel()
	want := func(n int) []string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf("ofKid%d", i), fmt.Sprintf("allOfKid%d", i))
			if i%2 == 1 {
				out = append(out, fmt.Sprintf("ofBase%d", i))
			}
		}
		slices.Sort(out)
		return out
	}
	small, few := inheritedCallers(t, 2)
	large, many := inheritedCallers(t, 50)
	require.Equal(t, want(2), small)
	require.Equal(t, want(50), large)
	require.Equal(t, few, many, "reader queries: %d for 2 types, %d for 50", few, many)
}
