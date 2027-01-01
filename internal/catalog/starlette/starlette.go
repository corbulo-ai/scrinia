// Package starlette is the catalogue of Starlette's routing (py:starlette.routing, py:starlette.applications): Route and Mount
// objects in a list that an application, or a Mount, is given. A Route serves an endpoint under a path; it registers on no
// receiver, the list holding it is its router (catalog.Wiring.Held, as Django's path). A Mount puts the routes of its list under a
// prefix. Middleware(cls) in the application's list, or in a Route's or Mount's, stands in front of what it is written in.
//
// Not stated here: Mount(app=...) and Router(...) given an application, Host, WebSocketRoute, and add_route.
package starlette

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"starlette"}

const source = "Starlette 0.41 starlette/routing.py: Route(path, endpoint, *, methods=None, name=None, include_in_schema=True, middleware=None) " +
	"(methods None: GET for a function), Mount(path, app=None, routes=None, name=None, *, middleware=None); starlette/applications.py " +
	"Starlette(debug=False, routes=None, middleware=None, ...), add_middleware; starlette/middleware/__init__.py Middleware(cls, *args)"

// Package is the Starlette catalogue package.
var Package = &c.Package{ID: 381, Name: "starlette", Entries: entries()}

func entries() []c.Entry {
	a0 := c.Arg(0)
	at := func(i uint8, keyword string) *c.Endpoint {
		e := c.Arg(i)
		e.Keyword = keyword
		return &e
	}
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	rule := func(callee c.Callee, params uint8, w ...c.Wiring) c.Entry {
		return c.Rule(callee, c.Entry{Summary: fresh(params), Wiring: w, Source: source})
	}
	unread := []string{"debug", "routes", "middleware", "exception_handlers", "on_startup", "on_shutdown", "lifespan", "name", "include_in_schema", "path", "endpoint"}
	out := []c.Entry{
		rule(c.Fn("py:starlette.applications", "Starlette"), 2, c.Wiring{Kind: c.WireSub, Handler: at(1, "routes"), Unread: unread}),
		rule(c.Fn("py:starlette.routing", "Route"), 2, c.Wiring{Kind: c.WireRoute, Held: true, Method: model.MethodGet, MethodsKeyword: "methods",
			Path: at(0, "path"), Handler: at(1, "endpoint"), Join: c.JoinConcatTrimmed, Runs: model.RunsConcurrent, Unread: unread}),
		rule(c.Fn("py:starlette.routing", "Mount"), 3, c.Wiring{Kind: c.WireSub, Path: at(0, "path"), Handler: at(2, "routes"), Join: c.JoinConcatTrimmed, Unread: unread}),
		rule(c.Fn("py:starlette.middleware", "Middleware"), 1, c.Wiring{Kind: c.WireUse, Handler: &a0, Scope: c.UseHere}),
	}
	// what an application inherits from it has the same names there (FastAPI, whose own rules come first)
	for _, o := range [][2]string{{"py:starlette.applications", "Starlette"}, {"py:starlette.routing", "Router"}, {"py:fastapi", "FastAPI"}, {"py:fastapi", "APIRouter"}} {
		out = append(out, c.Rule(c.M(o[0], o[1], "mount"), c.Entry{Source: source, Summary: fresh(2),
			Wiring: []c.Wiring{{Kind: c.WireMount, Path: at(0, "path"), Handler: at(1, "app"), Join: c.JoinConcatTrimmed, Unread: unread}}}),
			c.Rule(c.M(o[0], o[1], "add_route"), c.Entry{Source: source, Summary: fresh(2),
				Wiring: []c.Wiring{{Kind: c.WireRoute, Method: model.MethodGet, MethodsKeyword: "methods", Path: at(0, "path"), Join: c.JoinConcat, Handler: at(1, "route"),
					Runs: model.RunsConcurrent, Unread: append([]string{"route"}, unread...)}}}))
	}
	return append(out, c.Rule(c.M("py:starlette.applications", "Starlette", "add_middleware"), c.Entry{Source: source, Summary: fresh(1),
		Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseAll}}}))
}
