// Package fastify is the catalogue of Fastify (npm:fastify): a route a FastifyInstance registers by a shorthand
// method (get, post, …) or by route(options), whose handler the server calls per request (a registered
// function is called).
//
// Keys: the entry's default export is the factory fastify(opts) (fastify.d.ts: `declare function fastify(...):
// FastifyInstance & PromiseLike<FastifyInstance>`); the shorthands are members of FastifyInstance
// (types/instance.d.ts: `get: RouteShorthandMethod<...>`, an interface of call signatures `(path, handler)` and
// `(path, opts, handler)`), so app.get(p, h) is (npm:fastify, FastifyInstance, get) whichever signature the call
// takes; route is `route(opts: RouteOptions): FastifyInstance` (types/route.d.ts RouteOptions: method, url,
// handler). Read at 4.26 (fastify.d.ts, types/instance.d.ts, types/route.d.ts, lib/route.js: the shorthands and
// route build the same route; the handler is called per request with the request and the reply).
package fastify

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"fastify"}

const pkg = "npm:fastify"

// Package is the Fastify catalogue package.
var Package = &c.Package{ID: 73, Name: "fastify", Entries: entries()}

// verbs are the shorthand route methods and their request methods.
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"delete", model.MethodDelete},
	{"patch", model.MethodPatch}, {"options", model.MethodOptions}, {"head", model.MethodHead}, {"all", model.MethodAny}}

func entries() []c.Entry {
	opts := s.A0
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "default"), s.Sig(1).Fresh().Wire(c.Wiring{Kind: c.WireRouter}).Entry()),
		// route(opts) registers opts.handler for opts.method (a method name, or several) under opts.url
		c.Rule(c.M(pkg, "FastifyInstance", "route"), s.Sig(1).Alias(s.Self).
			Wire(c.Wiring{Kind: c.WireRoute, Method: model.MethodAny, Path: s.P(opts.At("url")), Handler: s.P(opts.At("handler")),
				MethodArg: s.P(opts.At("method")), Join: c.JoinConcat}).Entry()),
		c.Rule(c.M(pkg, "FastifyInstance", "listen"), s.AsyncMade(2).Label(model.LabelNetwork).
			Wire(c.Wiring{Kind: c.WireServe, Handler: s.P(s.Self)}).Entry()),
	}
	for _, v := range verbs {
		// (path, handler) or (path, opts, handler): the handler is the last function argument, called per request
		out = append(out, c.Rule(c.M(pkg, "FastifyInstance", v.name), s.Sig(3).Alias(s.Self).
			Calls(s.Handler(c.LastFunc(), nil)).
			Wire(c.Wiring{Kind: c.WireRoute, Method: v.method, Path: s.P(s.A0), Handler: s.P(c.LastFunc()), Join: c.JoinConcat}).Entry()))
	}
	return out
}
