// Package http is the catalogue of net/http: the server mux's registrations, request values a handler reads, and
// the client's network effect.
//
// A handler runs concurrently with itself: net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package http

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "net/http"

// Package is the net/http catalogue package.
var Package = &c.Package{ID: 1, Name: "http", Entries: entries()}

// request is the request a handler is passed (catalog.HTTPRequest).
var request = c.HTTPRequest()

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	route := func(callee c.Callee) c.Entry {
		// a mux pattern is the whole route; the package functions register on DefaultServeMux
		return c.Rule(callee, c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny, PathForm: c.PathMethodPrefixed,
			Path: &a0, Handler: &a1, Join: c.JoinAbsolute, DefaultRouter: callee.Recv == ""}}})
	}
	param := func(recv, name string, src model.InputSource) c.Entry {
		return c.Rule(c.M(pkg, recv, name), c.Entry{
			Wiring: []c.Wiring{{Kind: c.WireRequestParam, Path: &a0, Source: src}}})
	}
	net := func(callee c.Callee) c.Entry {
		return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelNetwork}})
	}
	// handleFunc is HandleFunc's summary (net/http@go1.25.7 src/net/http/server.go:2881-2887 the mux's, 2901-2907 the
	// package's on DefaultServeMux, 2321-2323 HandlerFunc.ServeHTTP): it registers handler for the pattern (it panics
	// on a pattern it cannot register) and returns; the server calls handler later, for each request matching the
	// pattern, with a ResponseWriter it makes and the request the client sent.
	handleFunc := func(callee c.Callee) c.Entry {
		e := route(callee)
		s := &c.Summary{Params: 2, Complete: true, Panics: true, Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated,
			Params: []c.Passed{c.Made(), request}}}}
		if callee.Recv != "" { // the mux holds the pattern and the handler
			s.Flows = []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}}
		}
		e.Summary, e.Module, e.Versions = s, c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	// handle is Handle's summary (server.go:2870-2876 the mux's, 2891-2897 the package's on DefaultServeMux,
	// 2909-2913 register panics on a pattern it cannot register, 2847-2862 ServeMux.ServeHTTP): the mux keeps the
	// pattern and the handler; the server calls the handler's ServeHTTP later, for each matching request.
	serve := c.M(pkg, "Handler", "ServeHTTP")
	handle := func(callee c.Callee) c.Entry {
		e := route(callee)
		s := &c.Summary{Params: 2, Complete: true, Panics: true, Callbacks: []c.Callback{{Function: a1, Method: &serve, When: c.WhenRepeated,
			Params: []c.Passed{c.Made(), request}}}}
		if callee.Recv != "" {
			s.Flows = []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}}
		}
		e.Summary, e.Module, e.Versions = s, c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	return []c.Entry{
		c.Rule(c.Fn(pkg, "NewServeMux"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}),
		handle(c.M(pkg, "ServeMux", "Handle")), handleFunc(c.M(pkg, "ServeMux", "HandleFunc")),
		// The package functions register on DefaultServeMux, one router of the program. net/http has no middleware
		// registration: a handler is wrapped by the caller before it is registered.
		handle(c.Fn(pkg, "Handle")), handleFunc(c.Fn(pkg, "HandleFunc")),
		param("Request", "FormValue", model.InputForm), param("Request", "PostFormValue", model.InputForm),
		param("Request", "PathValue", model.InputPath), param("Request", "Cookie", model.InputCookie),
		param("Header", "Get", model.InputHeader),
		net(c.Fn(pkg, "Get")), net(c.Fn(pkg, "Post")), net(c.Fn(pkg, "Head")), net(c.Fn(pkg, "PostForm")),
		net(c.M(pkg, "Client", "Do")), net(c.M(pkg, "Client", "Get")), net(c.M(pkg, "Client", "Post")),
		net(c.M(pkg, "Client", "Head")), net(c.M(pkg, "Client", "PostForm")),
		served(c.Fn(pkg, "ListenAndServe"), 2, a1), served(c.Fn(pkg, "ListenAndServeTLS"), 4, c.Arg(3)),
		accepting(served(c.Fn(pkg, "Serve"), 2, a1), true), accepting(served(c.Fn(pkg, "ServeTLS"), 4, a1), false),
		serverServed(c.M(pkg, "Server", "ListenAndServe")), serverServed(c.M(pkg, "Server", "ListenAndServeTLS")),
		serverServed(c.M(pkg, "Server", "Serve")), serverServed(c.M(pkg, "Server", "ServeTLS")),
	}
}

// served is a package function that serves handler on the network (net/http@go1.25.7 src/net/http/server.go:
// 2969-2972 Serve, 2986-2989 ServeTLS, 3702-3705 ListenAndServe, 3712-3715 ListenAndServeTLS): it makes a Server
// whose Handler is handler and runs it; the server calls handler's ServeHTTP later, for each request, on a goroutine
// per connection (3494 go c.serve), with a ResponseWriter it makes and the request the client sent (3331-3341
// serverHandler.ServeHTTP; a nil handler is DefaultServeMux, 3333-3335). It always returns a non-nil error
// (3700, 2985). The handler is served: a root (WireServe), never a router it registers on.
func served(callee c.Callee, params uint8, handler c.Endpoint) c.Entry {
	serveHTTP := c.M(pkg, "Handler", "ServeHTTP")
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelNetwork}, Module: c.StandardModule,
		Versions: c.Versions{Min: "go1.25.7", Max: "go1.25.7"},
		Wiring:   []c.Wiring{{Kind: c.WireServe, Runs: model.RunsConcurrent, Handler: &handler, NilServesDefault: true}},
		Summary: &c.Summary{Params: params, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: handler, Method: &serveHTTP, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), request}}}}})
}

// accepting is e, the rule of a function serving the connections of the listener that is its argument 0: it calls the
// listener's Accept until that fails, and returns that error (server.go:3462-3481; ErrServerClosed only of a Server the
// program can shut down, which it does not hold here). whole: it returns no other; ServeTLS may return the error of
// loading its certificate (3511-3541), which no row states.
func accepting(e c.Entry, whole bool) c.Entry {
	accept, failed := c.M("net", "Listener", "Accept"), c.Res(0)
	e.Summary.Complete = whole
	e.Summary.Results, e.Summary.Facts = []c.Result{{Slot: 0, Nil: c.NilNever}}, []c.Fact{c.NotNil(0)}
	e.Summary.Callbacks = append(e.Summary.Callbacks, c.Callback{Function: c.Arg(0), Method: &accept, When: c.WhenEach,
		Results: []c.Returned{{How: c.HowCopy}, {To: &failed, How: c.HowCopy}}})
	return e
}

// serverServed is a Server method that serves the server's Handler field on the network (server.go:3377
// ListenAndServe, 3433 Serve, 3511 ServeTLS, 3732 ListenAndServeTLS; the field is read per request, 3332). The
// handler is a field below the receiver, which no stored wiring row names: the item is Open (NotBuilt).
func serverServed(callee c.Callee) c.Entry {
	handler := c.Recv().At("Handler")
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelNetwork}, Module: c.StandardModule,
		Versions: c.Versions{Min: "go1.25.7", Max: "go1.25.7"},
		Wiring:   []c.Wiring{{Kind: c.WireServe, Runs: model.RunsConcurrent, Handler: &handler}}})
}
