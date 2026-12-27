// Package pgx is the catalogue of github.com/jackc/pgx/v5 (pgx and pgxpool): database operations and transactions.
package pgx

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pgxPkg  = "github.com/jackc/pgx/v5"
	poolPkg = "github.com/jackc/pgx/v5/pgxpool"
)

// Package is the pgx catalogue package.
var Package = &c.Package{ID: 13, Name: "pgx", Entries: entries()}

// access is which way a statement method moves data (pgx v5 conn.go): Exec runs a statement and returns its command
// tag, CopyFrom copies rows into a table (copy_from.go), both writes; Query and QueryRow run the SQL they are given
// (argument 1, after the context): its verb decides. SendBatch runs a batch whose statements are queued elsewhere:
// not known.
var access = map[string][]c.Access{
	"Exec":     {c.Write(model.LabelStore)},
	"CopyFrom": {c.Write(model.LabelStore)},
	"Query":    {c.ByStatement(model.LabelStore, c.Arg(1))},
	"QueryRow": {c.ByStatement(model.LabelStore, c.Arg(1))},
}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	tx := []model.LabelKind{model.LabelStore, model.LabelTransaction}
	var out []c.Entry
	for _, r := range []struct{ pkg, recv string }{{pgxPkg, "Conn"}, {poolPkg, "Pool"}, {poolPkg, "Conn"}, {pgxPkg, "Tx"}} {
		for _, m := range []string{"Query", "QueryRow", "Exec", "SendBatch", "CopyFrom"} {
			out = append(out, c.Rule(c.M(r.pkg, r.recv, m), c.Entry{Labels: store, Access: access[m]}))
		}
		if r.recv != "Tx" {
			// Begin and BeginTx start the transaction they return (conn.go Conn.BeginTx, pgxpool/pool.go Pool.BeginTx)
			begin := c.Entry{Labels: tx, Events: []c.Event{{Kind: c.EventTxBegin, Object: c.Res(0)}}}
			out = append(out, c.Rule(c.M(r.pkg, r.recv, "Begin"), begin), c.Rule(c.M(r.pkg, r.recv, "BeginTx"), begin))
		}
	}
	// Tx is an interface (tx.go:145): Commit and Rollback end the transaction the receiver is, whichever implements it
	out = append(out, c.Rule(c.M(pgxPkg, "Tx", "Commit"), c.Entry{Labels: tx, Contract: true, Events: []c.Event{{Kind: c.EventTxCommit, Object: c.Recv()}}}),
		c.Rule(c.M(pgxPkg, "Tx", "Rollback"), c.Entry{Labels: tx, Contract: true, Events: []c.Event{{Kind: c.EventTxRollback, Object: c.Recv()}}}))
	// Connecting opens a network connection and runs no statement: Network, not Store (SQL execution is Store; driver's decision, H12b). A pool's constructors keep both: they may connect and run setup statements.
	for _, name := range []string{"Connect", "ConnectConfig"} {
		out = append(out, c.Rule(c.Fn(pgxPkg, name), c.Entry{Labels: []model.LabelKind{model.LabelNetwork}}))
	}
	for _, name := range []string{"New", "NewWithConfig"} {
		out = append(out, c.Rule(c.Fn(poolPkg, name), c.Entry{Labels: []model.LabelKind{model.LabelStore, model.LabelNetwork}}))
	}
	return out
}
