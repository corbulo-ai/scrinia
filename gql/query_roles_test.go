package gql_test

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// queryRoles are, by the text of its line, the effect of each call and what its arguments are to a query, of the calls of file that say either;
// what several calls of one line say is said once.
func queryRoles(t *testing.T, rd query.Reader, file, source string) map[string]string {
	t.Helper()
	var got struct {
		Ops struct {
			Rows []struct {
				Place     string
				Effect    []string
				Arguments []struct {
					Position int
					Keyword  string
					Role     []string
				}
			}
		}
	}
	askGQL(t.Context(), t, rd, newSession(t), `{ ops(op: [Call], in: "`+file+`") { rows(first: 300) { place effect arguments { position keyword role } } } }`, &got)
	lines := map[string][]string{}
	for _, r := range got.Ops.Rows {
		var said []string
		for _, e := range r.Effect {
			if e == "Store" {
				said = append(said, e)
			}
		}
		for _, a := range r.Arguments {
			if strings.HasPrefix(a.Keyword, "sends ") {
				continue // the statement that the calls of a chain make together, which Ruby's reader puts on the last of them
			}
			for _, role := range a.Role {
				if role == "Query" || role == "QueryParam" {
					said = append(said, strconv.Itoa(a.Position)+" "+role)
				}
			}
		}
		line := strings.TrimSpace(lineOf(t, map[string]string{file: source}, r.Place))
		lines[line] = append(lines[line], said...)
	}
	out := map[string]string{}
	for line, said := range lines {
		slices.SortFunc(said, func(a, b string) int {
			return cmp.Or(cmp.Compare(strings.Count(a, " "), strings.Count(b, " ")), cmp.Compare(a, b))
		}) // the effect first
		if said = slices.Compact(said); len(said) > 0 {
			out[line] = strings.Join(said, ", ")
		}
	}
	return out
}

// queriesSaid are what the lines of source say of their calls after "= ", by the line.
func queriesSaid(source string) map[string]string {
	want := map[string]string{}
	for _, line := range strings.Split(source, "\n") {
		for _, mark := range []string{"//= ", "#= "} {
			if _, says, ok := strings.Cut(line, mark); ok {
				want[strings.TrimSpace(line)] = says
			}
		}
	}
	return want
}

// TestQueryRole_go: in the libraries that send a statement or build one, the argument that is the text says so, and the values bound to it are told
// apart. A builder's piece has no effect of its own, and a map or a struct in the place of a text is no text. What is passed for one `...` is one
// argument, the list of them.
func TestQueryRole_go(t *testing.T) {
	t.Parallel()
	libs := map[string]string{}
	add := func(module, version, file, text string) {
		at := "go/" + module + "/@v/" + version + "/"
		libs[at+"go.mod"], libs[at+"VERIFIED"], libs[at+file] = "module "+module+"\n\ngo 1.21\n", "a library of the test\n", text
	}
	add("github.com/jmoiron/sqlx", "v1.4.0", "sqlx.go", `package sqlx

import (
	"context"
	"database/sql"
)

type DB struct{ *sql.DB }
type Rows struct{ *sql.Rows }

func (db *DB) Queryx(query string, args ...interface{}) (*Rows, error) { r, err := db.DB.Query(query, args...); return &Rows{r}, err }
func (db *DB) Get(dest interface{}, query string, args ...interface{}) error { return db.DB.QueryRow(query, args...).Scan(dest) }
func (db *DB) SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error { return db.DB.QueryRowContext(ctx, query, args...).Scan(dest) }
func (db *DB) NamedExec(query string, arg interface{}) (sql.Result, error) { return db.DB.Exec(query, arg) }
`)
	add("gorm.io/gorm", "v1.31.1", "gorm.go", `package gorm

type DB struct{ parts []interface{} }

func (db *DB) add(x ...interface{}) *DB { return &DB{append(db.parts, x...)} }

func (db *DB) Where(query interface{}, args ...interface{}) (tx *DB) { return db.add(query, args) }
func (db *DB) Order(value interface{}) (tx *DB)                     { return db.add(value) }
func (db *DB) Raw(sql string, values ...interface{}) (tx *DB)       { return db.add(sql, values) }
func (db *DB) Find(dest interface{}, conds ...interface{}) (tx *DB) { return db.add(dest, conds) }
`)
	add("github.com/mattermost/squirrel", "v0.5.0", "select.go", `package squirrel

type Eq map[string]interface{}
type Sqlizer interface{ ToSql() (string, []interface{}, error) }
type SelectBuilder struct{ parts []interface{} }
type expr struct {
	sql  string
	args []interface{}
}

func (e expr) ToSql() (string, []interface{}, error) { return e.sql, e.args, nil }
func Expr(sql string, args ...interface{}) Sqlizer     { return expr{sql, args} }
func Select(columns ...string) SelectBuilder           { return SelectBuilder{}.Columns(columns...) }

func (b SelectBuilder) Columns(columns ...string) SelectBuilder {
	for _, c := range columns {
		b.parts = append(b.parts, c)
	}
	return b
}
func (b SelectBuilder) From(from string) SelectBuilder { b.parts = append(b.parts, from); return b }
func (b SelectBuilder) Where(pred interface{}, args ...interface{}) SelectBuilder {
	b.parts = append(b.parts, pred, args)
	return b
}
func (b SelectBuilder) OrderBy(orderBys ...string) SelectBuilder { return b.Columns(orderBys...) }
`)
	add("github.com/mattermost/ldap", "v0.4.13", "search.go", `package ldap

type SearchRequest struct{ BaseDN, Filter string }

func NewSearchRequest(BaseDN string, Scope, DerefAliases, SizeLimit, TimeLimit int, TypesOnly bool, Filter string, Attributes []string, Controls []string) *SearchRequest {
	return &SearchRequest{BaseDN, Filter}
}
`)
	const src = `package main

import (
	"context"

	"github.com/jmoiron/sqlx"
	"github.com/mattermost/ldap"
	"github.com/mattermost/squirrel"
	"gorm.io/gorm"
)

type user struct{ Name string }

func statements(ctx context.Context, db *sqlx.DB, a string) {
	var u user
	db.Queryx("SELECT name FROM users WHERE name = '" + a + "'") //= Store, 0 Query
	db.Queryx("SELECT name FROM users WHERE name = $1", a) //= Store, 0 Query, 1 QueryParam
	db.Get(&u, "SELECT name FROM users WHERE name = $1 AND id = $2", a, 1) //= Store, 1 Query, 2 QueryParam
	db.SelectContext(ctx, &u, "SELECT name FROM users ORDER BY " + a) //= Store, 2 Query
	db.NamedExec("UPDATE users SET name = :name", u) //= Store, 0 Query, 1 QueryParam
}

func orm(db *gorm.DB, a string) {
	var u user
	db.Where("name = '" + a + "'") //= 0 Query
	db.Where("name = ?", a) //= 0 Query, 1 QueryParam
	db.Where(&user{Name: a})
	db.Where(map[string]interface{}{"name": a})
	db.Order(a + " desc") //= 0 Query
	db.Raw("SELECT name FROM users WHERE name = ?", a) //= Store, 0 Query, 1 QueryParam
	db.Find(&u)
}

func builder(a string) {
	squirrel.Select("name", a) //= 0 Query
	b := squirrel.Select()
	b.From("users " + a) //= 0 Query
	b.Where(squirrel.Eq{"name": a})
	b.Where("name = ?", a) //= 0 Query, 1 QueryParam
	b.OrderBy(a) //= 0 Query
	squirrel.Expr("lower(" + a + ")") //= 0 Query
}

func search(a string) {
	ldap.NewSearchRequest("dc=x", 0, 0, 0, 0, false, "(uid=" + a + ")", nil, nil) //= 6 Query
}

func main() {}
`
	h := heldfixture.HoldLibraries(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire (\n\tgithub.com/jmoiron/sqlx v1.4.0\n\tgorm.io/gorm v1.31.1\n\tgithub.com/mattermost/squirrel v0.5.0\n\tgithub.com/mattermost/ldap v0.4.13\n)\n", "main.go": src}, libs)
	require.Empty(t, h.Failed)
	require.Equal(t, queriesSaid(src), queryRoles(t, h.Reader, "main.go", src))
}

// TestQueryRole_ruby: the same of Active Record. Argument 0 of a call is its block. A hash of columns is no text. A symbol is
// taken for one, for the graph keeps both alike: it is a fixed value, as a written text is. A list that begins with a text has no role yet. A method
// called execute of another class is not the connection's.
func TestQueryRole_ruby(t *testing.T) {
	t.Parallel()
	const src = `class ApplicationRecord < ActiveRecord::Base
  self.abstract_class = true
end

class User < ApplicationRecord
  def self.texts(a)
    where("name = '#{a}'").to_a #= Store, 1 Query
    where("name = ?", a).to_a #= Store, 1 Query, 2 QueryParam
    where("name = ? OR nick = ?", a, a).to_a #= Store, 1 Query, 2 QueryParam, 3 QueryParam
    where(name: a).to_a #= Store
    order("#{a} DESC").first #= Store, 1 Query
    order(:name).first #= Store, 1 Query
    where({ name: a }).to_a #= Store
    where(["name = ?", a]).to_a #= Store
    find_by_sql("SELECT * FROM users WHERE name = '#{a}'") #= Store, 1 Query
    connection.execute("DELETE FROM users WHERE name = '#{a}'") #= Store, 1 Query
  end
end

class Report
  def run(a)
    User.joins("INNER JOIN posts ON posts.kind = '#{a}'").count #= Store, 1 Query
    User.count_by_sql("SELECT count(*) FROM #{a}") #= Store, 1 Query
    User.connection.select_value("SELECT max(id) FROM #{a}") #= Store, 1 Query
    ActiveRecord::Base.connection.exec_query("SELECT * FROM #{a}") #= Store, 1 Query
    Arel.sql("lower(#{a})") #= 1 Query
    Net::LDAP::Filter.construct("(uid=#{a})") #= 1 Query
    Net::LDAP::Filter.eq("uid", a) #= 2 Query
    Net::LDAP::Filter.equals("uid", a)
    Runner.new.execute("a text #{a}")
  end
end

class Runner
  def execute(text)
    text.size
  end
end
`
	files := map[string]string{"Gemfile": "gem \"rails\"\n", "db/schema.rb": "ActiveRecord::Schema[8.0].define(version: 1) do\n  create_table \"users\" do |t|\n    t.string \"name\"\n  end\nend\n", "app/models/user.rb": src}
	require.Equal(t, queriesSaid(src), queryRoles(t, languageReader(t, "ruby", files), "app/models/user.rb", src))
}

// TestQueryRole_pieceIsNoStatement: a piece of a query is no statement that could not be read: a program that only builds queries has no store call
// that is not understood, and a builder that comes back from a piece is still made of it.
func TestQueryRole_pieceIsNoStatement(t *testing.T) {
	t.Parallel()
	at := "go/github.com/mattermost/squirrel/@v/v0.5.0/"
	h := heldfixture.HoldLibraries(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.25\n\nrequire github.com/mattermost/squirrel v0.5.0\n", "main.go": `package main

import (
	"os"

	"github.com/mattermost/squirrel"
)

func main() {
	os.Stdout.WriteString(squirrel.Expr("x = " + os.Args[1]))
}
`}, map[string]string{at + "go.mod": "module github.com/mattermost/squirrel\n\ngo 1.21\n", at + "VERIFIED": "a library of the test\n",
		at + "expr.go": "package squirrel\n\nfunc Expr(sql string, args ...interface{}) string { return \"(\" + sql + \")\" }\n"})
	require.Empty(t, h.Failed)
	var got struct {
		StoreCallsUnread struct{ Total int }
		Ops              struct {
			Rows []struct {
				Origins struct{ Rows []struct{ Inputs []string } }
			}
		}
	}
	askGQL(t.Context(), t, h.Reader, newSession(t), `{ storeCallsUnread { total } ops(callee: ["os.File.WriteString"]) { rows { origins(argument: 0) { rows { inputs } } } } }`, &got)
	require.Zero(t, got.StoreCallsUnread.Total)
	require.Len(t, got.Ops.Rows, 1)
	var inputs []string
	for _, o := range got.Ops.Rows[0].Origins.Rows {
		inputs = append(inputs, o.Inputs...)
	}
	require.Contains(t, inputs, "Args", "what the library does with the text is the library's to say")
}
