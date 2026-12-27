// Package gin is the catalogue of github.com/gin-gonic/gin: engine construction, method registrations, groups and
// middleware. Static file routes, NoRoute/NoMethod handlers and the engine's options are not stated.
//
// A handler runs concurrently with itself: an Engine is an http.Handler (gin.go:583 ServeHTTP) that net/http
// serves, net/http@go1.25.7 src/net/http/server.go:3493 (Server.Serve: go c.serve(connCtx), a goroutine per connection).
package gin

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/gin-gonic/gin"

// Package is the gin catalogue package. Engine is a root router (gin.go:188-218 New: its embedded RouterGroup has
// basePath "/" and root true; gin has no API mounting an Engine under a prefix, and net/http serving it under one
// hands it the whole request path, so a route registered on an Engine has the path it registers).
var Package = &c.Package{ID: 25, Name: "gin", Entries: entries(), RootRouters: []c.TypeName{{Pkg: pkg, Name: "Engine"}},
	Cells: []c.Cell{{Name: body, Source: "gin@v1.10.0 context.go: Context.Request holds the client's *http.Request; the body " +
		"binding methods decode c.Request.Body (binding.JSON, XML, YAML, TOML Bind), GetRawData reads it whole"}}}

// body is a context's request body, as the handler's binding methods read it.
const body = pkg + ".Context#body"

// bodyBinds are the Context methods that decode the request body into their argument: Bind and ShouldBind (the
// binding the request's content type picks: a body or form binding for a request with a body), and the JSON, XML,
// YAML and TOML forms, the ShouldBindBodyWith ones keeping the body for another read. The Query, Header and Uri forms
// read no body; the With forms take the binding as an argument (not stated).
var bodyBinds = []string{"Bind", "BindJSON", "BindXML", "BindYAML", "BindTOML", "ShouldBind", "ShouldBindJSON", "ShouldBindXML",
	"ShouldBindYAML", "ShouldBindTOML", "ShouldBindBodyWithJSON", "ShouldBindBodyWithXML", "ShouldBindBodyWithYAML",
	"ShouldBindBodyWithTOML"}

var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"GET", model.MethodGet}, {"POST", model.MethodPost}, {"DELETE", model.MethodDelete}, {"PATCH", model.MethodPatch},
	{"PUT", model.MethodPut}, {"OPTIONS", model.MethodOptions}, {"HEAD", model.MethodHead}, {"Any", model.MethodAny}}

func entries() []c.Entry {
	a0, a1, a2 := c.Arg(0), c.Arg(1), c.Arg(2)
	at := func(e c.Entry, s *c.Summary) c.Entry {
		e.Summary, e.Module, e.Versions = s, pkg, c.Versions{Min: "v1.10.0", Max: "v1.10.0"}
		return e
	}
	// A handler (gin.HandlerFunc, func(*Context)) runs later, per request, with the context the engine fills from the
	// client's request (gin.go:583-592 ServeHTTP, context.go:182-188 Next runs the chain in order).
	invoked := func(fn c.Endpoint) []c.Callback {
		return []c.Callback{{Function: fn, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest, Body: body}}}}
	}
	// registered is a route registration's summary (routergroup.go:86-91 handle: the path is joined to the group's
	// base path, the group's handlers are copied in front of the call's (241-248 combineHandlers), the chain is added
	// to the engine's tree (gin.go:336-358 addRoute panics on a path not starting with "/" or an empty chain); the
	// group, or its engine for the root group, is returned (254-259)).
	registered := func(path, handlers c.Endpoint) *c.Summary {
		return &c.Summary{Params: handlers.Index + 1, Variadic: true, NResults: 1, Complete: true, Panics: true,
			Flows: []c.Flow{{From: path, To: c.Recv(), How: c.HowDerived}, {From: handlers, To: c.Recv(), How: c.HowCopy},
				{From: c.Recv(), To: c.Res(0), How: c.HowDerived}},
			Callbacks: invoked(handlers)}
	}
	// used is Use's summary (routergroup.go:65-68: appends to the group's handlers, which later registrations and
	// groups copy; gin.go:312-317 the engine's Use also rebuilds its 404 and 405 chains).
	used := func() *c.Summary {
		return &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
			Flows:     []c.Flow{{From: a0, To: c.Recv(), How: c.HowCopy}, {From: c.Recv(), To: c.Res(0), How: c.HowDerived}},
			Callbacks: invoked(a0)}
	}
	newEngine := func() *c.Summary {
		return &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: a0, When: c.WhenNow, Params: []c.Passed{c.Made()}}}}
	}
	out := []c.Entry{
		// gin.go:188-218 New, 221-226 Default (New, then Use(Logger(), Recovery())): a new engine, then each option
		// function called once with it (gin.go:228-236 With); an option is a repository function the engine is handed to.
		at(c.Rule(c.Fn(pkg, "New"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}), newEngine()),
		at(c.Rule(c.Fn(pkg, "Default"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRouter}}}), newEngine()),
		// gin.go:312-317 Use returns the engine itself: a route registered through the result is on the same router
		at(c.Rule(c.M(pkg, "Engine", "Use"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Rest: true, Scope: c.UseLater, Alias: true}}}), used()),
	}
	// RouterGroup's methods are the engine's too (it embeds its root group); IRoutes and IRouter are its interfaces.
	for _, recv := range []string{"RouterGroup", "IRoutes"} {
		for _, v := range verbs {
			out = append(out, at(c.Rule(c.M(pkg, recv, v.name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: v.method,
				Path: &a0, Handler: &a1, Chain: true, Join: c.JoinClean}}}), registered(a0, a1)))
		}
		for _, name := range []string{"Handle", "Match"} { // the method, or the methods, are the first argument
			out = append(out, at(c.Rule(c.M(pkg, recv, name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRoute, Runs: model.RunsConcurrent, Method: model.MethodAny,
				MethodArg: &a0, Path: &a1, Handler: &a2, Chain: true, Join: c.JoinClean}}}), registered(a1, a2)))
		}
		// routergroup.go:65-68 Use returns group.returnObj(): the same group, or the engine for the root group
		out = append(out, at(c.Rule(c.M(pkg, recv, "Use"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Rest: true, Scope: c.UseLater, Alias: true}}}), used()))
	}
	// routergroup.go:72-78 Group: a new group whose base path is the joined path (utils.go:128-138 joinPaths) and
	// whose handlers are the receiver's, then the call's.
	for _, recv := range []string{"RouterGroup", "IRouter"} {
		made := func(e c.Entry) c.Entry { return e }
		if recv == "IRouter" { // the interface
			made = c.OfInterface
		}
		out = append(out, made(at(c.Rule(c.M(pkg, recv, "Group"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireSub, Path: &a0, Join: c.JoinClean},
			{Kind: c.WireUse, Handler: &a1, Rest: true, Scope: c.UseMade}}}),
			&c.Summary{Params: 2, Variadic: true, NResults: 1, Complete: true, Panics: true,
				Results:   []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Flows:     []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}, {From: a1, To: c.Res(0), How: c.HowCopy}},
				Callbacks: invoked(a1)})))
	}
	// the body reads: a binding decodes the body into what its argument points at; GetRawData returns its bytes
	into := c.Arg(0)
	into.Below = true
	for _, name := range bodyBinds {
		out = append(out, at(c.Rule(c.M(pkg, "Context", name), c.Entry{}), &c.Summary{Params: 1, NResults: 1,
			Flows: []c.Flow{{From: c.CellOf(c.Recv(), body), To: into, How: c.HowDerived}}}))
	}
	out = append(out, at(c.Rule(c.M(pkg, "Context", "GetRawData"), c.Entry{}), &c.Summary{NResults: 2,
		Flows: []c.Flow{{From: c.CellOf(c.Recv(), body), To: c.Res(0), How: c.HowCopy}}}))
	return out
}
