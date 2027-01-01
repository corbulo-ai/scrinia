package gql_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// groupsProgram has every sort of way to a call: straight, through a cycle, through an interface, through a function value that
// two callers hand to one function, and none; and a call of which it isn't known what it runs.
const groupsProgram = `package m

import "os"

type store interface{ save() }

type disk struct{}

func (disk) save() { target() }

type memory struct{}

func (memory) save() {}

func target() { _ = os.Getenv("A") }

func straight() { target() }

func round(n int) {
	if n > 0 {
		back(n - 1)
	}
}

func back(n int) {
	round(n)
	straight()
}

func through(s store) { s.save() }

func run(f func()) { f() }

func one() { run(straight) }

func other() { run(nothing) }

func nothing() {}

func both() {
	one()
	other()
	round(2)
}

var hook func()

func open() { hook() }

func Set(f func()) { hook = f }

func main() {
	both()
	through(disk{})
	open()
	nothing()
}
`

// Cohorts write down no more of the ways than what is asked of them. Whatever that is, the cohorts, what each reached and the places
// on its way are the same, and so is what is asked within one.
func TestCohorts_whatIsAskedChangesNothing(t *testing.T) {
	t.Parallel()
	pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": groupsProgram})
	type row struct {
		Place   string   `json:"place"`
		Name    string   `json:"name"`
		Reached *string  `json:"reached"`
		Path    []string `json:"path"`
	}
	type cohort struct {
		Key    string          `json:"key"`
		Count  int             `json:"count"`
		Exact  bool            `json:"exact"`
		Answer string          `json:"answer"`
		Gaps   json.RawMessage `json:"gaps"`
		Rows   []row           `json:"rows"`
	}
	for _, target := range []string{`along: Calls, target: {callee: "target"}`, `along: Calls, target: {effect: [EnvRead]}`, `along: Guards, target: {literal: "0"}`} {
		ask := func(fields string) (cohorts []cohort, within []string) {
			t.Helper()
			sess, err := gql.OpenSession("")
			require.NoError(t, err)
			run := func(doc string, data any) {
				out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, doc, gql.JSON)
				require.NoError(t, err, out)
				answer := struct {
					Data   any
					Errors []any
				}{Data: data}
				require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
				require.Empty(t, answer.Errors, out)
			}
			var data struct{ Functions struct{ Cohorts []cohort } }
			run(`{ functions { cohorts(`+target+`) { key count exact answer `+fields+` } } }`, &data)
			for _, c := range data.Functions.Cohorts {
				var in json.RawMessage
				run(`{ functions(within: "`+c.Answer+`") { total complete gaps { kind reason place } rows(first: 100) { name } } }`, &in)
				within = append(within, string(in))
			}
			return data.Functions.Cohorts, within
		}
		whole, wholeWithin := ask(`gaps { kind reason place at read } rows(first: 100) { place name reached path }`)
		require.NotEmpty(t, whole)
		groups, groupsWithin := ask(`rows(first: 100) { place name reached path }`)
		ends, _ := ask(`rows(first: 100) { place name reached }`)
		require.Equal(t, wholeWithin, groupsWithin, target)
		ways := 0
		for i := range whole {
			whole[i].Gaps = nil
			for j := range whole[i].Rows {
				ways += len(whole[i].Rows[j].Path)
			}
		}
		require.Equal(t, whole, groups, target)
		require.Positive(t, ways, "%s: no way has a place", target)
		for i := range whole {
			for j := range whole[i].Rows {
				whole[i].Rows[j].Path = nil
			}
		}
		require.Equal(t, whole, ends, target)
	}
}
