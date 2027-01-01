package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// opOwners answers every call of files with its owner, and how many reader queries the document ran.
func opOwners(t *testing.T, n int) (map[string]string, int) {
	t.Helper()
	pin := pinned(t, relationFiles(n))
	rd := &countingReader{Reader: pin.Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ ops(op: [Call]) { total rows(first: 100000) { place owner { name place } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Ops struct {
				Total int `json:"total"`
				Rows  []struct {
					Place string `json:"place"`
					Owner *struct {
						Name  string `json:"name"`
						Place string `json:"place"`
					} `json:"owner"`
				} `json:"rows"`
			} `json:"ops"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.Len(t, answer.Data.Ops.Rows, answer.Data.Ops.Total)
	owners := map[string]string{}
	for _, r := range answer.Data.Ops.Rows {
		require.NotNil(t, r.Owner, "the call at %s has no owner: %s", r.Place, out)
		owners[r.Place] = r.Owner.Name + "@" + r.Owner.Place
	}
	return owners, rd.queries
}

// TestOpOwner_subQueriesDoNotGrowWithRows: a page of operations answers its rows' owners in one hop over the page,
// never a hop per row (the owners of a pull request's changed lines on Lido: 2,514 hops, each answer carrying the
// generation's absent units, 1,423,110 breaks and 10 GB). Each row's owner is the one a page of that row alone
// answers.
func TestOpOwner_subQueriesDoNotGrowWithRows(t *testing.T) {
	t.Parallel()
	small, few := opOwners(t, 4)
	large, many := opOwners(t, 24)
	require.Len(t, small, 4*3)
	require.Len(t, large, 24*3)
	require.Equal(t, few, many, "reader queries: %d for %d rows, %d for %d", few, len(small), many, len(large))

	pin := pinned(t, relationFiles(24))
	for k := range 5 {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess},
			fmt.Sprintf(`{ ops(op: [Call]) { rows(first: 1, after: "%d") { place owner { name place } } } }`, k*7), gql.JSON)
		require.NoError(t, err, out)
		var answer struct {
			Data struct {
				Ops struct {
					Rows []struct {
						Place string `json:"place"`
						Owner struct {
							Name  string `json:"name"`
							Place string `json:"place"`
						} `json:"owner"`
					} `json:"rows"`
				} `json:"ops"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
		rows := answer.Data.Ops.Rows
		require.Len(t, rows, 1, out)
		require.Equal(t, rows[0].Owner.Name+"@"+rows[0].Owner.Place, large[rows[0].Place], "the owner of %s", rows[0].Place)
	}
	for p, o := range large {
		require.Regexp(t, `^example\.com/m\.F\d+@f\d+\.go:13$`, o, "the owner of %s", p)
	}
}

// opCallbacks answers every call of n functions that each hand a function to the library, with what it runs and when,
// and how many reader queries the document ran.
func opCallbacks(t *testing.T, n int) (map[string]string, int) {
	t.Helper()
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n"}
	for i := range n {
		files[fmt.Sprintf("f%03d.go", i)] = fmt.Sprintf(`package m

import (
	"sort"
	"time"
)

// F%[1]d hands two functions on.
func F%[1]d(xs []int) {
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	time.AfterFunc(time.Second, func() { println(len(xs)) })
}
`, i)
	}
	rd := &countingReader{Reader: pinned(t, files).Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ ops(op: [Call]) { rows(first: 100000) { place callbacks { when function { name } } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Ops struct {
				Rows []struct {
					Place     string `json:"place"`
					Callbacks []struct {
						When     string `json:"when"`
						Function struct {
							Name string `json:"name"`
						} `json:"function"`
					} `json:"callbacks"`
				} `json:"rows"`
			} `json:"ops"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	runs := map[string]string{}
	for _, r := range answer.Data.Ops.Rows {
		for _, c := range r.Callbacks {
			runs[r.Place] += c.Function.Name + " " + c.When
		}
	}
	return runs, rd.queries
}

// TestOpCallbacks_subQueriesDoNotGrowWithRows: a page of operations answers what its rows' calls run in one hop over
// the page and one to the owners, never two per row.
func TestOpCallbacks_subQueriesDoNotGrowWithRows(t *testing.T) {
	t.Parallel()
	small, few := opCallbacks(t, 3)
	large, many := opCallbacks(t, 20)
	require.Equal(t, map[string]string{
		"f000.go:10": "example.com/m.F0.func1 Each", "f000.go:11": "example.com/m.F0.func2 Later",
		"f001.go:10": "example.com/m.F1.func1 Each", "f001.go:11": "example.com/m.F1.func2 Later",
		"f002.go:10": "example.com/m.F2.func1 Each", "f002.go:11": "example.com/m.F2.func2 Later",
	}, small)
	require.Len(t, large, 20*2)
	for p, r := range small {
		require.Equal(t, r, large[p])
	}
	require.Equal(t, few, many, "reader queries: %d for %d rows, %d for %d", few, len(small), many, len(large))
}

// TestOpForms_subQueriesDoNotGrowWithRows: what an operation's own node holds of it is asked for no row on its own.
func TestOpForms_subQueriesDoNotGrowWithRows(t *testing.T) {
	t.Parallel()
	asked := func(n int, fields string) int {
		rd := &countingReader{Reader: pinned(t, relationFiles(n)).Internal().Reader}
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess}, `{ ops { total rows(first: 100000) { `+fields+` } } }`, gql.JSON)
		require.NoError(t, err, out)
		require.NotContains(t, out, `"errors"`)
		return rd.queries
	}
	require.Equal(t, asked(4, "place"), asked(24, "place typeForm iterSource spread"))
}
