// Package httprouter is the catalogue of github.com/julienschmidt/httprouter: construction and method
// registrations. The router has no groups and no middleware. ServeFiles and the router's NotFound, MethodNotAllowed
// and PanicHandler fields are not stated.
//
// A handler runs concurrently with itself: a Router is an http.Handler (router.go:378 ServeHTTP) that net/http
// serves, net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package httprouter

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/julienschmidt/httprouter"

// Package is the httprouter catalogue package.
var Package = &c.Package{ID: 28, Name: "httprouter", Entries: entries()}

var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"GET", model.MethodGet}, {"HEAD", model.MethodHead}, {"OPTIONS", model.MethodOptions}, {"POST", model.MethodPost},
	{"PUT", model.MethodPut}, {"PATCH", model.MethodPatch}, {"DELETE", model.MethodDelete}}

func entries() []c.Entry {
	a0, a1, a2 := c.Arg(0), c.Arg(1), c.Arg(2)
	serve := c.M("net/http", "Handler", "ServeHTTP")
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, c.Versions{Min: "v1.3.0", Max: "v1.3.0"}
		return e
	}
	// registered is a registration's summary (router.go:244-262 Handle: panics on a path not starting with "/",
	// adds the handle to the method's tree (the tree panics on a conflicting path); 378-452 ServeHTTP calls the
	// found handle with the server's ResponseWriter, the client's request and the path's parameters).
	registered := func(path, h c.Endpoint, method *c.Callee, params []c.Passed) *c.Summary {
		return &c.Summary{Params: h.Index + 1, Complete: true, Panics: true,
			Flows:     []c.Flow{{From: path, To: c.Recv(), How: c.HowDerived}, {From: h, To: c.Recv(), How: c.HowCopy}},
			Callbacks: []c.Callback{{Function: h, Method: method, When: c.WhenRepeated, Params: params}}}
	}
	request := []c.Passed{c.Made(), c.HTTPRequest()}
	handle := append(append([]c.Passed{}, request...), c.Passed{Kind: c.PassExternal, Source: model.InputPath})
	route := func(method model.RequestMethod, methodArg *c.Endpoint, path, h c.Endpoint) []c.Wiring {
		return []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: method, MethodArg: methodArg, Path: &path, Handler: &h, Join: c.JoinAbsolute}}
	}
	out := []c.Entry{
		// router.go:192-199 New: a new router.
		at(c.Rule(c.Fn(pkg, "New"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}),
			&c.Summary{NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}),
		at(c.Rule(c.M(pkg, "Router", "Handle"), c.Entry{Wiring: route(model.MethodAny, &a0, a1, a2)}), registered(a1, a2, nil, handle)),
		// router.go:267-278 Handler wraps an http.Handler in a Handle that calls its ServeHTTP; 282-284 HandlerFunc
		// passes an http.HandlerFunc to Handler.
		at(c.Rule(c.M(pkg, "Router", "Handler"), c.Entry{Wiring: route(model.MethodAny, &a0, a1, a2)}), registered(a1, a2, &serve, request)),
		at(c.Rule(c.M(pkg, "Router", "HandlerFunc"), c.Entry{Wiring: route(model.MethodAny, &a0, a1, a2)}), registered(a1, a2, nil, request)),
	}
	for _, v := range verbs { // router.go:202-234: r.Handle(method, path, handle)
		out = append(out, at(c.Rule(c.M(pkg, "Router", v.name), c.Entry{Wiring: route(v.method, nil, a0, a1)}), registered(a0, a1, nil, handle)))
	}
	return out
}
