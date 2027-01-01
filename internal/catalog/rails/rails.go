// Package rails is the catalogue of Rails' routes as lang/ruby hands them over: it reads the routes files as the mapper
// runs them (lang/ruby/rails_routes.go) and writes, at each resources, verb or mount, one call of the route set's own
// add_route for each request method and whole path, passed the controller's filters that run before the action, in order
// (lang/ruby/rails_filters.go), and the action.
//
// Every Ruby call passes its block as argument 0: the request method is argument 1, the path 2, the chain starts at 3.
package rails

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"actiondispatch", "actioncontroller"}

const source = "Rails 8.0 actionpack/lib/action_dispatch/routing/mapper.rb (Mapper: map_match, add_route; Resources: resources, " +
	"resource, member, collection; Scoping: scope, namespace, controller), route_set.rb (RouteSet#add_route), " +
	"abstract_controller/callbacks.rb (before_action, around_action, skip_before_action)"

// Package is the Rails catalogue package.
var Package = &c.Package{ID: 361, Name: "rails", Entries: entries()}

func entries() []c.Entry {
	verb, path, chain := c.Arg(1), c.Arg(2), c.Arg(3)
	out := []c.Entry{c.Rule(c.M("ruby", "ActionDispatch::Routing::RouteSet", "add_route"), c.Entry{Source: source,
		Summary: &c.Summary{Params: 4, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}},
		Wiring: []c.Wiring{{Kind: c.WireRoute, Method: model.MethodAny, MethodArg: &verb, Path: &path, Handler: &chain, Chain: true,
			Join: c.JoinAbsolute, DefaultRouter: true, Runs: model.RunsConcurrent}}})}
	// what a controller reads of the request it answers
	for _, class := range []string{"ActionController::Base", "ActionController::API"} {
		for _, r := range []struct {
			name string
			src  model.InputSource
		}{{"params", model.InputRequest}, {"request", model.InputRequest}, {"cookies", model.InputCookie}} {
			out = append(out, c.Rule(c.M("ruby", class, r.name), c.Entry{Source: source, Summary: &c.Summary{Params: 1, NResults: 1,
				Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Externals: []c.External{{To: c.Res(0), Source: r.src}, {To: c.Res(0).Elem(), Source: r.src}}}}))
		}
	}
	// a part of the request, by whatever method: params[:id], params.require(:item).permit(:name), request.headers
	for _, class := range []string{"ActionController::Parameters", "ActionDispatch::Request"} {
		out = append(out, c.Rule(c.M("ruby", class, ""), c.Entry{Source: source, Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1,
			Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
			Flows: []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}, {From: c.Recv().Elem(), To: c.Res(0), How: c.HowDerived},
				{From: c.Recv(), To: c.Res(0).Elem(), How: c.HowDerived}, {From: c.Recv().Elem(), To: c.Res(0).Elem(), How: c.HowDerived}}}}))
	}
	return out
}
