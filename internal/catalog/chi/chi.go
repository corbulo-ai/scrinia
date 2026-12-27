// Package chi is the catalogue of github.com/go-chi/chi/v5 and of its releases before v5, which import as
// github.com/go-chi/chi (v1.5.0 to v4.1.2): router construction, route, group, mount and middleware registration,
// path parameters.
//
// A handler runs concurrently with itself: a Mux is an http.Handler (mux.go:63 ServeHTTP) that net/http serves,
// net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package chi

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// module is one import path of chi with the versions its rules are read at.
type module struct {
	pkg      string
	versions c.Versions
}

// The summaries are read at v5.2.5 (the lines cited); v5.0.12 and v5.2.3 state the same: their mux.go differs in
// how Handle and HandleFunc split a "METHOD /path" pattern (not stated here), in Match/Find and in setting the
// request's path values, and chain.go is identical. github.com/go-chi/chi is read at every release from v1.5.0 to
// v4.1.2 (v1.5.x re-tag v4.1.2 with a go.mod; the module's other versions, v0.9.0 and v1.0.0, have the older
// interface{} handler API and no rule): NewRouter, Get and its siblings, Handle, HandleFunc, Group, Use and chain
// are the same code in every one of them; Route, With and Mount differ only in how they build the inline mux, the
// not-found handlers and the mounted route path (v4.1.2 mux.go:263-270 Route: fn is called when not nil, then
// Mount, which panics on an existing pattern; 226-250 With; 279-319 Mount: mountHandler calls handler.ServeHTTP),
// none of which the rules state.
var modules = []module{
	{pkg: "github.com/go-chi/chi/v5", versions: c.Versions{Min: "v5.0.12", Max: "v5.2.5"}},
	{pkg: "github.com/go-chi/chi", versions: c.Versions{Min: "v1.5.0", Max: "v4.1.2"}},
}

// Package is the chi catalogue package.
var Package = &c.Package{ID: 10, Name: "chi", Entries: entries()}

var methods = map[string]model.RequestMethod{"Get": model.MethodGet, "Head": model.MethodHead, "Post": model.MethodPost,
	"Put": model.MethodPut, "Patch": model.MethodPatch, "Delete": model.MethodDelete, "Options": model.MethodOptions,
	"Connect": model.MethodConnect, "Trace": model.MethodTrace}

var methodOrder = []string{"Get", "Head", "Post", "Put", "Patch", "Delete", "Options", "Connect", "Trace"}

func entries() []c.Entry {
	var out []c.Entry
	for _, m := range modules {
		out = append(out, entriesOf(m)...)
	}
	return out
}

// entriesOf are the rules of one import path of chi; the library lines cited are v5.2.5's (modules says where the
// earlier releases agree).
func entriesOf(m module) []c.Entry {
	pkg := m.pkg
	a0, a1 := c.Arg(0), c.Arg(1)
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "NewRouter"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}},
			Summary: &c.Summary{NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.Fn(pkg, "NewMux"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}},
			Summary: &c.Summary{NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.Fn(pkg, "URLParam"), c.Entry{
			Wiring:  []c.Wiring{{Kind: c.WireRequestParam, Path: &a1, Source: model.InputPath}},
			Summary: &c.Summary{Params: 2, NResults: 1, Flows: []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}}}}),
	}
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, m.versions
		return e
	}
	// handled is a verb's summary (chi/v5@v5.2.5 mux.go:155-157 Get and its siblings, 121-123 HandleFunc, 416-437
	// handle): the mux keeps the pattern and the handler in its tree (it panics on a pattern not starting with "/")
	// and returns; the server calls the handler later, for each matching request, with its ResponseWriter and the
	// request the client sent.
	handled := func() *c.Summary {
		return &c.Summary{Params: 2, Complete: true, Panics: true,
			Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}},
			Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), c.HTTPRequest()}}}}
	}
	// grouped is Route's and Group's summary (mux.go:272-280 Route, 262-268 Group): the mux makes a sub-router,
	// calls fn with it before returning, and returns it (Route panics on a nil fn).
	grouped := func(fn c.Endpoint, panics bool) *c.Summary {
		return &c.Summary{Params: fn.Index + 1, NResults: 1, Complete: true, Panics: panics,
			Results:   []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: fn, When: c.WhenNow, Params: []c.Passed{c.Made()}}}}
	}
	serve := c.M("net/http", "Handler", "ServeHTTP")
	self := c.Recv()
	// served is Handle's and Mount's summary (mux.go:109-117 Handle, 416-437 handle; 289-340 Mount, 322 the mounted
	// handler's ServeHTTP): the mux keeps the pattern and the handler (both panic on a pattern they cannot take)
	// and returns; the handler's ServeHTTP runs later, for each matching request, with the server's ResponseWriter
	// and the client's request.
	served := func() *c.Summary {
		return &c.Summary{Params: 2, Complete: true, Panics: true,
			Flows: []c.Flow{{From: a0, To: c.Recv(), How: c.HowDerived}, {From: a1, To: c.Recv(), How: c.HowCopy}},
			Callbacks: []c.Callback{{Function: a1, Method: &serve, When: c.WhenRepeated,
				Params: []c.Passed{c.Made(), c.HTTPRequest()}}}}
	}
	// wrapped is what Use and With do with their middleware (mux.go:100-105 Use: panics once the mux has a handler,
	// i.e. after its first route; 236-257 With: a new inline mux sharing the receiver's tree; chain.go:36-49 chain
	// and mux.go:513-515, 428-430: each middleware is called later, once, when the stack is built, with the next
	// handler — the mux's own routing handler, a route's handler held in the mux's tree, or the next middleware's
	// result — and the handler it returns runs in front of that one, the first registered outermost).
	wrapped := func(results uint8) *c.Summary {
		s := &c.Summary{Params: 1, Variadic: true, NResults: results, Complete: true, Panics: results == 0,
			Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassBelow, From: &self, Derived: true}}}}}
		if results == 0 {
			s.Flows = []c.Flow{{From: a0, To: c.Recv(), How: c.HowCopy}}
		} else {
			s.Results = []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
			s.Flows = []c.Flow{{From: a0, To: c.Res(0), How: c.HowCopy}}
		}
		return s
	}
	// Calls on a *Mux and through the Router interface name different receivers; both are the same registration.
	for _, recv := range []string{"Mux", "Router"} {
		made := func(e c.Entry) c.Entry { return e }
		if recv == "Router" {
			made = c.OfInterface
		}
		for _, m := range methodOrder {
			out = append(out, at(c.Rule(c.M(pkg, recv, m), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: methods[m], Path: &a0, Handler: &a1, Join: c.JoinConcat}}}), handled()))
		}
		out = append(out,
			at(c.Rule(c.M(pkg, recv, "Handle"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny, Path: &a0, Handler: &a1, Join: c.JoinConcat}}}), served()),
			at(c.Rule(c.M(pkg, recv, "HandleFunc"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny, Path: &a0, Handler: &a1, Join: c.JoinConcat}}}), handled()),
			made(at(c.Rule(c.M(pkg, recv, "Route"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireGroup, Path: &a0, Handler: &a1, Join: c.JoinConcat, Returns: true}}}), grouped(a1, true))),
			made(at(c.Rule(c.M(pkg, recv, "Group"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireGroup, Handler: &a0, Returns: true}}}), grouped(a0, false))),
			made(at(c.Rule(c.M(pkg, recv, "With"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireWith, Handler: &a0, Rest: true, Scope: c.UseMade}}}), wrapped(1))),
			at(c.Rule(c.M(pkg, recv, "Mount"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireMount, Path: &a0, Handler: &a1, Join: c.JoinConcat}}}), served()),
			at(c.Rule(c.M(pkg, recv, "Use"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Rest: true, Scope: c.UseLater}}}), wrapped(0)),
		)
	}
	return out
}
