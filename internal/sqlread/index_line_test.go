package sqlread

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// schemaLines are the columns (name type, then its facts) and the key and unique constraints as read.
func schemaLines(cols []ColumnDef, cons []Constraint) []string {
	var out []string
	for _, c := range cols {
		l := c.Name + " " + c.Type
		if c.NotNull {
			l += " not-null"
		}
		if c.Default != nil {
			l += " default " + exprText(*c.Default)
		}
		out = append(out, l)
	}
	for _, c := range cons {
		switch c.Kind {
		case ConstraintUnique:
			out = append(out, "unique("+strings.Join(c.Columns, ",")+")")
		case ConstraintPrimaryKey:
			out = append(out, "primary("+strings.Join(c.Columns, ",")+")")
		}
	}
	return out
}

// TestIndexLineOrColumn: a line of CREATE TABLE starting with a word that is MySQL's for an index and a plain name in
// PostgreSQL and SQLite. want is what the line states beside the table's columns a and b: nothing for an index.
func TestIndexLineOrColumn(t *testing.T) {
	for _, tt := range []struct {
		line string
		want []string
		gap  bool
	}{
		// columns (PostgreSQL, SQLite)
		{"key VARCHAR(20) NOT NULL UNIQUE", []string{"key varchar(20) not-null", "unique(key)"}, false},
		{"key TEXT PRIMARY KEY", []string{"key text not-null", "primary(key)"}, false},
		{"KEY TEXT", []string{"key text"}, false},
		{"key", []string{"key "}, false},
		{"key NUMERIC(10, 2) DEFAULT 0", []string{"key numeric(10,2) default '0'"}, false},
		{"key TIMESTAMP(3) WITH TIME ZONE", []string{"key timestamp(3) with time zone"}, false},
		{"key CHARACTER VARYING(20)", []string{"key character varying(20)"}, false},
		{"key ENUM('a','b') NOT NULL", []string{"key enum(a,b) not-null"}, false},
		{"key shop.code(8)", []string{"key shop.code(8)"}, false},
		{"key code(8) NOT NULL", []string{"key code(8) not-null"}, false},
		{"key geometry(Point, 4326)", []string{"key geometry(Point,4326)"}, false},
		{"key geometry(Point) NOT NULL", []string{"key geometry(Point) not-null"}, false},
		{"key TEXT CHECK (length(key) > 1)", []string{"key text"}, false},
		{"index INTEGER NOT NULL", []string{"index integer not-null"}, false},
		{"fulltext TSVECTOR", []string{"fulltext tsvector"}, false},
		{"spatial VARCHAR(9)", []string{"spatial varchar(9)"}, false},
		{"exclude BOOLEAN NOT NULL", []string{"exclude boolean not-null"}, false},
		{"`key` VARCHAR(20)", []string{"key varchar(20)"}, false},
		// indexes (MySQL, MariaDB) and an exclusion constraint (PostgreSQL)
		{"KEY (a)", nil, false},
		{"KEY idx (a, b)", nil, false},
		{"KEY key (A)", nil, false},
		{"KEY `idx` (`a`)", nil, false},
		{"INDEX idx (a DESC, lower(b))", nil, false},
		{"KEY k (a(10))", nil, false},
		{"KEY k ((lower(a)), b)", nil, false},
		{"KEY USING BTREE (a)", nil, false},
		{"INDEX idx USING HASH (a)", nil, false},
		{"KEY idx (a) USING BTREE COMMENT 'x'", nil, false},
		{"INDEX IF NOT EXISTS idx (a)", nil, false},
		{"FULLTEXT KEY ft (a) WITH PARSER ngram", nil, false},
		{"FULLTEXT INDEX ft (a)", nil, false},
		{"FULLTEXT (a)", nil, false},
		{"SPATIAL INDEX (a)", nil, false},
		{"UNIQUE KEY u (a)", []string{"unique(a)"}, false},
		{"UNIQUE INDEX (a)", []string{"unique(a)"}, false},
		{"EXCLUDE USING gist (a WITH =)", nil, false},
		// an index of what is no column of the table, or a column of a type with a word in its bracket
		{"key geometry(Point)", nil, true},
	} {
		for _, at := range []string{"first", "last"} {
			t.Run(tt.line+" "+at, func(t *testing.T) {
				sql := "CREATE TABLE t (a TEXT, b TEXT, " + tt.line + ")"
				if at == "first" {
					sql = "CREATE TABLE t (" + tt.line + ", a TEXT, b TEXT)"
				}
				st := ReadOne(sql)
				require.Equal(t, KindCreateTable, st.Kind, st.Gap)
				assert.Equal(t, tt.gap, st.Gap != "", st.Gap)
				var got []string
				for _, l := range schemaLines(st.Table.Columns, st.Table.Constraints) {
					if l != "a text" && l != "b text" {
						got = append(got, l)
					}
				}
				assert.Equal(t, tt.want, got)
			})
		}
	}
}

// TestAlterKeyColumn: ALTER TABLE adding and dropping a column of such a name, and an index.
func TestAlterKeyColumn(t *testing.T) {
	for _, tt := range []struct {
		action string
		kind   AlterKind
		want   []string // an added column's lines, or the name dropped
	}{
		{"ADD key TEXT UNIQUE", AlterAddColumn, []string{"key text", "unique(key)"}},
		{"ADD code TEXT UNIQUE", AlterAddColumn, []string{"code text", "unique(code)"}},
		{"ADD COLUMN key TEXT UNIQUE", AlterAddColumn, []string{"key text", "unique(key)"}},
		{"ADD index VARCHAR(20) NOT NULL", AlterAddColumn, []string{"index varchar(20) not-null"}},
		{"ADD KEY idx (b)", AlterAddConstraint, nil},
		{"ADD INDEX (b DESC)", AlterAddConstraint, nil},
		{"ADD UNIQUE KEY u (b)", AlterAddConstraint, []string{"unique(b)"}},
		{"DROP key", AlterDropColumn, []string{"key"}},
		{"DROP key CASCADE", AlterDropColumn, []string{"key"}},
		{"DROP KEY idx", AlterDropConstraint, []string{"idx"}},
		{"DROP INDEX idx", AlterDropConstraint, []string{"idx"}},
	} {
		t.Run(tt.action, func(t *testing.T) {
			st := ReadOne("ALTER TABLE a " + tt.action)
			require.Equal(t, KindAlterTable, st.Kind, st.Gap)
			require.Len(t, st.Alter, 1)
			a := st.Alter[0]
			require.Equal(t, tt.kind, a.Kind)
			var got []string
			switch a.Kind {
			case AlterAddColumn:
				got = schemaLines([]ColumnDef{a.Column}, a.Extra)
			case AlterDropColumn:
				got = []string{a.Column.Name}
			case AlterDropConstraint:
				got = []string{a.Name}
			default:
				got = schemaLines(nil, []Constraint{a.Constraint})
			}
			assert.Equal(t, tt.want, got)
		})
	}
}
