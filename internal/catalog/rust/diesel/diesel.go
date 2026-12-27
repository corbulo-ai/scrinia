// Package diesel is the catalogue of the diesel crate (a Rust query builder): the calls building a statement
// and the calls running it, read by the persisted-data run from the running call back to the collection it starts
// from (model.EffectBuild*), and the handle types diesel's table! writes (the front end states its items,
// lang/rust procMacroTable).
//
//   - insert_into(t), replace_into(t), insert_or_ignore_into(t), update(t), delete(t) (query_builder/functions.rs)
//     start an insert, update or delete of t's collection.
//   - QueryDsl's filter, or_filter, select, order, order_by, then_order_by, limit, offset, distinct, count,
//     into_boxed, find and the joins (query_dsl/mod.rs), the update and delete statements' own filter, the insert's
//     values, the update's set and the upsert's on_conflict, do_update, do_nothing and set extend the statement
//     their receiver builds: a predicate is a condition, values and set write, a select reads its fields, a join's
//     argument is a collection the statement reads.
//   - ExpressionMethods' eq, eq_any and comparisons (expression_methods/global_expression_methods.rs) compare the
//     field their receiver is the handle of; BoolExpressionMethods' and and or combine conditions; JoinOnDsl's on
//     joins its receiver on a condition.
//   - RunQueryDsl's execute, load, get_result, get_results and first (query_dsl/mod.rs) run the statement.
//   - sql_query(text) (query_builder/functions.rs) is a statement written as text, run by its builder.
package diesel

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"diesel"}

const pkg = "diesel"

// Package is the diesel catalogue package.
var Package = &c.Package{ID: 318, Name: "diesel", Entries: entries(),
	Handles: []c.HandleRule{{Form: "{c}::table"}, {Form: "{c}::columns::{f}"}}}

func entries() []c.Entry {
	store := []model.LabelKind{model.LabelStore}
	role := func(rs ...c.OperandRole) c.Entry { return c.Entry{Labels: store, Roles: rs} }
	// a builder trait's method is provided by the trait and every type has it by a blanket impl: what the rule says
	// is what every implementation does (a call dispatched over the trait's implementations reads it too)
	contract := func(rs ...c.OperandRole) c.Entry { return c.Entry{Labels: store, Roles: rs, Contract: true} }
	recv := func(r model.EffectRole) c.OperandRole { return c.OperandRole{Role: r, At: c.Recv()} }
	arg := func(r model.EffectRole) c.OperandRole { return c.OperandRole{Role: r, At: c.Arg(0)} }
	var out []c.Entry
	fns := map[string]model.EffectRole{"insert_into": model.EffectBuildInsert, "replace_into": model.EffectBuildInsert,
		"insert_or_ignore_into": model.EffectBuildInsert, "update": model.EffectBuildUpdate, "delete": model.EffectBuildDelete}
	for _, n := range []string{"insert_into", "replace_into", "insert_or_ignore_into", "update", "delete"} {
		out = append(out, c.Rule(c.Fn(pkg, "query_builder::functions::"+n), role(arg(fns[n]))))
	}
	out = append(out, c.Rule(c.Fn(pkg, "query_builder::functions::sql_query"),
		c.Entry{Labels: store, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(0)}},
			Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(0))}}))
	const (
		dsl    = "query_dsl::QueryDsl"
		run    = "query_dsl::RunQueryDsl"
		expr   = "expression_methods::global_expression_methods::ExpressionMethods"
		text   = "expression_methods::text_expression_methods::TextExpressionMethods"
		boolx  = "expression_methods::bool_expression_methods::BoolExpressionMethods"
		upd    = "query_builder::update_statement::UpdateStatement"
		del    = "query_builder::delete_statement::DeleteStatement"
		ins    = "query_builder::insert_statement::IncompleteInsertStatement"
		insert = "query_builder::insert_statement::InsertStatement"
		upsert = "upsert::on_conflict_extension"
	)
	traits := map[string]bool{dsl: true, run: true, expr: true, text: true, boolx: true, "query_dsl::join_dsl::JoinOnDsl": true}
	of := func(recvType string, rs ...c.OperandRole) c.Entry {
		if traits[recvType] {
			return contract(rs...)
		}
		return role(rs...)
	}
	extend := func(recvType, m string, more ...c.OperandRole) {
		out = append(out, c.Rule(c.M(pkg, recvType, m), of(recvType, append([]c.OperandRole{recv(model.EffectBuildFrom)}, more...)...)))
	}
	for _, m := range []string{"filter", "or_filter"} {
		extend(dsl, m, arg(model.EffectBuildCondition))
	}
	extend(upd, "filter", arg(model.EffectBuildCondition))
	extend(del, "filter", arg(model.EffectBuildCondition))
	extend(del, "or_filter", arg(model.EffectBuildCondition))
	extend(dsl, "select", arg(model.EffectBuildSelect))
	for _, m := range []string{"order", "order_by", "then_order_by", "limit", "offset", "distinct", "count", "into_boxed", "find", "group_by"} {
		extend(dsl, m)
	}
	for _, m := range []string{"inner_join", "left_join", "left_outer_join"} {
		extend(dsl, m, arg(model.EffectBuildJoin))
	}
	extend(ins, "values", arg(model.EffectBuildWrite))
	extend(upd, "set", arg(model.EffectBuildWrite))
	extend(insert, "on_conflict")
	extend(insert, "on_conflict_do_nothing")
	extend(upsert+"::IncompleteOnConflict", "do_update")
	extend(upsert+"::IncompleteOnConflict", "do_nothing")
	extend(upsert+"::IncompleteDoUpdate", "set", arg(model.EffectBuildWrite))
	out = append(out, c.Rule(c.M(pkg, "query_dsl::join_dsl::JoinOnDsl", "on"),
		contract(recv(model.EffectBuildJoin), arg(model.EffectBuildCondition))))
	for _, m := range []string{"execute", "load", "get_result", "get_results", "first"} {
		out = append(out, c.Rule(c.M(pkg, run, m), contract(recv(model.EffectBuildRun))))
	}
	out = append(out, c.Rule(c.M(pkg, expr, "eq"), contract(recv(model.EffectKeyEqual))),
		c.Rule(c.M(pkg, expr, "eq_any"), contract(recv(model.EffectKeyIn))))
	for _, m := range []string{"ne", "ne_all", "gt", "ge", "lt", "le", "between", "not_between", "is_null", "is_not_null"} {
		out = append(out, c.Rule(c.M(pkg, expr, m), contract(recv(model.EffectKeyCompare))))
	}
	for _, m := range []string{"like", "not_like", "ilike", "not_ilike"} {
		out = append(out, c.Rule(c.M(pkg, text, m), contract(recv(model.EffectKeyCompare))))
	}
	for _, m := range []string{"and", "or"} {
		out = append(out, c.Rule(c.M(pkg, boolx, m), contract(recv(model.EffectBuildCondition), arg(model.EffectBuildCondition))))
	}
	return out
}
