package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyMixins: a program that mixes a module into a class by a method of its own, under a name that it puts together, has the module
// among the class's ancestors: its method is the one that is called, and its super is the class's own. Where the name isn't
// known, a method that such a module may override is open, and the others are not.
func TestRubyMixins(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"edition.rb": `module Edition
  def self.parts
    if both?
      %w[plus late]
    elsif plus?
      %w[plus]
    else
      %w[]
    end
  end
  def self.plus? = File.exist?("plus")
  def self.both? = File.exist?("late")
end
`,
		"extend.rb": `module Extending
  def extend_with(name, namespace: Object, below: false)
    each_part(name, namespace) { |part| put_before(part, below) }
  end
  def extend_unless((name, _other), *rest)
    unless rest.empty?
      extend_with(rest.first || name)
    else
      extend_with(self.name)
    end
  end
  def extend_all
    extend_with(name)
  end
  def add_with(name)
    each_part(name, Object) do |part|
      include part
    end
  end
  def class_with(name)
    each_part(name, Object) { |part| extend part }
  end
  private
  def put_before(part, below)
    prepend(part)
    descendants.each { |d| d.prepend(part) } if below
  end
  def each_part(name, namespace)
    Edition.parts.each do |p|
      space = found(namespace, p.upcase)
      part = found(space, name)
      yield(part) if part
    end
  end
  def found(space, name)
    space && space.const_defined?(name, false) && space.const_get(name, false)
  end
end
Module.prepend(Extending)
`,
		"concern.rb": `module Patched
  def class_methods(&block)
    super
    side = const_get(:ClassMethods, false)
    side.prepend @_prepended if @_prepended
    extend side if ENV["CHECKED"]
  end
end
module ActiveSupport
  module Concern
    prepend Patched
  end
end
module Held
  extend ActiveSupport::Concern
  class_methods do
    def listed = 1
  end
end
class Kept
  include Held
end
`,
		"cached.rb": `module Cached
  def self.extended(klass)
    made = Module.new
    klass.const_set(:CachedExtension, made)
    klass.prepend(made)
  end
  def cached(name)
    const_get(:CachedExtension).module_eval do
      define_method(name) { @cache ||= super() }
    end
  end
end
class Counted
  extend Cached
  cached :total
  cached def sum = 1
  def total = 1
  def show = 1
end
class CountedBelow < Counted
  def total = 2
end
`,
		"named.rb": `module Front
  KEYS = { a: :first, b: :second }.values.freeze
  KEYS.each do |key|
    define_method(key) { 1 }
    define_method(:"#{key}=") { |v| v }
  end
  Settings.all.each { |s| define_method("#{s}_locked?") { true } }
  attr_reader(*%w[third])
end
class Named
  prepend Front
  def first = 1
  def kept = 1
  def a_locked? = 1
  def third = 1
end
class Anyhow
  Settings.all.each { |s| define_method(s) { true } }
  def kept = 1
end
`,
		"small.rb": `class Listed < ActiveRecord::Base
  extend ActiveModel::Naming
  include GlobalID::Identification
end
class Mixed < ActiveRecord::Base
  extend Unread::Gem
end
`,
		"order.rb": `module OrderM
  def who = 1
  def only_m = 1
end
module OrderN
  def who = 2
end
module OrderOne
  include OrderN
  include OrderM
end
module OrderTwo
  include OrderM
  include OrderN
end
class OrderBoth
  include OrderOne
  include OrderTwo
  def call_who = who
end
`,
		"lone.rb": `module Lone
  def judge = allowed
  def allowed = 1
end
module Strict
  def allowed = 2
end
module Lone
  prepend Strict
end
module Apart
  def judge = allowed
  def allowed = 1
end
module Listing
  extend ActiveSupport::Concern
  def self.names = 1
end
module Longer
  extend ActiveSupport::Concern
  class_methods do
    def names = super
  end
end
Listing.prepend(Longer)
module Listing
  prepend Longer
end
`,
		"app.rb": `class Post
  def show = own
  def own = 1
  def only = 1
  def self.build = 1
end
Post.extend_with("Post")
module Deep
  class Note
    def show = 1
  end
end
Deep::Note.extend_all
class Added
  def first = 1
end
Added.add_with("Added")
class Tool
end
Tool.class_with("Tool")
class Base
  def run = 1
end
class Sub < Base
  def run = 1
end
Base.extend_with("Base", below: true)
class Written
  prepend PLUS::Loose
  def show = 1
end
class Taken
  include Hooked
end
module Hooked
  def self.included(base)
    base.extend(Added)
    base.class_eval { include Inner }
  end
  module Added
    def built = 1
  end
  module Inner
    def inner = 1
  end
end
class Chosen
  def show = 1
  if ENV["X"]
    extend_with("Chosen")
  elsif ENV["Y"]
    attr_reader :x
  else
    attr_reader :y
  end
  (attr_reader :z) unless ENV["Z"]
end
if ENV["X"]
  Chosen.extend_with("Chosen")
else
  puts 1
end
begin
  puts 2
rescue StandardError
  puts 3
end
class Turned
  def show = 1
end
if ENV["X"]
  puts 1
elsif ENV["Y"]
  Turned.extend_unless(["Turned", 1])
end
class Missing
  def show = 1
end
Missing.extend_with("Missing")
class Unknown
  def show = 1
  def alone = 1
end
Unknown.extend_with(ENV["NAME"])
class Old
  def self.make = 1
end
Old.extend_with("Old")
`,
		"plus.rb": `module PLUS
  module Post
    extend ActiveSupport::Concern
    class_methods do
      def build = super
    end
    def show = super
    def own = 2
  end
  module Deep
    module Note
      def show = super
    end
  end
  module Added
    def first = 2
    def second = 2
  end
  module Tool
    def make = 2
  end
  module Base
    def run = super
  end
  module Old
    def self.prepended(base)
      base.singleton_class.prepend ClassMethods
    end
    module ClassMethods
      def make = super
    end
  end
  module Turned
    def show = super
  end
  module Chosen
    def show = super
  end
  module Loose
    def show = 3
  end
  module Unseen
    def show = 3
    def listed = 3
  end
end
`,
		"use.rb": `def a = Post.new.show
def b = Post.new.only
def c = Post.build
def d = Deep::Note.new.show
def e = Added.new.first
def f = Added.new.second
def g = Tool.make
def h = Sub.new.run
def i = Missing.new.show
def j = Unknown.new.show
def k = Unknown.new.alone
def l = Old.make
def m = Written.new.show
def p2 = Turned.new.show
def q = Kept.listed
def r1 = Counted.new.total
def r2 = Counted.new.sum
def r3 = Counted.new.show
def s1 = Named.new.kept
def s2 = Named.new.first
def s3 = Named.new.a_locked?
def s4 = Named.new.third
def s5 = Anyhow.new.kept
def t1 = Listed.sequence_name
def t2 = Mixed.sequence_name
def u1 = OrderBoth.new.who
def u2 = OrderBoth.new.only_m
def v1 = Listing.names
def p1 = Chosen.new.show
def n = Taken.built
def o = Taken.new.inner
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Owner          struct{ Name string }
			Callee         []struct{ Name string }
			CalleeComplete bool
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(op: [Call, OpaqueCall]) { total rows(first: 500) { owner { name } callee { name } calleeComplete } } }`, &got)
	calls := map[string][]string{}
	for _, o := range got.Ops.Rows {
		by := strings.TrimPrefix(o.Owner.Name, "ruby/program.")
		for _, c := range o.Callee {
			if n := strings.TrimPrefix(c.Name, "ruby/program."); n != c.Name {
				calls[by] = append(calls[by], n)
			}
		}
		if !o.CalleeComplete {
			calls[by] = append(calls[by], "?")
		}
		slices.Sort(calls[by])
	}
	for by, want := range map[string][]string{
		"Object#a":                       {"PLUS::Post.show"},
		"PLUS::Post.show":                {"Post.show"},
		"Post.show":                      {"PLUS::Post.own"}, // of an application's class: nobody outside derives from it
		"Object#b":                       {"Post.only"},
		"Object#c":                       {"PLUS::Post::ClassMethods.build"},
		"PLUS::Post::ClassMethods.build": {"#<Class:Post>.build"},
		"Object#d":                       {"PLUS::Deep::Note.show"},
		"PLUS::Deep::Note.show":          {"Deep::Note.show"},
		"Object#e":                       {"Added.first"},
		"Object#f":                       {"PLUS::Added.second"},
		"Object#g":                       {"PLUS::Tool.make"},
		"Object#h":                       {"PLUS::Base.run"},
		"PLUS::Base.run":                 {"?"},                         // of Base or of Sub
		"Object#i":                       {"Missing.show"},              // the program has no such module
		"Object#k":                       {"Unknown.alone"},             // which no module it might be has
		"Object#q":                       {"Held::ClassMethods.listed"}, // a concern's language is read as what it means, also where the program changes it
		"Object#r3":                      {"Counted.show"},              // which the module made for the class doesn't have
		"Object#s1":                      {"Named.kept"},                // which the module in front, by the list and the form of its names, doesn't have
		"Object#u1":                      {"OrderM.who"},                // as Ruby mixes them in: OrderBoth, OrderTwo, OrderOne, OrderM, OrderN
		"Object#u2":                      {"OrderM.only_m"},
		"OrderBoth.call_who":             {"OrderM.who"},
		// the class's own method, and a gap beside it: a module that isn't known, or one made for the class, may have it too
		"Object#j":  {"?", "Unknown.show"},
		"Object#p2": {"?", "PLUS::Turned.show"}, // one way the module is known and the other not: that one may stand before both
		"Object#r1": {"?", "Counted.total"},     // not that of a class below, which the object isn't of
		"Object#r2": {"?", "Counted.sum"},
		// modules that no class of the program has: by their own order
		"Lone.judge":                   {"?", "Strict.allowed"},
		"Apart.judge":                  {"?", "Apart.allowed"},
		"Object#v1":                    {"Longer::ClassMethods.names"}, // of a concern, prepended to another
		"Longer::ClassMethods.names":   {"#<Class:Listing>.names"},
		"Object#p1":                    {"PLUS::Chosen.show"}, // under a condition
		"Object#m":                     {"PLUS::Loose.show"},  // as it is written
		"Object#n":                     {"Hooked::Added.built"},
		"Object#o":                     {"Hooked::Inner.inner"},
		"Object#l":                     {"PLUS::Old::ClassMethods.make"},
		"PLUS::Old::ClassMethods.make": {"#<Class:Old>.make"},
	} {
		assert.Equal(t, want, calls[by], by)
	}
	require.NotContains(t, calls["Object#t1"], "?", "the small module beside Active Record doesn't have it")
	require.Contains(t, calls["Object#t2"], "?", "a gem's module may have it")
	for _, by := range []string{"Object#s2", "Object#s3", "Object#s4", "Object#s5"} {
		require.Contains(t, calls[by], "?", "%s: it may be defined under that name", by)
	}
}
