package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubySelfCalls: a call on self in an application runs what the program's classes have: nobody else knows their names. In a gem code
// outside may derive from the class. So it may be where the program itself makes classes without a name below one, or mixes a module into a
// library's class.
func TestRubySelfCalls(t *testing.T) {
	t.Parallel()
	const app = `class Base
  def run = step
  def step = 1
end
class Sub < Base
  def step = 2
end
class Alone
  def run = step
  def step = 1
end
Named = Class.new(Alone)
class Below
  def run = step
  def step = 1
end
def make = Class.new(Below) { def step = 2 }
module Lent
  def run = step
  def step = 1
end
Rack::Request.include(Lent)
module Own
  def run = step
  def step = 1
end
class Has
  include Own
end
`
	whole := func(t *testing.T, files map[string]string) map[string]bool {
		t.Helper()
		h := heldfixture.HoldRuby(t, files)
		require.Empty(t, h.Failed)
		var got struct {
			Functions gqlRows[struct {
				Name              string
				TransitiveCallees struct {
					Complete bool
					Rows     []struct{ Name string }
				}
			}]
		}
		askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions(named: ".run") { total rows(first: 50) { name transitiveCallees { complete rows { name } } } } }`, &got)
		out := map[string]bool{}
		for _, f := range got.Functions.Rows {
			out[strings.TrimPrefix(f.Name, "ruby/program.")] = f.TransitiveCallees.Complete
		}
		return out
	}
	assert.Equal(t, map[string]bool{"Base.run": true, "Alone.run": true, "Below.run": false, "Lent.run": false, "Own.run": true},
		whole(t, map[string]string{"app.rb": app}))
	assert.Equal(t, map[string]bool{"Base.run": false, "Alone.run": false, "Below.run": false, "Lent.run": false, "Own.run": false},
		whole(t, map[string]string{"app.rb": app, "x.gemspec": "Gem::Specification.new { |s| s.name = \"x\" }\n"}))
	assert.Equal(t, map[string]bool{"Base.run": false, "Alone.run": true, "Below.run": false, "Lent.run": false, "Own.run": true},
		whole(t, map[string]string{"app.rb": app, "made.rb": "def under(c) = Class.new(c) { def step = 5 }\ndef all = under(Base)\n"}), "a class that is handed around may be derived from, by one that has its own step")
	assert.Equal(t, map[string]bool{"Base.run": true, "Alone.run": true, "Below.run": false, "Lent.run": false, "Own.run": true, "Inner.run": false},
		whole(t, map[string]string{"app.rb": app, "gems/x/x.gemspec": "1\n", "gems/x/lib/x.rb": "class Inner\n  def run = step\n  def step = 1\nend\n"}), "a gem in the program")
}

// TestRubyMadeObject: an object that C.new makes is of C and no class below it: a call on it runs C's method, also where it is kept in a
// local or an instance variable first. A record that a query gives may be of a class below, as may an argument.
func TestRubyMadeObject(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{"all.rb": `class Access
  def can?(x) = x
end
class Snip < Access
  def can?(x) = 2
end
class Post < ActiveRecord::Base
  def can?(x) = 3
end
class Draft < Post
  def can?(x) = 4
end
def a = Access.new.can?(1)
def b
  t = Access.new
  t.can?(1)
end
class Uses
  def initialize
    @a = Access.new
  end
  def c = @a.can?(1)
end
def d = (t = Snip.new).can?(1)
def e(id)
  p = Post.find(id)
  p.can?(1)
end
def f = Post.new.can?(1)
`})
	require.Empty(t, h.Failed)
	var got struct {
		Functions gqlRows[struct {
			Name    string
			Callees struct{ Rows []struct{ Name string } }
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ functions { total rows(first: 300) { name callees { rows { name } } } } }`, &got)
	calls := map[string][]string{}
	for _, f := range got.Functions.Rows {
		for _, c := range f.Callees.Rows {
			if n := strings.TrimPrefix(c.Name, "ruby/program."); strings.HasSuffix(n, ".can?") {
				by := strings.TrimPrefix(f.Name, "ruby/program.")
				calls[by] = append(calls[by], n)
				slices.Sort(calls[by])
			}
		}
	}
	for by, want := range map[string][]string{
		"Object#a": {"Access.can?"}, "Object#b": {"Access.can?"}, "Uses.c": {"Access.can?"}, "Object#d": {"Snip.can?"},
		"Object#e": {"Draft.can?", "Post.can?"}, "Object#f": {"Post.can?"},
	} {
		assert.Equal(t, want, calls[by], by)
	}
}
