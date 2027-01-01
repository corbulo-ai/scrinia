package sqlread

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// show prints a statement's facts, one per line, in the notation the tests write their answers in.
func show(st Statement) string {
	var b strings.Builder
	line := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	line("kind %s", kindName(st.Kind))
	if st.Gap != "" {
		line("gap %s", st.Gap)
	}
	for i, a := range st.Accesses {
		s := fmt.Sprintf("access %d %s %s", i, a.Table, modeName(a.Mode))
		if a.Alias != "" {
			s += " as " + a.Alias
		}
		if a.Lock != LockNone {
			s += fmt.Sprintf(" lock%d", a.Lock)
		}
		if a.Every {
			s += " every"
		}
		if a.DoNothing {
			s += " do-nothing"
		}
		line("%s", s)
		for _, c := range a.Columns {
			line("  %s", useText(c.Role, c.Column, c.Pos, c.Value, c.Op))
		}
		for _, c := range a.Upsert {
			line("  upsert %s = %s", c.Column, exprText(c.Value))
		}
	}
	for _, u := range st.Unattributed {
		line("unattributed %s of %v", useText(u.Role, u.Column, u.Pos, u.Value, u.Op), u.Candidates)
	}
	for _, o := range st.Outputs {
		line("output %d %s %s", o.Pos, o.Name, exprText(o.Expr))
	}
	if st.Params > 0 {
		line("params %d %v", st.Params, st.ParamNames)
	}
	return b.String()
}

func useText(role Role, col string, pos int, v Expr, op string) string {
	switch role {
	case RoleSelected:
		return fmt.Sprintf("selected %s at %d", col, pos)
	case RoleKey:
		return fmt.Sprintf("key %s %s %s", col, op, exprText(v))
	case RoleWritten:
		if col == "" {
			return fmt.Sprintf("written #%d = %s", pos, exprText(v))
		}
		return fmt.Sprintf("written %s = %s", col, exprText(v))
	case RoleFilter:
		return "filter " + col
	case RoleOrder:
		return "order " + col
	case RoleRead:
		return "read " + col
	}
	return "?"
}

func exprText(e Expr) string {
	switch e.Kind {
	case ExprParam:
		if e.Name != "" {
			return fmt.Sprintf("@%s", e.Name)
		}
		return fmt.Sprintf("$%d", e.Param)
	case ExprLiteral:
		return "'" + e.Text + "'"
	case ExprNull:
		return "null"
	case ExprDefault:
		return "default"
	case ExprColumn:
		return fmt.Sprintf("col(%d %s)", e.Table, e.Name)
	case ExprFunc:
		var args []string
		for _, a := range e.Args {
			args = append(args, exprText(a))
		}
		return e.Text + "(" + strings.Join(args, ",") + ")"
	case ExprComputed:
		var args []string
		for _, a := range e.Args {
			args = append(args, exprText(a))
		}
		for _, a := range e.Values {
			args = append(args, exprText(a))
		}
		return "computed(" + strings.Join(args, ",") + ")"
	}
	return "-"
}

var kindNames = map[Kind]string{KindSelect: "select", KindInsert: "insert", KindUpdate: "update", KindDelete: "delete",
	KindCreateTable: "create-table", KindCreateView: "create-view", KindAlterTable: "alter-table",
	KindDropTable: "drop-table", KindCreateIndex: "create-index", KindCreateType: "create-type",
	KindCreateTrigger: "create-trigger", KindCreateFunction: "create-function", KindTruncate: "truncate",
	KindBegin: "begin", KindCommit: "commit", KindRollback: "rollback", KindNoData: "no-data", KindGap: "gap",
	KindSet: "set", KindDropIndex: "drop-index", KindDropView: "drop-view", KindSavepoint: "savepoint",
	KindLock: "lock", KindDropFunction: "drop-function", KindDropTrigger: "drop-trigger", KindDropType: "drop-type"}

func kindName(k Kind) string { return kindNames[k] }

func modeName(m Mode) string {
	return map[Mode]string{ModeRead: "read", ModeInsert: "insert", ModeUpdate: "update", ModeDelete: "delete"}[m]
}

func trim(s string) string {
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(s), "\n") {
		out = append(out, strings.TrimRight(strings.TrimPrefix(strings.TrimLeft(l, "\t"), ""), " "))
	}
	return strings.Join(out, "\n") + "\n"
}

// TestReadData reads data statements; each answer is written from the statement's meaning.
func TestReadData(t *testing.T) {
	tests := []struct {
		name, sql, want string
	}{
		{"update with keys and values", `UPDATE analysis_runs
SET status = $1, error_message = $2, updated_at = NOW()
WHERE id = $3 AND project_id = $4`, `
kind update
access 0 analysis_runs update
  written status = $1
  written error_message = $2
  written updated_at = now()
  key id = $3
  key project_id = $4
params 4 []`},
		{"select join with aliases, keys and order", `SELECT r.id, r.status, p.name FROM analysis_runs r
JOIN projects p ON p.id = r.project_id WHERE r.project_id = $1 AND r.status IN ('pending', 'running') ORDER BY r.created_at DESC LIMIT 1`, `
kind select
access 0 analysis_runs read as r
  filter project_id
  selected id at 0
  selected status at 1
  key project_id = $1
  key status IN computed('pending','running')
  order created_at
access 1 projects read as p
  filter id
  selected name at 2
output 0 id col(0 id)
output 1 status col(0 status)
output 2 name col(1 name)
params 1 []`},
		{"insert with returning and upsert", `INSERT INTO health_current (project_id, assessment_id, score) VALUES ($1, $2, $3)
ON CONFLICT (project_id) DO UPDATE SET assessment_id = EXCLUDED.assessment_id, score = EXCLUDED.score
RETURNING project_id`, `
kind insert
access 0 health_current insert
  written project_id = $1
  written assessment_id = $2
  written score = $3
  key project_id conflict $1
  selected project_id at 0
  upsert assessment_id = $2
  upsert score = $3
output 0 project_id col(0 project_id)
params 3 []`},
		{"select for update of one table", `SELECT a.id FROM jobs a JOIN workers w ON w.id = a.worker_id WHERE a.state = 'queued' FOR UPDATE OF a SKIP LOCKED`, `
kind select
access 0 jobs read as a lock1
  filter worker_id
  selected id at 0
  key state = 'queued'
access 1 workers read as w
  filter id
output 0 id col(0 id)`},
		{"delete with a sub-query", `DELETE FROM findings WHERE run_id IN (SELECT id FROM analysis_runs WHERE completed_at < $1)`, `
kind delete
access 0 findings delete
  key run_id IN computed()
access 1 analysis_runs read
  selected id at 0
  filter completed_at
params 1 []`},
		{"update every row", `UPDATE settings SET version = version + 1`, `
kind update
access 0 settings update every
  read version
  written version = computed(col(0 version),'1')`},
		{"with clause feeding an update", `WITH stale AS (SELECT id FROM pr_runs WHERE status = 'pending' AND created_at < now() - interval '1 hour')
UPDATE pr_runs SET status = 'failed' WHERE id IN (SELECT id FROM stale)`, `
kind update
access 0 pr_runs read
  selected id at 0
  key status = 'pending'
  filter created_at
access 1 pr_runs update
  written status = 'failed'
  key id IN computed()`},
		{"named parameters and casts", `UPDATE analysis_runs SET status = @status::varchar(20), completed_at = CASE WHEN @status::varchar(20) IN ('completed', 'failed') THEN NOW() ELSE NULL END WHERE id = sqlc.arg(id)`, `
kind update
access 0 analysis_runs update
  written status = @status
  written completed_at = computed(computed(@status,'completed','failed'),now(),null)
  key id = @id
params 2 [status id]`},
		{"unqualified columns over two tables", `SELECT name, total FROM users, orders WHERE users.id = orders.user_id AND total > ?`, `
kind select
access 0 users read
  filter id
access 1 orders read
  filter user_id
unattributed selected name at 0 of [0 1]
unattributed selected total at 1 of [0 1]
unattributed filter total of [0 1]
output 0 name col(-1 name)
output 1 total col(-1 total)
params 1 []`},
		{"insert from select, by position", `INSERT INTO archive SELECT * FROM runs WHERE id = $1`, `
kind insert
access 0 archive insert
  written #0 = col(1 *)
access 1 runs read
  selected * at 0
  key id = $1
params 1 []`},
		{"mysql on duplicate key", "INSERT INTO `counters` (`name`, `n`) VALUES (?, 1) ON DUPLICATE KEY UPDATE n = n + VALUES(n)", `
kind insert
access 0 counters insert
  written name = $1
  written n = '1'
  read n
  upsert n = computed(col(0 n),'1')
params 1 []`},
		{"select star", `SELECT * FROM users WHERE email = :email`, `
kind select
access 0 users read
  selected * at 0
  key email = @email
output 0  col(0 *)
params 1 [email]`},
		{"exists with a correlated column", `SELECT id FROM projects p WHERE EXISTS (SELECT 1 FROM analysis_runs r WHERE r.project_id = p.id AND r.status = 'running')`, `
kind select
access 0 projects read as p
  selected id at 0
access 1 analysis_runs read as r
  key project_id = col(0 id)
  key status = 'running'
output 0 id col(0 id)`},
		{"a comment and a string holding a semicolon", `-- the latest; by time
SELECT note FROM notes WHERE body = 'a;b' /* ; */`, `
kind select
access 0 notes read
  selected note at 0
  key body = 'a;b'
output 0 note col(0 note)`},
		{"pyformat placeholders and a modulo", `UPDATE runs SET status = %s, n = n % 7 WHERE id = %(id)s AND note LIKE '50%%'`, `
kind update
access 0 runs update
  written status = $1
  read n
  written n = computed(col(0 n),'7')
  key id = @id
  filter note
params 2 [id]`},
		{"execute is a gap", `EXECUTE stmt(1)`, `
kind gap
gap EXECUTE is not read at "EXECUTE"`},
		{"unterminated string is a gap", `SELECT 'abc FROM t`, `
kind gap
gap unterminated string`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			all := Read(tt.sql)
			require.Len(t, all, 1)
			assert.Equal(t, trim(tt.want), show(all[0]))
		})
	}
}

// TestReadSchema reads definition statements.
func TestReadSchema(t *testing.T) {
	sql := `
CREATE TABLE analysis_runs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    status VARCHAR(20) NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'completed')),
    parent_id TEXT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_parent FOREIGN KEY (parent_id) REFERENCES analysis_runs (id) ON DELETE SET NULL,
    UNIQUE (project_id, created_at)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_one_running ON analysis_runs (project_id) WHERE status = 'running';
ALTER TABLE analysis_runs ADD COLUMN IF NOT EXISTS workflow_id TEXT, DROP COLUMN parent_id, ALTER COLUMN status SET DEFAULT 'queued';
ALTER TABLE analysis_runs RENAME COLUMN workflow_id TO workflow_run_id;
CREATE TYPE run_state AS ENUM ('a', 'b');
DROP TABLE IF EXISTS old_runs, older_runs CASCADE;
CREATE OR REPLACE FUNCTION touch() RETURNS trigger AS $$
BEGIN
  NEW.updated_at = now();
  UPDATE projects SET touched_at = now() WHERE id = NEW.project_id;
  RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_touch BEFORE UPDATE ON analysis_runs FOR EACH ROW EXECUTE FUNCTION touch();
CREATE VIEW running AS SELECT id, project_id FROM analysis_runs WHERE status = 'running';
BEGIN ISOLATION LEVEL SERIALIZABLE;
COMMIT;
CREATE EXTENSION IF NOT EXISTS pgcrypto;
`
	all := Read(sql)
	require.Len(t, all, 12)

	ct := all[0]
	require.Equal(t, KindCreateTable, ct.Kind, ct.Gap)
	require.Equal(t, "analysis_runs", ct.Table.Name.Name)
	var cols []string
	for _, c := range ct.Table.Columns {
		d := ""
		if c.Default != nil {
			d = " default " + exprText(*c.Default)
		}
		cols = append(cols, fmt.Sprintf("%s %s notnull=%v%s", c.Name, c.Type, c.NotNull, d))
	}
	assert.Equal(t, []string{
		"id text notnull=true",
		"project_id text notnull=true",
		"status varchar(20) notnull=true default 'pending'",
		"parent_id text notnull=false",
		"created_at timestamptz notnull=true default now()",
	}, cols)
	var cons []string
	for _, c := range ct.Table.Constraints {
		cons = append(cons, fmt.Sprintf("%d %s %v -> %s %v del%d %v", c.Kind, c.Name, c.Columns, c.RefTable, c.RefCols, c.OnDelete, c.Allowed))
	}
	assert.Equal(t, []string{
		"1  [id] ->  [] del0 []",
		"3  [project_id] -> projects [id] del3 []",
		"4  [status] ->  [] del0 [pending running completed]",
		"3 fk_parent [parent_id] -> analysis_runs [id] del4 []",
		"2  [project_id created_at] ->  [] del0 []",
	}, cons)

	ix := all[1]
	require.Equal(t, KindCreateIndex, ix.Kind, ix.Gap)
	assert.Equal(t, IndexDef{Name: "idx_one_running", Table: Name{Name: "analysis_runs"}, Columns: []string{"project_id"}, Unique: true, Partial: true, Where: "status = 'running'"}, *ix.Index)

	al := all[2]
	require.Equal(t, KindAlterTable, al.Kind, al.Gap)
	require.Len(t, al.Alter, 3)
	assert.Equal(t, AlterAddColumn, al.Alter[0].Kind)
	assert.Equal(t, "workflow_id", al.Alter[0].Column.Name)
	assert.Equal(t, AlterDropColumn, al.Alter[1].Kind)
	assert.Equal(t, "parent_id", al.Alter[1].Column.Name)
	assert.Equal(t, AlterSetDefault, al.Alter[2].Kind)
	assert.Equal(t, "'queued'", exprText(*al.Alter[2].Column.Default))

	rn := all[3]
	require.Len(t, rn.Alter, 1)
	assert.Equal(t, AlterRenameColumn, rn.Alter[0].Kind)
	assert.Equal(t, "workflow_run_id", rn.Alter[0].To)

	assert.Equal(t, []string{"a", "b"}, all[4].Enum.Values)
	assert.Equal(t, KindDropTable, all[5].Kind)
	assert.Equal(t, []Name{{Name: "old_runs"}, {Name: "older_runs"}}, all[5].Dropped)
	assert.True(t, all[5].Cascade)

	fn := all[6]
	require.Equal(t, KindCreateFunction, fn.Kind, fn.Gap)
	assert.True(t, fn.Function.Trigger)
	assert.Equal(t, "plpgsql", fn.Function.Language)
	require.Len(t, fn.Function.Body, 1)
	assert.Equal(t, trim(`
kind update
access 0 projects update
  written touched_at = now()
  key id = col(-1 project_id)`), show(fn.Function.Body[0]))

	tr := all[7]
	require.Equal(t, KindCreateTrigger, tr.Kind, tr.Gap)
	assert.Equal(t, Trigger{Name: "trg_touch", Table: Name{Name: "analysis_runs"}, Timing: "BEFORE", Events: []string{"UPDATE"},
		Function: Name{Name: "touch"}, EachRow: true}, *tr.Trigger)

	v := all[8]
	require.Equal(t, KindCreateView, v.Kind, v.Gap)
	assert.Equal(t, []ColumnDef{{Name: "id"}, {Name: "project_id"}}, v.Table.Columns)
	require.Len(t, v.Accesses, 1)
	assert.Equal(t, "analysis_runs", v.Accesses[0].Table.Name)

	assert.Equal(t, KindBegin, all[9].Kind)
	assert.Equal(t, "SERIALIZABLE", all[9].Isolation)
	assert.Equal(t, KindCommit, all[10].Kind)
	assert.Equal(t, KindNoData, all[11].Kind)
}

// TestReadOne: a text holding several statements is no one statement.
func TestReadOne(t *testing.T) {
	assert.Equal(t, KindGap, ReadOne("SELECT 1; SELECT 2").Kind)
	assert.Equal(t, KindSelect, ReadOne("SELECT 1;").Kind)
	assert.Equal(t, KindGap, ReadOne("  ").Kind)
}
