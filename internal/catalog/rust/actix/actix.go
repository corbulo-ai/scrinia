// Package actix is the catalogue of actix-web 4 (the Cargo package actix-web): the application and its scopes,
// resources and routes as routers, the registrations that put one inside another, middleware, and the server that
// runs the application factory. Keys are the identities the Rust front end gives a call: the package, the declaring
// module path and type, the member (app.rs declares App in the private module app, so App::route is
// actix-web app::App route; web::scope is the function web::scope).
//
// Read at actix-web 4.12.1 and 4.13.0 (the stubbed versions; the declarations the rules key on are the same in both,
// src/app.rs, scope.rs, resource.rs, route.rs, config.rs, web.rs). How the pieces compose:
//   - App::route(path, route) and Scope::route are Resource::new(path).route(route) given to service (app.rs:227-233,
//     scope.rs:260-266): the route object is mounted under the path;
//   - a resource registers under its own pattern, with a leading slash ensured at the root (resource.rs:428-432);
//     inside a scope the scope's pattern is its prefix (scope.rs:388-400): paths join as the prefix without its
//     trailing slashes, a slash, the path (JoinSlashTrimmed);
//   - wrap wraps the whole service of the App, Scope, Resource or Route it is called on, whatever the order of the
//     registrations (app.rs:339, scope.rs:297, resource.rs:259, route.rs:48): scope All;
//   - guard and method add a matcher to the route, resource or scope (route.rs:136-160, resource.rs:127,
//     scope.rs:108): Route::method's argument is an http::Method (actix-web re-exports actix-http's, which is the
//     http crate's), named by its constant (Method::POST); guard's is a guard value, a method one when it is the
//     result of guard::Get/Post/… (guard/mod.rs:325-353, MethodGuard), else Open (DynamicName);
//   - web::get/post/put/patch/delete/head/trace are Route::new().method(Method::X) (web.rs:102-129, the crate's
//     method_route! macro) and web::method(m) is Route::new().method(m) (web.rs:144): routers whose routes have that
//     method; web::route() is Route::new(), a route of any method (web.rs:97);
//   - Route::to and Resource::to register the handler with the method of the route or resource they are called on:
//     the method its maker states, narrowed by its guards (route.rs:210; resource.rs:241);
//   - configure calls its function now with a ServiceConfig whose registrations join the receiver's (app.rs:185,
//     scope.rs:186, config.rs:374).
//
// A handler runs concurrently with itself: HttpServer::new takes a factory it calls once per worker thread
// (server.rs:112 new, 1102 run; the workers default to the number of physical cores, server.rs workers), each worker
// serving its own App, and a worker interleaves the requests it has in flight.
//
// Not stated here (WHAT THE FILES DID NOT TELL ME in the proof): web::to, the #[get]/#[post]/#[route]
// attribute routes (actix-web-codegen's proc-macro attributes: no stored row names an attribute), request
// extractors (a handler parameter's type decides what it is given: no rule form keys on a parameter's type), and
// app_data/Data (state injection has no stored wiring form).
package actix

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "actix-web"

// Package is the actix-web catalogue package.
var Package = &c.Package{ID: 110, Name: "actix-web", Entries: entries()}

var versions = c.Versions{Min: "4.12.1", Max: "4.13.0"}

const (
	app      = "app::App"
	scope    = "scope::Scope"
	resource = "resource::Resource"
	route    = "route::Route"
	config   = "config::ServiceConfig"
	server   = "server::HttpServer"
)

func entries() []c.Entry {
	a0, a1, recv := c.Arg(0), c.Arg(1), c.Recv()
	at := func(callee c.Callee, w []c.Wiring, s *c.Summary) c.Entry {
		e := c.Rule(callee, c.Entry{Wiring: w, Summary: s})
		e.Module, e.Versions = pkg, versions
		return e
	}
	// fresh is a constructor's summary: its result is a new object.
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	// builder is a builder method's summary: it returns its receiver unchanged (`mut self … -> Self`,
	// ServiceConfig's `&mut self … -> &mut Self`), so registrations chained on its result are on the same object
	// (the router's trajectory). What it keeps of its arguments (value hops) is not stated here: those
	// are kind-1 rules.
	builder := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, Flows: []c.Flow{{From: recv, To: c.Res(0), How: c.HowCopy}}}
	}
	// later is a builder method keeping a function the server calls per request.
	later := func(fn c.Endpoint) *c.Summary {
		s := builder(fn.Index + 1)
		s.Callbacks = []c.Callback{{Function: fn, When: c.WhenRepeated}}
		return s
	}
	// configured is configure's summary: the function is called now, with a ServiceConfig the call makes.
	configured := func() *c.Summary {
		s := builder(1)
		s.Callbacks = []c.Callback{{Function: a0, When: c.WhenNow, Params: []c.Passed{c.Made()}}}
		return s
	}
	mountAt := []c.Wiring{{Kind: c.WireMount, Path: &a0, Handler: &a1, Join: c.JoinSlashTrimmed}}
	mount := []c.Wiring{{Kind: c.WireMount, Handler: &a0}}
	use := []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseAll}}
	// methodValues are the values that name a request method where a method or a guard is passed: the http crate's
	// Method constants (http 0.2.12 src/method.rs:73-97), also as actix-http's re-export of http's Method
	// (actix-http 3.22.0 src/lib.rs:32: the identity the front end gives Method::POST named through actix_web::http
	// while actix-http is not read), and actix-web's method guards (guard/mod.rs:345-353)
	var methodValues []c.MethodValue
	for _, m := range []struct {
		konst, guard string
		method       model.RequestMethod
	}{{"GET", "Get", model.MethodGet}, {"POST", "Post", model.MethodPost}, {"PUT", "Put", model.MethodPut},
		{"DELETE", "Delete", model.MethodDelete}, {"HEAD", "Head", model.MethodHead}, {"OPTIONS", "Options", model.MethodOptions},
		{"CONNECT", "Connect", model.MethodConnect}, {"PATCH", "Patch", model.MethodPatch}, {"TRACE", "Trace", model.MethodTrace}} {
		methodValues = append(methodValues, c.MethodValue{Callee: c.Fn("http", "method::Method::"+m.konst), Method: m.method},
			c.MethodValue{Callee: c.Fn("actix-http", "Method::"+m.konst), Method: m.method},
			c.MethodValue{Callee: c.Fn(pkg, "guard::"+m.guard), Method: m.method})
	}
	match := []c.Wiring{{Kind: c.WireMatch, MethodArg: &a0, MethodValues: methodValues}}
	group := []c.Wiring{{Kind: c.WireGroup, Handler: &a0}}
	sub := []c.Wiring{{Kind: c.WireSub, Path: &a0, Join: c.JoinSlashTrimmed}}
	out := []c.Entry{
		at(c.M(pkg, app, "new"), []c.Wiring{{Kind: c.WireRouter}}, fresh(0)),
		at(c.Fn(pkg, "web::scope"), sub, fresh(1)),
		at(c.M(pkg, scope, "new"), sub, fresh(1)),
		at(c.Fn(pkg, "web::resource"), sub, fresh(1)),
		at(c.M(pkg, resource, "new"), sub, fresh(1)),
		at(c.Fn(pkg, "web::route"), []c.Wiring{{Kind: c.WireRouter}}, fresh(0)),
		at(c.Fn(pkg, "web::method"), []c.Wiring{{Kind: c.WireRouter, MethodArg: &a0, MethodValues: methodValues}}, fresh(1)),
		at(c.M(pkg, route, "new"), []c.Wiring{{Kind: c.WireRouter}}, fresh(0)),
		// Route::to and Resource::to keep the handler the route calls for each request it matches (route.rs:215,
		// resource.rs:241): a route of its router's method, any until a maker or a matcher narrows it
		at(c.M(pkg, route, "to"), []c.Wiring{{Kind: c.WireRoute, Method: model.MethodAny, RouterMethod: true, Handler: &a0,
			Runs: model.RunsConcurrent}, {Kind: c.WireUse, Scope: c.UseParams}}, later(a0)),
		at(c.M(pkg, resource, "to"), []c.Wiring{{Kind: c.WireRoute, Method: model.MethodAny, RouterMethod: true, Handler: &a0,
			Runs: model.RunsConcurrent}, {Kind: c.WireUse, Scope: c.UseParams}}, later(a0)),
		at(c.M(pkg, resource, "route"), mount, builder(1)),
		at(c.M(pkg, server, "new"), nil, &c.Summary{Params: 1, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated}}}),
	}
	for _, m := range []struct {
		name   string
		method model.RequestMethod
	}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"patch", model.MethodPatch},
		{"delete", model.MethodDelete}, {"head", model.MethodHead}, {"trace", model.MethodTrace}} {
		out = append(out, at(c.Fn(pkg, "web::"+m.name), []c.Wiring{{Kind: c.WireRouter, Method: m.method}}, fresh(0)))
	}
	for _, r := range []string{app, scope, config} {
		out = append(out,
			at(c.M(pkg, r, "route"), mountAt, builder(2)),
			at(c.M(pkg, r, "service"), mount, builder(1)))
	}
	for _, r := range []string{app, scope, config} {
		out = append(out, at(c.M(pkg, r, "configure"), group, configured()))
	}
	for _, r := range []string{app, scope, resource, route} {
		out = append(out, at(c.M(pkg, r, "wrap"), use, builder(1)))
	}
	// from_fn makes a middleware that calls the function for each request with the request and the rest of the chain
	// (middleware/from_fn.rs)
	held := fresh(1)
	held.Results, held.Flows, held.Callbacks = nil, []c.Flow{{From: a0, To: c.Res(0), How: c.HowCopy}}, []c.Callback{{Function: a0, When: c.WhenRepeated}}
	out = append(out, at(c.Fn(pkg, "middleware::from_fn::from_fn"), nil, held))
	for _, r := range []string{scope, resource, route} {
		out = append(out, at(c.M(pkg, r, "guard"), match, builder(1)))
	}
	out = append(out, at(c.M(pkg, route, "method"), match, builder(1)))
	return out
}
