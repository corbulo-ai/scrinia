package gql_test

import (
	"fmt"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const pointerTables = "CREATE TABLE notes (id bigint NOT NULL PRIMARY KEY, project_id bigint REFERENCES projects(id));\nCREATE TABLE groups (id bigint NOT NULL PRIMARY KEY, name text);\nCREATE TABLE projects (id bigint NOT NULL PRIMARY KEY, name text, group_id bigint REFERENCES groups(id));\nCREATE TABLE domains (id bigint NOT NULL PRIMARY KEY, project_id bigint REFERENCES projects(id));\n"

// TestChangeablePointers: a domain's group is its project's, which another function changes without a look at the domain.
func TestChangeablePointers(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		hold func() *heldfixture.Held
		want []string
	}{
		"ruby": {func() *heldfixture.Held {
			return heldfixture.HoldRuby(t, map[string]string{"db/structure.sql": pointerTables, "models.rb": `class Group < ActiveRecord::Base
end
class Project < ActiveRecord::Base
  belongs_to :group
  def owner = group
end
class Domain < ActiveRecord::Base
  belongs_to :project
  def root = project.owner
end
class Claim
  include Sidekiq::Worker
  def perform(id)
    Domain.find(id).root
  end
end
class Note < ActiveRecord::Base
  belongs_to :project
  def group_name = project.owner.name
end
def verify(id) = Claim.perform_async(id)
def move(id, to) = Project.find(id).update!(group: to)
def maybe(project, to)
  project.group = to
end
class Transfer
  attr_reader :project
  def initialize(project)
    @project = project
  end
  def execute(to)
    project.group = to
    project.save!
  end
end
class Again
  def initialize(project)
    @project = project
  end
  def execute(to)
    @project.update!(name: "x", group: to)
  end
end
def again(id, to)
  Again.new(Project.find(id)).execute(to)
  Project.find(id).where(group: to)
end
def transfer(id, to)
  Transfer.new(Project.find(id)).execute(to)
end
`})
		}, []string{
			"projects.group_id movers [models.rb:22] setters [models.rb:32 models.rb:41] possible [models.rb:24] of 1 left out 0",
			"  domains.project_id from Job [models.rb:21] unseen by 1: models.rb:9 models.rb:5",
			"  notes.project_id from Unknown [] unseen by 1: models.rb:19 models.rb:5"}},
		"go": {func() *heldfixture.Held {
			return heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "schema.sql": pointerTables, "m.go": `package m

import (
	"context"
	"database/sql"
)

type Domain struct{ ID, ProjectID int64 }
type Project struct{ ID, GroupID int64 }
type Group struct{ ID int64 }

func domain(ctx context.Context, db *sql.DB, id int64) (d Domain, err error) {
	err = db.QueryRowContext(ctx, "SELECT id, project_id FROM domains WHERE id = $1", id).Scan(&d.ID, &d.ProjectID)
	return d, err
}

func project(ctx context.Context, db *sql.DB, id int64) (p Project, err error) {
	err = db.QueryRowContext(ctx, "SELECT id, group_id FROM projects WHERE id = $1", id).Scan(&p.ID, &p.GroupID)
	return p, err
}

func group(ctx context.Context, db *sql.DB, id int64) (g Group, err error) {
	err = db.QueryRowContext(ctx, "SELECT id FROM groups WHERE id = $1", id).Scan(&g.ID)
	return g, err
}

func Root(ctx context.Context, db *sql.DB, id int64) (Group, error) {
	d, err := domain(ctx, db, id)
	if err != nil {
		return Group{}, err
	}
	p, err := project(ctx, db, d.ProjectID)
	if err != nil {
		return Group{}, err
	}
	return group(ctx, db, p.GroupID)
}

func Joined(ctx context.Context, db *sql.DB, id int64) *sql.Row {
	return db.QueryRowContext(ctx, "SELECT groups.id FROM domains JOIN projects ON projects.id = domains.project_id JOIN groups ON groups.id = projects.group_id WHERE domains.id = $1", id)
}

func Move(ctx context.Context, db *sql.DB, id, to int64) error {
	_, err := db.ExecContext(ctx, "UPDATE projects SET group_id = $1 WHERE id = $2", to, id)
	return err
}
`})
		}, []string{
			"projects.group_id movers [m.go:44] setters [] possible [] of 1 left out 0",
			"  domains.project_id from Unknown [] unseen by 1: m.go:40 m.go:40 m.go:18 m.go:23"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h := tt.hold()
			require.Empty(t, h.Failed)
			type op struct{ Place string }
			var got struct {
				ChangeablePointers struct {
					Complete bool
					Rows     []struct {
						Column                 string
						Movers, PossibleMovers []op
						Setters                []op
						PossibleLeftOut        int
						Namesakes              int
						Hanging                []struct {
							Column, From   string
							EnqueuedBy     []op
							Reads          []struct{ First, Second op }
							UnseenByMovers int
						}
					}
				}
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ changeablePointers { complete rows { column movers { place } setters { place } possibleMovers { place } possibleLeftOut namesakes
				hanging { column from enqueuedBy { place } reads { first { place } second { place } } unseenByMovers } } } }`, &got)
			require.False(t, got.ChangeablePointers.Complete)
			var rows []string
			places := func(ops []op) (out []string) {
				for _, o := range ops {
					out = append(out, o.Place)
				}
				return out
			}
			for _, r := range got.ChangeablePointers.Rows {
				rows = append(rows, fmt.Sprintf("%s movers %v setters %v possible %v of %d left out %d", r.Column, places(r.Movers), places(r.Setters), places(r.PossibleMovers), r.Namesakes, r.PossibleLeftOut))
				for _, h := range r.Hanging {
					s := fmt.Sprintf("  %s from %s %v unseen by %d:", h.Column, h.From, places(h.EnqueuedBy), h.UnseenByMovers)
					for _, x := range h.Reads {
						s += " " + x.First.Place + " " + x.Second.Place
					}
					rows = append(rows, s)
				}
			}
			require.Equal(t, tt.want, rows)
		})
	}
}

// TestChangeablePointers_manyColumnsOfTheName: where many tables have a column of the name, a few writes on an object that is not known to be a row are
// told all the same, and many are counted; "No" is only said where there is none.
func TestChangeablePointers_manyColumnsOfTheName(t *testing.T) {
	t.Parallel()
	for writes, want := range map[int]string{0: "No 0 0", 2: "Perhaps 2 0", 7: "Perhaps 0 7"} {
		t.Run(strconv.Itoa(writes), func(t *testing.T) {
			t.Parallel()
			schema, src := pointerTables, `class Project < ActiveRecord::Base
  belongs_to :group
end
class Group < ActiveRecord::Base
end
class Domain < ActiveRecord::Base
  belongs_to :project
  def root = project.group
end
def root(id) = Domain.find(id).root
`
			for i := range 6 {
				schema += fmt.Sprintf("CREATE TABLE other%d (id bigint PRIMARY KEY, group_id bigint REFERENCES groups(id));\n", i)
			}
			for i := range writes {
				src += fmt.Sprintf("def set%d(thing, to)\n  thing.group = to\nend\n", i)
			}
			h := heldfixture.HoldRuby(t, map[string]string{"db/structure.sql": schema, "models.rb": src})
			require.Empty(t, h.Failed)
			var got struct {
				ChangeablePointers struct {
					Rows []struct {
						Column, Changed                string
						PossibleCount, PossibleLeftOut int
					}
				}
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ changeablePointers { rows { column changed possibleCount possibleLeftOut } } }`, &got)
			require.Len(t, got.ChangeablePointers.Rows, 1)
			r := got.ChangeablePointers.Rows[0]
			require.Equal(t, "projects.group_id "+want, fmt.Sprintf("%s %s %d %d", r.Column, r.Changed, r.PossibleCount, r.PossibleLeftOut))
		})
	}
}
