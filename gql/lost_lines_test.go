package gql_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestGaps_largestLossFirst: an answer about a directory names the longest stretch of lines that were not read first, not the
// one whose file comes first.
func TestGaps_largestLossFirst(t *testing.T) {
	t.Parallel()
	lost := func(n int) string {
		return "export function a() { return 1 }\n) foo ] bar (\n" + strings.Repeat("  } ) ] => x;\n", n)
	}
	pin := pinned(t, map[string]string{"package.json": `{"name": "a"}`, "src/a.ts": lost(0), "src/b.ts": lost(40), "src/c.ts": lost(5),
		"src/d.ts": "export function d() { return 2 }\n"})
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `{ functions(in: "src") { total complete gaps { reason place read } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Functions struct {
				Complete bool
				Gaps     []struct{ Reason, Place, Read string }
			}
		}
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.False(t, answer.Data.Functions.Complete)
	var at []string
	for _, g := range answer.Data.Functions.Gaps {
		at = append(at, strings.Split(g.Place, ":")[0]+" "+g.Read)
	}
	require.Len(t, at, 3, out)
	for i, f := range []string{"src/b.ts", "src/c.ts", "src/a.ts"} {
		require.Contains(t, at[i], f, "%v", at)
	}
}
