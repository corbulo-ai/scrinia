package gql_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// ownedOps counts the operations that the questions for what functions own answer with.
type ownedOps struct {
	query.Reader
	nodes int
}

func (r *ownedOps) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	s, err := r.Reader.Run(ctx, w)
	if err == nil && strings.Contains(string(w.Text), `"via":"owns"`) {
		for i := range s.Nodes {
			if s.Nodes[i].Kind == "value" {
				r.nodes++
			}
		}
	}
	return s, err
}

// Of the functions of an answer only the operations that the list asks for are read, not all that they own: an answer may hold most
// of the program. By hand from groupsProgram: both makes three calls.
func TestWithin_readsOnlyTheOperationsAsked(t *testing.T) {
	t.Parallel()
	rd := &ownedOps{Reader: pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": groupsProgram}).Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	ask := func(doc string) (places []string, complete bool) {
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Ops struct {
					Complete bool
					Rows     []struct{ Place string }
				}
			}
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		for _, r := range answer.Data.Ops.Rows {
			places = append(places, r.Place)
		}
		return places, answer.Data.Ops.Complete
	}
	ask(`{ functions(named: "both") { answer total } }`)
	within, complete := ask(`{ ops(within: "a1", op: [Call]) { complete rows { place } } }`)
	require.Len(t, within, 3)
	require.Equal(t, 3, rd.nodes)
	of, all := ask(`{ ops(owner: "both", op: [Call]) { complete rows { place } } }`)
	require.Equal(t, of, within)
	require.Equal(t, all, complete)

	rd.nodes = 0
	every, _ := ask(`{ ops(within: "a1") { complete rows(first: 100) { place } } }`)
	require.Greater(t, len(every), 3)
}
