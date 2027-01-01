package gql_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestActiveRecordColumns: a column has the lines that set it before a save, and those that go through it to the record it names.
func TestActiveRecordColumns(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRuby(t, map[string]string{
		"db/structure.sql": "CREATE TABLE groups (id bigint NOT NULL PRIMARY KEY);\nCREATE TABLE projects (id bigint NOT NULL PRIMARY KEY, name text, group_id bigint REFERENCES groups(id));\nCREATE TABLE domains (id bigint NOT NULL PRIMARY KEY, project_id bigint REFERENCES projects(id));\n",
		"models.rb": `class Group < ActiveRecord::Base
  has_one :project
  include Named
end
class Site < Project
end
class Project < ActiveRecord::Base
  belongs_to :group
  attr_accessor :note
  include Movable
  include Named
  def title=(t)
    self.name = t
  end
end
module Movable
  def move_to(g)
    self.group = g
    save!
  end
end
module Named
  def call_it(n)
    self.name = n
    save!
  end
end
class Domain < ActiveRecord::Base
  belongs_to :project
  def home = project.group
  def safe = project&.group
end
`,
		"use.rb": `def move(id, to)
  project = Project.find(id)
  project.group = to
  project.note = "x"
  project.save!
end
def assign(id, to) = Project.find(id).update!(group: to)
def two(id, other)
  project = Project.find(id)
  project.group = other
  project = Project.find(other)
  project.name = "x"
  project.save
end
def main(id) = Group.find(id).project
`,
	})
	require.Empty(t, h.Failed)
	var got struct {
		StoreFields struct {
			Rows []struct {
				QualifiedName string
				Writers, Uses gqlRows[struct{ Place string }]
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ storeFields(named: ["projects.group_id", "domains.project_id", "projects.name", "projects.note", "projects.group"]) { rows { qualifiedName
		writers { total rows { place } } uses(role: [Key, Filter]) { total rows { place } } } } }`, &got)
	writers, through := map[string][]string{}, map[string][]string{}
	for _, f := range got.StoreFields.Rows {
		for _, w := range f.Writers.Rows {
			writers[f.QualifiedName] = append(writers[f.QualifiedName], w.Place)
		}
		for _, w := range f.Uses.Rows {
			through[f.QualifiedName] = append(through[f.QualifiedName], w.Place)
		}
		slices.Sort(writers[f.QualifiedName])
		slices.Sort(through[f.QualifiedName])
		writers[f.QualifiedName], through[f.QualifiedName] = slices.Compact(writers[f.QualifiedName]), slices.Compact(through[f.QualifiedName])
	}
	require.Equal(t, []string{"models.rb:19", "use.rb:5", "use.rb:7"}, writers["projects.group_id"])
	require.Equal(t, []string{"use.rb:13"}, writers["projects.name"])
	require.Empty(t, writers["projects.note"])
	require.Empty(t, writers["projects.group"])
	require.Equal(t, []string{"models.rb:30", "models.rb:31"}, through["domains.project_id"])
	require.Subset(t, through["projects.group_id"], []string{"models.rb:30", "models.rb:31", "use.rb:15"})
}

// TestActiveRecord_newThenSave: what a new record is made with is written by the save that follows: of a local, of an instance variable, of the
// record itself, in a block around it (a transaction), with an association's own build, and by assign_attributes. A record of which another
// assignment makes something else is not known.
func TestActiveRecord_newThenSave(t *testing.T) {
	t.Parallel()
	lines := `def local(a, p)
  x = Note.new(body: a, project: p)
  x.state = 1
  x.save!
end
class Memo
  def call(a)
    @x ||= Note.new(body: a)
    @x.save
  end
end
def direct(a) = Note.new(body: a).save!
def inside(a)
  x = Note.new(body: a)
  Note.transaction do
    x.state = 2
    x.save!
  end
end
def built(id, a)
  x = Project.find(id).notes.build(body: a)
  x.save!
end
def given(a)
  x = Note.new
  x.assign_attributes(body: a)
  x.save!
end
def found(id, a)
  x = Project.find(id).notes.find_by(state: 1)
  x.update!(body: a)
end
def either(id, a)
  x = Project.find(id).notes.build(body: a)
  x = Project.find(id) if a
  x.save!
end
def param(x, a)
  x = Project.find(1).notes.build(body: a) if a
  x.save!
end`
	h := heldfixture.HoldRuby(t, map[string]string{
		"db/structure.sql": "CREATE TABLE projects (id bigint PRIMARY KEY);\nCREATE TABLE notes (id bigint PRIMARY KEY, body text, state int, project_id bigint REFERENCES projects(id));\n",
		"models.rb":        "class Project < ActiveRecord::Base\n  has_many :notes\nend\nclass Note < ActiveRecord::Base\n  belongs_to :project\nend\n",
		"use.rb":           lines + "\n"})
	require.Empty(t, h.Failed)
	var got struct {
		StoreFields struct {
			Rows []struct {
				QualifiedName string
				Writers       gqlRows[struct{ Place string }]
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ storeFields(named: ["notes.body", "notes.state", "notes.project_id"]) { rows { qualifiedName writers { total rows { place } } } } }`, &got)
	writers := map[string][]string{}
	for _, f := range got.StoreFields.Rows {
		for _, w := range f.Writers.Rows {
			writers[f.QualifiedName] = append(writers[f.QualifiedName], w.Place)
		}
		slices.Sort(writers[f.QualifiedName])
		writers[f.QualifiedName] = slices.Compact(writers[f.QualifiedName])
	}
	require.Equal(t, map[string][]string{
		"notes.body":       {"use.rb:12", "use.rb:17", "use.rb:22", "use.rb:27", "use.rb:31", "use.rb:4", "use.rb:9"},
		"notes.state":      {"use.rb:17", "use.rb:4"},
		"notes.project_id": {"use.rb:4"},
	}, writers)
}
