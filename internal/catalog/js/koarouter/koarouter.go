// Package koarouter is the catalogue of koa-router (npm:@koa/router, and npm:koa-router, its earlier name): a route a
// Router registers by a verb, whose middleware chain the router runs per request (a registered function is
// called).
//
// Keys: both packages are `export = Router` of a class Router (@koa/router 12 index.d.ts: `get(path: string | RegExp |
// Array<string | RegExp>, ...middleware: Array<Router.Middleware>): Router` and a named overload `get(name: string,
// path, ...middleware)`), so router.get(p, ...mw) is (npm:@koa/router, Router, get). Read at 12.0.1 (lib/router.js
// Router.prototype[method]: a string second argument makes the first a route name, else the first is the path; every
// middleware is composed in order, the last run innermost: the route's handler by position).
package koarouter

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"koarouter"}

// modules are the package's two names.
var modules = []string{"npm:@koa/router", "npm:koa-router"}

// Package is the koa-router catalogue package.
var Package = &c.Package{ID: 74, Name: "koa-router", Entries: entries()}

// verbs are the route verbs and their methods (methods.js's list, all).
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"delete", model.MethodDelete},
	{"del", model.MethodDelete}, {"patch", model.MethodPatch}, {"options", model.MethodOptions}, {"head", model.MethodHead},
	{"all", model.MethodAny}}

func entries() []c.Entry {
	var out []c.Entry
	for _, m := range modules {
		out = append(out, c.Rule(c.M(m, "Router", "constructor"), s.Sig(1).Void().Wire(c.Wiring{Kind: c.WireRouter}).Entry()))
		// use(path?, ...middleware) is in front of the routes registered after it, under the path; a router's routes() given to it
		// mounts that router (lib/router.js Router.prototype.use, routes: the function returned names its router)
		out = append(out, c.Rule(c.M(m, "Router", "use"), s.Sig(2).Variadic().Alias(s.Self).
			Calls(c.Callback{Function: s.A0, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest}, c.Made()}}).
			Wire(c.Wiring{Kind: c.WireUse, Path: s.P(s.A0), Join: c.JoinConcat, OptionalPath: true, Handler: s.P(s.A1), Rest: true, Scope: c.UseLater}).Entry()),
			c.Rule(c.M(m, "Router", "routes"), s.Sig(0).Alias(s.Self).Entry()),
			c.Rule(c.M(m, "Router", "middleware"), s.Sig(0).Alias(s.Self).Entry()))
		for _, v := range verbs {
			// the path at argument 0, then the chain: every middleware runs per request with the context and next;
			// the last is the handler (a route name in argument 0 moves the path to argument 1: a string there is no
			// function, so the chain's item is Open)
			out = append(out, c.Rule(c.M(m, "Router", v.name), s.Sig(2).Variadic().Alias(s.Self).
				Calls(c.Callback{Function: s.A1, When: c.WhenRepeated, Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest}, c.Made()}}).
				Wire(c.Wiring{Kind: c.WireRoute, Method: v.method, Path: s.P(s.A0), Handler: s.P(s.A1), Join: c.JoinConcat, Chain: true}).Entry()))
		}
	}
	return out
}
