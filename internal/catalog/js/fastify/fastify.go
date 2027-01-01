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
	// what runs before a handler (lib/hooks.js, lib/route.js): a hook of the instance, or of one around it, whatever the order (a
	// route takes the hooks of its instance when the server is ready), and the hooks a route's options name (fronts.OptionHooks).
	// register runs a plugin with an instance of its own, whose hooks are in front of its routes alone and whose routes are under
	// the prefix of the options; a plugin made by fastify-plugin gets the instance itself
	out = append(out,
		c.Rule(c.M(pkg, "FastifyInstance", "addHook"), s.Sig(2).Alias(s.Self).Calls(s.Handler(s.A1, nil)).
			Wire(c.Wiring{Kind: c.WireUse, Handler: s.P(s.A1), Scope: c.UseAll}).Entry()),
		c.Rule(c.M(pkg, "FastifyInstance", "register"), s.Sig(2).Variadic().Alias(s.Self).
			Calls(c.Callback{Function: s.A0, When: c.WhenLater, Params: []c.Passed{c.Made()}}).
			Wire(c.Wiring{Kind: c.WireGroup, Handler: s.P(s.A0), Path: s.P(s.A1.At("prefix")), Join: c.JoinConcat}).Entry()),
		c.Rule(c.Fn("npm:fastify-plugin", "default"), s.Sig(2).Copy(s.A0).
			Wire(c.Wiring{Kind: c.WireUse, Scope: c.UseUnread, Note: "a plugin made by fastify-plugin puts its hooks in front of the routes of the instance that registers it, which is not read"}).Entry()))
	// decorate(name, value) makes value the property name of the instance, and of every instance made from it; decorateRequest and
	// decorateReply that of each request and reply (lib/decorate.js: decorate, decorateConstructor). A program declares the
	// property on the interface (declare module "fastify").
	for _, d := range []struct{ name, of string }{{"decorate", "FastifyInstance"}, {"decorateRequest", "FastifyRequest"}, {"decorateReply", "FastifyReply"}} {
		e := s.Sig(3).Alias(s.Self).Open().Entry()
		e.Puts = []c.Put{{Of: d.of, Name: 0, Value: 1}}
		out = append(out, c.Rule(c.M(pkg, "FastifyInstance", d.name), e))
	}
	for _, v := range verbs {
		// (path, handler) or (path, opts, handler): the handler is the last function argument, called per request
		out = append(out, c.Rule(c.M(pkg, "FastifyInstance", v.name), s.Sig(3).Alias(s.Self).
			Calls(s.Handler(c.LastFunc(), nil)).
			Wire(c.Wiring{Kind: c.WireRoute, Method: v.method, Path: s.P(s.A0), Handler: s.P(c.LastFunc()), Join: c.JoinConcat}).Entry()))
	}
	return out
}
