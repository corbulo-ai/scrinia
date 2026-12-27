// Package requests is the catalogue of Requests (py:requests; lang/python names a Python module m as py:m): its
// module-level verbs send an HTTP request over the network and return the response.
//
// Keys: requests.post(url, ...) is keyed on (py:requests, post); the verbs are module functions (requests/api.py),
// each request(method, url, **kwargs) with its method. Where the body is passed: post(url, data=None, json=None,
// **kwargs), put(url, data=None, **kwargs) and patch(url, data=None, **kwargs) take it as argument 1 or the keyword
// data (post's JSON body as argument 2 or json); get, head, options and delete take it only as a keyword of
// **kwargs, which no rule reads here. The package declares no Vocabulary: "requests" is an ordinary word (a shared
// package's node requests), as express and echo are.
package requests

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg    = "py:requests"
	source = "Requests 2.32 requests/api.py: request(method, url, **kwargs) sends through a Session and returns its " +
		"Response; get(url, params=None, **kwargs), options(url, **kwargs), head(url, **kwargs), post(url, data=None, " +
		"json=None, **kwargs), put(url, data=None, **kwargs), patch(url, data=None, **kwargs), delete(url, **kwargs) " +
		"are request with their method"
)

// Package is the Requests catalogue package.
var Package = &c.Package{ID: 315, Name: "requests", Entries: entries()}

// timeoutAt is a position no call passes an argument at: a verb takes its timeout only by name, among its **kwargs.
const timeoutAt = 100

// waits is how long a request may take (Requests 2.32.5 sessions.py Session.request, timeout=None; adapters.py:629-641
// HTTPAdapter.send): timeout is a number of seconds that limits connecting and each silence, or the pair of the two;
// None, the default, limits nothing, and nothing limits the whole call.
func waits() []c.OperandRole {
	timeout := c.Named(timeoutAt, "timeout")
	out := []c.OperandRole{{Role: model.EffectWaitUnlimited}}
	for _, r := range []model.EffectRole{model.EffectWaitConnect, model.EffectWaitSilence, model.EffectWaitSeconds, model.EffectWaitNoneUnlimited} {
		out = append(out, c.OperandRole{Role: r, At: timeout})
	}
	return out
}

func entries() []c.Entry {
	url := c.Named(0, "url")
	// send is a verb sending method's request to url, its body at the given endpoints: a network call that returns
	// the response, a fresh object (a failure raises: requests.exceptions)
	send := func(m model.RequestMethod, params uint8, body ...c.Endpoint) c.Entry {
		roles := []c.OperandRole{{Role: model.EffectURL, At: url}, {Role: model.EffectMethod, Method: m}}
		for _, b := range body {
			roles = append(roles, c.OperandRole{Role: model.EffectData, At: b})
		}
		roles = append(roles, waits()...)
		return c.Entry{Source: source, Labels: []model.LabelKind{model.LabelNetwork}, Roles: roles,
			Summary: &c.Summary{Params: params, Variadic: true, NResults: 1, Panics: true,
				Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}
	}
	return []c.Entry{
		c.Rule(c.Fn(pkg, "get"), send(model.MethodGet, 2)),
		c.Rule(c.Fn(pkg, "options"), send(model.MethodOptions, 1)),
		c.Rule(c.Fn(pkg, "head"), send(model.MethodHead, 1)),
		c.Rule(c.Fn(pkg, "post"), send(model.MethodPost, 3, c.Named(1, "data"), c.Named(2, "json"))),
		c.Rule(c.Fn(pkg, "put"), send(model.MethodPut, 2, c.Named(1, "data"))),
		c.Rule(c.Fn(pkg, "patch"), send(model.MethodPatch, 2, c.Named(1, "data"))),
		c.Rule(c.Fn(pkg, "delete"), send(model.MethodDelete, 1)),
	}
}
