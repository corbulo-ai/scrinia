package gql_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestStoreChecks: what a table's rows must meet, over its migrations: a constraint dropped is gone, all parts of it, a field renamed is told by its
// new name, and a condition that isn't read is told with its text.
func TestStoreChecks(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": "package m\n",
		"migrations/001_init.up.sql": `CREATE TABLE milestones (
  id bigint NOT NULL PRIMARY KEY,
  project_id bigint,
  team_id bigint,
  title text,
  state text CHECK (state IN ('open', 'closed')),
  CONSTRAINT one_owner CHECK (num_nonnulls(team_id, project_id) = 1),
  CONSTRAINT short CHECK (char_length(title) <= 255)
);
CREATE TABLE issues (
  id bigint,
  namespace_id bigint,
  from_id bigint,
  to_id bigint,
  CONSTRAINT always CHECK (namespace_id IS NOT NULL AND (from_id IS NULL) = (to_id IS NULL))
);
CREATE UNIQUE INDEX one_open ON milestones (project_id) WHERE state = 'open';
`,
		"migrations/002_more.up.sql": `ALTER TABLE milestones RENAME COLUMN team_id TO group_id;
ALTER TABLE issues DROP CONSTRAINT always;
ALTER TABLE issues
  ADD CONSTRAINT filled CHECK (namespace_id IS NOT NULL) NOT VALID;
`})
	require.Empty(t, h.Failed)
	var got struct {
		Collections struct {
			Rows []struct {
				Name   string
				Checks []struct {
					Kind                   string
					Fields, Values         []string
					Condition, Name, Place string
					NotValid, MoreFields   bool
				}
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ collections { rows { name checks { kind fields values condition name place notValid moreFields } } } }`, &got)
	said := map[string][]string{}
	for _, c := range got.Collections.Rows {
		for _, k := range c.Checks {
			require.False(t, k.MoreFields)
			s := fmt.Sprintf("%s %s %v at %s", k.Kind, k.Name, k.Fields, k.Place)
			if len(k.Values) > 0 {
				s += " = " + strings.Join(k.Values, " ")
			}
			if k.Kind == "Check" || k.Kind == "Unique" || k.Kind == "Index" {
				s += " where " + k.Condition
			}
			if k.NotValid {
				s += " not valid"
			}
			said[c.Name] = append(said[c.Name], s)
		}
		slices.Sort(said[c.Name])
	}
	require.Equal(t, map[string][]string{
		"milestones": {
			"Allowed  [state] at migrations/001_init.up.sql:6 = open closed",
			"Check short [title] at migrations/001_init.up.sql:8 where char_length(title) <= 255",
			"ExactlyOne one_owner [group_id project_id] at migrations/001_init.up.sql:7",
			"Index one_open [project_id] at migrations/001_init.up.sql:17 where state = 'open'",
			"Unique one_open [project_id] at migrations/001_init.up.sql:17 where state = 'open'",
		},
		"issues": {"Filled filled [namespace_id] at migrations/002_more.up.sql:4 not valid"},
	}, said)
}

// TestSchemaNotRead: a statement of the schema that isn't read makes the list of tables incomplete, with its line; a column with the name of a word of
// the language, and tables joined in brackets, are read.
func TestSchemaNotRead(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "m.go": "package m\n",
		"schema.sql": `CREATE TABLE hooks (id bigint, filter jsonb DEFAULT '{}' NOT NULL, CONSTRAINT k CHECK (jsonb_typeof(filter) = 'object'));
CREATE TABLE teams (id bigint, locked boolean);
CREATE INDEX free ON teams (id) WHERE (locked IS NULL OR NOT locked);
CREATE VIEW both AS SELECT h.id FROM ((hooks h JOIN teams t ON ((t.id = h.id))) LEFT JOIN teams u ON ((u.id = h.id)));
`, "more.sql": "CREATE TABLE lost (id bigint, CONSTRAINT k CHECK (id ===> 1));\n"})
	require.Empty(t, h.Failed)
	var got struct {
		Collections struct {
			Complete bool
			Gaps     []struct{ Kind, Place, Read string }
			Rows     []struct{ Name string }
		}
		StoreFields struct{ Complete bool }
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ collections { complete gaps { kind place read } rows { name } } storeFields { complete } }`, &got)
	var names []string
	for _, r := range got.Collections.Rows {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	require.Equal(t, []string{"both", "hooks", "teams"}, names)
	require.False(t, got.Collections.Complete)
	require.False(t, got.StoreFields.Complete)
	require.Len(t, got.Collections.Gaps, 1)
	require.Equal(t, "schema_not_read more.sql:1", got.Collections.Gaps[0].Kind+" "+got.Collections.Gaps[0].Place)
}
