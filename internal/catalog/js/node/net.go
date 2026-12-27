package node

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// serve is a server constructor: the request listener (the last argument, after optional options) is the
// server's handler, called by Node for every request after the call returns with (request, response).
func serve(n uint8) *s.S {
	last := c.LastFunc()
	return s.Sig(n).Fresh().Calls(c.Callback{Function: last, When: c.WhenRepeated, Params: []c.Passed{c.Made(), c.Made()}}).
		Wire(c.Wiring{Kind: c.WireServe, Handler: &last})
}

// serveHTTP is an HTTP server maker (node:http's and node:https's createServer and Server constructor, node:http2's
// compatibility listener): serve, with the request the client sent as the listener's first parameter, from outside
// the program. req and res are instances of the module's request and response classes (node:http's
// http.d.ts RequestListener<Request = IncomingMessage, Response = ServerResponse>; Node's _http_server.js
// parserOnIncoming emits 'request' with an IncomingMessage and a ServerResponse; node:https serves node:http's
// classes; node:http2's compatibility API passes Http2ServerRequest and Http2ServerResponse), so an untyped
// listener's reads of them are the classes' members.
func serveHTTP(n uint8, req, res c.ClassName, ctor bool) *s.S {
	last := c.LastFunc()
	cb := s.Handler(last, nil)
	cb.Params[0].Class, cb.Params[1].Class = &req, &res
	sh := s.Sig(n).Fresh()
	if ctor {
		sh = s.Sig(n).Void()
	}
	return sh.Calls(cb).Wire(c.Wiring{Kind: c.WireServe, Handler: &last})
}

// request is an outbound request to the URL, host or options in argument 0 (role to the network effect); its
// response callback (last) runs later.
func request(role model.EffectRole) *s.S {
	return s.Sig(3).Fresh().Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater, Params: []c.Passed{c.Made()}}).
		Label(model.LabelNetwork).Role(role, s.A0)
}

// httpEntries: node:http and node:https servers (a root handler, W1 by WireServe) and clients (a network effect).
func httpEntries() []c.Entry {
	var out []c.Entry
	h1 := []c.ClassName{{Pkg: "node:http", Name: "IncomingMessage"}, {Pkg: "node:http", Name: "ServerResponse"}}
	h2 := []c.ClassName{{Pkg: "node:http2", Name: "Http2ServerRequest"}, {Pkg: "node:http2", Name: "Http2ServerResponse"}}
	for _, m := range []mod{"node:http", "node:https"} {
		out = append(out,
			c.Rule(m.fn("createServer"), serveHTTP(2, h1[0], h1[1], false).Entry()),
			// new Server(listener) and new Server(options, listener), as createServer
			c.Rule(m.cls("Server", "constructor"), serveHTTP(2, h1[0], h1[1], true).Entry()),
		)
	}
	out = append(out, c.Rule(mod("node:http2").fn("createServer"), serveHTTP(2, h2[0], h2[1], false).Entry()))
	// http.Server and https.Server inherit net.Server's listen and close; a message's write and end are
	// stream.Writable's (no own declaration in http.d.ts)
	for _, m := range []mod{"node:http", "node:https"} {
		out = append(out, c.Rule(m.fn("request"), request(model.EffectURL).Entry()), c.Rule(m.fn("get"), request(model.EffectURL).Entry()))
	}
	h := mod("node:http")
	return append(out,
		c.Rule(h.cls("ServerResponse", "writeHead"), s.Sig(3).Alias(s.Self).Into(s.Self.At("headers"), s.A1, s.A2).Entry()),
		c.Rule(h.cls("OutgoingMessage", "setHeader"), s.Sig(2).Alias(s.Self).Into(s.Self.At("headers").Elem(), s.A1).Into(s.Self.At("headers").Keys(), s.A0).Entry()),
		c.Rule(h.cls("OutgoingMessage", "getHeader"), s.Sig(1).Copy(s.Self.At("headers").Elem()).Maybe().Entry()),
	)
}

// netEntries: node:net sockets and servers, node:dns lookups and node:url's helpers.
func netEntries() []c.Entry {
	n, dns, dnsp, url := mod("node:net"), mod("node:dns"), mod("node:dns/promises"), mod("node:url")
	out := []c.Entry{
		c.Rule(n.fn("createServer"), serve(2).Entry()),
		c.Rule(n.fn("createConnection"), request(model.EffectHost).Entry()),
		c.Rule(n.fn("connect"), request(model.EffectHost).Entry()),
		c.Rule(n.cls("Server", "listen"), s.Sig(3).Alias(s.Self).Calls(c.Callback{Function: c.LastFunc(), When: c.WhenLater}).Label(model.LabelNetwork).Entry()),
		c.Rule(n.cls("Server", "close"), s.Sig(1).Alias(s.Self).Calls(c.Callback{Function: s.A0, When: c.WhenLater, If: c.Arity(s.A0, c.FormFunction)}).
			Label(model.LabelNetwork).Entry()),
		c.Rule(n.cls("Socket", "write"), s.Test(3).Label(model.LabelNetwork).Entry()),
		c.Rule(n.cls("Socket", "end"), s.Sig(3).Alias(s.Self).Label(model.LabelNetwork).Entry()),
		c.Rule(n.cls("Socket", "connect"), s.Sig(3).Alias(s.Self).Label(model.LabelNetwork).Role(model.EffectHost, s.A0).Entry()),
		c.Rule(url.fn("fileURLToPath"), s.Pure(2, s.A0).Throws().Entry()),
		c.Rule(url.fn("pathToFileURL"), s.Sig(2).Fresh().Derive(s.A0).Entry()),
		c.Rule(url.fn("parse"), s.Sig(3).Fresh().DeriveInto(s.R0.Elem(), s.A0).Entry()),
		c.Rule(url.fn("format"), s.Pure(2, s.A0, s.A0.Elem()).Entry()),
		c.Rule(url.fn("resolve"), s.Pure(2, s.A0, s.A1).Entry()),
		c.Rule(url.cls("URL", "constructor"), s.Sig(2).Void().DeriveInto(s.Self, s.A0, s.A1).Throws().Role(model.EffectURL, s.A0).Role(model.EffectBase, s.A1).Entry()),
		c.Rule(url.cls("URL", "toString"), s.Pure(0, s.Self).Entry()),
	}
	for _, f := range []string{"lookup", "resolve", "resolve4", "resolve6", "resolveMx", "resolveTxt", "reverse"} {
		results := []c.Passed{c.Made()}
		if f == "lookup" {
			results = append(results, c.Made()) // lookup calls back with (err, address, family)
		}
		out = append(out,
			ruleAt(dns.fn(f), s.ErrorFirst(3, c.LastFuncIndex, results...).Label(model.LabelNetwork).Role(model.EffectHost, s.A0)),
			ruleAt(dnsp.fn(f), s.AsyncMade(2).Label(model.LabelNetwork).Role(model.EffectHost, s.A0)))
	}
	return out
}
