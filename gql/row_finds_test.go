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
	"github.com/corbulo-ai/scrinia/internal/query"
)

// testedFiles are n files, each with G<i>, F<i> calling it, and a test TestF<i> calling F<i>.
func testedFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

// G%[1]d answers %[1]d.
func G%[1]d() int { return %[1]d }

// F%[1]d calls G%[1]d.
func F%[1]d() int { return G%[1]d() + 1 }
`, i)
		files[fmt.Sprintf("f%03d_test.go", i)] = fmt.Sprintf(`package m

import "testing"

func TestF%[1]d(t *testing.T) {
	if F%[1]d() == 0 {
		t.Fatal("zero")
	}
}
`, i)
	}
	return files
}

// rowNames asks field (a function list) of a page of rows functions named pattern, and answers the finds over the
// whole generation the document ran and each row's list of names.
func rowNames(t *testing.T, pin *held.Pin, pattern string, rows int, field string) (int, map[string][]string) {
	t.Helper()
	rd := &findCounter{Reader: pin.Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		fmt.Sprintf(`{ functions(named: %q, tests: true) { rows(first: %d) { name list: %s { total rows(first: 1000) { name } } } } }`,
			pattern, rows, field), gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	var answer struct {
		Data struct {
			Functions struct {
				Rows []struct {
					Name string `json:"name"`
					List struct {
						Total int `json:"total"`
						Rows  []struct {
							Name string `json:"name"`
						} `json:"rows"`
					} `json:"list"`
				} `json:"rows"`
			} `json:"functions"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Len(t, answer.Data.Functions.Rows, rows, out)
	got := map[string][]string{}
	for _, r := range answer.Data.Functions.Rows {
		names := []string{}
		for _, x := range r.List.Rows {
			names = append(names, x.Name)
		}
		require.Len(t, names, r.List.Total, r.Name)
		got[r.Name] = names
	}
	return rd.finds, got
}

// index is the number in name example.com/m.<letters><i>.
func index(t *testing.T, name string) int {
	t.Helper()
	var i int
	for k := len(name) - 1; k >= 0; k-- {
		if name[k] < '0' || name[k] > '9' {
			_, err := fmt.Sscanf(name[k+1:], "%d", &i)
			require.NoError(t, err, name)
			return i
		}
	}
	t.Fatalf("no number in %s", name)
	return 0
}

// TestTransitiveCallers_noFindPerRow: a page of functions answers each row's transitive callers from the row's own
// node (the stored transitive-callers follow, less the row itself by its handle), never by a find of the function
// by its name per row (0.08 s per row). G<i>'s callers are F<i>, and with tests TestF<i>.
func TestTransitiveCallers_noFindPerRow(t *testing.T) {
	t.Parallel()
	pin := pinned(t, testedFiles(30))
	for _, c := range []struct {
		field string
		want  func(i int) []string
	}{
		{"transitiveCallers", func(i int) []string { return []string{fmt.Sprintf("example.com/m.F%d", i)} }},
		{"transitiveCallers(tests: true)", func(i int) []string {
			return []string{fmt.Sprintf("example.com/m.F%d", i), fmt.Sprintf("example.com/m.TestF%d", i)}
		}},
	} {
		few, _ := rowNames(t, pin, "G*", 5, c.field)
		many, got := rowNames(t, pin, "G*", 25, c.field)
		require.Equal(t, few, many, "%s: finds over the generation: %d for 5 rows, %d for 25", c.field, few, many)
		for name, callers := range got {
			require.ElementsMatch(t, c.want(index(t, name)), callers, "%s of %s", c.field, name)
		}
	}
}

// TestTestedBy_noFindPerRow: a page of functions answers each row's tests with the row itself named by its handle
// (where it is untested, its gap), never by a find of the function by its name per row. F<i> and G<i> are tested by
// TestF<i>.
func TestTestedBy_noFindPerRow(t *testing.T) {
	t.Parallel()
	pin := pinned(t, testedFiles(30))
	// whether every test's calls are known is decided once per generation, by the first document asking it:
	// asked here, before the finds a page makes are counted
	rowNames(t, pin, "F*", 1, "testedBy")
	for _, pattern := range []string{"F*", "G*"} {
		few, _ := rowNames(t, pin, pattern, 5, "testedBy")
		many, got := rowNames(t, pin, pattern, 25, "testedBy")
		require.Equal(t, few, many, "%s: finds over the generation: %d for 5 rows, %d for 25", pattern, few, many)
		for name, tests := range got {
			require.Equal(t, []string{fmt.Sprintf("example.com/m.TestF%d", index(t, name))}, tests, "testedBy of %s", name)
		}
	}
}

// startCounter counts the start nodes of the follows a document runs: a follow from every test of the repository
// per row is one start per test, work growing with the generation per row.
type startCounter struct {
	query.Reader
	starts int
}

func (c *startCounter) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	if strings.Contains(string(w.Text), `"ask":"follow"`) {
		c.starts += len(w.Starts)
	}
	return c.Reader.Run(ctx, w)
}

// TestTestedBy_onePassPerRow: a function whose callers are all known (unexported: no code outside names it) answers
// its tests from its own transitive callers (one follow from the row), never from a calls walk from every test of the
// repository per row. On 30 and 120 files, a page of 5 rows starts its follows from the same number of nodes; g<i>
// is tested by TestF<i> (through f<i>), completely.
func TestTestedBy_onePassPerRow(t *testing.T) {
	t.Parallel()
	page := func(n int) (int, string) {
		files := testedFiles(n)
		for name, src := range files {
			// g<i> and f<i> unexported: their caller sets are closed
			files[name] = strings.NewReplacer("func G", "func g", "func F", "func f", "return G", "return g", "if F", "if f", "// G", "// g", "// F", "// f", "calls G", "calls g").Replace(src)
		}
		pin := pinned(t, files)
		rd := &startCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
			`{ functions(named: "g*") { rows(first: 5) { name list: testedBy { total complete rows(first: 1000) { name } } } } }`, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		return rd.starts, out
	}
	small, _ := page(30)
	large, out := page(120)
	require.Equal(t, small, large, "start nodes of a page's follows: %d on 30 files, %d on 120", small, large)
	require.NotContains(t, out, `"complete":false`, out)
	got := rowNamesOf(t, out)
	require.Len(t, got, 5)
	for name, tests := range got {
		require.Equal(t, []string{fmt.Sprintf("example.com/m.TestF%d", index(t, name))}, tests, "testedBy of %s", name)
	}
}

// TestFunctionOpsEffect_languageFromTheRow: a page of functions asking their operations by effect reads each row's
// language (whose catalogue's coverage the answer states) off the row's own node, never by a find of the function by
// its name per row. Every row is Go's, so each states Go's coverage of the effect alike.
func TestFunctionOpsEffect_languageFromTheRow(t *testing.T) {
	t.Parallel()
	pin := pinned(t, testedFiles(30))
	page := func(rows int) (int, string) {
		rd := &findCounter{Reader: pin.Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
			fmt.Sprintf(`{ functions(named: "F*") { rows(first: %d) { name ops(effect: [Log, Store]) { total gaps { kind reason read } } } } }`, rows), gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		return rd.finds, out
	}
	few, _ := page(5)
	many, out := page(25)
	require.Equal(t, few, many, "finds over the generation: %d for 5 rows, %d for 25", few, many)
	var answer struct {
		Data struct {
			Functions struct {
				Rows []struct {
					Name string          `json:"name"`
					Ops  json.RawMessage `json:"ops"`
				} `json:"rows"`
			} `json:"functions"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Len(t, answer.Data.Functions.Rows, 25, out)
	first := string(answer.Data.Functions.Rows[0].Ops)
	for _, r := range answer.Data.Functions.Rows {
		require.JSONEq(t, first, string(r.Ops), r.Name)
	}
	t.Log(first)
}

// coversAllocs are the allocations a page of 5 tests spends on their covers beyond the page asked without it, on a
// generation of testedFiles(n); and each test's covered functions.
func coversAllocs(t *testing.T, n int) (float64, map[string][]string) {
	t.Helper()
	pin := pinned(t, testedFiles(n))
	run := func(field string) string {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
			fmt.Sprintf(`{ functions(named: "TestF*", tests: true) { rows(first: 5) { name %s } } }`, field), gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`, out)
		return out
	}
	field := "list: covers { total complete rows(first: 1000) { name } }"
	base := testing.AllocsPerRun(3, func() { run("") })
	with := testing.AllocsPerRun(3, func() { run(field) })
	out := run(field)
	require.NotContains(t, out, `"complete":false`, out)
	return with - base, rowNamesOf(t, out)
}

// rowNamesOf is each row's list of names in a page answered as rowNames reads it.
func rowNamesOf(t *testing.T, out string) map[string][]string {
	t.Helper()
	var answer struct {
		Data struct {
			Functions struct {
				Rows []struct {
					Name string `json:"name"`
					List struct {
						Rows []struct {
							Name string `json:"name"`
						} `json:"rows"`
					} `json:"list"`
				} `json:"rows"`
			} `json:"functions"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	got := map[string][]string{}
	for _, r := range answer.Data.Functions.Rows {
		names := []string{}
		for _, x := range r.List.Rows {
			names = append(names, x.Name)
		}
		got[r.Name] = names
	}
	return got
}

// TestCovers_workIsTheTestsWalk: a page of tests answers each test's covered production functions from its own
// complete calls walk kept to production code, never by intersecting it with the find of every production function
// (an intersection reads both inputs whole: per row, work growing with the generation). TestF<i> covers F<i> and
// G<i>, completely.
func TestCovers_workIsTheTestsWalk(t *testing.T) {
	small, got := coversAllocs(t, 30)
	large, _ := coversAllocs(t, 120)
	require.Positive(t, small)
	require.Less(t, large, 1.25*small, "allocations of 5 rows' covers: %.0f on 30 files, %.0f on 120", small, large)
	require.Len(t, got, 5)
	for name, covered := range got {
		i := index(t, name)
		require.ElementsMatch(t, []string{fmt.Sprintf("example.com/m.F%d", i), fmt.Sprintf("example.com/m.G%d", i)}, covered, name)
	}
}
