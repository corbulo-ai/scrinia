package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyScopes: scope :name, -> { … } gives a model a class method of that name, which runs the block with the class, or the relation it is
// called on, as its self: a call of the scope is a call of it, on the class, on a relation, on an association and in another scope. One that a
// concern states is a class method of each model that has the concern. Where the block isn't written there, the call stays open.
func TestRubyScopes(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"all.rb": `module Listed
  extend ActiveSupport::Concern
  included do
    scope :listed, -> { where(listed: true) }
  end
end
class Team < ActiveRecord::Base
  has_many :projects
  def a = projects.shown.by_state(1)
  def b = Project.listed
end
class Project < ActiveRecord::Base
  include Listed
  belongs_to :team
  scope :shown, -> { where(shown: true) }
  scope :by_state, ->(state) { where(state: state) }
  scope :both, -> { shown.by_state(2).listed }
  scope :given, Filter
  def self.c = where(x: 1).shown
  def self.d = given
end
class Special < Project
  scope :shown, lambda { all } do
    def few = limit(2)
  end
end
class Sheet
  def shown = 1
  def f = shown
end
def g = Project.both
`})
	require.Empty(t, h.Failed)
	var got struct {
		Functions gqlRows[struct {
			Name    string
			Callees struct {
				Complete bool
				Rows     []struct{ Name string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions { total rows(first: 300) { name callees { complete rows { name } } } } }`, &got)
	calls := map[string][]string{}
	names := 0
	for _, f := range got.Functions.Rows {
		by := strings.TrimPrefix(f.Name, "ruby/program.")
		if strings.HasSuffix(by, ".shown") && strings.HasPrefix(by, "#<") {
			names++
		}
		for _, c := range f.Callees.Rows {
			if n := strings.TrimPrefix(c.Name, "ruby/program."); n != c.Name {
				calls[by] = append(calls[by], n)
			}
		}
		if !f.Callees.Complete {
			calls[by] = append(calls[by], "?")
		}
		slices.Sort(calls[by])
	}
	assert.Equal(t, 2, names, "a scope's block is one function")
	for by, want := range map[string][]string{
		"Team.a":                    {"#<Class:Project>.by_state", "#<Class:Project>.shown", "#<Class:Special>.shown"},
		"Team.b":                    {"Listed::ClassMethods.listed"},
		"#<Class:Project>.both":     {"#<Class:Project>.by_state", "#<Class:Project>.shown", "#<Class:Special>.shown", "Listed::ClassMethods.listed"},
		"#<Class:Project>.by_state": nil,
		"#<Class:Project>.shown":    nil,
		"#<Class:Project>.c":        {"#<Class:Project>.shown", "#<Class:Special>.shown"},
		"#<Class:Project>.d":        {"?"},
		"Sheet.f":                   {"Sheet.shown"},
		"Object#g":                  {"#<Class:Project>.both"},
	} {
		assert.Equal(t, want, calls[by], by)
	}
}
