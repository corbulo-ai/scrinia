// Package csql is the catalogue of the C database client libraries C and C++ programs call with C linkage (named
// under the C library package by their names alone, as libc's): the SQLite C API and PostgreSQL's libpq. A call
// that runs or prepares statement text is a store call: the text's operand, and where its parameters are.
//
//   - SQLite (sqlite3.h, 3.37): sqlite3_exec(db, sql, callback, arg, errmsg) runs every statement of sql;
//     sqlite3_prepare, _v2, _v3 (db, sql, nbyte, [flags,] &stmt, &tail) compile the first statement of sql into
//     stmt, whose parameters later sqlite3_bind_* calls bind by index: those binds are not read, so the accesses'
//     parameter values are not known.
//   - libpq (libpq-fe.h, PostgreSQL 14): PQexec(conn, query) and PQsendQuery(conn, query) run query;
//     PQexecParams(conn, command, nParams, paramTypes, paramValues, …) and PQsendQueryParams run command with
//     paramValues[i] bound to $(i+1) (argument 4: an array, its elements bound in order); PQprepare(conn, name,
//     query, nParams, paramTypes) and PQsendPrepare prepare query under name (argument 2), whose later
//     PQexecPrepared runs by name: its parameters are not bound to the prepared text.
//   - sqlite3_mprintf(format, …) formats its arguments into a fresh text as printf does: statements built with it
//     are read with each value spliced in place.
package csql

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"sqlite3_exec", "PQexec"}

// pkg is the C library package (lang/cfamily.LibC; the catalogue imports no language package).
const pkg = "c"

// Package is the C database client catalogue package.
var Package = &c.Package{ID: 316, Name: "csql", Entries: entries()}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	text := func(at uint8, source string) c.Entry {
		return c.Entry{Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(at)}},
			Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(at))}, Source: source}
	}
	withParams := func(at, params uint8, source string) c.Entry {
		e := text(at, source)
		e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectQueryParam, At: c.Arg(params)})
		return e
	}
	var out []c.Entry
	for _, f := range []string{"sqlite3_exec", "sqlite3_prepare", "sqlite3_prepare_v2", "sqlite3_prepare_v3"} {
		out = append(out, c.Rule(c.Fn(pkg, f), text(1, "sqlite3.h 3.37")))
	}
	for _, f := range []string{"PQexec", "PQsendQuery"} {
		out = append(out, c.Rule(c.Fn(pkg, f), text(1, "libpq-fe.h PostgreSQL 14")))
	}
	for _, f := range []string{"PQexecParams", "PQsendQueryParams"} {
		out = append(out, c.Rule(c.Fn(pkg, f), withParams(1, 4, "libpq-fe.h PostgreSQL 14")))
	}
	for _, f := range []string{"PQprepare", "PQsendPrepare"} {
		out = append(out, c.Rule(c.Fn(pkg, f), text(2, "libpq-fe.h PostgreSQL 14")))
	}
	// sqlite3_mprintf(format, …): the text format makes of the arguments, printf's way (SQLite's %q and %Q escape a
	// string for a quoted literal: a value spliced into the statement's text)
	out = append(out, c.Rule(c.Fn(pkg, "sqlite3_mprintf"), c.Entry{
		Roles: []c.OperandRole{{Role: model.EffectFormat, At: c.Arg(0)}},
		Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilMaybe}},
			Flows: []c.Flow{{From: c.Arg(0), To: c.Res(0), How: c.HowDerived}, {From: c.Arg(1), To: c.Res(0), How: c.HowDerived}}},
		Source: "sqlite3.h 3.37 sqlite3_mprintf"}))
	return out
}
