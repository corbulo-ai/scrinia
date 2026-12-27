package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// countingReader counts the finds of callables a document runs, and every query it asks of the reader.
type countingReader struct {
	query.Reader
	finds         int
	everyCallable int // finds of every callable (no name predicate)
	queries       int // every reader query: a written query, a group, a get, a hop, …
}

func (c *countingReader) Run(ctx context.Context, w query.Written) (*query.Section, error) {
	c.queries++
	if strings.Contains(string(w.Text), `"ask":"find"`) && strings.Contains(string(w.Text), `"callable"`) {
		c.finds++
		if !strings.Contains(string(w.Text), `"name"`) {
			c.everyCallable++
		}
	}
	return c.Reader.Run(ctx, w)
}

func (c *countingReader) From(ctx context.Context, w query.Written, frontier string) (*query.Section, error) {
	c.queries++
	return c.Reader.From(ctx, w, frontier)
}

func (c *countingReader) FromOn(ctx context.Context, earlier *query.Section, w query.Written, frontier string) (*query.Section, error) {
	c.queries++
	return c.Reader.FromOn(ctx, earlier, w, frontier)
}

func (c *countingReader) On(ctx context.Context, earlier *query.Section, w query.Written) (*query.Section, error) {
	c.queries++
	return c.Reader.On(ctx, earlier, w)
}

func (c *countingReader) Group(ctx context.Context, earlier *query.Section, g query.GroupSpec) (*query.Section, error) {
	c.queries++
	return c.Reader.Group(ctx, earlier, g)
}

func (c *countingReader) Get(ctx context.Context, handles []string) ([]query.Node, error) {
	c.queries++
	return c.Reader.Get(ctx, handles)
}

func (c *countingReader) Neighbours(ctx context.Context, handles, families []string, dir query.Direction) (*query.Section, error) {
	c.queries++
	return c.Reader.Neighbours(ctx, handles, families, dir)
}

// relationFiles is a module of n files, each declaring F calling the next file's F (a call), an I's M (a dispatch to
// every file's T.M) and a function value (H), each call on a line of its own.
func relationFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"i.go": "package m\n\n// I has M.\ntype I interface{ M() int }\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

// T%[1]d implements I.
type T%[1]d struct{}

// M answers %[1]d.
func (T%[1]d) M() int { return %[1]d }

// H%[1]d answers %[1]d.
func H%[1]d() int { return %[1]d }

// F%[1]d calls the next F, i's M and a function value.
func F%[1]d(i I) int {
	g := H%[1]d
	a := F%[2]d(i)
	b := i.M()
	c := g()
	return a + b + c
}
`, i, (i+1)%n)
	}
	return files
}

// relationCallees answers the relations of files' calls with their callees, and how many reader queries it ran.
func relationCallees(t *testing.T, n int) (map[string][]string, int) {
	t.Helper()
	pin := pinned(t, relationFiles(n))
	rd := &countingReader{Reader: pin.Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ files { relations { rows(first: 100000) { from to via count calls { total rows(first: 100000) { place callee { name place exported } } } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Files struct {
				Relations struct {
					Rows []struct {
						Count int `json:"count"`
						Calls struct {
							Total int `json:"total"`
							Rows  []struct {
								Place  string `json:"place"`
								Callee []struct {
									Name  string `json:"name"`
									Place string `json:"place"`
								} `json:"callee"`
							} `json:"rows"`
						} `json:"calls"`
					} `json:"rows"`
				} `json:"relations"`
			} `json:"files"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	callees := map[string][]string{}
	for _, r := range answer.Data.Files.Relations.Rows {
		require.Equal(t, r.Count, r.Calls.Total)
		require.Len(t, r.Calls.Rows, r.Count)
		for _, c := range r.Calls.Rows {
			var cs []string
			for _, f := range c.Callee {
				cs = append(cs, f.Name+"@"+f.Place)
			}
			callees[c.Place] = cs
		}
	}
	return callees, rd.queries
}

// TestRelations_subQueriesDoNotGrowWithCalls: a relations page answers its calls' callees in the same reader queries
// however many calls it shows, never a few per call (a large project: 161,317 sub-queries for one page). Each call's
// callees are those asked of that call alone (a one-row page of its function's calls).
func TestRelations_subQueriesDoNotGrowWithCalls(t *testing.T) {
	t.Parallel()
	small, few := relationCallees(t, 4)
	large, many := relationCallees(t, 24)
	require.Len(t, small, 4*3)
	require.Len(t, large, 24*3)
	require.Equal(t, few, many, "reader queries: %d for %d calls, %d for %d", few, len(small), many, len(large))

	// each call alone: the one-row pages of F3's calls, each read in a document of its own
	pin := pinned(t, relationFiles(24))
	for k := range 3 {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
			fmt.Sprintf(`{ function(name: "F3") { function { ops(op: [Call]) { rows(first: 1, after: "%d") { place callee { name place } } } } } }`, k), gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Function struct {
					Function struct {
						Ops struct {
							Rows []struct {
								Place  string `json:"place"`
								Callee []struct {
									Name  string `json:"name"`
									Place string `json:"place"`
								} `json:"callee"`
							} `json:"rows"`
						} `json:"ops"`
					} `json:"function"`
				} `json:"function"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		rows := answer.Data.Function.Function.Ops.Rows
		require.Len(t, rows, 1, out)
		var alone []string
		for _, f := range rows[0].Callee {
			alone = append(alone, f.Name+"@"+f.Place)
		}
		require.NotEmpty(t, alone, out)
		require.Equal(t, alone, large[rows[0].Place], "the callees of %s", rows[0].Place)
	}
	require.Len(t, large["f003.go:16"], 24, "i.M() dispatches to every T.M: %v", large["f003.go:16"])
}

// TestOpCallee_onePassOverCallables: a page's calls' callees are read off one follow of the stored call rows from
// every call, never a find of callables by name (a relations page of grafana asked each of its calls' callees, each a
// find over every callable of the generation: about 49 ms a file pair, 515 s a page).
func TestOpCallee_onePassOverCallables(t *testing.T) {
	t.Parallel()
	const n = 60
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf("package m\n\n// F%d calls F%d.\nfunc F%d() int { return F%d() + 1 }\n", i, (i+1)%n, i, (i+1)%n)
	}
	pin := pinned(t, files)
	rd := &countingReader{Reader: pin.Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ files { relations { rows(first: 100) { from calls { rows { callee { name place } } } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Files struct {
				Relations struct {
					Rows []struct {
						From  string `json:"from"`
						Calls struct {
							Rows []struct {
								Callee []struct {
									Name  string `json:"name"`
									Place string `json:"place"`
								} `json:"callee"`
							} `json:"rows"`
						} `json:"calls"`
					} `json:"rows"`
				} `json:"relations"`
			} `json:"files"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	rows := answer.Data.Files.Relations.Rows
	require.Len(t, rows, n)
	for _, r := range rows {
		var i int
		_, err := fmt.Sscanf(r.From, "f%03d.go", &i)
		require.NoError(t, err, r.From)
		require.Len(t, r.Calls.Rows, 1)
		require.Len(t, r.Calls.Rows[0].Callee, 1)
		require.Equal(t, fmt.Sprintf("example.com/m.F%d", (i+1)%n), r.Calls.Rows[0].Callee[0].Name)
		require.Equal(t, fmt.Sprintf("f%03d.go:4", (i+1)%n), r.Calls.Rows[0].Callee[0].Place)
	}
	// the callees are read off one follow of the stored call rows from every call: no find of callables by name
	require.Zero(t, rd.finds, "finds of callables: %d for %d calls", rd.finds, n)
}

// TestOpCalleeCount_countsWhatCalleeLists: Op.calleeCount is how many functions Op.callee lists and how many of them
// are exported, for a direct call and a call through a function value; for a dispatch through an exported function's
// interface parameter (implementers outside the repository may be passed) the list is open, so the count is null.
func TestOpCalleeCount_countsWhatCalleeLists(t *testing.T) {
	t.Parallel()
	pin := pinned(t, relationFiles(6))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
		`{ function(name: "F2") { function { ops(op: [Call]) { rows { place callee { exported } calleeComplete calleeCount { total exported } } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Function struct {
				Function struct {
					Ops struct {
						Rows []struct {
							Place  string `json:"place"`
							Callee []struct {
								Exported bool `json:"exported"`
							} `json:"callee"`
							CalleeComplete bool `json:"calleeComplete"`
							CalleeCount    *struct {
								Total    int `json:"total"`
								Exported int `json:"exported"`
							} `json:"calleeCount"`
						} `json:"rows"`
					} `json:"ops"`
				} `json:"function"`
			} `json:"function"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	rows := answer.Data.Function.Function.Ops.Rows
	require.Len(t, rows, 3, out)
	totals := map[string]int{}
	listed := map[string]int{}
	for _, r := range rows {
		listed[r.Place] = len(r.Callee)
		if !r.CalleeComplete {
			require.Nil(t, r.CalleeCount, r.Place)
			continue
		}
		exported := 0
		for _, c := range r.Callee {
			if c.Exported {
				exported++
			}
		}
		require.NotNil(t, r.CalleeCount, r.Place)
		require.Equal(t, len(r.Callee), r.CalleeCount.Total, r.Place)
		require.Equal(t, exported, r.CalleeCount.Exported, r.Place)
		totals[r.Place] = r.CalleeCount.Total
	}
	require.Equal(t, map[string]int{"f002.go:15": 1, "f002.go:17": 1}, totals)
	require.Equal(t, map[string]int{"f002.go:15": 1, "f002.go:16": 6, "f002.go:17": 1}, listed)
}

// TestAnswerBytes_pagesPastBound: an answer stops near its bound (Config.AnswerBytes) instead of growing with
// what it lists, and never nulls a field to do so: a list reached past the bound ends its page at the rows answered
// (at least one), with a page_ended error naming the row to continue after, and the next document reads the rest
// with rows(after:). Read page by page, the relations page listing every dispatch candidate of every call answers
// every relation; the same page counting the callees fits in one.
func TestAnswerBytes_pagesPastBound(t *testing.T) {
	t.Parallel()
	pin := pinned(t, relationFiles(24))
	const bound = 4 << 20
	type gqlErr struct {
		Message    string `json:"message"`
		Path       []any  `json:"path"`
		Extensions struct {
			Code string `json:"code"`
		} `json:"extensions"`
	}
	run := func(callee, after string) (string, int, int, []gqlErr) {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, AnswerBytes: bound},
			`{ files { relations { total rows(first: 100000, after: "`+after+`") { from to count calls { total rows(first: 100000) { place `+callee+` } } } } } }`, gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Files struct {
					Relations *struct {
						Total int               `json:"total"`
						Rows  []json.RawMessage `json:"rows"`
					} `json:"relations"`
				} `json:"files"`
			} `json:"data"`
			Errors []gqlErr `json:"errors"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		require.NotNil(t, answer.Data.Files.Relations, "the list is answered, never nulled: %.2000s", out)
		return out, answer.Data.Files.Relations.Total, len(answer.Data.Files.Relations.Rows), answer.Errors
	}
	read, pages, total := 0, 0, -1
	for total < 0 || read < total {
		out, tot, n, errs := run("callee { name place exported }", fmt.Sprint(read))
		total = tot
		require.Positive(t, n, "every page answers a row: %.2000s", out)
		for _, e := range errs {
			require.Equal(t, "page_ended", e.Extensions.Code, e.Message)
		}
		read += n
		pages++
		require.Less(t, pages, total+2, "the pages advance")
	}
	require.Equal(t, total, read, "every relation is read")
	require.Greater(t, pages, 1, "the listed callees passed the bound: the list was read in pages")
	_, tot, n, errs := run("calleeCount { total exported }", "0")
	require.Empty(t, errs)
	require.Equal(t, tot, n, "the counted callees fit one page")
}

// TestOpCallee_openCallIsIncomplete: a call whose callee set is open (a function value passed in by callers outside
// the repository) says so: calleeComplete false, a gap naming why, and calleeCount null (not known, never 0). A
// static call is complete, with no gap and its count.
func TestOpCallee_openCallIsIncomplete(t *testing.T) {
	t.Parallel()
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"m.go": "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n\n// G calls F and f.\nfunc G(f func() int) int {\n\ta := F(1)\n\tb := f()\n\treturn a + b\n}\n"}
	pin := pinned(t, files)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
		`{ function(name: "G") { function { ops(op: [Call]) { rows { place callee { name } calleeComplete calleeGaps { kind reason } calleeCount { total } } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Function struct {
				Function struct {
					Ops struct {
						Rows []struct {
							Place          string `json:"place"`
							CalleeComplete bool   `json:"calleeComplete"`
							CalleeGaps     []struct {
								Kind   string `json:"kind"`
								Reason string `json:"reason"`
							} `json:"calleeGaps"`
							CalleeCount *struct {
								Total int `json:"total"`
							} `json:"calleeCount"`
						} `json:"rows"`
					} `json:"ops"`
				} `json:"function"`
			} `json:"function"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	byPlace := map[string]int{}
	rows := answer.Data.Function.Function.Ops.Rows
	for i, r := range rows {
		byPlace[r.Place] = i
	}
	require.Contains(t, byPlace, "m.go:8", out)
	require.Contains(t, byPlace, "m.go:9", out)
	static, open := rows[byPlace["m.go:8"]], rows[byPlace["m.go:9"]]
	require.True(t, static.CalleeComplete, out)
	require.Empty(t, static.CalleeGaps, out)
	require.NotNil(t, static.CalleeCount, out)
	require.Equal(t, 1, static.CalleeCount.Total, out)
	require.False(t, open.CalleeComplete, out)
	require.NotEmpty(t, open.CalleeGaps, out)
	require.Nil(t, open.CalleeCount, "an open call's count is not known: %s", out)
}
