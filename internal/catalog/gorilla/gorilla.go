// Package gorilla is the catalogue of github.com/gorilla/mux: router construction, path registrations, sub-routers
// under a path prefix, middleware, a route's method matcher. A route's other matchers (Host, Headers, Queries,
// Schemes, set on the route a registration returns) and routes built from Router.Path, Router.Methods or NewRoute
// are not stated.
//
// A handler runs concurrently with itself: a Router is an http.Handler (mux.go:175 ServeHTTP) that net/http
// serves, net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package gorilla

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/gorilla/mux"

// Package is the gorilla/mux catalogue package.
var Package = &c.Package{ID: 24, Name: "gorilla", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	self := c.Recv()
	serve := c.M("net/http", "Handler", "ServeHTTP")
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, c.Versions{Min: "v1.8.1", Max: "v1.8.1"}
		return e
	}
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	// A registration makes a route, appends it to the router and returns it (mux.go:279-284 NewRoute); a path that
	// does not start with "/" is kept as the route's error, nothing panics (route.go:184-195). The router's
	// ServeHTTP calls the matched handler's ServeHTTP later, per request (mux.go:175-213).
	registered := func(method *c.Callee) *c.Summary {
		return &c.Summary{Params: 2, NResults: 1, Complete: true, Results: fresh,
			Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}},
			Callbacks: []c.Callback{{Function: a1, Method: method, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), c.HTTPRequest()}}}}
	}
	route := []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny, Path: &a0, Handler: &a1, Join: c.JoinConcatTrimmed}}
	return []c.Entry{
		// mux.go:25-27: a new router.
		at(c.Rule(c.Fn(pkg, "NewRouter"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}),
			&c.Summary{NResults: 1, Complete: true, Results: fresh}),
		// mux.go:300-303 HandleFunc → route.go:136-138 Route.HandlerFunc wraps f in http.HandlerFunc.
		at(c.Rule(c.M(pkg, "Router", "HandleFunc"), c.Entry{Wiring: route}), registered(nil)),
		// mux.go:294-296 Handle → route.go:128-133 Route.Handler keeps the handler.
		at(c.Rule(c.M(pkg, "Router", "Handle"), c.Entry{Wiring: route}), registered(&serve)),
		// middleware.go:24-28 Use appends; mux.go:138-148 Match wraps the matched handler at each request with every
		// middleware of the router, the last first, so the first registered runs first and a middleware registered
		// after a route is in front of it too.
		at(c.Rule(c.M(pkg, "Router", "Use"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Rest: true, Scope: c.UseAll}}}),
			&c.Summary{Params: 1, Variadic: true, Complete: true, Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowCopy}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassBelow, From: &self, Derived: true}}}}}),
		// mux.go:337-339 PathPrefix → route.go:379-382: a new route of the router matching the prefix; route.go:192-194
		// joins it to the path of the router it is made on, that path's trailing slashes removed.
		at(c.Rule(c.M(pkg, "Router", "PathPrefix"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub, Path: &a0, Join: c.JoinConcatTrimmed}}}),
			&c.Summary{Params: 1, NResults: 1, Complete: true, Results: fresh, Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}}}),
		// mux.go:279-284 NewRoute: a new route of the router with a copy of its configuration and no matcher of its
		// own, appended to the router's routes: PathPrefix's route without a prefix (router.NewRoute().Subrouter()
		// is a sub-router on the router's own path).
		at(c.Rule(c.M(pkg, "Router", "NewRoute"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub}}}),
			&c.Summary{NResults: 1, Complete: true, Results: fresh}),
		// route.go:335-340 Methods: adds a method matcher to the route (the names upper-cased) and returns the route.
		// The route's other matchers (Host, Headers, Queries, Schemes) have no place in an item and are not stated.
		at(c.Rule(c.M(pkg, "Route", "Methods"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireMatch, MethodArg: &a0}}}),
			&c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
				Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: c.Recv(), To: c.Res(0), How: c.HowCopy}}}),
		// route.go:494-499 Subrouter: a new router with a copy of the route's configuration (its path prefix), added
		// to the route as a matcher.
		at(c.Rule(c.M(pkg, "Route", "Subrouter"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub}}}),
			&c.Summary{NResults: 1, Complete: true, Results: fresh}),
	}
}
