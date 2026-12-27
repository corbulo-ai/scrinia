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
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "FastAPI"), c.Entry{Summary: fresh(0), Wiring: []c.Wiring{{Kind: c.WireRouter}}, Source: source}),
		c.Rule(c.Fn(pkg, "APIRouter"), c.Entry{Summary: fresh(0), Wiring: []c.Wiring{{Kind: c.WireRouter}}, Source: source}),
		// app.include_router(router): the router's routes are served by the application, under no prefix of its own
		c.Rule(c.M(pkg, "FastAPI", "include_router"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilAlways}}},
			Wiring:  []c.Wiring{{Kind: c.WireMount, Handler: &a0}}}),
	}
	for _, recv := range []string{"FastAPI", "APIRouter"} {
		for _, v := range verbs {
			out = append(out, c.Rule(c.M(pkg, recv, v.name), c.Entry{Summary: fresh(1), Source: source,
				Wiring: []c.Wiring{{Kind: c.WireRoute, Method: v.method, Path: &a0, Target: true, Runs: model.RunsConcurrent}}}))
		}
	}
	return out
}
