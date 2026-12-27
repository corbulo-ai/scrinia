// Package sinatra is the catalogue of Sinatra's modular applications as Ruby programs write them (lang/ruby names
// a class method of a library class ruby:#<Class:<class>>.<name>, Ruby's name for the class's singleton class, and
// a call written with no receiver in a class body is called on the class: lang/ruby call): a route verb called in
// the body of a class deriving from Sinatra::Base (or Sinatra::Application) registers its block as the handler of
// the request method and path it names.
//
// Keys: the verbs are Sinatra::Base's class methods (lib/sinatra/base.rb, `class << self`: get, put, post, delete,
// head, options, patch, link, unlink, each calling route(verb, path, options, &block)); a class whose superclass the
// source names as Sinatra::Application calls them through it. Every Ruby call passes its block as argument 0: the path is argument 1. A classic application's top-level verbs (Sinatra::Delegator,
// mixed into the main object by `require "sinatra"`) are not modelled: such a call is open.
package sinatra

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"sinatra"}

const (
	pkg    = "ruby"
	source = "Sinatra 4.1 lib/sinatra/base.rb: Sinatra::Base class methods get (also registers head), put, post, delete, " +
		"head, options, patch, link, unlink → route(verb, path, options = {}, &block)"
)

// Package is the Sinatra catalogue package.
var Package = &c.Package{ID: 330, Name: "sinatra", Entries: entries()}

var (
	handler, path = c.Arg(0), c.Arg(1)
)

// verbs are the route verbs and the request method each registers.
var verbs = []struct {
	name   string
	method model.RequestMethod
}{{"get", model.MethodGet}, {"post", model.MethodPost}, {"put", model.MethodPut}, {"delete", model.MethodDelete},
	{"patch", model.MethodPatch}, {"head", model.MethodHead}, {"options", model.MethodOptions}}

func entries() []c.Entry {
	var out []c.Entry
	for _, class := range []string{"#<Class:Sinatra::Base>", "#<Class:Sinatra::Application>"} {
		for _, v := range verbs {
			out = append(out, c.Rule(c.M(pkg, class, v.name), c.Entry{Source: source,
				Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}},
				Wiring: []c.Wiring{{Kind: c.WireRoute, Method: v.method, Path: &path, Handler: &handler, Join: c.JoinConcat,
					Runs: model.RunsConcurrent}}}))
		}
	}
	return out
}
