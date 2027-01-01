// Package grape is the catalogue of Grape's APIs as lang/ruby hands them over: it reads the body of a class below
// Grape::API as Grape runs it (lang/ruby/grape.go) and writes, at each verb, one call of a registration of its own name,
// register_endpoint, for each request method and whole path, passed what runs before the endpoint, in order, and the
// endpoint. Those are methods of the class of endpoints, as Grape makes them (Grape::Endpoint.generate_api_method).
//
// Every Ruby call passes its block as argument 0: the request method is argument 1, the path 2, the chain starts at 3.
package grape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"grape"}

const (
	pkg    = "ruby"
	class  = "#<Class:Grape::API::Instance>"
	source = "Grape 2.4 lib/grape/dsl/routing.rb (route(methods, paths, route_options, &block), version, prefix, namespace, mount), " +
		"lib/grape/dsl/callbacks.rb (before, before_validation, after_validation, after, finally), lib/grape/endpoint.rb (run: " +
		"run_filters befores, before_validations, validators, after_validations, then the block, then afters and finallies)"
)

// Package is the Grape catalogue package.
var Package = &c.Package{ID: 360, Name: "grape", Entries: entries()}

func entries() []c.Entry {
	verb, path, chain, later := c.Arg(1), c.Arg(2), c.Arg(3), c.Arg(1)
	none := []c.Result{{Slot: 0, Nil: c.NilNever}}
	out := []c.Entry{c.Rule(c.M(pkg, class, "register_endpoint"), c.Entry{Source: source,
		Summary: &c.Summary{Params: 4, Variadic: true, NResults: 1, Results: none},
		Wiring: []c.Wiring{{Kind: c.WireRoute, Method: model.MethodAny, MethodArg: &verb, Path: &path, Handler: &chain, Chain: true,
			Join: c.JoinAbsolute, DefaultRouter: true, Runs: model.RunsConcurrent}}})}
	for _, name := range []string{"after", "finally", "rescue_from"} {
		out = append(out, c.Rule(c.M(pkg, class, name), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, NResults: 1, Results: none, Callbacks: []c.Callback{{Function: later, When: c.WhenRepeated}}}}))
	}
	// what an endpoint reads of the request it answers
	for _, r := range []struct {
		name string
		src  model.InputSource
	}{{"params", model.InputRequest}, {"declared", model.InputRequest}, {"request", model.InputRequest}, {"headers", model.InputHeader},
		{"cookies", model.InputCookie}} {
		out = append(out, c.Rule(c.M(pkg, "Grape::Endpoint", r.name), c.Entry{Source: source, Summary: &c.Summary{Params: 1, Variadic: true,
			NResults: 1, Results: none, Externals: []c.External{{To: c.Res(0), Source: r.src}, {To: c.Res(0).Elem(), Source: r.src}}}}))
	}
	return out
}
