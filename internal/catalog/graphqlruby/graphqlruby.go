// Package graphqlruby is the catalogue of the schemas of GraphQL Ruby as lang/ruby hands them over: it reads the bodies of
// the types (lang/ruby/graphql.go) and writes, at each field that a method of the program answers, one call of a
// registration of its own name, register_field, passed the type's and the field's name (Mutation.itemCreate) and that
// method. A keyword argument of such a method is the value of argument_given: what the query says.
//
// Every Ruby call passes its block as argument 0: the field's path is argument 1, what answers it argument 2.
package graphqlruby

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"graphqlruby"}

const (
	pkg    = "ruby"
	source = "graphql 2.6 lib/graphql/schema/member/has_fields.rb (field), field.rb (resolve: the resolver class's object, else the " +
		"type's method of the name), resolver.rb (resolve_with_support: ready?, authorized?, then resolve with the arguments)"
)

// Package is the GraphQL Ruby catalogue package.
var Package = &c.Package{ID: 362, Name: "graphql-ruby", Entries: entries()}

func entries() []c.Entry {
	path, handler := c.Arg(1), c.Arg(2)
	return []c.Entry{
		c.Rule(c.M(pkg, "#<Class:GraphQL::Schema::Member>", "register_field"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 3, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: handler, When: c.WhenRepeated}}},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &path, Handler: &handler, Entry: model.EntryRPC, Runs: model.RunsConcurrent}}}),
		c.Rule(c.M(pkg, "GraphQL::Schema::Member", "argument_given"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
				Externals: []c.External{{To: c.Res(0), Source: model.InputBody}, {To: c.Res(0).Elem(), Source: model.InputBody}}}}),
	}
}
