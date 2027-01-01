package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyIncluders: what a module calls on self is the method that every class including it has; where they differ, or one
// has none that is known, it is open. So a helper's params is the endpoint's, and a request's input.
func TestRubyIncluders(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"a.rb": `module Finds
  def one = shared(1)
  def two = differs(1)
  def three = missing_here(1)
  def four = [1].each { |x| shared(x) }
end
module Alone
  def five = shared(1)
end
module Shared
  def shared(x) = x
end
class A
  include Finds
  include Shared
  def differs(x) = 1
end
class B
  include Shared
  include Finds
  def differs(x) = 2
end
module Reads
  def item = File.read(params[:path])
  def each_item = [1].each { |x| File.write(params[:path], x) }
end
class Api < Grape::API
  helpers Reads
  get(:x) { item }
end
`,
	})
	require.Empty(t, h.Failed)
	calls := callsOf(t, h, "")
	require.Equal(t, []string{"Shared.shared"}, calls["Finds.one"])
	require.Equal(t, []string{"differs"}, calls["Finds.two"])
	require.Equal(t, []string{"missing_here"}, calls["Finds.three"])
	require.Equal(t, []string{"Shared.shared"}, calls["Finds.four#0"])
	require.Equal(t, []string{"shared"}, calls["Alone.five"])
	require.Contains(t, calls["Reads.item"], "Grape::Endpoint.params")
	require.Contains(t, calls["Reads.each_item#0"], "Grape::Endpoint.params")

	var got struct {
		Ops gqlRows[struct {
			Origins gqlRows[struct{ Inputs []string }]
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["#<Class:File>.read"]) { total rows { origins(argument: 1) { total rows { inputs } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	require.Len(t, got.Ops.Rows[0].Origins.Rows, 1)
	require.Equal(t, []string{"Request"}, got.Ops.Rows[0].Origins.Rows[0].Inputs)
}

// TestRailsFilterByEither: where a library's module may have the filter's method, both ways are there.
func TestRailsFilterByEither(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"config/routes.rb": "Rails.application.routes.draw do\n  get \"a\", to: \"items#show\"\nend\n",
		"items.rb":         "class ItemsController < ActionController::Base\n  include Outside::Checks\n  before_action :allow_read!\n  def show = 1\n  def method_missing(name, *args) = head(:forbidden)\nend\n",
	})
	require.Empty(t, h.Failed)
	require.ElementsMatch(t, []string{"ItemsController.method_missing", "allow_read!", "respond_to?"},
		callsOf(t, h, "items.rb")["ItemsController.before_action allow_read! or by method_missing"])
}

// TestRubyBehindGemModule: a gem's module that a class includes doesn't hide what the program itself defines further up.
func TestRubyBehindGemModule(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"a.rb": `module Helps
  def allowed!(x) = x
end
class Base
  include Helps
  def own = 1
end
class Item < Base
  include Some::Gem
  def one = allowed!(1)
  def two = own
  def three = of_the_gem
end
class Batch < ActiveRecord::Base
  include Some::Gem
  def self.table_name_prefix = "x_"
  def self.drop = where(old: true).in_batches.delete_all
end
`})
	require.Empty(t, h.Failed)
	calls := callsOf(t, h, "")
	require.Equal(t, []string{"Helps.allowed!"}, calls["Item.one"])
	require.Equal(t, []string{"Base.own"}, calls["Item.two"])
	require.Equal(t, []string{"Some::Gem.of_the_gem"}, calls["Item.three"])
	var got struct {
		Ops gqlRows[struct {
			StoreTouches []struct {
				Mode       string
				Collection struct{ Name string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["delete_all"]) { total rows { storeTouches { mode collection { name } } } } }`, &got)
	require.Len(t, got.Ops.Rows, 1)
	require.Len(t, got.Ops.Rows[0].StoreTouches, 1)
	require.Equal(t, "Delete x_batches", got.Ops.Rows[0].StoreTouches[0].Mode+" "+got.Ops.Rows[0].StoreTouches[0].Collection.Name)
}

// TestActiveRecordAbstract: a class method of an abstract model asks the table of the class it is called on, which isn't known.
func TestActiveRecordAbstract(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"a.rb": `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
  def self.recent = where(old: false)
end
class Item < ApplicationRecord
end
def one = Item.where(old: false)
`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place        string
			StoreTouches []struct{ Collection struct{ Name string } }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["where"]) { total rows { place storeTouches { collection { name } } } } }`, &got)
	tables := map[string]int{}
	for _, o := range got.Ops.Rows {
		tables[o.Place] = len(o.StoreTouches)
	}
	require.Equal(t, map[string]int{"a.rb:3": 0, "a.rb:7": 1}, tables)
}
