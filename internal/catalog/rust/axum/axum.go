// Package axum is the catalogue of axum's router at the lines a stub is shipped for, each its own rule set (0.x
// lines are majors of their own):
//   - 0.3, read at 0.3.4 (src/routing/mod.rs): Router::new makes a router; Router::route mounts a service (a method
//     router, a handler service) under a path; Router::merge mounts another router's routes with no prefix;
//   - 0.7, read at 0.7.9 (src/routing/mod.rs, path_router.rs, method_routing.rs): the same three, and the method
//     routers get/post/… of routing::method_routing, each a fresh MethodRouter holding a route of its method to the
//     handler (a held route: Router::route mounting the method router gives it its path).
//
// Keys are the identities the Rust front end gives a call: Router is declared in the module routing (axum
// routing::Router), the method routers in routing::method_routing.
//
// What stands in front of a route:
//   - Router::layer and Router::route_layer, MethodRouter::layer and route_layer wrap the routes registered on the router
//     before the call, those merged and nested into it before too, and none added later (0.7.9 routing/mod.rs layer:
//     path_router.layer maps every route there is; 0.8.9 the same): scope Earlier, the last one added the outermost;
//   - middleware::from_fn and from_fn_with_state make a layer that calls the function for each request with the request and the
//     rest of the chain (axum 0.7.9 middleware/from_fn.rs);
//   - nest mounts a router under a prefix, its "/" the prefix itself (0.7.9 path_router.rs path_for_nested_route, which also
//     drops one of two slashes where the prefix ends in one: JoinNest does not).
//
// Not stated here (WHAT THE FILES DID NOT TELL ME in the proof): 0.3's method routers (its handler_method_routing
// functions return a router type no rule here reads), nest_service, fallback, and the request extractors but String (the body,
// passed by the parameter's type: ParamsByType); Json, Form, Path, Query, Bytes and the rest are not stated.
package axum

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg     = "axum"
	router  = "routing::Router"
	methods = "routing::method_routing::"
)

// Package is the axum catalogue package.
var Package = &c.Package{ID: 111, Name: "axum", Entries: entries()}

func entries() []c.Entry {
	a0, a1, recv := c.Arg(0), c.Arg(1), c.Recv()
	at := func(v c.Versions, callee c.Callee, w []c.Wiring, s *c.Summary) c.Entry {
		e := c.Rule(callee, c.Entry{Wiring: w, Summary: s})
		e.Module, e.Versions = pkg, v
		return e
	}
	// builder: route and merge take self by value and return it (0.3.4 mod.rs:113-141, 210-237; 0.7.9 mod.rs:164-169,
	// 230-279), so registrations chained on the result are on the same router (its trajectory); what
	// they keep of their arguments is a kind-1 rule. route panics on a path that is empty or starts with no slash
	// (0.3.4 mod.rs:120-128; 0.7.9 path_router.rs:47-57, panic_on_err!), merge on two fallbacks (0.7.9 mod.rs:267).
	builder := func(params uint8, panics bool) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, Panics: panics, Flows: []c.Flow{{From: recv, To: c.Res(0), How: c.HowCopy}}}
	}
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	// one rule set for both lines read: a callee's rules are applied by identity, every set's together (derive's
	// Library), so a set per line would register each call twice; the range holds the lines between, which no stub
	// serves
	both := c.Versions{Min: "0.3.4", Max: "0.8.9"}
	v07 := c.Versions{Min: "0.7.9", Max: "0.8.9"}
	out := []c.Entry{
		at(both, c.M(pkg, router, "new"), []c.Wiring{{Kind: c.WireRouter}}, fresh(0)),
		// a route's path is the whole path at its router (matchit inserts it as written: 0.3.4 mod.rs:134, 0.7.9
		// path_router.rs:59-90): the service mounted there has no path of its own
		// (Alias: each returns self, so a route chained on its result is on the same router)
		at(both, c.M(pkg, router, "route"), []c.Wiring{{Kind: c.WireMount, Path: &a0, Handler: &a1, Join: c.JoinConcat, Alias: true}}, builder(2, true)),
		at(both, c.M(pkg, router, "merge"), []c.Wiring{{Kind: c.WireMount, Handler: &a0, Alias: true}}, builder(1, true)),
	}
	layer := []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseEarlier, Alias: true}}
	// serve runs the service it is given for every connection (0.7.9 serve.rs, 0.8.9 serve/mod.rs)
	out = append(out, at(v07, c.Fn(pkg, "serve::serve"), []c.Wiring{{Kind: c.WireServe, Handler: &a1}}, fresh(2)))
	for _, r := range []string{router, methods + "MethodRouter"} {
		for _, name := range []string{"layer", "route_layer"} {
			out = append(out, at(both, c.M(pkg, r, name), layer, builder(1, name == "route_layer")))
		}
	}
	out = append(out, at(both, c.M(pkg, router, "nest"), []c.Wiring{{Kind: c.WireMount, Path: &a0, Handler: &a1, Join: c.JoinNest, Alias: true}}, builder(2, true)),
		at(both, c.M(pkg, router, "with_state"), nil, builder(1, false)))
	// what answers a path no route has is kept beside the routes: the router is the same one (0.7.9 routing/mod.rs:303-345 fallback,
	// fallback_service, method_not_allowed_fallback, each tap_inner! over self)
	for _, name := range []string{"fallback", "fallback_service", "method_not_allowed_fallback"} {
		out = append(out, at(both, c.M(pkg, router, name), nil, builder(1, false)))
	}
	// the layer from_fn returns holds the function, which each request runs
	made := func(fn c.Endpoint) *c.Summary {
		return &c.Summary{Params: fn.Index + 1, NResults: 1, Complete: true, Flows: []c.Flow{{From: fn, To: c.Res(0), How: c.HowCopy}},
			Callbacks: []c.Callback{{Function: fn, When: c.WhenRepeated}}}
	}
	out = append(out, at(both, c.Fn(pkg, "middleware::from_fn::from_fn"), nil, made(a0)),
		at(both, c.Fn(pkg, "middleware::from_fn::from_fn_with_state"), nil, made(a1)))
	// 0.7.9 method_routing.rs:104-171, 437-445: get, post, … are top_level_handler_fn!, on(MethodFilter::X, handler)
	// = MethodRouter::new().on(filter, handler) (464-471): a fresh method router whose route of that method calls the
	// handler per request, on the tokio runtime's worker threads (several requests at once)
	// the handler's parameters are its extractors, each given what its type's FromRequest or FromRequestParts impl
	// takes from the request (0.7.9 handler/mod.rs:222-240: every parameter but the last from_request_parts, the
	// last from_request): String is FromRequest only (axum-core 0.4.5 extract/request_parts.rs:124-143, the body
	// buffered and read as UTF-8), so a String parameter is the request's body, a value from outside
	extractors := []c.ByType{{Type: c.Fn("alloc", "string::String"), Pass: &c.Passed{Kind: c.PassExternal, Source: model.InputBody}}}
	for _, m := range []struct {
		name   string
		method model.RequestMethod
	}{{"connect", model.MethodConnect}, {"delete", model.MethodDelete}, {"get", model.MethodGet}, {"head", model.MethodHead},
		{"options", model.MethodOptions}, {"patch", model.MethodPatch}, {"post", model.MethodPost}, {"put", model.MethodPut},
		{"trace", model.MethodTrace}} {
		s := fresh(1)
		s.Callbacks = []c.Callback{{Function: a0, When: c.WhenRepeated, ParamsByType: extractors}}
		out = append(out, at(v07, c.Fn(pkg, methods+m.name),
			[]c.Wiring{{Kind: c.WireRoute, Method: m.method, Handler: &a0, Held: true, Runs: model.RunsConcurrent},
				{Kind: c.WireUse, Scope: c.UseParams}}, s))
	}
	return out
}
