package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyRecordReceivers: what an association of a model gives is a record of the class that the program states for it, and what a relation
// is asked for that isn't its own is the class's: a call on one is a call of a method of that class. Where the class isn't stated
// (polymorphic), or the program defines the reader itself, it isn't known.
func TestRubyRecordReceivers(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"all.rb": `class Team < ActiveRecord::Base
  has_many :projects
  def name_of = 1
  def self.active_ones = where(active: true)
end
class Special < Team
  def name_of = 2
end
class Project < ActiveRecord::Base
  belongs_to :team
  belongs_to :owner, polymorphic: true
  belongs_to :other, class_name: "Team"
  has_many :items
  def plan = 1
  def a = team.name_of
  def b = other.name_of
  def c = owner.name_of
  def d = items.ready
  def e = items.where(x: 1).ready
  def f = items.first.cost
end
class Item < ActiveRecord::Base
  belongs_to :project
  def self.ready = where(ready: true)
  def cost = 1
  def g = project.team.name_of
  def h = project.plan
  def i = project&.plan
end
class Own < ActiveRecord::Base
  belongs_to :project
  def project = other_thing
  def j = project.plan
end
def k(id) = Item.find(id).project.plan
module Titled
  extend ActiveSupport::Concern
  def title = 1
  class_methods do
    def listed = where(listed: true)
  end
end
class Doc < ActiveRecord::Base
  include Titled
end
class Paper < ActiveRecord::Base
  include Titled
  def title = 2
  def self.listed = all
end
class Book < ActiveRecord::Base
  include Titled
end
class Novel < Book
  def title = 3
end
class Page < ActiveRecord::Base
  belongs_to :doc
  belongs_to :book
  has_many :docs
  def l = doc.title
  def m = book.title
  def n = docs.listed
end
`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Owner  struct{ Name string }
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows(first: 300) { owner { name } callee { name } } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		for _, c := range o.Callee {
			if n := strings.TrimPrefix(c.Name, "ruby/program."); n != c.Name {
				by := strings.TrimPrefix(o.Owner.Name, "ruby/program.")
				calls[by] = append(calls[by], n)
				slices.Sort(calls[by])
			}
		}
	}
	for by, want := range map[string][]string{
		"Project.a": {"Special.name_of", "Team.name_of"}, // a record of a class below may be there
		"Project.b": {"Special.name_of", "Team.name_of"},
		"Project.c": nil,
		"Project.d": {"#<Class:Item>.ready"},
		"Project.e": {"#<Class:Item>.ready"},
		"Project.f": {"Item.cost"},
		"Item.g":    {"Special.name_of", "Team.name_of"},
		"Item.h":    {"Project.plan"},
		"Item.i":    {"Project.plan"},
		"Own.j":     {"Own.project"},
		"Object#k":  {"Project.plan"},
		"Page.l":    {"Titled.title"}, // not that of another class that has the module
		"Page.m":    {"Novel.title", "Titled.title"},
		"Page.n":    {"Titled::ClassMethods.listed"},
	} {
		assert.Equal(t, want, calls[by], by)
	}
}

// TestRubyQueryChains: each query method in a chain that stands for a query of a model is Active Record's, not the last one alone: in a scope's
// block, behind a scope of the program, and behind an association. One on a value that isn't known stays open.
func TestRubyQueryChains(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"all.rb": `class Team < ActiveRecord::Base
  has_many :projects
  def a = projects.shown.order(:x).limit(2).first
end
class Project < ActiveRecord::Base
  belongs_to :team
  scope :shown, -> { where(shown: true) }
  scope :other, -> { where.not(shown: nil) }
  scope :with_team, -> { shown.includes(:team).joins(:team).where(x: 1) }
  def self.b = where.not(x: 1).select(:id)
  def self.c(list) = list.select(:id).limit(1)
end
`})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place  string
			Callee []struct{ Name string }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows(first: 300) { place callee { name } } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		for _, c := range o.Callee {
			n := c.Name[strings.LastIndex(c.Name, ".")+1:]
			if strings.Contains(c.Name, "ActiveRecord::") {
				n = "AR " + n
			}
			calls[o.Place] = append(calls[o.Place], n)
			slices.Sort(calls[o.Place])
		}
	}
	// to_sql stands for what a scope adds to the statement, which isn't read
	assert.Equal(t, []string{"AR first", "AR limit", "AR order", "AR projects", "AR to_sql", "shown"}, calls["all.rb:3"])
	assert.Equal(t, []string{"AR not", "AR where"}, slices.DeleteFunc(calls["all.rb:8"], func(n string) bool { return strings.HasSuffix(n, "scope") }))
	assert.Equal(t, []string{"AR includes", "AR joins", "AR to_sql", "AR where", "shown"}, slices.DeleteFunc(calls["all.rb:9"], func(n string) bool { return strings.HasSuffix(n, "scope") }))
	assert.Equal(t, []string{"AR not", "AR select", "AR where"}, calls["all.rb:10"])
	assert.Equal(t, []string{"limit", "select"}, calls["all.rb:11"])
}
