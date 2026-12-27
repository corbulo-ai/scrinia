package memgraph

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestRouteTrie_matchesEveryRouteAsAlone: matching a shape through the tries of many routes at once gives each route
// path the form matching it alone gives (matchShape over that path), for random routes sharing prefixes, parameters,
// catch-alls and dynamic segments, and random shapes of constant text and values.
func TestRouteTrie_matchesEveryRouteAsAlone(t *testing.T) {
	t.Parallel()
	rng := &cases{x: 0x9e3779b97f4a7c15}
	words := []string{"users", "user", "items", "v1", "v2", "a", "orders", "x.json"}
	segs := []string{":id", "{id}", "{id:[0-9]+}", "<int:id>", "*", "{rest...}", "<path:p>", "**", dynamicPart, ""}
	seg := func() string {
		if rng.IntN(3) == 0 {
			return segs[rng.IntN(len(segs))]
		}
		return words[rng.IntN(len(words))]
	}
	for round := 0; round < 2000; round++ {
		ex := newExprArena()
		var routes []netRoute
		for r := 0; r < 1+rng.IntN(8); r++ {
			var paths [][]routeSegment
			for p := 0; p < 1+rng.IntN(2); p++ {
				parts := make([]string, rng.IntN(4))
				for i := range parts {
					parts[i] = seg()
				}
				paths = append(paths, routePath("/"+strings.Join(parts, "/")))
			}
			routes = append(routes, netRoute{paths: paths})
		}
		m := newShapeMatcher(ex, routes)
		for s := 0; s < 10; s++ {
			var parts []texpr
			if rng.IntN(3) == 0 {
				parts = append(parts, ex.lit("https://h"))
			}
			for i := 0; i < rng.IntN(4); i++ {
				switch rng.IntN(4) {
				case 0:
					parts = append(parts, valueText)
				case 1:
					parts = append(parts, ex.lit("/"), valueText)
				default:
					parts = append(parts, ex.lit("/"+words[rng.IntN(len(words))]))
				}
			}
			if rng.IntN(4) == 0 {
				parts = append(parts, ex.lit("?q=1"))
			}
			e := ex.cat(parts...)
			whole, suffix := map[[2]int]model.MatchForm{}, map[[2]int]model.MatchForm{}
			m.whole(e, func(ri, pi int, f model.MatchForm) { whole[[2]int{ri, pi}] = f })
			m.suffix(e, func(ri, pi int, f model.MatchForm) { suffix[[2]int{ri, pi}] = f })
			for ri, r := range routes {
				for pi, p := range r.paths {
					k := [2]int{ri, pi}
					alone := matchShape(ex, e, p, true)
					got := model.MatchInvalid
					if f, ok := whole[k]; ok {
						got = f
					} else if f, ok := suffix[k]; ok {
						got = f
					}
					require.Equal(t, alone, got, fmt.Sprintf("round %d shape %d route %d path %d %+v", round, s, ri, pi, p))
				}
			}
		}
	}
}

// routeMatchRun is n client calls, call i requesting /svc<i>/items/<value>, matched to n routes, route i serving
// /svc<i>/items/:id and /svc<i>/items/:id/history: the network run's rows and the work its path automata did.
func routeMatchRun(n int) (*model.NetworkRecord, int64) {
	nr := &networkRun{ex: newExprArena()}
	var routes []netRoute
	groups := map[endpointGroup][]ctxRequest{}
	for i := 0; i < n; i++ {
		routes = append(routes, netRoute{fn: uint32(i), method: model.MethodGet, handlers: []uint32{uint32(100 + i)},
			paths: [][]routeSegment{routePath(fmt.Sprintf("/svc%d/items/:id", i)), routePath(fmt.Sprintf("/svc%d/items/:id/history", i))}})
		url := nr.ex.cat(nr.ex.lit(fmt.Sprintf("/svc%d/items/", i)), valueText)
		groups[endpointGroup{fn: uint32(i), op: 1, sfn: uint32(i), sop: 1}] = []ctxRequest{{method: model.MethodGet, url: url}}
	}
	nr.match = newShapeMatcher(nr.ex, routes)
	rec := &model.NetworkRecord{}
	nr.matchGroups(rec, groups, routes)
	return rec, nr.ex.matchSteps
}

// TestRouteMatch_linearInRoutes: matching n client calls to n routes takes work linear in n: each
// request's path is read once through the routes' trie (a constant segment found by its text), never once per route.
// Before, each request ran a fresh automaton per route and path: steps 1,008 / 3,654 / 13,766 / 52,374 at n = 8 / 16 /
// 32 / 64; through the trie 224 / 460 / 940 / 1,900.
func TestRouteMatch_linearInRoutes(t *testing.T) {
	t.Parallel()
	sizes := []int{8, 16, 32, 64}
	var steps []int64
	for _, n := range sizes {
		rec, s := routeMatchRun(n)
		require.Len(t, rec.CallFn, n, "each call matches its own route")
		for i := range rec.CallFn {
			require.Equal(t, rec.CallFn[i], rec.RouteFn[i], "call %d matches its own route", i)
			require.Equal(t, model.MatchTemplate, rec.Match[i])
		}
		steps = append(steps, s)
	}
	t.Logf("route match steps at %v: %v", sizes, steps)
	for i := 1; i < len(steps); i++ {
		require.LessOrEqual(t, float64(steps[i])/float64(steps[i-1]), 2.5, "steps %v at %v", steps, sizes)
	}
}

// cases is a fixed sequence of case choices (xorshift64), so every run checks the same cases.
type cases struct{ x uint64 }

// IntN is the next choice among n.
func (c *cases) IntN(n int) int {
	c.x ^= c.x << 13
	c.x ^= c.x >> 7
	c.x ^= c.x << 17
	return int(c.x % uint64(n))
}
