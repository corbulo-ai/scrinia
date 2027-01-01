package memgraph_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The conditions in front of a function are all in the answer however long its routers are followed: a parser hands on to fifty
// handlers of one interface, each calls back into it under a condition of its own, and the function is served at many routes. Past
// the work the routers may take the answer breaks at the registrations and is not complete. Not parallel: it sets the bound of the package.
func TestGuards_conditionsBeforeRouters(t *testing.T) {
	const handlers, routes = 50, 700 // more routes than the question expands before it looks at its work
	var b strings.Builder
	b.WriteString("package main\n\nimport \"net/http\"\n\ntype handler interface{ handle(n int) }\n\nvar all []handler\n\n" +
		"func mark() {}\n\nfunc parse(n int) {\n\tif n == 1000 {\n\t\tmark()\n\t}\n\tall[n].handle(n)\n}\n\n" +
		"func serve(w http.ResponseWriter, r *http.Request) {\n\tif r.Method == \"PUT\" {\n\t\tparse(len(r.URL.Path))\n\t}\n}\n")
	for i := range handlers {
		fmt.Fprintf(&b, "\ntype h%d struct{}\n\nfunc (h%d) handle(n int) {\n\tif n == %d {\n\t\tparse(n + 1)\n\t}\n}\n", i, i, i)
	}
	b.WriteString("\nfunc main() {\n\tmux := http.NewServeMux()\n")
	for i := range handlers {
		fmt.Fprintf(&b, "\tall = append(all, h%d{})\n", i)
	}
	for i := range routes {
		fmt.Fprintf(&b, "\tmux.HandleFunc(\"/r%d\", serve)\n", i)
	}
	b.WriteString("\thttp.ListenAndServe(\":1\", mux)\n}\n")
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": b.String()})
	require.Empty(t, h.Failed)
	gr := h.Graph
	line := 1 + strings.Count(b.String()[:strings.Index(b.String(), "func mark")], "\n")
	mark, ok, err := gr.Enclosing(t.Context(), "main.go", uint32(line))
	require.NoError(t, err)
	require.True(t, ok)
	// what the field guards asks: with the step from a condition's function to its callers
	d, err := memgraph.UserQuery([]byte(`{"ask": "follow", "extends": "guards", "rules+": [{"inLanes": ["value"], "via": "in function", "family": "owns", "adj": "in",
		"from": {"kinds": ["block"]}, "to": {"kinds": ["callable"]}}]}`))
	require.NoError(t, err)
	ask := func() (conditions int, res *memgraph.Result) {
		res, err := gr.Run(t.Context(), d, []uint32{mark})
		require.NoError(t, err)
		for _, ends := range res.Ends {
			for _, e := range ends {
				if e == "condition" {
					conditions++
				}
			}
		}
		return conditions, res
	}
	_, whole := ask()
	for _, brk := range whole.Breaks {
		require.NotEqual(t, model.ReasonBudget, brk.Reason)
	}

	defer memgraph.RoutesWork(0)()
	got, cut := ask()
	require.Equal(t, 1+1+handlers, got, "the one in parse, the one in serve, and each handler's")
	left := map[uint32]bool{}
	for _, brk := range cut.Breaks {
		if brk.Reason == model.ReasonBudget {
			require.Contains(t, brk.Detail, "router of this registration")
			left[brk.At] = true
		}
	}
	require.NotEmpty(t, left, "what was left out is named")
}
