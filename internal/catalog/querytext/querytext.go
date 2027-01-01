// Package querytext is the catalogue of the library calls that are given the text of a query, or a piece of one: which argument is the text,
// and which are the values that are bound to it. A text that is put together with a value lets whoever gives the value say what the query
// does; a bound value does not.
//
// Each rule stands beside what is read of the library itself (catalog.Entry, Beside). One that sends a statement has the effect Store. A
// builder sends nothing by what it is given: its pieces (EffectQueryPart) have the role and no effect. Where a parameter takes a text or something
// else, a map of columns or a struct, the role holds for a text alone: the library quotes the rest itself.
package querytext

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"gorm", "squirrel", "jmoiron"}

// Go are the rules for Go.
var Go = &c.Package{ID: 385, Name: "querytext", Entries: inGo()}

// sends is the rule of a callee that sends the statement at argument query, with the values from argument query+1 on: many, as many as the
// statement has places; else one that holds them all.
func sends(callee c.Callee, query uint8, many bool, source string) c.Entry {
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelStore}, Beside: true, RolesVariadic: many, Source: source,
		Roles:  []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(query)}, {Role: model.EffectQueryParam, At: c.Arg(query + 1)}},
		Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(query))}})
}

// prepares is the rule of a callee that hands the statement at argument query to the store, to be run later.
func prepares(callee c.Callee, query uint8, source string) c.Entry {
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelStore}, Beside: true, Source: source,
		Roles: []c.OperandRole{{Role: model.EffectQuery, At: c.Arg(query)}}, Access: []c.Access{c.ByStatement(model.LabelStore, c.Arg(query))}})
}

// piece is the rule of a builder's callee whose argument at is a piece of the query where it is a text, with the values bound to it after it.
func piece(callee c.Callee, at uint8, source string) c.Entry {
	text := *c.Arity(c.Arg(at), c.FormText)
	return c.Rule(callee, c.Entry{Beside: true, RolesVariadic: true, Source: source, Roles: []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(at), If: []c.Condition{text}},
		{Role: model.EffectQueryParam, At: c.Arg(at + 1), If: []c.Condition{text}}}})
}

// pieces is the rule of a builder's callee each of whose arguments is a piece of the query.
func pieces(callee c.Callee, source string) c.Entry {
	return c.Rule(callee, c.Entry{Beside: true, RolesVariadic: true, Source: source, Roles: []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(0)}}})
}

func inGo() []c.Entry {
	var out []c.Entry
	const sqlx, sqlxSource = "github.com/jmoiron/sqlx", "sqlx 1.4.0 sqlx.go:301-499, 663-722; sqlx_context.go:55-371; named.go:441, 452; named_context.go:116, 127"
	for _, recv := range []string{"DB", "Tx", "Conn"} {
		m := func(name string) c.Callee { return c.M(sqlx, recv, name) }
		for _, name := range []string{"Queryx", "QueryRowx", "MustExec"} {
			out = append(out, sends(m(name), 0, true, sqlxSource), sends(m(name+"Context"), 1, true, sqlxSource))
		}
		for _, name := range []string{"Get", "Select"} { // the destination comes first
			out = append(out, sends(m(name), 1, true, sqlxSource), sends(m(name+"Context"), 2, true, sqlxSource))
		}
		for _, name := range []string{"NamedQuery", "NamedExec"} {
			out = append(out, sends(m(name), 0, false, sqlxSource), sends(m(name+"Context"), 1, false, sqlxSource))
		}
		for _, name := range []string{"Preparex", "PrepareNamed"} {
			out = append(out, prepares(m(name), 0, sqlxSource), prepares(m(name+"Context"), 1, sqlxSource))
		}
	}
	// the functions take what they run on first, or after the context
	f := func(name string) c.Callee { return c.Fn(sqlx, name) }
	for _, name := range []string{"Get", "Select"} {
		out = append(out, sends(f(name), 2, true, sqlxSource), sends(f(name+"Context"), 3, true, sqlxSource))
	}
	out = append(out, sends(f("MustExec"), 1, true, sqlxSource), sends(f("MustExecContext"), 2, true, sqlxSource),
		prepares(f("Preparex"), 1, sqlxSource), prepares(f("PreparexContext"), 2, sqlxSource))
	for _, name := range []string{"NamedQuery", "NamedExec"} {
		out = append(out, sends(f(name), 1, false, sqlxSource), sends(f(name+"Context"), 2, false, sqlxSource))
	}

	const gorm, gormSource = "gorm.io/gorm", "gorm 1.31.1 chainable_api.go:64-313, 461; finisher_api.go:556, 769"
	for _, name := range []string{"Raw", "Exec"} {
		out = append(out, sends(c.M(gorm, "DB", name), 0, true, gormSource))
	}
	for _, name := range []string{"Where", "Not", "Or", "Having", "Joins", "InnerJoins", "Select", "Table", "Order", "Group", "Distinct"} {
		out = append(out, piece(c.M(gorm, "DB", name), 0, gormSource))
	}
	out = append(out, c.Rule(c.M(gorm, "DB", "Pluck"), c.Entry{Beside: true, Source: gormSource, Roles: []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(0)}}}))

	const squirrelSource = "mattermost/squirrel 0.5.0 expr.go:27; statement.go:9-47; select.go:237-389; update.go:210-289; delete.go:158-236; insert.go:230-260"
	for _, pkg := range []string{"github.com/mattermost/squirrel", "github.com/Masterminds/squirrel"} {
		out = append(out, piece(c.Fn(pkg, "Expr"), 0, squirrelSource), pieces(c.Fn(pkg, "Select"), squirrelSource), pieces(c.M(pkg, "StatementBuilderType", "Select"), squirrelSource),
			piece(c.M(pkg, "StatementBuilderType", "Where"), 0, squirrelSource))
		for _, b := range []string{"SelectBuilder", "UpdateBuilder", "DeleteBuilder", "InsertBuilder"} {
			for _, name := range []string{"Where", "Having", "Join", "LeftJoin", "RightJoin", "InnerJoin", "CrossJoin", "JoinClause", "OrderByClause", "Prefix", "Suffix", "Column"} {
				if methods[b][name] {
					out = append(out, piece(c.M(pkg, b, name), 0, squirrelSource))
				}
			}
			for _, name := range []string{"Columns", "From", "GroupBy", "OrderBy", "Options"} {
				if methods[b][name] {
					out = append(out, pieces(c.M(pkg, b, name), squirrelSource))
				}
			}
		}
	}

	for _, pkg := range []string{"github.com/go-ldap/ldap/v3", "github.com/mattermost/ldap"} {
		out = append(out, c.Rule(c.Fn(pkg, "NewSearchRequest"), c.Entry{Beside: true, Source: "mattermost/ldap search.go:279 NewSearchRequest(BaseDN, …, Filter, Attributes, Controls)",
			Roles: []c.OperandRole{{Role: model.EffectQueryPart, At: c.Arg(6)}}}))
	}
	return out
}

// methods are the methods of squirrel's builders that take a piece of the query.
var methods = map[string]map[string]bool{
	"SelectBuilder": set("Where", "Having", "Join", "LeftJoin", "RightJoin", "InnerJoin", "CrossJoin", "JoinClause", "OrderByClause", "Prefix", "Suffix", "Column",
		"Columns", "From", "GroupBy", "OrderBy", "Options"),
	"UpdateBuilder": set("Where", "Prefix", "Suffix", "From", "OrderBy"),
	"DeleteBuilder": set("Where", "Join", "LeftJoin", "RightJoin", "InnerJoin", "CrossJoin", "JoinClause", "Prefix", "Suffix", "From", "OrderBy"),
	"InsertBuilder": set("Prefix", "Suffix", "Columns", "Options"),
}

func set(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}
