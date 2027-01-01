package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestGraphQLRuby: each field that the program answers is a way in: a mutation's and a resolver's resolve behind their
// ready? and authorized?, a type's own method, also where a class method of the program's calls field.
func TestGraphQLRuby(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"app/graphql/all.rb": `module Mounts
  extend ActiveSupport::Concern
  class_methods do
    def mount_one(klass, **opts)
      field klass.graphql_name.underscore.to_sym, mutation: klass, **opts
    end
  end
end
class CreateItem < GraphQL::Schema::Mutation
  graphql_name "ItemCreate"
  argument :name, String, required: true
  def authorized?(**args) = context[:user].admin?
  def resolve(name:) = File.write(name, "x")
end
class Items < GraphQL::Schema::Resolver
  def resolve = []
end
class MutationType < GraphQL::Schema::Object
  graphql_name "Mutation"
  include Mounts
  mount_one CreateItem, null: true
end
class ItemType < GraphQL::Schema::Object
  field :items, resolver: Items
  field :long_name, String
  field :title, String
  field :computed_by, String, resolver: pick(:x)
  field :owner, String, method: :holder
  def long_name = object.name
end
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Entries gqlRows[struct {
			Kind, Path, Place string
			Handler           *struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ entries(kind: [RPC]) { total rows { kind path place handler { name } } } }`, &got)
	rs := map[string]string{}
	for _, e := range got.Entries.Rows {
		rs[e.Path+" "+e.Place] = "?"
		if e.Handler != nil {
			rs[e.Path+" "+e.Place] = e.Handler.Name
		}
	}
	require.Equal(t, map[string]string{
		"Mutation.itemCreate app/graphql/all.rb:21": "ruby/program.CreateItem.field Mutation.itemCreate",
		"Item.items app/graphql/all.rb:24":          "ruby/program.Items.field Item.items",
		"Item.longName app/graphql/all.rb:25":       "ruby/program.ItemType.long_name",
		"Item.computedBy app/graphql/all.rb:27":     "?", // its class is computed
	}, rs)
	require.ElementsMatch(t, []string{"CreateItem.authorized?", "CreateItem.resolve"}, callsOf(t, h, "app/")["CreateItem.field Mutation.itemCreate"])

	var write struct {
		Ops gqlRows[struct {
			Origins gqlRows[struct {
				Kind   string
				Inputs []string
			}]
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["File.write", "#<Class:File>.write"]) { total rows { origins(argument: 1) { total rows { kind inputs } } } } }`, &write)
	require.Len(t, write.Ops.Rows, 1)
	require.Len(t, write.Ops.Rows[0].Origins.Rows, 1)
	require.Equal(t, []string{"Body"}, write.Ops.Rows[0].Origins.Rows[0].Inputs, "an argument of the field comes from the query")
}
