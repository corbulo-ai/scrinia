package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestRubyCallbacks: a call that loads, saves or destroys a record runs the callbacks that its class, the classes above and
// their concerns declare for that, and the end of the associations that depend on it. Where they are all read and there is none, the
// list of what the call does is whole; a gem's part is named where it isn't.
func TestRubyCallbacks(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"models.rb": `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
end
module Audited
  extend ActiveSupport::Concern
  included do
    after_commit :audit, on: [:create, :destroy]
  end
  class_methods do
    def watches(*names)
      names.map(&:to_sym).each { |n| after_save :"watch_#{n}" }
    end
    def computed(x, **opts)
      before_save :"on_#{x.y}"
      before_destroy opts.merge(prepend: true) do
        last
      end
    end
    def stamps(name) = before_update(:"stamp_#{name}")
  end
  def audit = File.write("log", "x")
end
module Plainly
  def self.included(base)
    base.extend ClassMethods
    base.before_save :plain
  end
  module ClassMethods
  end
  def plain = 1
end
class Old < ApplicationRecord
  include Plainly
  def save(*) = super
end
class Bare < ApplicationRecord
  validates :name, presence: true
  belongs_to :order
end
class Order < ApplicationRecord
  include Audited
  has_many :lines, dependent: :destroy
  has_many :notes, dependent: :delete_all
  has_many :marks, dependent: :nullify
  stamps :time
  after_initialize :set_up
  after_find { |o| found(o) }
  before_validation :tidy, on: :create
  validate :fits, if: :sized?
  validates :code, code: true
  validates :key, uniqueness: true
  before_save Sealer
  after_destroy -> { gone }, unless: -> { kept? }
  def set_up = 1
  def found(o) = 1
  def tidy = 1
  def fits = 1
  def sized? = true
  def stamp_time = 1
  def gone = 1
  def kept? = false
end
class CodeValidator < ActiveModel::EachValidator
  def validate_each(record, attribute, value) = 1
end
class Sealer
  def self.before_save(record) = 1
end
class Line < ApplicationRecord
  belongs_to :order, touch: true
  before_destroy :unlink
  def unlink = 1
end
class Note < ApplicationRecord
end
class Mark < ApplicationRecord
end
class RushOrder < Order
  skip_callback :save, :before, Sealer
  skip_callback :initialize, :after, :set_up
  after_create :hurry
  def hurry = 1
end
class Tracked < ApplicationRecord
  include Paper::Trail
end
class Pictured < ApplicationRecord
  mount_uploader :image, Object
  before_destroy :wipe
  def wipe = 1
end
class Named < ApplicationRecord
  include Audited
  watches :one, "two"
  def watch_one = 1
  def watch_two = 1
end
class Computed < ApplicationRecord
  include Audited
  computed Named
  def last = 1
end
class Extended < ApplicationRecord
  self < Named
  define_model_callbacks :sync
  after_sync :nothing
  tagged :x
end
Extended.extend_by("Extended")
module Extras
  module Extended
    extend ActiveSupport::Concern
    prepended do
      before_save :more
    end
    def more = 1
  end
end
module Extending
  def extend_by(name) = found_for(name) { |m| prepend(m) }
  def tagged(name) = 1
  def found_for(name)
    yield Extras.const_get(name)
  end
end
Module.prepend(Extending)
class Guessed < ApplicationRecord
end
Guessed.extend_by(ENV["PART"])
module Extras
  module Nowhere
    extend ActiveSupport::Concern
    prepended do
      before_save :more
    end
  end
end
class Front < ApplicationRecord
  prepend Extras::Front
end
module Extras
  module Front
    extend ActiveSupport::Concern
    prepended do
      after_find :fronted
    end
    def fronted = 1
  end
end
class Odd < ApplicationRecord
  keeps_history
end
`,
		"use.rb": `def bare(id) = Bare.find(id).update!(name: "x")
def bare_end(id) = Bare.find_by(id: id).destroy!
def old(id)
  o = Old.find(id)
  o.save
end
def named(id)
  o = Named.find(id)
  o.save
end
def computed(id)
  o = Computed.find(id)
  o.save
end
def computed_end(id)
  o = Computed.find(id)
  o.destroy
end
def extended(id) = Extended.find(id)
def extended_saved(id)
  o = Extended.find(id)
  o.save
end
def guessed(id) = Guessed.find(id)
def guessed_saved(id)
  o = Guessed.find(id)
  o.save
end
def front(id) = Front.find(id)
def symbol = Bare.order(:name).to_a
def included = Bare.includes(:order)
def text = Bare.where("name IS NULL").first
def number = Bare.find(1)
def listed = Bare.find_by("name = ?", "x")
def spread(args) = Bare.where(*args).to_a
def loads(id) = Order.find(id)
def makes(k) = RushOrder.create!(key: k)
def ends(id)
  o = Order.find(id)
  o.destroy
end
def unchecked(id)
  o = Order.find(id)
  o.save(validate: false)
end
def columns(id)
  o = Order.find(id)
  o.update_columns(key: 1)
end
def counts = Order.where(key: 1).count
def tracked(id) = Tracked.find(id)
def pictured(id) = Pictured.find(id)
def picture_saved(id)
  p = Pictured.find(id)
  p.save!
end
def picture_ends = Pictured.destroy_all
def odd(id) = Odd.find(id)
class ApplicationRecord
  def self.any(id) = find(id)
end
`,
	})
	require.Empty(t, h.Failed)
	type reached struct {
		Total    int
		Complete bool
		Rows     []struct{ Name string }
		Gaps     []struct{ Reason, Place string }
	}
	reach := func(name string) ([]string, reached) {
		var got struct {
			Function struct {
				Function *struct{ TransitiveCallees reached }
			}
		}
		askGQL(t.Context(), t, h.Reader, newSession(t), `{ function(name: "`+name+`") { function { transitiveCallees { total complete rows(first: 100) { name } gaps { reason place } } } } }`, &got)
		require.NotNil(t, got.Function.Function, name)
		var out []string
		for _, r := range got.Function.Function.TransitiveCallees.Rows {
			if n := strings.TrimPrefix(r.Name, "ruby/program."); n != r.Name && !strings.Contains(n, " ") { // one the source names
				out = append(out, n)
			}
		}
		slices.Sort(out)
		return out, got.Function.Function.TransitiveCallees
	}
	open := map[string][]string{
		"Object#computed_end": {"models.rb:16"}, // last, which its class has and the concern doesn't say
	}
	for name, want := range map[string][]string{
		"Object#bare":           nil,
		"Object#bare_end":       nil,
		"Object#symbol":         nil, // no argument is taken for a block
		"Object#included":       nil,
		"Object#text":           nil,
		"Object#number":         nil,
		"Object#listed":         nil,
		"Object#spread":         nil, // what it is given is no callback
		"Object#loads":          {"Order.found", "Order.set_up"},
		"Object#makes":          {"Audited.audit", "CodeValidator.validate_each", "Order.fits", "Order.sized?", "Order.tidy", "RushOrder.hurry"},
		"Object#ends":           {"Audited.audit", "Line.unlink", "Order.found", "Order.gone", "Order.kept?", "Order.set_up"},
		"Object#unchecked":      {"#<Class:Sealer>.before_save", "Audited.audit", "Order.found", "Order.set_up", "Order.stamp_time", "RushOrder.hurry"},
		"Object#columns":        {"Order.found", "Order.set_up"},
		"Object#counts":         nil,
		"Object#old":            {"Old.save", "Plainly.plain"}, // by its own save, which calls the library's
		"Object#named":          {"Named.watch_one", "Named.watch_two"},
		"Object#computed_end":   {"Audited.before_destroy"}, // the block of the concern
		"Object#extended":       nil,
		"Object#extended_saved": {"Extras::Extended.more"}, // the module that the program mixes in under a name it puts together
		"Object#guessed":        nil,                       // none of those it may be declares anything for a load
		"Object#front":          {"Extras::Front.fronted"},
		"Object#pictured":       nil,
	} {
		got, l := reach(name)
		for _, w := range want {
			require.Contains(t, got, w, name)
		}
		if want == nil {
			require.Empty(t, got, name)
		}
		// everything of these models is read: with callbacks or without, the list of what the call runs is whole, a call on self in
		// them too (nobody outside derives from an application's model), but for what the program writes nowhere
		var gaps []string
		for _, g := range l.Gaps {
			gaps = append(gaps, g.Place)
		}
		slices.Sort(gaps)
		require.Equal(t, open[name], slices.Compact(gaps), name)
		require.Equal(t, len(gaps) == 0, l.Complete, name)
		if name == "Object#makes" {
			require.NotContains(t, got, "#<Class:Sealer>.before_save", "taken out")
			require.NotContains(t, got, "Order.set_up", "taken out")
			require.NotContains(t, got, "Order.stamp_time", "of an update")
		}
		if name == "Object#unchecked" {
			require.NotContains(t, got, "Order.fits", "not validated")
		}
		if name == "Object#loads" {
			require.NotContains(t, got, "Order.gone")
			require.NotContains(t, got, "Order.fits")
		}
	}
	for _, name := range []string{"Object#tracked", "Object#picture_saved", "Object#picture_ends", "Object#odd", "Object#computed", "Object#guessed_saved", "#<Class:ApplicationRecord>.any"} {
		_, l := reach(name)
		require.False(t, l.Complete, name)
		require.NotEmpty(t, l.Gaps, name)
	}
	calls := callsOf(t, h, "")
	require.Contains(t, calls["Tracked.load callbacks"], "Paper::Trail.callbacks", "a gem's module is named")
	require.Contains(t, calls["Odd.load callbacks"], "#<Class:ActiveRecord::Base>.keeps_history callbacks", "and its class method")
	require.Contains(t, calls["Guessed.save callbacks"], "#<Class:ActiveRecord::Base>.extend_by callbacks")
	require.NotContains(t, calls["Extended.save callbacks"], "#<Class:ActiveRecord::Base>.extend_by callbacks", "the module is found")
	require.Contains(t, calls["Extended.save callbacks"], "Extras::Extended.more")
	require.Contains(t, calls["Pictured.save callbacks"], "#<Class:ActiveRecord::Base>.mount_uploader callbacks")

	// what depends on a record that ends is changed with it
	var ends struct {
		Function struct {
			Function *struct {
				Changed struct{ Rows []struct{ Name string } }
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ function(name: "Object#ends") { function { changed: collections(mode: [Insert, Update, Delete]) { rows { name } } } } }`, &ends)
	var tables []string
	for _, r := range ends.Function.Function.Changed.Rows {
		tables = append(tables, r.Name)
	}
	require.ElementsMatch(t, []string{"orders", "lines", "notes", "marks"}, tables)
}
