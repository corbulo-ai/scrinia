// Package pgclient is the catalogue of the rust-postgres crates (tokio-postgres, its async client, and postgres,
// the blocking one over it): a client's and a transaction's statement methods run the statement text they are
// given (argument 0) with its parameters (argument 1: a slice, each element bound to $1, $2, … in order); a client's
// transaction() begins the transaction it returns, whose commit and rollback end it.
//
// tokio-postgres 0.7 src/client.rs (Client::execute, query, query_one, query_opt, batch_execute, simple_query,
// transaction), src/transaction.rs (Transaction: the same statement methods, commit, rollback), src/generic_client.rs
// (GenericClient, implemented by both: its rules are contracts); postgres 0.19 src/client.rs, src/transaction.rs and
// src/generic_client.rs, the same names. A statement method's argument 0 is generic (ToStatement: the text or a
// prepared Statement); a prepared one is no text the run reads, a gap.
package pgclient

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"tokio-postgres"}

// Package is the rust-postgres catalogue package.
var Package = &c.Package{ID: 324, Name: "rust-postgres", Entries: entries()}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	withParams := c.Entry{Labels: store,
		Roles:  []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}, {Role: model.EffectQueryParam, At: c.Arg(1)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	textOnly := c.Entry{Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	var out []c.Entry
	for _, crate := range []string{"tokio-postgres", "postgres"} {
		for _, recv := range []string{"client::Client", "transaction::Transaction", "generic_client::GenericClient"} {
			contract := recv == "generic_client::GenericClient"
			for _, m := range []string{"execute", "query", "query_one", "query_opt"} {
				e := c.Rule(c.M(crate, recv, m), withParams)
				e.Contract = contract
				out = append(out, e)
			}
			if !contract {
				for _, m := range []string{"batch_execute", "simple_query"} {
					out = append(out, c.Rule(c.M(crate, recv, m), textOnly))
				}
			}
		}
		out = append(out,
			c.Rule(c.M(crate, "client::Client", "transaction"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxBegin, Object: c.Res(0)}}}),
			c.Rule(c.M(crate, "transaction::Transaction", "transaction"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxBegin, Object: c.Res(0)}}}),
			c.Rule(c.M(crate, "transaction::Transaction", "commit"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxCommit, Object: c.Recv()}}}),
			c.Rule(c.M(crate, "transaction::Transaction", "rollback"), c.Entry{Labels: store, Events: []c.Event{{Kind: c.EventTxRollback, Object: c.Recv()}}}))
	}
	return out
}
