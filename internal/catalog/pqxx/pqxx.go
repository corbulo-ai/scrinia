// Package pqxx is the catalogue of libpqxx, PostgreSQL's C++ client: a transaction object's statement
// methods run the statement text they are given in that transaction, and its commit and abort end it.
//
// libpqxx 6.4 include/pqxx/transaction_base.hxx (7.x keeps the names): transaction_base::exec(query[, desc]),
// exec0, exec1 (query is argument 0), exec_n(rows, query) (argument 1), exec_params(query, args…) and its 0/1/_n
// forms (each argument after the query binds the next $n), query_value<T>(query); commit(), abort(). Every
// transaction class (work, transaction<>, robusttransaction, subtransaction, nontransaction) is a transaction_base:
// the receiver is the transaction the statement runs in. Constructing one is no call (C++ construction), so which
// transaction it is is not identified. connection::prepare(name, definition) (6.x: connection_base) prepares the
// definition (argument 1) under name, run later by exec_prepared: its parameters are not bound to the text.
package pqxx

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"pqxx"}

// pkg is the C++ library package (lang/cfamily's library package for C++ declarations).
const pkg = "c++"

const tx = "pqxx::transaction_base"

// Package is the libpqxx catalogue package.
var Package = &c.Package{ID: 317, Name: "pqxx", Entries: entries()}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	run := func(query uint8, params bool) c.Entry {
		e := c.Entry{Labels: store,
			Roles:  []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(query)}, {Role: model.EffectTransaction, At: c.Recv()}},
			Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(query))}, Source: "libpqxx 6.4 transaction_base.hxx"}
		if params {
			e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectQueryParam, At: c.Arg(query + 1)})
			e.RolesVariadic = true
		}
		return e
	}
	var out []c.Entry
	for _, m := range []string{"exec", "exec0", "exec1", "query_value"} {
		out = append(out, c.Rule(c.M(pkg, tx, m), run(0, false)))
	}
	out = append(out, c.Rule(c.M(pkg, tx, "exec_n"), run(1, false)))
	for _, m := range []string{"exec_params", "exec_params0", "exec_params1"} {
		out = append(out, c.Rule(c.M(pkg, tx, m), run(0, true)))
	}
	out = append(out, c.Rule(c.M(pkg, tx, "exec_params_n"), run(1, true)),
		c.Rule(c.M(pkg, tx, "commit"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxCommit, Object: c.Recv()}}}),
		c.Rule(c.M(pkg, tx, "abort"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxRollback, Object: c.Recv()}}}))
	prepare := c.Entry{Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(1)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(1))}, Source: "libpqxx 6.4 connection_base.hxx; 7.x connection.hxx"}
	for _, recv := range []string{"pqxx::connection_base", "pqxx::connection"} {
		out = append(out, c.Rule(c.M(pkg, recv, "prepare"), prepare))
	}
	return out
}
