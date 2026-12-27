// Package echo is the catalogue of github.com/labstack/echo/v4: construction, method registrations, groups and
// middleware. The router's own insertion (what a registration panics on) was not read: the registration rules are
// not complete. Pre middleware, static file routes and host routers are not stated.
//
// A handler runs concurrently with itself: an Echo is an http.Handler (echo.go:648 ServeHTTP) that net/http
// serves, net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package echo

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/labstack/echo/v4"

// Package is the echo catalogue package.
var Package = &c.Package{ID: 26, Name: "echo", Entries: entries(), Cells: []c.Cell{{Name: body,
	Source: "echo@v4.11.4 context.go: the context holds the client's *http.Request (Request()); bind.go DefaultBinder.BindBody decodes its Body"}}}

// body is a context's request body, as Bind reads it. Request().Body, the same bytes read through the returned
// request's field, is not stated: no row writes the result's Body from the context.
const body = pkg + ".Context#body"

var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"CONNECT", model.MethodConnect}, {"DELETE", model.MethodDelete}, {"GET", model.MethodGet}, {"HEAD", model.MethodHead},
	{"OPTIONS", model.MethodOptions}, {"PATCH", model.MethodPatch}, {"POST", model.MethodPost}, {"PUT", model.MethodPut},
	{"TRACE", model.MethodTrace}, {"Any", model.MethodAny}}

func entries() []c.Entry {
	a0, a1, a2, a3 := c.Arg(0), c.Arg(1), c.Arg(2), c.Arg(3)
	self := c.Recv()
	at := func(e c.Entry, s *c.Summary) c.Entry {
		if s != nil {
			e.Summary = s
		}
		e.Module, e.Versions = pkg, c.Versions{Min: "v4.11.4", Max: "v4.11.4"}
		return e
	}
	// A handler (func(Context) error) runs later, per request, with the context echo fills from the client's
	// request (echo.go:648-675 ServeHTTP). A middleware (func(next HandlerFunc) HandlerFunc) is called later, when a
	// request is served, with the next handler — the route's handler or the next middleware's result — the first
	// listed outermost (echo.go:1011-1016 applyMiddleware).
	handler := func(fn c.Endpoint) c.Callback {
		return c.Callback{Function: fn, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest, Body: body}}}
	}
	wraps := func(fn c.Endpoint) c.Callback {
		return c.Callback{Function: fn, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassBelow, From: &self, Derived: true}}}
	}
	// registered is a route registration (echo.go:576-590 add: the router keeps a function applying the call's
	// middleware to the handler; group.go:120-128 Group.Add puts the group's middleware in front and its prefix
	// before the path, as written).
	registered := func(path, h, m c.Endpoint) *c.Summary {
		return &c.Summary{Params: m.Index + 1, Variadic: true, NResults: 1,
			Flows: []c.Flow{{From: path, To: c.Recv(), How: c.HowDerived}, {From: h, To: c.Recv(), How: c.HowCopy},
				{From: m, To: c.Recv(), How: c.HowCopy}},
			Callbacks: []c.Callback{handler(h), wraps(m)}}
	}
	route := func(method model.RequestMethod, methodArg *c.Endpoint, path, h, m c.Endpoint) []c.Wiring {
		return []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: method, MethodArg: methodArg, Path: &path, Handler: &h, Join: c.JoinConcat},
			{Kind: c.WireUse, Handler: &m, Rest: true, Scope: c.UseCall}}
	}
	used := func(scope c.UseScope, complete bool) c.Entry {
		return c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Rest: true, Scope: scope}},
			Summary: &c.Summary{Params: 1, Variadic: true, Complete: complete,
				Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowCopy}}, Callbacks: []c.Callback{wraps(a0)}}}
	}
	out := []c.Entry{
		// echo.go:362-388 New: a new Echo.
		at(c.Rule(c.Fn(pkg, "New"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}),
			&c.Summary{NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}),
	}
	for _, recv := range []string{"Echo", "Group"} {
		for _, v := range verbs {
			out = append(out, at(c.Rule(c.M(pkg, recv, v.name), c.Entry{Wiring: route(v.method, nil, a0, a1, a2)}), registered(a0, a1, a2)))
		}
		for _, name := range []string{"Add", "Match"} { // the method, or the methods, are the first argument
			out = append(out, at(c.Rule(c.M(pkg, recv, name), c.Entry{Wiring: route(model.MethodAny, &a0, a1, a2, a3)}), registered(a1, a2, a3)))
		}
		// echo.go:607-611 Echo.Group: a new group with the prefix, its middleware registered with Group.Use;
		// group.go:98-105 Group.Group: the receiver's prefix then the argument, the receiver's middleware then the
		// call's.
		out = append(out, at(c.Rule(c.M(pkg, recv, "Group"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub, Path: &a0, Join: c.JoinConcat},
			{Kind: c.WireUse, Handler: &a1, Rest: true, Scope: c.UseMade}}}),
			&c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Flows:     []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}, {From: a1, To: c.Res(0), How: c.HowCopy}},
				Callbacks: []c.Callback{wraps(a1)}}))
	}
	// echo.go:473-475 Echo.Use appends to e.middleware, applied to whatever handler is found at each request
	// (654-657): in front of every route whatever the order. group.go:21-32 Group.Use appends to the group's
	// middleware, which a registration copies when it is made (120-128): in front of later registrations only; it
	// also registers catch-all not-found routes for the group (not stated: the rule is not complete).
	out = append(out, at(c.Rule(c.M(pkg, "Echo", "Use"), used(c.UseAll, true)), nil), at(c.Rule(c.M(pkg, "Group", "Use"), used(c.UseLater, false)), nil))
	// Context.Bind (an interface method, the contract of every context: bind.go DefaultBinder.Bind binds the path
	// and query parameters, then the body) decodes the body into what its argument points at
	into := c.Arg(0)
	into.Below = true
	out = append(out, at(c.Rule(c.M(pkg, "Context", "Bind"), c.Entry{Contract: true}), &c.Summary{Params: 1, NResults: 1,
		Flows: []c.Flow{{From: c.CellOf(c.Recv(), body), To: into, How: c.HowDerived}}}))
	return out
}
