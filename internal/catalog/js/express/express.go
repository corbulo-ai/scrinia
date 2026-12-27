// Package express is the catalogue of Express (npm:express, its types in npm:express-serve-static-core): express()
// and Router() make routers; a route verb registers a chain (route middleware, then the handler) under a path;
// use appends middleware or mounts a router, under an optional prefix; a handler declaring four parameters is an
// error handler (basis Syntax: its declared parameter count); listen serves the app; the request's values are
// request inputs and the response's writers write the response.
//
// Keys: express is `export = e`, so express() is (npm:express, "", default) and express.Router is
// (npm:express, "", Router). The verbs are members of the router interfaces declared in
// npm:express-serve-static-core (IRouter; Application, which redeclares get and use; IRoute for app.route(p)): a
// rule matches only a call whose receiver resolves to those types, never a member named get on any receiver (a
// cache.get('/x') or a local get function is not a route; old known-wrong #3).
package express

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg  = "npm:express"
	core = "npm:express-serve-static-core"
)

// errorParams is the parameter count of an Express error handler, (err, req, res, next).
const errorParams = 4

// Package is the Express catalogue package.
var Package = &c.Package{ID: 45, Name: "express", Entries: entries(), Members: members()}

// Verbs are the route verbs and their methods (IRouterMatcher members of IRouter and IRoute).
var Verbs = []struct {
	Name   string
	Method model.RequestMethod
}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"delete", model.MethodDelete},
	{"patch", model.MethodPatch}, {"options", model.MethodOptions}, {"head", model.MethodHead}, {"all", model.MethodAny}}

func router() *s.S { return s.Sig(1).Fresh().Wire(c.Wiring{Kind: c.WireRouter}) }

// route registers on the receiver router: the path at argument 0 (none on an IRoute, whose path is its router's: an
// empty path joined to the route(p) prefix), then
// the chain from the next argument (Express 4 Router#route: every function is a handle, run in order; the last is the
// handler only by position): the last element is the route's handler, each earlier one middleware of this route only,
// and an element declaring four parameters an error handler.
func route(m model.RequestMethod, path bool) *s.S {
	w := c.Wiring{Kind: c.WireRoute, Method: m, Handler: s.P(s.A0), Join: c.JoinConcat, Chain: true, ErrorParams: errorParams}
	handlers, params := s.A0, uint8(1)
	if path {
		w.Path, w.Handler = s.P(s.A0), s.P(s.A1)
		handlers, params = s.A1, 2
	}
	// every function of the chain is called per request with the request (middleware and handler alike)
	return s.Sig(params).Variadic().Alias(s.Self).Wire(w).Calls(handler(handlers, nil))
}

// handler is a function of a chain, called per request with the request and the response: the request's body is
// its member body (express-serve-static-core Request.body, which a body parser in front of it sets: express.json,
// express.text), where a network hop enters it. The two are instances of express-serve-static-core's Request and
// Response (Express 4 lib/router/layer.js handle_request: fn(req, res, next), req and res the app's request and
// response prototypes, which express-serve-static-core types as Request and Response).
func handler(fn c.Endpoint, cond *c.Condition) c.Callback {
	cb := s.Handler(fn, cond)
	cb.Params[0].Body = "body"
	cb.Params[0].Class = &c.ClassName{Pkg: core, Name: "Request"}
	cb.Params[1].Class = &c.ClassName{Pkg: core, Name: "Response"}
	return cb
}

// appGet is Application#get: app.get(path, ...handlers) registers a GET route and returns the app; app.get(name),
// one argument, returns the setting's value and registers nothing.
func appGet() *s.S {
	sh := route(model.MethodGet, true).WireIf(c.Arity(s.A1, c.FormPassed))
	r := sh.Entry().Summary.Results
	r[0].Alias, r[0].Nil = nil, c.NilMaybe
	sum := sh.Entry().Summary
	sum.Conditional = append(sum.Conditional, c.Conditional{Result: &c.Result{Alias: s.P(s.Self), Nil: c.NilNever}, Cond: *c.Arity(s.A1, c.FormPassed)})
	return sh.Copy(s.Self.At("settings").Elem())
}

// use appends the middleware (or mounts the routers) from argument 1 under the prefix at argument 0, or from
// argument 0 when it is not a path; each is in front of the registrations made on the router after it (Express runs
// its layers in registration order).
func use() *s.S {
	return s.Sig(2).Variadic().Alias(s.Self).Wire(c.Wiring{Kind: c.WireUse, Path: s.P(s.A0), Join: c.JoinConcat, OptionalPath: true,
		Handler: s.P(s.A1), Rest: true, Scope: c.UseLater, ErrorParams: errorParams}).
		Calls(handler(s.A0, c.Arity(s.A0, c.FormFunction))).Calls(handler(s.A1, nil))
}

func entries() []c.Entry {
	out := []c.Entry{
		c.Rule(c.Fn(pkg, "default"), router().Entry()),
		c.Rule(c.Fn(pkg, "Router"), router().Entry()),
		c.Rule(c.Fn(pkg, "json"), s.Sig(1).Fresh().Label(model.LabelCodec).Entry()),
		c.Rule(c.Fn(pkg, "urlencoded"), s.Sig(1).Fresh().Label(model.LabelCodec).Entry()),
		c.Rule(c.Fn(pkg, "raw"), s.Sig(1).Fresh().Entry()),
		c.Rule(c.Fn(pkg, "text"), s.Sig(1).Fresh().Entry()),
		c.Rule(c.Fn(pkg, "static"), s.Sig(2).Fresh().Label(model.LabelFile).Role(model.EffectPath, s.A0).Entry()),
	}
	for _, v := range Verbs {
		out = append(out, c.Rule(c.M(core, "IRouter", v.Name), route(v.Method, true).Entry()))
	}
	out = append(out,
		c.Rule(c.M(core, "IRouter", "use"), use().Entry()),
		// route(path) is a sub-router whose verbs register under path
		c.Rule(c.M(core, "IRouter", "route"), s.Sig(1).Fresh().Wire(c.Wiring{Kind: c.WireSub, Path: s.P(s.A0), Join: c.JoinConcat}).Entry()),
		// Application redeclares get and use only; its other verbs and route are IRouter's (link follows the base)
		c.Rule(c.M(core, "Application", "get"), appGet().Entry()),
		c.Rule(c.M(core, "Application", "use"), use().Entry()),
	)
	for _, v := range Verbs {
		out = append(out, c.Rule(c.M(core, "IRoute", v.Name), route(v.Method, false).Entry()))
	}
	return append(out, append(appEntries(), responseEntries()...)...)
}

// appEntries: listen serves the app (its receiver) on the network; a setting read takes the setting's name.
func appEntries() []c.Entry {
	return []c.Entry{
		c.Rule(c.M(core, "Application", "listen"), s.Sig(3).Fresh().Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater}).
			Label(model.LabelNetwork).Wire(c.Wiring{Kind: c.WireServe, Handler: s.P(s.Self)}).Entry()),
		c.Rule(c.M(core, "Application", "set"), s.Sig(2).Alias(s.Self).Into(s.Self.At("settings").Elem(), s.A1).Entry()),
		c.Rule(c.M(core, "Application", "enable"), s.Sig(1).Alias(s.Self).Entry()),
		c.Rule(c.M(core, "Application", "disable"), s.Sig(1).Alias(s.Self).Entry()),
	}
}

// responseEntries: the response writers write the response's body, status, headers and location (inventory S42);
// the body is the response stream's data (its Elem part, as node's res.write writes it), computed from the
// argument (res.json sends its JSON text); sendFile and download read a file and call their trailing callback.
func responseEntries() []c.Entry {
	body, headers := s.Self.Elem(), s.Self.At("headers")
	done := func(args ...c.Passed) c.Callback {
		return c.Callback{Function: c.LastFunc(), When: c.WhenLater, Params: append([]c.Passed{c.Made()}, args...)}
	}
	rows := []s.Row{
		s.R("json", func() *s.S { return s.Sig(1).DeriveInto(body, s.A0).Alias(s.Self).Label(model.LabelCodec) }),
		s.R("jsonp", func() *s.S { return s.Sig(1).DeriveInto(body, s.A0).Alias(s.Self).Label(model.LabelCodec) }),
		s.R("send", func() *s.S { return s.Sig(1).DeriveInto(body, s.A0).Alias(s.Self) }),
		s.R("status", func() *s.S { return s.Sig(1).Alias(s.Self).Into(s.Self.At("statusCode"), s.A0) }),
		s.R("sendStatus", func() *s.S { return s.Sig(1).Alias(s.Self).Into(s.Self.At("statusCode"), s.A0) }),
		s.R("set", func() *s.S { return s.Sig(2).Alias(s.Self).Into(headers.Elem(), s.A1).Into(headers.Keys(), s.A0) }),
		s.R("header", func() *s.S { return s.Sig(2).Alias(s.Self).Into(headers.Elem(), s.A1).Into(headers.Keys(), s.A0) }),
		s.R("cookie", func() *s.S { return s.Sig(3).Alias(s.Self).DeriveInto(headers.Elem(), s.A0, s.A1) }),
		s.R("redirect", func() *s.S { return s.Sig(2).Void().Into(s.Self.At("location"), s.A0, s.A1) }),
		// render(view, locals, cb): with cb, the html goes to cb(err, html) and nothing is sent
		s.R("render", func() *s.S {
			return s.Sig(3).Void().DeriveInto(body, s.A1).Calls(done(c.PassDerived(s.A1))).Label(model.LabelFile).Role(model.EffectPath, s.A0)
		}),
		s.R("sendFile", func() *s.S { return s.Sig(3).Void().Calls(done()).Label(model.LabelFile).Role(model.EffectPath, s.A0) }),
		s.R("download", func() *s.S { return s.Sig(4).Void().Calls(done()).Label(model.LabelFile).Role(model.EffectPath, s.A0) }),
	}
	req := []s.Row{
		s.R("get", func() *s.S { return param(model.InputHeader) }),
		s.R("header", func() *s.S { return param(model.InputHeader) }),
		s.R("param", func() *s.S { return param(model.InputPath) }),
	}
	out := []c.Entry{}
	for _, r := range rows {
		out = append(out, r.Rule(c.M(core, "Response", r.Name)))
	}
	for _, r := range req {
		out = append(out, r.Rule(c.M(core, "Request", r.Name)))
	}
	return out
}

// param reads the request value of src named by argument 0 (as chi.URLParam and http.Request.FormValue in Go).
func param(src model.InputSource) *s.S {
	return s.Sig(2).Maybe().External(s.R0, src).Wire(c.Wiring{Kind: c.WireRequestParam, Path: s.P(s.A0), Source: src})
}

// members: the request's input maps are request values of their source (the whole map; a member of it is named by
// the member read below).
func members() []c.MemberRule {
	in := func(name string, src model.InputSource) c.MemberRule {
		return c.MemberOf(c.Member{Pkg: core, Type: "Request", Name: name}, c.MemberRule{Input: src,
			Wiring: []c.Wiring{{Kind: c.WireRequestParam, Source: src}}})
	}
	// headers is node:http IncomingMessage's (Request extends it): the member rule is node's
	return []c.MemberRule{in("body", model.InputBody), in("query", model.InputQuery), in("params", model.InputPath),
		in("cookies", model.InputCookie), in("signedCookies", model.InputCookie)}
}
