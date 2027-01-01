package gql_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

const sisterSchema = `CREATE TABLE users (id bigint PRIMARY KEY, blocked boolean, created_at timestamp);
CREATE TABLE teams (id bigint PRIMARY KEY, root_id bigint, created_at timestamp);
CREATE TABLE projects (id bigint PRIMARY KEY, root_id bigint, created_at timestamp);
CREATE TABLE agents (id bigint PRIMARY KEY, project_id bigint REFERENCES projects(id), created_at timestamp);
CREATE TABLE notes (id bigint PRIMARY KEY, project_id bigint REFERENCES projects(id), body text, created_at timestamp);
CREATE TABLE job_grants (id bigint PRIMARY KEY, agent_id bigint REFERENCES agents(id), team_id bigint REFERENCES teams(id), config text, kind text, label text, reach text, scope text, created_at timestamp);
CREATE TABLE user_grants (id bigint PRIMARY KEY, agent_id bigint REFERENCES agents(id), team_id bigint REFERENCES teams(id), config text, kind text, label text, reach text, scope text, created_at timestamp);
CREATE TABLE org_grants (id bigint PRIMARY KEY, agent_id bigint REFERENCES agents(id), org_id bigint REFERENCES users(id), config text, kind text, label text, reach text, scope text, created_at timestamp);
CREATE TABLE idle_grants (id bigint PRIMARY KEY, agent_id bigint REFERENCES agents(id), team_id bigint REFERENCES teams(id), config text, kind text, label text, reach text, scope text, created_at timestamp);
`

// TestSisterTables: tables of nearly the same form, of which one is read with a condition on what the row belongs to and the others aren't. Which
// rows are read (a key, a reference) is no such condition, nor are tables sisters that share no more than a project; one that is read nowhere is
// named.
func TestSisterTables(t *testing.T) {
	t.Parallel()
	for lang, c := range map[string]struct {
		hold func() *heldfixture.Held
		want []string
	}{
		"ruby": {func() *heldfixture.Held {
			return heldfixture.HoldRuby(t, map[string]string{"db/structure.sql": sisterSchema, "m.rb": `class Project < ActiveRecord::Base
end
class Team < ActiveRecord::Base
end
class Agent < ActiveRecord::Base
  belongs_to :project
end
class JobGrant < ActiveRecord::Base
  belongs_to :agent
end
class UserGrant < ActiveRecord::Base
  belongs_to :agent
end
class OrgGrant < ActiveRecord::Base
end
class Note < ActiveRecord::Base
end
def jobs(team, root)
  query = JobGrant.where(team_id: team).joins(agent: :project)
  query.where(projects: { root_id: root }).to_a
end
def users(team, agent) = UserGrant.where(team_id: team, agent_id: agent).joins(agent: :project).to_a
def orgs(org) = OrgGrant.where(org_id: org).to_a
def notes(project) = Note.where(project_id: project).to_a
`})
		}, []string{"share [agent_id config kind label reach scope], never read [idle_grants]", "job_grants [team_id] 2 asks projects.root_id m.rb:20",
			"org_grants [org_id] 1 not [projects.root_id]", "user_grants [team_id] 1 not [projects.root_id]"}},
		"go": {func() *heldfixture.Held {
			return heldfixture.Hold(t, map[string]string{"schema.sql": sisterSchema, "go.mod": "module m\n\ngo 1.25\n", "m.go": `package m

import "database/sql"

func jobs(db *sql.DB, team, root int) (*sql.Rows, error) {
	return db.Query("SELECT g.id FROM job_grants g JOIN agents a ON a.id = g.agent_id JOIN projects p ON p.id = a.project_id WHERE g.team_id = $1 AND p.root_id = $2", team, root)
}

func users(db *sql.DB, team, agent int) (*sql.Rows, error) {
	return db.Query("SELECT g.id FROM user_grants g WHERE g.team_id = $1 AND g.agent_id = $2", team, agent)
}

func orgs(db *sql.DB, org int) (*sql.Rows, error) {
	return db.Query("SELECT id FROM org_grants WHERE org_id = $1", org)
}

func notes(db *sql.DB, project int) (*sql.Rows, error) {
	return db.Query("SELECT id FROM notes WHERE project_id = $1", project)
}
`})
		}, []string{"share [agent_id config kind label reach scope], never read [idle_grants]", "job_grants [team_id] 1 asks projects.root_id m.go:6",
			"org_grants [org_id] 1 not [projects.root_id]", "user_grants [team_id] 1 not [projects.root_id]"}},
	} {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			h := c.hold()
			require.Empty(t, h.Failed)
			var got struct {
				SisterTables struct {
					Total, Groups, NotCompared int
					Complete                   bool
					Gaps                       []struct{ Kind string }
					Rows                       []struct {
						Shared, NeverRead []string
						Tables            []struct {
							Name          string
							Only, AsksNot []string
							Reads         int
							Asks          []struct {
								Column string
								Ops    []struct{ Place string }
							}
						}
					}
				}
			}
			askGQL(t.Context(), t, h.Reader, newSession(t), `{ sisterTables { total groups notCompared complete gaps { kind } rows { shared neverRead tables { name only reads asks { column ops { place } } asksNot } } } }`, &got)
			var rows []string
			for _, r := range got.SisterTables.Rows {
				rows = append(rows, fmt.Sprintf("share %v, never read %v", r.Shared, r.NeverRead))
				for _, x := range r.Tables {
					line := fmt.Sprintf("%s %v %d", x.Name, x.Only, x.Reads)
					for _, a := range x.Asks {
						line += " asks " + a.Column
						for _, o := range a.Ops {
							line += " " + o.Place
						}
					}
					rows = append(rows, strings.TrimSuffix(fmt.Sprintf("%s not %v", line, x.AsksNot), " not []"))
				}
			}
			require.Equal(t, c.want, rows)
			require.Equal(t, 1, got.SisterTables.Groups)
			require.Equal(t, 0, got.SisterTables.NotCompared)
			require.False(t, got.SisterTables.Complete)
			require.Len(t, got.SisterTables.Gaps, 1)
		})
	}
}
