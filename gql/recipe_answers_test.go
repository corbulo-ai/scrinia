package gql_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/gql/recipes"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// answerOf asks the recipe called name of rd, with its own names, and decodes the answer into v.
func answerOf(t *testing.T, rd query.Reader, name string, v any) {
	t.Helper()
	found, err := recipes.Find(name)
	require.NoError(t, err)
	require.Equal(t, name, found[0].Name)
	askGQL(t.Context(), t, rd, newSession(t), found[0].Text, v)
}

// TestRecipe_panics: of two divisions without a check, the one that a request reaches has its route, and the one of a command has none.
func TestRecipe_panics(t *testing.T) {
	t.Parallel()
	rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n",
		"store/share.go": `package store

func Share(total, parts int) int { return total / parts }

func Each(total, parts int) int { return total / parts }

type Index struct{ of map[string]int }

func (x *Index) Put(k string, n int) { x.of[k] = n }

func Room(n int) []byte { return make([]byte, n) }
`,
		"main.go": `package main

import (
	"net/http"
	"strconv"

	"example.com/m/store"
)

func main() {
	http.HandleFunc("GET /share", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.Atoi(r.URL.Query().Get("parts"))
		store.Share(100, n)
		store.Room(n)
	})
	new(store.Index).Put("a", store.Each(100, len("a")))
	http.ListenAndServe(":8080", nil)
}
`})
	type crash struct {
		Place string
		Owner struct {
			Reachable struct{ Result string }
			Routes    gqlRows[struct{ Method, Path string }]
		}
		Origins gqlRows[struct {
			Kind   string
			Inputs []string
		}]
	}
	var got struct{ Index, Divide, NilMap, Size gqlRows[crash] }
	answerOf(t, rd, "panics", &got)
	routes := map[string]int{}
	for _, r := range got.Divide.Rows {
		require.Equal(t, "Holds", r.Owner.Reachable.Result, r.Place)
		routes[r.Place] = r.Owner.Routes.Total
	}
	require.Equal(t, map[string]int{"store/share.go:3": 1, "store/share.go:5": 0}, routes)
	require.Equal(t, "store/share.go:9", got.NilMap.Rows[0].Place)
	require.Len(t, got.Size.Rows, 1)
	require.Equal(t, 1, got.Size.Rows[0].Owner.Routes.Total)
	var inputs []string
	for _, o := range got.Size.Rows[0].Origins.Rows {
		inputs = append(inputs, o.Inputs...)
	}
	require.Contains(t, inputs, "Request")
}

// chained is a server that asks its plugins one after the other, each through the interface of all. The plugin that is given as body
// calls the next one; Size takes the lock and gives it back.
func chained(body string) map[string]string {
	return map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package main

import "sync"

type Handler interface{ Serve(n int) int }

type Zones struct {
	mu   sync.RWMutex
	next Handler
	of   map[int]int
}

func (z *Zones) Serve(n int) int {
` + body + `}

func (z *Zones) Size() int {
	z.mu.RLock()
	defer z.mu.RUnlock()
	return len(z.of)
}

type Last struct{}

func (Last) Serve(n int) int { return n }

func main() {
	var h Handler = Last{}
	for range 2 {
		h = &Zones{next: h, of: map[int]int{}}
	}
	println(h.Serve(1), h.(*Zones).Size())
}
`}
}

// TestRecipe_selfLock: a function that calls through an interface while it holds its lock is named among what that call can run, so it may
// wait for itself; one that gives the lock back first is not in question. A function that calls one that takes its lock surely does.
func TestRecipe_selfLock(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		body, key string
		itself    bool
	}{
		"held over the next one": {"\tz.mu.RLock()\n\tdefer z.mu.RUnlock()\n\treturn z.next.Serve(z.of[n])\n", "Unresolved", true},
		"given back first":       {"\tz.mu.RLock()\n\tm := z.of[n]\n\tz.mu.RUnlock()\n\treturn z.next.Serve(m)\n", "Refuted", false},
		"taken again":            {"\tz.mu.RLock()\n\tdefer z.mu.RUnlock()\n\treturn z.Size()\n", "Holds", false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rd := languageReader(t, "go", chained(c.body))
			for _, recipe := range []string{"self-lock", "nested-locks"} {
				var got struct {
					Ops struct {
						Then []struct {
							Key  string
							Rows []struct {
								Name string
								Gaps []struct {
									Candidates *gqlRows[struct{ Name string }]
								}
							}
						}
					}
				}
				answerOf(t, rd, recipe, &got)
				key, itself := "", false
				for _, g := range got.Ops.Then {
					for _, r := range g.Rows {
						if r.Name != "example.com/m.Zones.Serve" {
							continue
						}
						key = g.Key
						for _, gap := range r.Gaps {
							for i := 0; gap.Candidates != nil && i < len(gap.Candidates.Rows); i++ {
								itself = itself || gap.Candidates.Rows[i].Name == r.Name
							}
						}
					}
				}
				require.Equal(t, c.key, key, recipe)
				require.Equal(t, c.itself, itself, recipe)

				found, err := recipes.Find(recipe)
				require.NoError(t, err)
				out, err := gql.Run(t.Context(), gql.Config{Reader: rd, Session: newSession(t)}, found[0].Text, gql.Text)
				require.NoError(t, err)
				require.Equal(t, c.itself, strings.Contains(out, "may come back to this function: `candidates` names it at m.go:16"), out)
			}
		})
	}
}
