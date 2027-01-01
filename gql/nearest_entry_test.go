package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

// entriesProgram is a library function Target with many entries that lead to it: program far over three calls, and programs e0
// to e9 over two calls each. Each program of near calls it itself.
func entriesProgram(near ...string) map[string]string {
	files := map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "internal/lib/lib.go": `package lib

func Target() {}

func Over() { Target() }

func Further() { Over() }
`, "cmd/a/main.go": "package main\n\nimport \"example.com/m/internal/lib\"\n\nfunc main() { lib.Further() }\n"}
	for i := range 10 {
		files[fmt.Sprintf("cmd/e%d/main.go", i)] = "package main\n\nimport \"example.com/m/internal/lib\"\n\nfunc main() { lib.Over() }\n"
	}
	for _, n := range near {
		files["cmd/"+n+"/main.go"] = "package main\n\nimport \"example.com/m/internal/lib\"\n\nfunc main() { lib.Target() }\n"
	}
	return files
}

// wayTo answers the places of the path that Function.reachable names for the function called name, asked with also beside it.
func wayTo(t *testing.T, ctx context.Context, pin *held.Pin, name, also string) []string {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(ctx, gql.Config{Reader: pin.Internal().Reader, Session: sess},
		`{ function(name: "`+name+`") { function { reachable { result path { place } `+also+` } } } }`, gql.JSON)
	require.NoError(t, err, out)
	var a struct {
		Data struct {
			Function struct {
				Function struct {
					Reachable struct {
						Result string `json:"result"`
						Path   []struct {
							Place string `json:"place"`
						} `json:"path"`
					} `json:"reachable"`
				} `json:"function"`
			} `json:"function"`
		} `json:"data"`
		Errors []json.RawMessage `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &a), out)
	require.Empty(t, a.Errors, out)
	require.Equal(t, "Holds", a.Data.Function.Function.Reachable.Result)
	places := []string{}
	for _, p := range a.Data.Function.Function.Reachable.Path {
		places = append(places, p.Place)
	}
	return places
}

// TestReachablePath_beginsAtTheNearestEntry: of all entries that lead to a function, the path begins at the nearest, and of
// those equally near at the first by name, whatever else is asked of the verdict.
func TestReachablePath_beginsAtTheNearestEntry(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		near []string
		want []string
	}{
		{"one is nearest", []string{"z"}, []string{"cmd/z/main.go:5"}},
		{"three are equally near", []string{"z", "q", "y"}, []string{"cmd/q/main.go:5"}},
		{"ten are equally near, over a call", nil, []string{"cmd/e0/main.go:5", "internal/lib/lib.go:5"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			pin := pinned(t, entriesProgram(c.near...))
			for _, also := range []string{"", "witness", "answer gaps { kind }", "witnessTotal testCodeLeftOut"} {
				require.Equal(t, c.want, wayTo(t, context.Background(), pin, "example.com/m/internal/lib.Target", also), "asked with %q", also)
			}
		})
	}
}

// TestReachablePath_sameAtAnyWidth: the path is the same when its question runs alone and when many run side by side, on a graph
// held afresh each time.
func TestReachablePath_sameAtAnyWidth(t *testing.T) {
	t.Parallel()
	names := []string{"example.com/m/internal/lib.Target", "example.com/m/internal/lib.Over", "example.com/m/internal/lib.Further"}
	want := map[string][]string{
		names[0]: {"cmd/p/main.go:5"},
		names[1]: {"cmd/e0/main.go:5"},
		names[2]: {"cmd/a/main.go:5"},
	}
	for _, width := range []int{1, 8} {
		pin := pinned(t, entriesProgram("p", "x", "w"))
		got := make([]map[string][]string, width)
		var wg sync.WaitGroup
		for i := range width {
			wg.Go(func() {
				got[i] = map[string][]string{}
				for k := range names { // each begins with another one
					n := names[(i+k)%len(names)]
					got[i][n] = wayTo(t, context.Background(), pin, n, "")
				}
			})
		}
		wg.Wait()
		for i := range got {
			require.True(t, maps.EqualFunc(want, got[i], func(a, b []string) bool { return strings.Join(a, " ") == strings.Join(b, " ") }),
				"width %d, run %d: %v", width, i, got[i])
		}
	}
}

// TestReachablePath_costsTheNearestEntryOnly: what lies behind the nearest entry is not followed: a function that an entry calls
// costs the same however many functions, called by one another, lead to it besides.
func TestReachablePath_costsTheNearestEntryOnly(t *testing.T) {
	t.Parallel()
	followed := func(n int) int64 {
		var b strings.Builder
		b.WriteString("package lib\n\nfunc Target() {}\n\nfunc F0() { Target() }\n")
		for i := 1; i <= n; i++ {
			fmt.Fprintf(&b, "\nfunc F%d() { F%d() }\n", i, i-1)
		}
		pin := pinned(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "internal/lib/lib.go": b.String(),
			"cmd/a/main.go": "package main\n\nimport \"example.com/m/internal/lib\"\n\nfunc main() { lib.Target() }\n"})
		own := &collect{}
		require.Equal(t, []string{"cmd/a/main.go:5"}, wayTo(t, held.ObserveQueries(context.Background(), own), pin, "example.com/m/internal/lib.Target", ""))
		own.mu.Lock()
		defer own.mu.Unlock()
		var work int64
		for _, e := range own.events {
			if e.Kind == indexer.EventQueryAnswered {
				work += e.Query.Expanded
			}
		}
		return work
	}
	few, many := followed(5), followed(200)
	require.Positive(t, few)
	require.Equal(t, few, many)
}
