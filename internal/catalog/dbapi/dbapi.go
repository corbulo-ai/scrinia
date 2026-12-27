// Package dbapi is the catalogue of Python's DB-API drivers (PEP 249): the standard library's sqlite3, psycopg2,
// psycopg (3) and PyMySQL. A connection made by the module's connect, and the cursors it makes, are objects no
// declaration types (sqlite3's are C types; the drivers' are not read): ResultTypes states what each call makes, so
// a method called on the object is the type's. execute(operation, parameters) runs the statement text (argument 0)
// with the parameters (argument 1: a sequence bound to ? or %s in order, a mapping to :name or %(name)s); its direction
// is the statement's verb.
package dbapi

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"sqlite3", "psycopg", "psycopg2", "pymysql"}

// Package is the DB-API catalogue package.
var Package = &c.Package{ID: 321, Name: "dbapi", Entries: entries()}

// driver is one DB-API driver: its module, the connect function's result type, the connection's and the cursor's.
type driver struct {
	module, connect, conn, cursor string
	connExecutes                  bool // the connection has execute (a nonstandard shortcut: sqlite3, psycopg 3)
}

// drivers, from each driver's source: CPython 3.12 Modules/_sqlite/connection.c (connect, Connection.cursor,
// execute, executemany: "Executes an SQL statement" through a new cursor), Modules/_sqlite/cursor.c (execute,
// executemany); psycopg2 2.9 lib/__init__.py connect → extensions.connection, psycopg/connection_type.c cursor,
// psycopg/cursor_type.c execute; psycopg 3.1 psycopg/connection.py Connection.connect, cursor, execute
// (self.cursor().execute), psycopg/cursor.py Cursor.execute; PyMySQL 1.1 pymysql/__init__.py connect →
// connections.Connection, connections.py cursor → cursors.Cursor, cursors.py Cursor.execute.
var drivers = []driver{
	{module: "py:sqlite3", connect: "py:sqlite3.Connection", conn: "Connection", cursor: "py:sqlite3.Cursor", connExecutes: true},
	{module: "py:psycopg2", connect: "py:psycopg2.extensions.connection", conn: "", cursor: "py:psycopg2.extensions.cursor"},
	{module: "py:psycopg", connect: "py:psycopg.Connection", conn: "Connection", cursor: "py:psycopg.Cursor", connExecutes: true},
	{module: "py:pymysql", connect: "py:pymysql.connections.Connection", conn: "", cursor: "py:pymysql.cursors.Cursor"},
}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	execute := func(cursor string) c.Entry {
		return c.Entry{Labels: store, ResultTypes: []string{cursor},
			Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}, {Role: model.EffectQueryParam, At: c.Arg(1)}}, RolesComplete: true,
			Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	}
	// executemany runs the statement once per parameter set of argument 1: no one set binds its parameters
	executeMany := func(cursor string) c.Entry {
		return c.Entry{Labels: store, ResultTypes: []string{cursor},
			Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}}, Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	}
	var out []c.Entry
	for _, d := range drivers {
		connPkg, connType := split(d.connect)
		curPkg, curType := split(d.cursor)
		out = append(out, c.Rule(c.Fn(d.module, "connect"), c.Entry{Labels: []model.LabelKind{model.LabelStore}, ResultTypes: []string{d.connect}}))
		if d.conn != "" {
			// psycopg 3's Connection.connect class method makes the connection too
			out = append(out, c.Rule(c.M(d.module, d.conn, "connect"), c.Entry{Labels: store, ResultTypes: []string{d.connect}}))
		}
		out = append(out, c.Rule(c.M(connPkg, connType, "cursor"), c.Entry{ResultTypes: []string{d.cursor}}),
			c.Rule(c.M(curPkg, curType, "execute"), execute(d.cursor)),
			c.Rule(c.M(curPkg, curType, "executemany"), executeMany(d.cursor)))
		// fetchone, fetchmany and fetchall return rows of the cursor's last statement (PEP 249 "Cursor methods")
		for _, m := range []string{"fetchone", "fetchmany", "fetchall"} {
			out = append(out, c.Rule(c.M(curPkg, curType, m), c.Entry{Roles: []c.OperandRole{{Role: model.EffectStatementRows, At: c.Recv()}}}))
		}
		// commit and rollback end the transaction the connection has open (PEP 249 "Connection methods")
		out = append(out, c.Rule(c.M(connPkg, connType, "commit"), c.Entry{Labels: []model.LabelKind{model.LabelStore, model.LabelTransaction},
			Events: []c.Event{{Kind: c.EventTxCommit, Object: c.Recv()}}}),
			c.Rule(c.M(connPkg, connType, "rollback"), c.Entry{Labels: []model.LabelKind{model.LabelStore, model.LabelTransaction},
				Events: []c.Event{{Kind: c.EventTxRollback, Object: c.Recv()}}}))
		if d.connExecutes {
			out = append(out, c.Rule(c.M(connPkg, connType, "execute"), execute(d.cursor)),
				c.Rule(c.M(connPkg, connType, "executemany"), executeMany(d.cursor)))
		}
	}
	return out
}

// split is a type's package and name: the text before and after its last dot.
func split(t string) (pkg, name string) {
	for i := len(t) - 1; i >= 0; i-- {
		if t[i] == '.' {
			return t[:i], t[i+1:]
		}
	}
	return "", t
}
