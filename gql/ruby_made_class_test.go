package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyClassMadeBelow: a class that is made while the program runs, below one that the source doesn't name, replaces the methods it defines
// and no other. A call of one of these has a gap beside its callee, on each class that the program hands around; a call of another name has
// none, and neither has one on a class beside it or below it. Where what it defines isn't written there, every name has the gap, and below self it is the classes that self may be alone.
func TestRubyClassMadeBelow(t *testing.T) {
	t.Parallel()
	const classes = `class Base
  def run = step
  def step = 1
  def go = other
  def other = 1
  def self.say = kind
  def self.kind = 1
  def self.tell = word
  def self.word = 1
end
class Kid < Base
  def kid_runs = step
end
class Apart
  def run = step
  def step = 1
end
module Extra
  extend ActiveSupport::Concern
  def other = 2
  class_methods do
    def word = 2
  end
end
Made.of(Base)
`
	for _, p := range []struct {
		name, made string
		open       []string // the functions with a gap beside the callee
	}{
		{"its block defines", "def m(c) = Class.new(c) { def step = 2\n def self.kind = 2 }\n", []string{"Base.run", "#<Class:Base>.say"}},
		{"nothing of its own", "def m(c) = Class.new(c) { self.table_name = 'x' }\n", nil},
		{"no block", "def m(c) = Class.new(c)\n", nil},
		{"by other ways", "def m(c)\n  Class.new(c) do\n    attr_reader :step\n    class << self\n      def kind = 3\n    end\n  end\nend\n", []string{"Base.run", "#<Class:Base>.say"}},
		{"what is done with it", "def m(c)\n  k = Class.new(c)\n  k.define_singleton_method(:kind) { 2 }\n  k.include(Extra)\n  k\nend\n", []string{"Base.go", "#<Class:Base>.say", "#<Class:Base>.tell"}},
		{"in a block it is given to", "def m(c) = Class.new(c).tap { |k| k.define_method(:other) { 3 } }\n", []string{"Base.go"}},
		{"a module that is mixed in", "def m(c) = Class.new(c) { include Extra }\n", []string{"Base.go", "#<Class:Base>.tell"}},
		{"a block that isn't written there", "def m(c, &b) = Class.new(c).tap { |k| k.class_eval(&b) }\n", []string{"Base.run", "Base.go", "#<Class:Base>.say", "#<Class:Base>.tell"}},
		{"a block passed on", "def m(c, &b) = Class.new(c, &b)\n", []string{"Base.run", "Base.go", "#<Class:Base>.say", "#<Class:Base>.tell"}},
		{"below self", "class Eng\n  def self.build(&b) = Class.new(self).tap { |k| k.class_eval(&b) }\n  def run = step\n  def step = 1\nend\nclass EngKid < Eng\n  def kid_runs = step\nend\n", []string{"Eng.run", "EngKid.kid_runs"}},
		{"below one it names", "def m = Class.new(Base) { def other = 3 }\n", []string{"Base.go"}},
	} {
		t.Run(p.name, func(t *testing.T) {
			t.Parallel()
			h := heldfixture.HoldRuby(t, map[string]string{"app.rb": classes, "made.rb": p.made})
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
			var open []string
			for _, f := range got.Functions.Rows {
				name := strings.TrimPrefix(f.Name, "ruby/program.")
				if !slices.Contains([]string{"run", "go", "say", "tell", "kid_runs"}, name[strings.LastIndex(name, ".")+1:]) {
					continue
				}
				assert.NotEmpty(t, f.Callees.Rows, "%s keeps its callee", name)
				if !f.Callees.Complete {
					open = append(open, name)
				}
			}
			assert.ElementsMatch(t, p.open, open)
		})
	}
}
