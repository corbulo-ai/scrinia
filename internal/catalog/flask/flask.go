// Package flask is the catalogue of Flask (py:flask; lang/python names a Python module m as py:m): the application
// and blueprint objects, their route decorators, and the request values a handler reads.
//
// Keys: a decorator is evaluated as a call where the def runs (the module's top level), and Python's decorator
// syntax @app.route(path) is a call of the route method that returns the decorator: the rule is keyed on that
// resolved method, (py:flask, Flask, route) — never on a decorator's spelling, so a local function named route is
// no Flask route. The decorated declaration is the rule's target (catalog.Wiring.Target). The request is the
// module global flask.request; the index cannot tell a module from an object in a library's dotted path, so its
// members are keyed by the path split at its last name (request.args.get is (py:flask.request.args, get)).
//
// Method: @route(path) without methods registers GET only (Flask's default, flask/sansio/scaffold.py);
// @route(path, methods=[...]) registers each method the list names (catalog.Wiring.MethodsKeyword: a list or tuple
// of string constants; any other value claims no method). Any other keyword argument (url_prefix=..., endpoint=...)
// binds a parameter by name, which no rule reads: its wiring item is Open (NotBuilt), so it never claims a prefix it
// did not read.
package flask

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"flask"}

const (
	pkg     = "py:flask"
	request = "py:flask.request"
	source  = "Flask 3.0 flask/sansio/scaffold.py: route, get, post, put, delete, patch (_method_route); flask/app.py Flask; " +
		"flask/sansio/app.py, flask/sansio/blueprints.py register_blueprint; " +
		"flask/blueprints.py Blueprint; flask/wrappers.py Request (args, form, headers, cookies, get_json)"
)

// abortSource is where abort's rule is read from.
const abortSource = "Flask 3.0 flask/helpers.py abort (raises through the app's aborter); Werkzeug 3.0 werkzeug/exceptions.py abort, Aborter.__call__ (raises HTTPException)"

// Package is the Flask catalogue package.
var Package = &c.Package{ID: 302, Name: "flask", Entries: entries(), Members: members()}

// members are the request's input: the module global flask.request (werkzeug's Request of the request being served,
// flask/globals.py) and its members a handler reads — the query arguments, form fields, merged values, headers,
// cookies, uploaded files, the route's path parameters, the parsed and raw body (werkzeug/wrappers/request.py
// Request.args, form, values, headers, cookies, files, view_args, json, data, stream). A value read from one comes
// from the client.
func members() []c.MemberRule {
	in := func(name string, src model.InputSource) c.MemberRule {
		return c.MemberOf(c.Member{Pkg: request, Name: name}, c.MemberRule{Input: src})
	}
	return []c.MemberRule{in("args", model.InputQuery), in("form", model.InputForm), in("values", model.InputRequest),
		in("headers", model.InputHeader), in("cookies", model.InputCookie), in("files", model.InputForm),
		in("view_args", model.InputPath), in("json", model.InputBody), in("data", model.InputBody), in("stream", model.InputBody)}
}

var (
	a0   = c.Arg(0)
	path = &a0
)

// verbs are the route decorators of an application or a blueprint and the method each registers.
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"route", model.MethodGet}, {"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut},
	{"delete", model.MethodDelete}, {"patch", model.MethodPatch}}

func entries() []c.Entry {
	fresh := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	out := []c.Entry{
		// Flask(import_name), Blueprint(name, import_name): a new application or blueprint, a router
		c.Rule(c.Fn(pkg, "Flask"), c.Entry{Summary: fresh(1), Wiring: []c.Wiring{{Kind: c.WireRouter}}, Source: source}),
		c.Rule(c.Fn(pkg, "Blueprint"), c.Entry{Summary: fresh(2), Wiring: []c.Wiring{{Kind: c.WireRouter}}, Source: source}),
	}
	for _, recv := range []string{"Flask", "Blueprint"} {
		// recv.register_blueprint(bp): bp's routes are served by recv under bp's own prefix (flask/sansio/app.py,
		// blueprints.py); a url_prefix= keyword changes it (a keyword argument opens the item)
		out = append(out, c.Rule(c.M(pkg, recv, "register_blueprint"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilAlways}}},
			Wiring:  []c.Wiring{{Kind: c.WireMount, Handler: &a0}}}))
		// @recv.before_request registers the decorated function in front of the application's or blueprint's routes, whatever
		// the order; what it returns ends the request (flask/app.py preprocess_request)
		out = append(out, c.Rule(c.M(pkg, recv, "before_request"), c.Entry{Source: source, Summary: fresh(1),
			Wiring: []c.Wiring{{Kind: c.WireUse, Handler: &a0, Scope: c.UseAll}}}))
		if recv == "Blueprint" {
			out = append(out, c.Rule(c.M(pkg, recv, "before_app_request"), c.Entry{Source: source, Summary: fresh(1),
				Wiring: []c.Wiring{{Kind: c.WireUse, Scope: c.UseUnread, Note: "before_app_request puts a function in front of every route of the application"}}}))
		}
		for _, v := range verbs {
			// @recv.verb(rule): returns the decorator that registers the decorated function for the rule; route alone
			// takes methods= (the verbs set it themselves: _method_route). Under a blueprint's prefix the rule is
			// "/".join((url_prefix.rstrip("/"), rule.lstrip("/"))) (flask/sansio/blueprints.py
			// BlueprintSetupState.add_url_rule), an empty rule the prefix alone: JoinSlashTrimmed, which differs only
			// on a rule written with several leading slashes (Flask drops them all)
			w := c.Wiring{Kind: c.WireRoute, Method: v.method, Path: path, Target: true, Runs: model.RunsConcurrent, Join: c.JoinSlashTrimmed}
			if v.name == "route" {
				w.MethodsKeyword = "methods"
			}
			out = append(out, c.Rule(c.M(pkg, recv, v.name), c.Entry{Summary: fresh(1), Source: source, Wiring: []c.Wiring{w}}))
		}
	}
	// the request's values a handler reads by name: request.args.get(name) and the like; request.get_json() the body
	for _, p := range []struct {
		member string
		src    model.InputSource
	}{{"args", model.InputQuery}, {"form", model.InputForm}, {"headers", model.InputHeader}, {"cookies", model.InputCookie},
		{"values", model.InputRequest}, {"json", model.InputBody}} {
		out = append(out, c.Rule(c.Fn(request+"."+p.member, "get"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
				Externals: []c.External{{To: c.Res(0), Source: p.src}}},
			Wiring: []c.Wiring{{Kind: c.WireRequestParam, Path: path, Source: p.src}}}))
	}
	// abort(status) raises the HTTPException of the status (werkzeug's Aborter): it never returns; a handler that
	// tests its input and aborts protects what follows the test
	for _, p := range []string{pkg, "py:werkzeug.exceptions"} {
		out = append(out, c.Rule(c.Fn(p, "abort"), c.Entry{Exit: model.LeavePanic, Source: abortSource}))
	}
	// the body, a value from outside: request.get_json() decoded (None when it is not JSON), request.get_data() the
	// raw bytes, or text with as_text=True; the handler receives the client's data there (a network hop's receiving
	// call)
	body := func(src string, nils c.Nil) c.Entry {
		return c.Entry{Source: src,
			Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: nils}},
				Externals: []c.External{{To: c.Res(0), Source: model.InputBody}, {To: c.Res(0).Elem(), Source: model.InputBody}}},
			Wiring: []c.Wiring{{Kind: c.WireRequestParam, Source: model.InputBody}}}
	}
	return append(out, c.Rule(c.Fn(request, "get_json"), body(source, c.NilMaybe)),
		c.Rule(c.Fn(request, "get_data"), body(source+"; Werkzeug 3.0 werkzeug/wrappers/request.py get_data", c.NilNever)))
}
