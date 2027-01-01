package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCallee_newerGoCallsBack: a function of Go's library that calls a method of its argument back runs it in a project of a newer Go
// too: the call lists the method, and is complete.
func TestCallee_newerGoCallsBack(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"1.22", "1.99"} {
		rd := languageReader(t, "go", map[string]string{"go.mod": "module m\n\ngo " + version + "\n", "a.go": `package m

import "encoding/json"

type T struct{}

func (*T) UnmarshalJSON(b []byte) error { return nil }

func F(b []byte, t *T) error { return json.Unmarshal(b, t) }
`})
		var got struct {
			Ops struct {
				Rows []struct {
					Callee         []struct{ Name string }
					CalleeComplete bool
					CalleeGaps     []struct{ Reason, Read string }
				}
			}
		}
		askGQL(t.Context(), t, rd, newSession(t), `{ ops(op: [Call], owner: "F") { rows { callee { name } calleeComplete calleeGaps { reason read } } } }`, &got)
		require.Len(t, got.Ops.Rows, 1, version)
		r := got.Ops.Rows[0]
		require.Empty(t, r.CalleeGaps, version)
		require.True(t, r.CalleeComplete, version)
		require.Contains(t, r.Callee, struct{ Name string }{"m.T.UnmarshalJSON"}, version)
	}
}
