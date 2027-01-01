package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyConcern: what a concern (ActiveSupport::Concern) defines in class_methods and included is found on the classes
// that include it, through another concern too, and on their subclasses; a class's own method is found first, and a module
// that is no concern gives a class none.
func TestRubyConcern(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"concern.rb": `module Inner
  extend ActiveSupport::Concern
  class_methods do
    def from_inner = 1
  end
end
module Outer
  extend ActiveSupport::Concern
  include Inner
  included do
    attr_reader :size
    def on_object = 1
    def self.on_class = 1
    class << self
      def in_singleton = 1
    end
  end
  class_methods do
    def made = helper
    private
    def helper = 1
  end
end
module Plain
  def self.class_methods = yield
  class_methods do
    def not_given = 1
  end
end
`,
		"use.rb": `class Item
  include Outer
  include Plain
  def self.own = made
  def go = on_object
end
class Below < Item
  def self.made = 2
end
def one = Item.made
def two = Item.from_inner
def three = Item.on_class
def four = Item.in_singleton
def five = Below.from_inner
def six = Below.made
def seven = Item.new.size
def eight = Item.not_given
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Op     string
			Owner  struct{ Name string }
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows(first: 200) { op owner { name } callee { name } } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		for _, c := range o.Callee {
			calls[o.Owner.Name] = append(calls[o.Owner.Name], o.Op+" "+c.Name)
		}
	}
	for owner, callee := range map[string]string{
		"#<Class:Item>.own":        "Outer::ClassMethods.made",
		"Item.go":                  "Outer.on_object",
		"Outer::ClassMethods.made": "Outer::ClassMethods.helper",
		"Object#one":               "Outer::ClassMethods.made",
		"Object#two":               "Inner::ClassMethods.from_inner",
		"Object#three":             "Outer::ClassMethods.on_class",
		"Object#four":              "Outer::ClassMethods.in_singleton",
		"Object#five":              "Inner::ClassMethods.from_inner",
		"Object#six":               "#<Class:Below>.made",
		"Object#seven":             "Outer.size",
	} {
		require.Contains(t, calls["ruby/program."+owner], "Call ruby/program."+callee, owner)
	}
	require.Equal(t, []string{"OpaqueCall not_given"}, calls["ruby/program.Object#eight"])
}
