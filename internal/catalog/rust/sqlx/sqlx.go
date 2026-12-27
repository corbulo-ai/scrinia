// Package sqlx is the catalogue of the sqlx crate (async SQL for Rust): its query macros, and its query functions
// with the binds of the builder they return, run a statement.
//
//   - query!(sql, args…), query_as!(Type, sql, args…), query_scalar!(sql, args…) and their _unchecked forms
//     (sqlx-macros 0.7 src/lib.rs; the front end calls the macro's symbol on its expression arguments, the type
//     left out: lang/rust callMacros): the statement is argument 0, each later argument binds the next parameter.
//   - query(sql), query_as(sql), query_scalar(sql) (sqlx-core 0.7 src/query.rs, query_as.rs, query_scalar.rs) make
//     the builder the statement runs from (keyed by sqlx-core, where they are defined, and by the sqlx root that
//     re-exports them): the statement is argument 0.
//     Its .bind(v) calls bind the parameters in order; the index does not type the builder (its generic Query
//     type), so they are not bound: the accesses' parameter values are not known.
package sqlx

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"sqlx", "sqlx-core"}

const (
	pkg  = "sqlx"
	core = "sqlx-core"
)

// Package is the sqlx catalogue package.
var Package = &c.Package{ID: 323, Name: "sqlx", Entries: entries()}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	macro := c.Entry{Labels: store, RolesVariadic: true,
		Roles:  []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}, {Role: model.EffectQueryParam, At: c.Arg(1)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	var out []c.Entry
	for _, m := range []string{"query", "query_unchecked", "query_as", "query_as_unchecked", "query_scalar", "query_scalar_unchecked"} {
		out = append(out, c.Rule(c.Fn(pkg, m+"!"), macro))
	}
	builder := c.Entry{Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}
	for _, m := range []string{"query", "query_as", "query_scalar"} {
		// where they are defined, and the crate root that re-exports them (sqlx 0.7 src/lib.rs: pub use
		// sqlx_core::query::query, …): a call no held or stub copy resolves is named by the path the source writes
		out = append(out, c.Rule(c.Fn(core, m+"::"+m), builder), c.Rule(c.Fn(pkg, m), builder))
	}
	return out
}
