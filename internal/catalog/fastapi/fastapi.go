// Package fastapi is the catalogue of FastAPI (py:fastapi; lang/python names a Python module m as py:m): the
// application and router objects, their route decorators, and the inclusion of a router in an application.
//
// Keys: as Flask's (catalog/flask): @app.get(path) is a call of the get method returning the decorator, keyed on the
// resolved method (py:fastapi, FastAPI or APIRouter, get), with the decorated declaration as the rule's target
// (catalog.Wiring.Target). A call with keyword arguments (APIRouter(prefix=...), include_router(r, prefix=...))
// binds them by name, which the index does not model: it stays open and no rule applies to it.
package fastapi

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"fastapi"}

const (
	pkg    = "py:fastapi"
	source = "FastAPI 0.110 fastapi/applications.py FastAPI (get, post, put, delete, patch, options, head, include_router); " +
		"fastapi/routing.py APIRouter (the same verbs)"
)

// Package is the FastAPI catalogue package.
var Package = &c.Package{ID: 303, Name: "fastapi", Entries: entries()}

var a0 = c.Arg(0)

// verbs are the route decorators and the method each registers.
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"delete", model.MethodDelete},
	{"patch", model.MethodPatch}, {"options", model.MethodOptions}, {"head", model.MethodHead}}

func entries() []c.Entry {
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	by := func(i uint8, keyword string) *c.Endpoint {
		e := c.Arg(i)
		e.Keyword = keyword
		return &e
	}
	none := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilAlways}}}
	}
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "FastAPI"), c.Entry{Summary: fresh(0), Wiring: []c.Wiring{{Kind: c.WireRouter, Unread: applicationNames}}, Source: source}),
		// a router's prefix stands before the path of each of its routes, wherever it is included (applications.py, routing.py)
		c.Rule(c.Fn(pkg, "APIRouter"), c.Entry{Summary: fresh(0), Wiring: []c.Wiring{{Kind: c.WireRouter, Path: by(named, "prefix"), Join: c.JoinConcat, Unread: routerNames}}, Source: source}),
	}
	for _, recv := range []string{"FastAPI", "APIRouter"} {
		// include_router(router, prefix=...): its routes are served by this one, each under both prefixes
		out = append(out, c.Rule(c.M(pkg, recv, "include_router"), c.Entry{Source: source, Summary: none(1),
			Wiring: []c.Wiring{{Kind: c.WireMount, Handler: by(0, "router"), Path: by(named, "prefix"), Join: c.JoinConcat, Unread: routerNames}}}))
	}
	// Depends(f) and Security(f) run f for each request before the handler of what they are written in: a parameter of the
	// handler, the dependencies of a route, of a router or of the inclusion of one (fastapi/dependencies/utils.py
	// solve_dependencies, fastapi/routing.py get_request_handler)
	for _, name := range []string{"Depends", "Security"} {
		out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Source: source, Summary: fresh(1), Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseHere}}}))
	}
	for _, recv := range []string{"FastAPI", "APIRouter"} {
		if recv == "FastAPI" {
			// @app.middleware("http") registers the decorated function around every route; add_middleware(cls, ...) a class
			// (its dispatch or __call__: fronts.Framework.Classes)
			out = append(out, c.Rule(c.M(pkg, recv, "middleware"), c.Entry{Source: source, Summary: fresh(1),
				Wiring: []c.Wiring{{Kind: c.WireUse, Target: true, Scope: c.UseAll}}}),
				c.Rule(c.M(pkg, recv, "add_middleware"), c.Entry{Source: source, Summary: fresh(1),
					Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseAll}}}))
		}
		for _, v := range verbs {
			out = append(out, c.Rule(c.M(pkg, recv, v.name), c.Entry{Summary: fresh(1), Source: source,
				Wiring: []c.Wiring{{Kind: c.WireRoute, Method: v.method, Path: by(0, "path"), Join: c.JoinConcat, Target: true, Runs: model.RunsConcurrent, Unread: routeNames}}}))
		}
		route := c.Wiring{Kind: c.WireRoute, Method: model.MethodGet, MethodsKeyword: "methods", Path: by(0, "path"), Join: c.JoinConcat, Runs: model.RunsConcurrent, Unread: routeNames}
		decorator, called := route, route
		decorator.Target = true
		called.Handler = by(1, "endpoint")
		out = append(out, c.Rule(c.M(pkg, recv, "api_route"), c.Entry{Summary: fresh(1), Source: source, Wiring: []c.Wiring{decorator}}),
			c.Rule(c.M(pkg, recv, "add_api_route"), c.Entry{Summary: none(2), Source: source, Wiring: []c.Wiring{called}}))
		// a web socket begins with a GET of its path (RFC 6455 4.1)
		decorator.MethodsKeyword, called.MethodsKeyword = "", ""
		out = append(out, c.Rule(c.M(pkg, recv, "websocket"), c.Entry{Summary: fresh(1), Source: source, Wiring: []c.Wiring{decorator}}),
			c.Rule(c.M(pkg, recv, "add_api_websocket_route"), c.Entry{Summary: none(2), Source: source, Wiring: []c.Wiring{called}}))
	}
	return out
}

// named is the index of a parameter that is given by name alone.
const named = 99

// What is given by name and decides no path, method or handler.
var (
	routeNames = []string{"path", "endpoint", "response_model", "status_code", "tags", "dependencies", "summary", "description",
		"response_description", "responses", "deprecated", "operation_id", "response_model_include", "response_model_exclude", "response_model_by_alias",
		"response_model_exclude_unset", "response_model_exclude_defaults", "response_model_exclude_none", "include_in_schema", "response_class",
		"name", "callbacks", "openapi_extra", "generate_unique_id_function", "route_class_override", "strict_content_type"}
	routerNames = []string{"prefix", "router", "tags", "dependencies", "default_response_class", "responses", "callbacks", "redirect_slashes",
		"default", "dependency_overrides_provider", "route_class", "on_startup", "on_shutdown", "lifespan", "deprecated", "include_in_schema",
		"generate_unique_id_function", "strict_content_type"}
	applicationNames = []string{"debug", "title", "summary", "description", "version", "openapi_url", "openapi_tags", "servers", "dependencies",
		"default_response_class", "redirect_slashes", "docs_url", "redoc_url", "swagger_ui_oauth2_redirect_url", "swagger_ui_init_oauth", "middleware",
		"exception_handlers", "on_startup", "on_shutdown", "lifespan", "terms_of_service", "contact", "license_info", "openapi_prefix", "root_path",
		"root_path_in_servers", "responses", "callbacks", "webhooks", "deprecated", "include_in_schema", "swagger_ui_parameters",
		"generate_unique_id_function", "separate_input_output_schemas", "openapi_external_docs", "strict_content_type"}
)
