// Package reqwest is the hand-written catalogue of reqwest's asynchronous client, read at 0.12.28 (src/async_impl):
// a request is built in steps and sent by the last. Client::get/post/… make a RequestBuilder holding the URL and the
// method (client.rs: each is self.request(Method::X, url), and request(method, url) makes the builder around
// Request::new(method, url)); RequestBuilder::body and json store the body in the builder and return it
// (request.rs: `*req.body_mut() = Some(body.into()); self`); header adds a header and returns it; send sends the
// request the builder holds over the network (request.rs: self.client.execute_request(req)) and returns a future of
// the response. So the network call is send, given a request (EffectRequest) that a client verb made (EffectURL,
// EffectMethod) and a builder step may have given a body (EffectRequest and EffectData: memgraph's network run reads
// a call given a request, labelled no Network, as a step building that request).
//
// The rules are stated at 0.13.5, the hunted rules' version, whose sources state the same code for these methods
// (client.rs post: self.request(Method::POST, url); request.rs body: stores Some(body.into()); send:
// self.client.execute_request(req)): they are kept over the hunted ones there (catalog precedence: the hunted ones
// state no request, method or body roles), and, the callee's one rule set, they hold for the 0.12 line too, read
// here at 0.12.28 (derive applies a callee's rule sets together, so a set per line would apply both). Keys are the
// identities the Rust front end gives a call: Client is declared in async_impl::client (re-exported at the crate
// root), RequestBuilder in async_impl::request.
package reqwest

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg     = "reqwest"
	client  = "async_impl::client::Client"
	builder = "async_impl::request::RequestBuilder"
)

// Package is the reqwest catalogue package.
var Package = &c.Package{ID: 120, Name: "reqwest", Entries: entries()}

func entries() []c.Entry {
	recv, a0, a1, r0 := c.Recv(), c.Arg(0), c.Arg(1), c.Res(0)
	at := func(callee c.Callee, src string, e c.Entry) c.Entry {
		e = c.Rule(callee, e)
		e.Source = "reqwest@0.12.28 " + src
		e.Module, e.Versions = pkg, c.Versions{Min: "0.13.5", Max: "0.13.5"}
		return e
	}
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	// a client verb: a fresh RequestBuilder holding the URL (IntoUrl: a parse failure is held in it, reported by send)
	// and the method; the builder keeps a clone of the client
	verb := func(name, upper string, m model.RequestMethod) c.Entry {
		return at(c.M(pkg, client, name), "src/async_impl/client.rs: "+name+" is self.request(Method::"+upper+", url)",
			c.Entry{Roles: []c.OperandRole{{Role: model.EffectURL, At: a0}, {Role: model.EffectMethod, Method: m}}, RolesComplete: true,
				Summary: &c.Summary{Params: 1, NResults: 1, Results: fresh, Flows: []c.Flow{{From: a0, To: r0, How: c.HowDerived}}}})
	}
	// a builder step: it takes the builder by value and returns it, the request it holds extended
	step := func(name, src string, params uint8, roles ...c.OperandRole) c.Entry {
		flows := []c.Flow{{From: recv, To: r0, How: c.HowCopy}}
		for i := range params {
			flows = append(flows, c.Flow{From: c.Arg(i), To: r0, How: c.HowDerived})
		}
		return at(c.M(pkg, builder, name), src, c.Entry{Roles: append([]c.OperandRole{{Role: model.EffectRequest, At: recv}}, roles...),
			RolesComplete: true, Summary: &c.Summary{Params: params, NResults: 1, Flows: flows}})
	}
	out := []c.Entry{
		at(c.M(pkg, client, "request"), "src/async_impl/client.rs: request(method, url) is RequestBuilder::new(self.clone(), url.into_url().map(|url| Request::new(method, url)))",
			c.Entry{Roles: []c.OperandRole{{Role: model.EffectMethod, At: a0}, {Role: model.EffectURL, At: a1}}, RolesComplete: true,
				Summary: &c.Summary{Params: 2, NResults: 1, Results: fresh, Flows: []c.Flow{{From: a1, To: r0, How: c.HowDerived}}}}),
		step("body", "src/async_impl/request.rs:279-284: body stores Some(body.into()) as the request's body and returns self", 1,
			c.OperandRole{Role: model.EffectData, At: a0}),
		step("json", "src/async_impl/request.rs:447-480: json serialises the value (serde_json::to_vec) as the request's body and returns self", 1,
			c.OperandRole{Role: model.EffectData, At: a0}),
		step("header", "src/async_impl/request.rs:194-200: header adds the header to the request and returns self", 2),
		at(c.M(pkg, builder, "send"), "src/async_impl/request.rs:516-521: send returns self.client.execute_request(req) for a request that built, else a future of its error",
			c.Entry{Labels: []model.LabelKind{model.LabelNetwork}, Roles: []c.OperandRole{{Role: model.EffectRequest, At: recv}}, RolesComplete: true,
				Summary: &c.Summary{Params: 0, NResults: 1, Results: fresh,
					PanicsOnly: "a timeout is set and no tokio runtime with a timer runs (0.13.5 src/async_impl/client.rs:2670-2682, tokio::time::sleep); the expect at 2657-2663 is of parts already valid"}}),
	}
	for _, v := range []struct {
		name, upper string
		m           model.RequestMethod
	}{{"get", "GET", model.MethodGet}, {"post", "POST", model.MethodPost}, {"put", "PUT", model.MethodPut},
		{"patch", "PATCH", model.MethodPatch}, {"delete", "DELETE", model.MethodDelete}, {"head", "HEAD", model.MethodHead}} {
		out = append(out, verb(v.name, v.upper, v.m))
	}
	return out
}
