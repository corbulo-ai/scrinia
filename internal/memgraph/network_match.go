package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// methodMatches reports whether a request of method call can be served by a route of method route: a route of any
// method serves every request, and a request whose method is not known (MethodAny) may be served by any route.
func methodMatches(call, route model.RequestMethod) bool {
	return call == model.MethodAny || route == model.MethodAny || call == route
}

// methodNamed is the request method a constant text names (its upper-case name, as a client sends it: "DELETE";
// axios lower-cases what it is given, so its config's "put" is PUT); ok false for any other text.
func methodNamed(text string) (model.RequestMethod, bool) {
	for _, m := range model.RequestMethodValues() {
		if m != model.MethodAny && m != model.MethodNone && strings.EqualFold(m.String(), text) {
			return m, true
		}
	}
	return model.MethodInvalid, false
}

// routeSegment is one segment of a route's full path.
type routeSegment struct {
	text     string
	param    bool
	catchAll bool
	dynamic  bool
}

// routePath is the segments of a route's full path. A parameter segment is `:id` (express, gin, echo), `{id}` or
// `{id:pattern}` (chi, net/http, Starlette) or `<id>` / `<conv:id>` (Flask); a catch-all is `*`, `**`, `*name`,
// `{rest...}`, or a path converter (`<path:rest>`, `{rest:path}`), which matches the rest of the path.
func routePath(full string) []routeSegment {
	s := strings.TrimSuffix(strings.TrimPrefix(full, "/"), "/")
	if s == "" {
		return nil
	}
	var out []routeSegment
	for _, p := range strings.Split(s, "/") {
		r := routeSegment{text: p}
		switch {
		case strings.Contains(p, dynamicPart):
			r.dynamic = true
		case p == "*" || p == "**" || strings.HasPrefix(p, "*") || strings.HasPrefix(p, "{") && strings.HasSuffix(p, "...}") ||
			strings.HasPrefix(p, "<path:") && strings.HasSuffix(p, ">") || strings.HasPrefix(p, "{") && strings.HasSuffix(p, ":path}"):
			r.catchAll = true
		case strings.HasPrefix(p, ":") || strings.Contains(p, "{") && strings.Contains(p, "}") || strings.HasPrefix(p, "<") && strings.HasSuffix(p, ">"):
			r.param = true
		}
		out = append(out, r)
	}
	return out
}

// matchShape is how a URL shape matches a route's full path: Constant or Template from the start, else (suffixOK)
// Suffix when the route's segments after its last dynamic one, or all of them, match the end of a path the shape
// makes that holds no value; MatchInvalid when none does. The network run matches every route at once through their
// tries (shapeMatcher); this is one route's match.
func matchShape(a *exprArena, e texpr, route []routeSegment, suffixOK bool) model.MatchForm {
	m := newShapeMatcher(a, []netRoute{{paths: [][]routeSegment{route}}})
	form := model.MatchInvalid
	m.whole(e, func(_, _ int, f model.MatchForm) { form = f })
	if form != model.MatchInvalid || !suffixOK {
		return form
	}
	m.suffix(e, func(_, _ int, f model.MatchForm) { form = f })
	return form
}

// shapeMatcher matches URL shapes to a set of routes through their tries (routeTries), one automaton per trie whose
// memo every shape it reads shares.
type shapeMatcher struct {
	w, s *pathAuto
}

func newShapeMatcher(a *exprArena, routes []netRoute) *shapeMatcher {
	whole, suffix := routeTries(routes)
	return &shapeMatcher{w: &pathAuto{a: a, mode: modeRoute, t: whole, memo: map[string][]pstate{}},
		s: &pathAuto{a: a, mode: modeSuffix, t: suffix, memo: map[string][]pstate{}}}
}

// whole visits each route path shape e matches from the start, once, with its form: Constant when some match has no
// parameter or catch-all taking part, else Template.
func (m *shapeMatcher) whole(e texpr, visit func(route, path int, form model.MatchForm)) {
	constant := map[[2]int]bool{}
	var order [][2]int
	m.w.matched(e, func(end trieEnd, c bool) {
		k := [2]int{end.route, end.path}
		was, seen := constant[k]
		if !seen {
			order = append(order, k)
		}
		constant[k] = was || c
	})
	for _, k := range order {
		form := model.MatchTemplate
		if constant[k] {
			form = model.MatchConstant
		}
		visit(k[0], k[1], form)
	}
}

// suffix visits each route path whose tail matches the end of a path shape e makes (Suffix), once.
func (m *shapeMatcher) suffix(e texpr, visit func(route, path int, form model.MatchForm)) {
	seen := map[[2]int]bool{}
	m.s.matched(e, func(end trieEnd, _ bool) {
		if k := [2]int{end.route, end.path}; !seen[k] {
			seen[k] = true
			visit(k[0], k[1], model.MatchSuffix)
		}
	})
}

// hasConstantPath reports whether a path shape e makes has a segment holding constant text, or is the root: a path
// of values only is matched to no route (its name is dynamic).
func hasConstantPath(a *exprArena, e texpr) bool {
	p := &pathAuto{a: a, mode: modeConst, memo: map[string][]pstate{}}
	return p.accepts(e)
}
