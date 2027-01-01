package gql_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestActiveRecord_otherTables: what a query asks of other tables than its own: those that it joins by an association, by a hash of associations or
// by text, the conditions on their columns, the condition of an association itself, those it goes through, and a query that is kept in a local and
// built on in the lines below.
func TestActiveRecord_otherTables(t *testing.T) {
	t.Parallel()
	lines := []string{
		"", // one for each line of use.rb, from 1
		`def by_name(n) = Grant.joins(:agent).where(agents: { project_id: n }).to_a`, "agents.id agents.project_id grants.agent_id",
		`def deep(n) = Grant.joins(agent: :project).where(agents: { projects: { root_id: n } }).to_a`, "agents.id agents.project_id grants.agent_id projects.id projects.root_id",
		`def listed(n) = Grant.joins(:group, agent: [:project]).where(group: { name: n }, level: 30..).to_a`, "agents.id agents.project_id grants.agent_id grants.group_id grants.level groups.id groups.name projects.id",
		`def text(n) = Grant.joins("INNER JOIN groups ON groups.id = " "grants.group_id").where("groups.name" => n).count`, "grants.group_id groups.id groups.name",
		`def through(user) = User.find(user).active_groups.to_a`, "groups.id members.group_id members.state members.user_id",
		`def own(id) = Group.find(id).live_grants.first`, "grants.group_id grants.state",
		`def removed(n) = Grant.joins(:group).where(groups: { name: n }).delete_all`, "grants.group_id grants.id groups.id groups.name",
		`def unjoined(n) = Grant.where(groups: { name: n }).to_a`, "groups.name ?",
		`def named(n) = Grant.with(few: Group.all).joins("JOIN few ON few.id = grants.group_id").where(level: n).to_a`, "grants.level ?",
		`def alias(n) = Grant.joins("JOIN groups g ON g.id = grants.group_id").where(g: { name: n }, level: 1).to_a`, "grants.group_id grants.level groups.id ?",
		`def expression(n) = Grant.joins("JOIN few ON few.id = grants.group_id").where("few.x" => n, level: 1).to_a`, "grants.level ?",
		`def twice(n) = Group.joins(:parent).where(name: n).to_a`, "groups.name ?",
	}
	var use, want []string
	for i := 1; i < len(lines); i += 2 {
		use, want = append(use, lines[i]), append(want, lines[i+1])
	}
	use = append(use, strings.Split(`def built(agent, root, one)
  query = Grant.where(agent_id: agent).joins(agent: :project)
  query = if one
      query.where(agents: { projects: { root_id: root } })
    else
      query.where(level: 1)
    end
  query = query.where(state: 2) if agent
  query.to_a
end
def changed(a, b)
  q = Grant.where(level: a)
  a = b
  [1, 2].each { |x| q = q.where(state: x) }
  q.to_a
end
def other(a)
  q = Grant.where(level: 1)
  q = Group.where(name: a) if a
  q.to_a
end`, "\n")...)
	h := heldfixture.HoldRuby(t, map[string]string{
		"db/structure.sql": `CREATE TABLE users (id bigint PRIMARY KEY);
CREATE TABLE groups (id bigint PRIMARY KEY, name text, parent_id bigint);
CREATE TABLE members (id bigint PRIMARY KEY, user_id bigint, group_id bigint, state int);
CREATE TABLE projects (id bigint PRIMARY KEY, root_id bigint);
CREATE TABLE agents (id bigint PRIMARY KEY, project_id bigint);
CREATE TABLE grants (id bigint PRIMARY KEY, agent_id bigint, group_id bigint, level int, state int);
`,
		"models.rb": `class User < ActiveRecord::Base
  has_many :members
  has_many :active_groups, -> { where(members: { state: 1 }) }, through: :members, source: :group
end
class Group < ActiveRecord::Base
  belongs_to :parent, class_name: "Group"
  has_many :live_grants, -> { where(state: 1) }, class_name: "Grant"
end
class Member < ActiveRecord::Base
  belongs_to :user
  belongs_to :group
end
class Project < ActiveRecord::Base
end
class Agent < ActiveRecord::Base
  belongs_to :project, class_name: "::Project"
  class Project < ActiveRecord::Base
  end
end
class Grant < ActiveRecord::Base
  belongs_to :agent
  belongs_to :group
end
`, "use.rb": strings.Join(use, "\n") + "\n"})
	require.Empty(t, h.Failed)
	var got struct {
		Ops gqlRows[struct {
			Place, Source string
			StoreTouches  []struct{ BuiltText bool }
			StoreUses     []struct {
				Role  string
				Field struct{ QualifiedName string }
			}
		}]
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ ops(effect: [Store], op: [Call]) { total rows(first: 200) { place source storeTouches { builtText } storeUses { role field { qualifiedName } } } } }`, &got)
	at := map[string]string{}
	for _, o := range got.Ops.Rows {
		require.True(t, strings.HasPrefix(o.Place, "use.rb:"), "the condition of an association sends nothing where it is stated: %s", o.Place)
		var fs []string
		for _, u := range o.StoreUses {
			if (u.Role == "Key" || u.Role == "Filter") && !slices.Contains(fs, u.Field.QualifiedName) {
				fs = append(fs, u.Field.QualifiedName)
			}
		}
		slices.Sort(fs)
		if slices.ContainsFunc(o.StoreTouches, func(t struct{ BuiltText bool }) bool { return t.BuiltText }) {
			fs = append(fs, "?")
		}
		if !slices.Equal(fs, []string{"groups.id"}) && !slices.Equal(fs, []string{"users.id"}) && len(fs) > 0 { // (the record that it starts at)
			at[o.Place] += strings.Join(fs, " ")
		}
	}
	for i, w := range want {
		require.Equal(t, w, at[fmt.Sprintf("use.rb:%d", i+1)], use[i])
	}
	for of, w := range map[string]string{
		"query = Grant":             "agents.id agents.project_id grants.agent_id projects.id",
		"root_id: root":             "agents.id agents.project_id grants.agent_id projects.id projects.root_id",
		"query.where(level":         "agents.id agents.project_id grants.agent_id grants.level projects.id",
		"state: 2":                  "agents.id agents.project_id grants.agent_id grants.state projects.id ?", // one of two conditions came before
		"query.to_a":                "agents.id agents.project_id grants.agent_id projects.id ?",
		"q = q.where(state":         "grants.level grants.state ?", // and that of the round before
		"q.to_a\nend\ndef o":        "grants.level ?",
		"q = Grant.where(level: 1)": "grants.level",
		"q.to_a\nend\n$":            "", // of one table or of another
	} {
		text := strings.Join(use, "\n") + "\n$"
		k := strings.Index(text, of)
		require.Positive(t, k, of)
		require.Equal(t, w, at[fmt.Sprintf("use.rb:%d", 1+strings.Count(text[:k], "\n"))], of)
	}
}
