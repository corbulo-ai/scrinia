package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// leadsTo gives in one list what transitiveCallers gives for each function, with the functions themselves: over every pair of
// functions of a program with straight calls, a cycle, an interface and function values.
func TestFunctions_leadsTo(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": groupsProgram})
	type list struct {
		Complete bool
		Rows     []struct {
			Name, StableKey   string
			TransitiveCallers *struct {
				Complete bool
				Rows     []struct{ Name string }
			}
		}
	}
	ask := func(doc string) map[string]list {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: pin.Internal().Reader, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var answer struct{ Data map[string]list }
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		return answer.Data
	}
	each := ask(`{ all: functions(in: "m.go", tests: true) { complete rows(first: 100) { name stableKey transitiveCallers(tests: true) { complete rows(first: 100) { name } } } } }`)["all"].Rows
	require.Greater(t, len(each), 10)
	longest := 0
	for i, f := range each {
		for _, g := range each[i:] {
			want, complete := []string{}, true
			for _, to := range each {
				if to.Name == f.Name || to.Name == g.Name {
					want = append(want, to.Name)
					complete = complete && to.TransitiveCallers.Complete
					for _, by := range to.TransitiveCallers.Rows {
						want = append(want, by.Name)
					}
				}
			}
			slices.Sort(want)
			want = slices.Compact(want)
			got := ask(fmt.Sprintf(`{ to: functions(leadsTo: [%q, %q], tests: true) { complete rows(first: 100) { name } } }`, f.StableKey, g.StableKey))["to"]
			var names []string
			for _, r := range got.Rows {
				names = append(names, r.Name)
			}
			slices.Sort(names)
			require.Equal(t, want, names, "%s, %s", f.Name, g.Name)
			require.Equal(t, complete, got.Complete, "%s, %s", f.Name, g.Name)
			longest = max(longest, len(names))
		}
	}
	require.Greater(t, longest, 5)
}

func TestFunctions_leadsToRefusesWhatIsNoKey(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, _ := gql.Run(context.Background(), gql.Config{Reader: pin.Internal().Reader, Session: sess}, `{ functions(leadsTo: ["example.com/m.F"]) { total } }`, gql.JSON)
	require.Contains(t, out, `no function has the stableKey \"example.com/m.F\"`)
}
