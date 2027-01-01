package memgraph_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A generation whose routers cannot be followed within RouterUsesWork still has its routes: what registers on a router,
// its handler and the mounts are as without the bound. Only whether a router is mounted anywhere else is open, for each
// of them, with the reason Budget, and so are the roots that rest on it. Not parallel: it sets the bound of the package.
func TestRouterUses_pastTheirWorkLeaveTheRoutes(t *testing.T) {
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": `package main

import "net/http"

type server struct{ mux *http.ServeMux }

func newServer() *server {
	api := http.NewServeMux()
	api.HandleFunc("/users", users)
	s := &server{mux: http.NewServeMux()}
	s.mux.Handle("/api/", http.StripPrefix("/api", api))
	s.mux.HandleFunc("/health", health)
	return s
}

func users(w http.ResponseWriter, r *http.Request)  {}
func health(w http.ResponseWriter, r *http.Request) {}

func main() { http.ListenAndServe(":1", newServer().mux) }
`})
	require.Empty(t, h.Failed)
	lim, err := capacity.Effective(1<<30, 1)
	require.NoError(t, err)
	wiring := func() *model.WiringRecord {
		rec, _, _, _, err := h.Graph.WiringRun(context.Background(), lim)
		require.NoError(t, err)
		return rec
	}
	whole := wiring()
	defer memgraph.UsesFuse(-1)()
	cut := wiring()

	require.Equal(t, [][]uint32{whole.OnTo, whole.MountBy, whole.HandlerTo, whole.RootTo}, [][]uint32{cut.OnTo, cut.MountBy, cut.HandlerTo, cut.RootTo})
	require.Equal(t, whole.OnCompl, cut.OnCompl)
	require.Equal(t, whole.HandlerCompl, cut.HandlerCompl)
	makers := 0
	for x, c := range whole.Nowhere {
		if c == model.CompletenessInvalid {
			require.Equal(t, c, cut.Nowhere[x])
			continue
		}
		makers++
		require.Equal(t, model.CompletenessOpen, cut.Nowhere[x])
		require.Equal(t, model.ReasonBudget, cut.NowhereReason[x])
	}
	require.Equal(t, 2, makers)
	for x, c := range cut.RootCompl {
		if c != model.CompletenessInvalid {
			require.Equal(t, model.CompletenessOpen, c, "item %d: no root is said to be the only one", x)
		}
	}
}

// The routes question ends at the work it may take: the routes it found are there, none is another's, and the answer is not
// complete: each registration it started from has a break that says why. Not parallel: it sets the bound of the package.
func TestRoutes_pastTheirWorkSaySo(t *testing.T) {
	const routes = 700 // more than the question expands before it looks at its work
	var b strings.Builder
	b.WriteString("package main\n\nimport \"net/http\"\n\nfunc h(w http.ResponseWriter, r *http.Request) {}\n\nfunc main() {\n\tmux := http.NewServeMux()\n")
	for i := range routes {
		fmt.Fprintf(&b, "\tmux.HandleFunc(\"/r%d\", h)\n", i)
	}
	b.WriteString("\thttp.ListenAndServe(\":1\", mux)\n}\n")
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n", "main.go": b.String()})
	require.Empty(t, h.Failed)
	d, err := memgraph.Query("routes")
	require.NoError(t, err)
	ask := func() (found map[uint32]bool, res *memgraph.Result) {
		res, err := h.Graph.Run(context.Background(), d, nil)
		require.NoError(t, err)
		found = map[uint32]bool{}
		for n, ends := range res.Ends {
			if slices.Contains(ends, "route") {
				found[n] = true
			}
		}
		return found, res
	}
	whole, res := ask()
	require.Len(t, whole, routes+1, "the registrations, and the line that serves them")
	require.Empty(t, res.Breaks)

	defer memgraph.RoutesWork(0)()
	cut, res := ask()
	require.NotEmpty(t, cut)
	for n := range cut {
		require.True(t, whole[n])
	}
	why := map[uint32]bool{}
	for _, brk := range res.Breaks {
		require.Equal(t, model.ReasonBudget, brk.Reason)
		require.NotEmpty(t, brk.Detail)
		why[brk.At] = true
	}
	require.Len(t, res.Starts, len(whole))
	for _, s := range res.Starts {
		require.True(t, why[s], "a start with no break")
	}
}
