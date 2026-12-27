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
)

// indexingFiles is a program whose functions index a list each, checked in the ways a list is; the text textChecked
// splits and the list bare indexes come from n functions each.
func indexingFiles(n int) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "main.go": `package main

import (
	"os"
	"sort"
	"strings"
)

type node struct{ next *node }

func main() {
	xs, ys := os.Args, os.Environ()
	bare(lists(len(ys)))
	checked(xs)
	if len(xs) > 2 {
		callerChecked(xs)
	}
	otherChecked(xs, ys)
	resultChecked(ys[0])
	textChecked(texts(len(ys)))
	sort.Slice(xs, func(i, j int) bool { return xs[i] < xs[j] })
	nilChecked(&node{})
	nilBare(&node{})
}

func bare(xs []string) string { return xs[1] }

func checked(xs []string) string {
	if len(xs) < 2 {
		return ""
	}
	return xs[1]
}

func callerChecked(xs []string) string { return xs[1] }

func otherChecked(xs, ys []string) string {
	if len(ys) < 2 {
		return ""
	}
	return xs[1]
}

func resultChecked(s string) string {
	parts := strings.Split(s, ",")
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

func textChecked(s string) string {
	if len(s) == 0 {
		return ""
	}
	parts := strings.Split(s, ",")
	return parts[1]
}

func nilChecked(p *node) *node {
	if p == nil {
		return nil
	}
	return p.next
}

func nilBare(p *node) *node { return p.next }
`}
	var lists, texts strings.Builder
	for i := range n {
		fmt.Fprintf(&lists, "\tcase %d:\n\t\treturn list%d(k)\n", i, i)
		fmt.Fprintf(&texts, "\tcase %d:\n\t\treturn text%d(k)\n", i, i)
		files[fmt.Sprintf("made%03d.go", i)] = fmt.Sprintf(`package main

func list%[1]d(k int) []string {
	out := make([]string, k)
	return append(out, "%[1]d")
}

func text%[1]d(k int) string {
	out := "a"
	for range k {
		out += "%[1]d"
	}
	return out
}
`, i)
	}
	files["made.go"] = "package main\n\nfunc lists(k int) []string {\n\tswitch k {\n" + lists.String() + "\t}\n\treturn nil\n}\n\n" +
		"func texts(k int) string {\n\tswitch k {\n" + texts.String() + "\t}\n\treturn \"\"\n}\n"
	return files
}

// unguardedAsked asks for the operations of main.go that args name: their functions, whether the answer is complete, and the
// facts its queries expanded.
func unguardedAsked(t *testing.T, pin *held.Pin, args string) (owners []string, complete bool, expanded int64) {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	own := &collect{}
	out, err := gql.Run(held.ObserveQueries(context.Background(), own), gql.Config{Pin: pin, Session: sess},
		`{ ops(in: "main.go", `+args+`) { complete rows(first: 100) { owner { name } } } }`, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	var a struct {
		Data struct {
			Ops struct {
				Complete bool `json:"complete"`
				Rows     []struct {
					Owner struct {
						Name string `json:"name"`
					} `json:"owner"`
				} `json:"rows"`
			} `json:"ops"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	for _, r := range a.Data.Ops.Rows {
		owners = append(owners, strings.TrimPrefix(r.Owner.Name, "example.com/m."))
	}
	own.mu.Lock()
	defer own.mu.Unlock()
	for _, e := range own.events {
		if e.Kind == indexer.EventQueryAnswered {
			expanded += e.Query.Expanded
		}
	}
	return owners, a.Data.Ops.Complete, expanded
}

// TestOpsUnguardedBy: a check of the indexed list, in the function or its caller, guards the index, and so does one of
// the list a library call returned; a check of another list, or of the text the list was split from, does not. An
// index whose callers are not all known (in a function handed to a library) is no row, and the answer is not complete.
func TestOpsUnguardedBy(t *testing.T) {
	t.Parallel()
	pin := pinned(t, indexingFiles(2))
	got, complete, _ := unguardedAsked(t, pin, "mayPanic: [IndexRange], unguardedBy: Bounds")
	require.ElementsMatch(t, []string{"main", "bare", "otherChecked", "textChecked"}, got)
	require.False(t, complete, "the function sort.Slice is given")
	got, _, _ = unguardedAsked(t, pin, "mayPanic: [NilDeref], unguardedBy: Nil")
	require.Contains(t, got, "nilBare")
	require.NotContains(t, got, "nilChecked")
}

// TestOpsUnguardedBy_costIsTheChecks: what an unguarded index's list, or the text it was split from, is made of
// decides nothing: the question expands as many facts however many functions make them.
func TestOpsUnguardedBy_costIsTheChecks(t *testing.T) {
	t.Parallel()
	small, large := pinned(t, indexingFiles(4)), pinned(t, indexingFiles(60))
	const args = "mayPanic: [IndexRange], unguardedBy: Bounds"
	want, _, few := unguardedAsked(t, small, args)
	got, _, many := unguardedAsked(t, large, args)
	require.ElementsMatch(t, want, got)
	require.Positive(t, few)
	require.LessOrEqual(t, float64(many), 1.5*float64(few), "facts expanded: %d where 4 functions make the values, %d where 60 do", few, many)
}
