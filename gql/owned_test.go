package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// findCounter counts the finds a document runs over the whole generation (a written find, which takes no start
// node): each tests every node of its kinds, which the engine's counters (facts expanded, edge rows scanned) do not
// count.
type findCounter struct {
	query.Reader
	finds int
}

func (c *findCounter) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if strings.Contains(string(w.Text), `"ask":"find"`) {
		c.finds++
	}
	return c.Reader.Run(ctx, w)
}

// ownedFiles are n files, each with a function F<i> holding a loop, a switch, calls and returns.
func ownedFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

// G%[1]d answers %[1]d.
func G%[1]d() int { return %[1]d }

// F%[1]d sums and switches.
func F%[1]d(xs []int) int {
	s := 0
	for _, x := range xs {
		switch x {
		case 0:
			return G%[1]d()
		default:
			s += x
		}
	}
	return s + G%[1]d()
}
`, i)
	}
	return files
}

// rowWork is what a page of rows F<i> spends on field beyond the page asked without it: the finds it runs over the
// whole generation and the engine work its queries report (facts expanded, edge rows scanned, nodes answered); and
// each row's field answer by function name.
func rowWork(t *testing.T, pin *held.Pin, rows int, field string) (int, int64, map[string]string) {
	t.Helper()
	ask := func(doc string) (int, int64, string) {
		rd := &findCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		own := &collect{}
		out, err := gql.Run(held.ObserveQueries(context.Background(), own), gql.Config{Reader: rd, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		own.mu.Lock()
		defer own.mu.Unlock()
		var w int64
		for _, e := range own.events {
			if e.Kind == indexer.EventQueryAnswered {
				w += e.Query.Expanded + e.Query.Scanned + int64(e.Query.Nodes)
			}
		}
		return rd.finds, w, out
	}
	page := fmt.Sprintf(`{ functions(named: "F*") { rows(first: %d) { name %%s } } }`, rows)
	baseFinds, baseWork, _ := ask(fmt.Sprintf(page, ""))
	finds, work, out := ask(fmt.Sprintf(page, field))
	var answer struct {
		Data struct {
			Functions struct {
				Rows []map[string]json.RawMessage `json:"rows"`
			} `json:"functions"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Len(t, answer.Data.Functions.Rows, rows, out)
	got := map[string]string{}
	key := strings.Fields(field)[0]
	if i := strings.Index(key, "("); i > 0 {
		key = key[:i]
	}
	for _, r := range answer.Data.Functions.Rows {
		var name string
		require.NoError(t, json.Unmarshal(r["name"], &name))
		got[name] = string(r[key])
	}
	return finds - baseFinds, work - baseWork, got
}

// TestFunctionOps_costIsAnswerNotGraph: a page of functions answers each row's operations, regions and exits from
// the row's own node (one hop of owns), never by a find over every value or block of the generation by the owner's
// name (Function.ops on EF: 26 s for 25 rows). A page runs no find per row, and the work of its rows' answers does not
// grow with the generation. Each row's answer is the function's own, the one a document asking that function alone
// answers.
func TestFunctionOps_costIsAnswerNotGraph(t *testing.T) {
	t.Parallel()
	small, large := pinned(t, ownedFiles(30)), pinned(t, ownedFiles(120))
	for _, field := range []string{
		"ops { total rows(first: 1000) { place op } }",
		"ops(op: [Call]) { total rows(first: 1000) { place } }",
		"regions { total rows(first: 1000) { id region hasDefault } }",
		"regions(kind: [Switch]) { total rows(first: 1000) { id } }",
		"exits { total rows(first: 1000) { id exit } }",
		"exits(kind: [Return]) { total rows(first: 1000) { id } }",
	} {
		fewFinds, smallWork, smallAnswers := rowWork(t, small, 5, field)
		manyFinds, _, _ := rowWork(t, small, 25, field)
		require.Equal(t, fewFinds, manyFinds, "%s: finds over the generation: %d for 5 rows, %d for 25", field, fewFinds, manyFinds)
		_, largeWork, _ := rowWork(t, large, 5, field)
		require.Positive(t, smallWork, field)
		require.LessOrEqual(t, largeWork, smallWork, "%s: engine work %d on 30 files, %d on 120", field, smallWork, largeWork)

		key := strings.Fields(field)[0]
		if i := strings.Index(key, "("); i > 0 {
			key = key[:i]
		}
		for name, got := range smallAnswers {
			require.NotContains(t, got, `"total":0`, "%s of %s", field, name)
			sess, err := gql.OpenSession("")
			require.NoError(t, err)
			out, err := gql.Run(context.Background(), gql.Config{Pin: small, Session: sess},
				fmt.Sprintf(`{ function(name: %q) { function { %s } } }`, name, field), gql.JSON)
			require.NoError(t, err, out)
			var alone struct {
				Data struct {
					Function struct {
						Function map[string]json.RawMessage `json:"function"`
					} `json:"function"`
				} `json:"data"`
			}
			require.NoError(t, json.Unmarshal([]byte(out), &alone), out)
			require.JSONEq(t, string(alone.Data.Function.Function[key]), got, "%s of %s", field, name)
		}
	}
}

// TestFileFunctions_hopFromTheFile: a page of files answers each file's functions by one hop of in-file from the file
// node, never by a find over every callable by the file's path: the page runs no find per row. Each file declares its
// own two functions.
func TestFileFunctions_hopFromTheFile(t *testing.T) {
	t.Parallel()
	pin := pinned(t, ownedFiles(30))
	page := func(rows int) (int, []byte) {
		rd := &findCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
			fmt.Sprintf(`{ files { rows(first: %d) { path functions { total rows { name } } } } }`, rows), gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		return rd.finds, []byte(out)
	}
	few, _ := page(5)
	many, out := page(25)
	require.Equal(t, few, many, "finds over the generation: %d for 5 files, %d for 25", few, many)
	var answer struct {
		Data struct {
			Files struct {
				Rows []struct {
					Path      string `json:"path"`
					Functions struct {
						Total int `json:"total"`
						Rows  []struct {
							Name string `json:"name"`
						} `json:"rows"`
					} `json:"functions"`
				} `json:"rows"`
			} `json:"files"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(out, &answer), string(out))
	require.Len(t, answer.Data.Files.Rows, 25, string(out))
	for _, f := range answer.Data.Files.Rows {
		if f.Path == "go.mod" {
			require.Zero(t, f.Functions.Total)
			continue
		}
		var i int
		_, err := fmt.Sscanf(f.Path, "f%03d.go", &i)
		require.NoError(t, err, f.Path)
		var got []string
		for _, r := range f.Functions.Rows {
			got = append(got, r.Name)
		}
		require.ElementsMatch(t, []string{fmt.Sprintf("example.com/m.F%d", i), fmt.Sprintf("example.com/m.G%d", i)}, got, f.Path)
		require.Equal(t, 2, f.Functions.Total, f.Path)
	}
}
