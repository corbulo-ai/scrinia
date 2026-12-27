// Package rusqlite is the catalogue of the rusqlite crate (SQLite for Rust): a connection's and a transaction's
// execute and query_row run the statement text they are given (argument 0) with its parameters (argument 1, bound
// to ?1, ?2, … in order): a store effect whose direction the statement's verb decides, and the operands the
// persisted-data run reads the statement and its parameters from.
package rusqlite

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"rusqlite"}

const pkg = "rusqlite"

// Package is the rusqlite catalogue package.
var Package = &c.Package{ID: 322, Name: "rusqlite", Entries: entries()}

// rusqlite 0.31 src/lib.rs Connection::execute (prepares sql, binds params, executes: the changed row count) and
// Connection::query_row (prepares sql, binds params, maps the first row with f); src/transaction.rs Transaction
// (Deref to Connection: the same methods).
func entries() []c.Entry {
	run := c.Entry{Labels: []model.LabelKind{model.LabelStore},
		Roles:  []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}, {Role: model.EffectQueryParam, At: c.Arg(1)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	var out []c.Entry
	for _, recv := range []string{"Connection", "Transaction"} {
		for _, m := range []string{"execute", "query_row"} {
			out = append(out, c.Rule(c.M(pkg, recv, m), run))
		}
	}
	return out
}
