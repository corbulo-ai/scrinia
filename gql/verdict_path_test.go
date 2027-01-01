package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// reachablePaths answers Function.reachable with fields for every function of files: of each its result and its path, as
// "place owner", and how many reader queries the document ran.
func reachablePaths(t *testing.T, files map[string]string, fields string) (map[string]string, map[string][]string, int) {
	t.Helper()
	rd := &countingReader{Reader: pinned(t, files).Internal().Reader}
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess},
		`{ functions { total rows(first: 1000) { name reachable { result `+fields+` } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var answer struct {
		Data struct {
			Functions struct {
				Total int `json:"total"`
				Rows  []struct {
					Name      string `json:"name"`
					Reachable struct {
						Result string `json:"result"`
						Path   []struct {
							Place string `json:"place"`
							Op    string `json:"op"`
						} `json:"path"`
					} `json:"reachable"`
				} `json:"rows"`
			} `json:"functions"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &answer), out)
	require.Empty(t, answer.Errors, out)
	require.Len(t, answer.Data.Functions.Rows, answer.Data.Functions.Total)
	results, paths := map[string]string{}, map[string][]string{}
	for _, r := range answer.Data.Functions.Rows {
		name := strings.TrimPrefix(r.Name, "example.com/m.")
		results[name], paths[name] = r.Reachable.Result, []string{}
		for _, o := range r.Reachable.Path {
			paths[name] = append(paths[name], o.Place+" "+o.Op)
		}
	}
	return results, paths, rd.queries
}

// TestVerdictPath_reachable: the path goes from the entry on, over a call, the call that starts a function written in place, and
// a function handed on as a value; it is empty for the entry itself and for a function nothing reaches.
func TestVerdictPath_reachable(t *testing.T) {
	t.Parallel()
	results, paths, _ := reachablePaths(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": `package main

func main() {
	first()
	apply(handed)
	go func() {
		started()
	}()
}

func first() { second() }

func second() {}

func apply(f func()) { f() }

func handed() {}

func started() {}

func lonely() {}
`}, "path { place op }")
	require.Equal(t, "Holds", results["main"])
	require.Empty(t, paths["main"], "the entry itself")
	require.Equal(t, "Refuted", results["lonely"])
	require.Empty(t, paths["lonely"], "nothing reaches it")
	require.Equal(t, []string{"main.go:4 Call"}, paths["first"])
	require.Equal(t, []string{"main.go:4 Call", "main.go:11 Call"}, paths["second"])
	require.Equal(t, "Holds", results["handed"])
	require.NotEmpty(t, paths["handed"], "handed on as a value")
	require.Equal(t, "main.go:5", strings.Fields(paths["handed"][0])[0], "the way begins in the entry: %v", paths["handed"])
	require.NotEmpty(t, paths["started"])
	require.Equal(t, "main.go:7 Call", paths["started"][len(paths["started"])-1])
	require.Equal(t, "main.go:6", strings.Fields(paths["started"][0])[0], "%v", paths["started"])
}

// TestVerdictPath_asksNothingMore: the path is in the answer that decides the verdict, so a page of functions costs the same
// questions with it as without.
func TestVerdictPath_asksNothingMore(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString("package main\n\nfunc main() { f0() }\n")
	for i := range 24 {
		fmt.Fprintf(&b, "\nfunc f%d() { f%d() }\n", i, i+1)
	}
	b.WriteString("\nfunc f24() {}\n")
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": b.String()}
	_, _, without := reachablePaths(t, files, "")
	_, paths, with := reachablePaths(t, files, "path { place op }")
	require.Len(t, paths["f24"], 25)
	require.Equal(t, without, with)
}
