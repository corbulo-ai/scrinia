// Package activerecord is the catalogue of the calls on Active Record's models, relations and records that send a
// statement. lang/ruby (records.go) writes the statement the call sends onto it as two keyword arguments no Ruby program
// can write: its text, and the values of its parameters ($1, $2, …) in order. A call without them sends one that isn't
// known. What the library runs of the record's class beside the statement (callbacks.go there) it passes in the same way, or,
// where the class isn't known, that it isn't.
package activerecord

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"activerecord"}

const source = "Rails 8.0 activerecord querying.rb, relation.rb, relation/query_methods.rb, relation/calculations.rb, persistence.rb, " +
	"associations.rb, model_schema.rb (compute_table_name)"

// Package is the Active Record catalogue package.
var Package = &c.Package{ID: 364, Name: "activerecord", Entries: entries()}

// Querying are the methods of a model's class and of a relation that read or change rows.
var Querying = []string{"find", "find_by", "find_by!", "find_by_id", "first", "first!", "last", "last!", "take", "take!", "pluck", "pick", "ids",
	"count", "sum", "maximum", "minimum", "average", "exists?", "find_each", "find_in_batches", "in_batches", "sole", "find_sole_by",
	"find_or_initialize_by", "any?", "none?", "many?", "empty?", "size", "to_a", "load", "each", "map", "create", "create!", "insert",
	"insert!", "insert_all", "insert_all!", "upsert", "upsert_all", "find_or_create_by", "find_or_create_by!", "create_or_find_by",
	"create_or_find_by!", "update_all", "touch_all", "update_counters", "delete_all", "destroy_all", "delete_by", "destroy_by"}

// Making are the methods that make a relation, whose query is sent where it is read. The last call of a chain that is used as
// a value stands for that; the ones before it lang/ruby names by the module that defines them, ActiveRecord::QueryMethods:
// they only make the next relation and send nothing.
var Making = []string{"where", "not", "all", "order", "reorder", "limit", "offset", "includes", "preload", "eager_load", "select", "distinct",
	"lock", "readonly", "references", "strict_loading", "reverse_order", "in_order_of", "optimizer_hints", "annotate", "extending", "create_with",
	"joins", "left_joins", "left_outer_joins", "group", "having", "or", "merge", "from", "unscope", "rewhere", "with", "and", "invert_where",
	"unscoped", "only", "except"}

// Saving are the methods of a record that change its own row.
var Saving = []string{"save", "save!", "update", "update!", "update_columns", "update_column", "update_attribute", "update_attribute!", "touch",
	"increment!", "decrement!", "toggle!", "destroy", "destroy!", "delete"}

// pieces are the methods whose first argument, where it is a text, goes into the query as it is written, with the values bound to it after it.
// order and pluck refuse a text that is more than a column since Rails 6.1, unless Arel.sql made it: what makes it is a piece then, and the
// text that they are given is one all the same.
var pieces = map[string]bool{"where": true, "not": true, "having": true, "rewhere": true, "order": true, "reorder": true, "group": true, "joins": true,
	"left_joins": true, "left_outer_joins": true, "select": true, "from": true, "pluck": true, "pick": true, "update_all": true, "delete_by": true,
	"destroy_by": true, "find_by": true, "find_by!": true, "exists?": true, "lock": true}

// piece are the roles of the arguments of method name that its caller wrote; none where it takes no text. A hash or a list of columns is no text: the
// library quotes it. A text that is put together is an object of Ruby's String, whose type does not say that it is a text, so the rule names what is
// none instead. A symbol is kept as a text is, and counts as one. Argument 0 is the block; the text is the first of the variadic parameter that follows
// it, and every argument after the text is a value bound to it.
func piece(name string) []c.OperandRole {
	if !pieces[name] {
		return nil
	}
	text := []c.Condition{*c.Arity(c.Arg(1), c.FormNotList)}
	return []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(1), If: text}, {Role: model.EffectQueryParam, At: c.Arg(2), If: text}}
}

// statements are the calls that are given a statement as it is: of a model (querying.rb:51, 59, 109 find_by_sql(sql, binds), count_by_sql(sql)), and of a
// connection (connection_adapters/abstract/database_statements.rb:69-212), whose binds come after a name for the log. Arel.sql (arel.rb:52) makes a
// piece of a query of a text and the values bound to it. The gem is not read here: the lines are those the ticket on the role Query cites.
func statements() []c.Entry {
	const source = "activerecord 8.0.5.2 querying.rb:51, 59, 109; connection_adapters/abstract/database_statements.rb:69-212; arel.rb:52"
	send := func(owner, name string, binds uint8) c.Entry {
		e := c.Entry{Source: source, Labels: []model.LabelKind{model.LabelStore}, Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(1)}},
			Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(1))}}
		if binds > 0 {
			e.Roles = append(e.Roles, c.OperandRole{Role: model.EffectQueryParam, At: c.Arg(binds)})
		}
		return c.Rule(c.M("ruby", owner, name), e)
	}
	var out []c.Entry
	for _, name := range []string{"find_by_sql", "async_find_by_sql"} {
		out = append(out, send("#<Class:ActiveRecord::Base>", name, 2))
	}
	out = append(out, send("#<Class:ActiveRecord::Base>", "count_by_sql", 0), send(Connection, "execute", 0))
	for _, name := range []string{"exec_query", "exec_insert", "exec_update", "exec_delete", "select_all", "select_one", "select_value", "select_values", "select_rows",
		"insert", "update", "delete"} {
		out = append(out, send(Connection, name, 3))
	}
	return append(out, c.Rule(c.M("ruby", "#<Class:Arel>", "sql"), c.Entry{Source: source, RolesVariadic: true,
		Roles:   []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(1)}, {Role: model.EffectQueryParam, At: c.Arg(2)}},
		Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Flows: []c.Flow{{From: c.Arg(1), To: c.Res(0), How: c.HowDerived}}}}))
}

// Connection is the class of a model's connection, as lang/ruby names what connection gives.
const Connection = "ActiveRecord::ConnectionAdapters::AbstractAdapter"

func entries() []c.Entry {
	text, values := c.Named(200, "sends statement"), c.Named(201, "sends values") // no call passes 200 arguments
	// a block, which is argument 0 and no other, runs before the call returns: once for each row it is given, or for the row that is
	// made; what follows it is the variadic parameter
	runs := []c.Callback{{Function: c.Arg(0), When: c.WhenEach, Params: []c.Passed{{Kind: c.PassMade}, {Kind: c.PassMade}}}}
	// and what the record's class has for its load, its checks and its change (lang/ruby callbacks.go): each a method of the class
	for i, name := range []string{"runs first", "runs second", "runs third"} {
		runs = append(runs, c.Callback{Function: c.Named(uint8(202+i), name), When: c.WhenNow, Params: []c.Passed{{Kind: c.PassMade}}})
	}
	var out []c.Entry
	add := func(owner string, names []string) {
		for _, name := range names {
			out = append(out, c.Rule(c.M("ruby", owner, name), c.Entry{Source: source, Labels: []model.LabelKind{model.LabelStore},
				Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}, Callbacks: runs, Invokes: []c.Endpoint{c.Named(205, "runs of a class not known")}},
				Roles:   append([]c.OperandRole{{Role: model.EffectQuery, At: text}, {Role: model.EffectQueryParam, At: values}}, piece(name)...), RolesVariadic: pieces[name],
				RolesComplete: true, Access: []c.Access{c.ByStatement(model.LabelStore, text)}}))
		}
	}
	add("#<Class:ActiveRecord::Base>", Querying)
	add("ActiveRecord::Relation", Querying)
	add("#<Class:ActiveRecord::Base>", Making)
	add("ActiveRecord::Relation", Making)
	add("ActiveRecord::Base", Saving)
	for _, name := range Making {
		out = append(out, c.Rule(c.M("ruby", "ActiveRecord::QueryMethods", name), c.Entry{Source: source, Roles: piece(name), RolesVariadic: pieces[name], Summary: &c.Summary{Params: 2, Variadic: true,
			NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Flows: []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}}}}))
	}
	return append(out, statements()...)
}
