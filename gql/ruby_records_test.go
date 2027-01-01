package gql_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestActiveRecord: a call on a model, a relation or a record is the statement it sends, with the conditions of the
// associations it goes through.
func TestActiveRecord(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"db/structure.sql": "CREATE TABLE items (id bigint NOT NULL, name text, project_id bigint, state text);\nCREATE TABLE projects (id bigint NOT NULL, name text);\nCREATE TABLE ci_runs (id bigint NOT NULL, item_id bigint, status text);\n",
		"models.rb": `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
end
class OtherRecord < ActiveRecord::Base
  primary_abstract_class
end
class Project < OtherRecord
  has_many :items
end
class Item < ApplicationRecord
  belongs_to :project
  has_many :runs, class_name: "Ci::Run"
  scope :active, -> { where(state: "active") }
  def close! = update!(state: "closed")
end
module Ci
  def self.table_name_prefix = "ci_"
  class Run < ApplicationRecord
    belongs_to :item
  end
  class NewEmoji < ApplicationRecord
    def self.table_name_prefix = "own_"
  end
end
`,
		"config/initializers/inflections.rb": "ActiveSupport::Inflector.inflections do |inflect|\n  inflect.uncountable %w[new_emoji]\nend\n",
		"patch.rb":                           "class ActiveRecord::Base\n  def self.added = 1\nend\n", // opened again: no model of its own
		"use.rb": `def leak(id) = Item.find(id)
def show(pid, id)
  project = Project.find(pid)
  project.items.find(id)
end
def rename(id, name)
  item = Item.find_by!(id: id)
  item.update!(name: name)
end
def chain(p) = Item.where(project: p).where.not(state: nil).order(:id).pluck(:name)
def scoped(p) = Item.active.where(project_id: p).delete_all
def make(pid, name) = Project.find(pid).items.create!(name: name)
def run(id) = Ci::Run.where("status = ?", id).first
def saves(id)
  i = Item.find(id)
  i.name = "x"
  i.save!
end
def each_one = Item.where(state: "x").find_each { |i| leak(i) }
def without = Item.where.not(state: "x").order(:id)
def kept = Ci::NewEmoji.all
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place     string
			StoreOpen any
			Reads     []string
			Writes    []string
			StoreUses []struct {
				Role, Value string
				Field       struct{ QualifiedName string }
			}
			StoreTouches []struct {
				Mode       string
				Every      bool
				BuiltText  bool
				Collection struct{ Name string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows(first: 100) { place storeUses { role value field { qualifiedName } } storeTouches { mode every builtText collection { name } } } } }`, &got)
	sent := map[string][]string{}
	for _, o := range got.Ops.Rows {
		require.Len(t, o.StoreTouches, 1, o.Place)
		var u []string
		for _, s := range o.StoreUses {
			if s.Role == "Selected" {
				continue
			}
			u = append(u, strings.TrimSpace(s.Role+" "+s.Field.QualifiedName+" "+s.Value))
		}
		slices.Sort(u)
		more := ""
		if o.StoreTouches[0].BuiltText {
			more = " and more"
		}
		sent[o.Place] = append(sent[o.Place], o.StoreTouches[0].Mode+" "+o.StoreTouches[0].Collection.Name+":"+strings.TrimRight(" "+strings.Join(u, ", ")+more, " "))
	}
	require.Equal(t, map[string][]string{
		"models.rb:13": {"Read items: Key items.state Param"},
		"models.rb:14": {"Update items: Key items.id Param, Written items.state Param"},
		"use.rb:1":     {"Read items: Key items.id Param"}, // of any project
		"use.rb:3":     {"Read projects: Key projects.id Param"},
		"use.rb:4":     {"Read items: Key items.id Param, Key items.project_id Param"}, // of this one
		"use.rb:7":     {"Read items: Key items.id Param"},
		"use.rb:8":     {"Update items: Key items.id Param, Written items.name Param"},
		"use.rb:10":    {"Read items: Filter items.state, Key items.project_id Param"},
		"use.rb:11":    {"Delete items: Key items.project_id Param and more"}, // and what the program's scope asks
		"use.rb:12":    {"Read projects: Key projects.id Param", "Insert items: Written items.name Param, Written items.project_id Param"},
		"use.rb:13":    {"Read ci_runs: Key ci_runs.status Param"},
		"use.rb:15":    {"Read items: Key items.id Param"},
		"use.rb:19":    {"Read items: Key items.state Param"},
		// a save inserts a new record, or updates the one of its id
		"use.rb:17": {"Insert items: Key items.id Param, Upsert items.(columns not known) Spliced, Upsert items.name Param, Written items.(columns not known) Spliced, Written items.id Param, Written items.name Param and more"},
		"use.rb:20": {"Read items: Filter items.state"},
		"use.rb:21": {"Read ci_new_emoji:"}, // the module's prefix, and no plural of it
	}, sent)
	var each struct {
		Ops gqlRows[struct {
			Callbacks []struct {
				When     string
				Function struct{ Name string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(callee: ["Relation.find_each"]) { total rows { callbacks { when function { name } } } } }`, &each)
	require.Len(t, each.Ops.Rows, 1)
	require.Len(t, each.Ops.Rows[0].Callbacks, 1, "the block is run for each row")
	require.Equal(t, "Each", each.Ops.Rows[0].Callbacks[0].When)
	calls := callsOf(t, h, "use.rb")
	require.Contains(t, calls["Object#leak"], "#<Class:ActiveRecord::Base>.find", "the call itself stands")
}
