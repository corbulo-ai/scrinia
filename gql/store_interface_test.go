package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// sqlcPgx is what sqlc writes for pgx: the statements run on an interface with pgx's results.
const sqlcPgx = `package db

import (
	"context"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	Exec(context.Context, string, ...interface{}) (pgconn.CommandTag, error)
	Query(context.Context, string, ...interface{}) (pgx.Rows, error)
	QueryRow(context.Context, string, ...interface{}) pgx.Row
	CopyFrom(ctx context.Context, tableName pgx.Identifier, columnNames []string, rowSrc pgx.CopyFromSource) (int64, error)
}

type Queries struct{}
`

// sqlcQueries is the file beside it, one for each file of queries. It does not import pgx.
const sqlcQueries = `package db

import "context"

const rescue = "UPDATE job SET state = 'lost' WHERE id = $1"

func (q *Queries) Rescue(ctx context.Context, db DBTX, id int64) error {
	_, err := db.Exec(ctx, rescue, id)
	return err
}

func (q *Queries) State(ctx context.Context, db DBTX, id int64) (s string, err error) {
	row := db.QueryRow(ctx, "SELECT state FROM job WHERE id = $1", id)
	err = row.Scan(&s)
	return s, err
}

func (q *Queries) All(ctx context.Context, db DBTX) error {
	rows, err := db.Query(ctx, "SELECT id FROM job")
	rows.Close()
	return err
}
`

// sqlcCopy is what sqlc writes for a bulk write.
const sqlcCopy = `package db

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (q *Queries) Insert(ctx context.Context, db DBTX, rows pgx.CopyFromSource) (int64, error) {
	return db.CopyFrom(ctx, pgx.Identifier{"job"}, []string{"id", "state"}, rows)
}

func (q *Queries) InsertPlain(ctx context.Context, db DBTX, rows pgx.CopyFromSource) (int64, error) {
	return db.CopyFrom(ctx, []string{"job"}, []string{"id"}, rows)
}
`

// TestStoreCalls_throughAnInterface: a statement that runs on an interface is read, however the pool comes to it: where the program gives it
// one, where a wrapper of the program holds it as an interface without a name, and where nothing in the repository gives it any, by
// the results that only the library's own methods have. An interface with the same method names and other results is none.
func TestStoreCalls_throughAnInterface(t *testing.T) {
	t.Parallel()
	const imports = "package main\n\nimport (\n\t\"context\"\n\n\t\"example.com/m/db\"\n\t\"github.com/jackc/pgx/v5\"\n\t\"github.com/jackc/pgx/v5/pgconn\"\n\t\"github.com/jackc/pgx/v5/pgxpool\"\n)\n\n"
	every := map[string]string{"db/job.sql.go:8": "", "db/job.sql.go:13": "", "db/job.sql.go:19": "", "db/copyfrom.go:10": "", "db/copyfrom.go:14": ""}
	for name, c := range map[string]struct {
		main string
		want map[string]string
	}{
		"given a pool": {"package main\n\nimport (\n\t\"context\"\n\n\t\"example.com/m/db\"\n\t\"github.com/jackc/pgx/v5/pgxpool\"\n)\n\nfunc Run(ctx context.Context, p *pgxpool.Pool) { (&db.Queries{}).Rescue(ctx, p, 1) }\n\nfunc main() {}\n",
			every},
		"wrapped": {imports + `type wrapper struct {
	dbtx interface {
		db.DBTX
		Begin(ctx context.Context) (pgx.Tx, error)
	}
}

func (w wrapper) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) { return w.dbtx.Exec(ctx, sql, args...) }
func (w wrapper) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) { return w.dbtx.Query(ctx, sql, args...) }
func (w wrapper) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row { return w.dbtx.QueryRow(ctx, sql, args...) }
func (w wrapper) CopyFrom(ctx context.Context, t pgx.Identifier, c []string, r pgx.CopyFromSource) (int64, error) {
	return w.dbtx.CopyFrom(ctx, t, c, r)
}

func Run(ctx context.Context, p *pgxpool.Pool) { (&db.Queries{}).Rescue(ctx, wrapper{p}, 1) }

func main() {}
`, every},
		"given nothing": {"package main\n\nfunc main() {}\n", every},
		"another one": {"package main\n\ntype runner interface {\n\tExec(name string) error\n\tQuery(name string) string\n}\n\nfunc Run(r runner) { r.Exec(\"DELETE FROM job\"); r.Query(\"x\") }\n\nfunc main() {}\n",
			every},
	} {
		for _, version := range []string{"v5.8.0", "v5.99.0"} { // the second is not held: its types are known by their names
			t.Run(name+" "+version, func(t *testing.T) {
				t.Parallel()
				rd := languageReader(t, "go", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n\nrequire github.com/jackc/pgx/v5 " + version + "\n",
					"db/db.go": sqlcPgx, "db/job.sql.go": sqlcQueries, "db/copyfrom.go": sqlcCopy, "main.go": c.main, "schema.sql": "CREATE TABLE job (id BIGINT PRIMARY KEY, state TEXT);\n"})
				var got struct {
					Collections gqlRows[struct {
						Name     string
						Accesses gqlRows[struct{ Place string }]
					}]
					StoreCallsUnread gqlRows[struct{ Place string }]
				}
				askGQL(t.Context(), t, rd, newSession(t), `{ collections(named: ["job"]) { rows { name accesses { total complete rows(first: 50) { place } } } } storeCallsUnread { rows { place } } }`, &got)
				require.Len(t, got.Collections.Rows, 1)
				places := map[string]string{}
				for _, a := range got.Collections.Rows[0].Accesses.Rows {
					places[a.Place] = ""
				}
				if version != "v5.8.0" { // the rows' table is written as a value of a type that is not held: the call is said to be unread
					require.NotContains(t, places, "db/copyfrom.go:10")
					for _, u := range got.StoreCallsUnread.Rows {
						if u.Place == "db/copyfrom.go:10" {
							places[u.Place] = ""
						}
					}
				}
				require.Equal(t, c.want, places)
			})
		}
	}
}
