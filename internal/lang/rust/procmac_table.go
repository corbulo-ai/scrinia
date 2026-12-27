package rust

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// declareID is the macro by which a Solana program states its own address.
const declareID = "declare_id"

// Third-party function-like procedural macros at item position: like the derives (deriveTable), a proc macro cannot
// run, so for the catalogue's crates the items one writes are stated here from its arguments, as
// declarations (impls carry their items' signatures, without bodies). Keyed by the package name of the crate the
// macro is named through and the macro's name.
var procMacroTable = map[[2]string]func(args []tt) (string, error){
	{"diesel", "table"}:           dieselTable,
	{"anchor-lang", declareID}:    programID("::anchor_lang::solana_program::pubkey::Pubkey"),
	{"solana-program", declareID}: programID("::solana_program::pubkey::Pubkey"),
}

// procMacroGlobs are the modules, beside those of the crate's paths, whose glob import brings a macro of procMacroTable: "" the
// crate's root.
var procMacroGlobs = map[string][]string{"anchor-lang": {"", "prelude"}, "solana-program": {""}}

// procMacro is the writer of the item-position invocation path names when it names a macro of procMacroTable: by a
// crate-qualified path, a use leaf of the scope naming it, or a #[macro_use] extern crate of the crate root.
func (w *walkCtx) procMacro(fe *fileExp, path string, parent int32) func([]tt) (string, error) {
	pkg := func(crate string) string {
		if id, ok := w.env.prelude[crate]; ok {
			crate = id
		}
		return w.p.packageName(crate)
	}
	if write := procMacroOf(path, w.usesOf(fe, parent), func() []useFact { return w.env.binds("") }, pkg); write != nil {
		return write
	}
	if strings.Contains(path, "::") {
		return nil
	}
	for _, c := range w.env.macroUseExterns {
		if f := procMacroTable[[2]string{pkg(c), path}]; f != nil {
			return f
		}
	}
	return nil
}

// procMacroOf is the writer of the invocation path names in a scope with the use leaves uses; root are those of the crate's root,
// and pkg names the package of a crate as the code names it.
func procMacroOf(path string, uses []useFact, root func() []useFact, pkg func(crate string) string) func([]tt) (string, error) {
	segs := strings.Split(path, "::")
	name := segs[len(segs)-1]
	if len(segs) == 2 && segs[0] == "crate" { // a macro the root imports is one of its names
		return procMacroOf(name, root(), root, pkg)
	}
	if len(segs) > 1 {
		first := segs[0]
		if first == "" && len(segs) > 2 {
			first = segs[1]
		}
		return procMacroTable[[2]string{pkg(first), name}]
	}
	for _, u := range uses {
		n := u.Alias
		if n == "" && len(u.Path) > 0 {
			n = u.Path[len(u.Path)-1]
		}
		if !u.Glob && n == name && len(u.Path) >= 2 {
			return procMacroTable[[2]string{pkg(u.Path[0]), u.Path[len(u.Path)-1]}]
		}
	}
	for _, u := range uses {
		if !u.Glob || len(u.Path) == 0 {
			continue
		}
		if of := pkg(u.Path[0]); slices.Contains(procMacroGlobs[of], strings.Join(u.Path[1:], "::")) {
			if f := procMacroTable[[2]string{of, name}]; f != nil {
				return f
			}
		}
	}
	return nil
}

// programID is declare_id! of anchor_lang (anchor-attribute-account id.rs) and solana_program (solana-sdk-macro): the address a
// program states of itself, a text in base 58 or an expression, as the static ID, and what reads it. pubkey is the type of an address.
func programID(pubkey string) func(args []tt) (string, error) {
	return func(args []tt) (string, error) {
		value := render(args)
		if len(args) == 0 {
			return "", errors.New("no address")
		}
		if text, ok := oneText(args); ok {
			b, ok := lang.Account(text)
			if !ok {
				return "", errors.New("a text that is no address")
			}
			digits := make([]string, len(b))
			for i, c := range b {
				digits[i] = strconv.Itoa(int(c))
			}
			value = pubkey + "::new_from_array([" + strings.Join(digits, ", ") + "])"
		}
		return "pub static ID: " + pubkey + " = " + value + ";\npub const ID_CONST: " + pubkey + " = " + value + ";\n" +
			"pub fn check_id(id: &" + pubkey + ") -> bool { id == &ID }\npub fn id() -> " + pubkey + " { ID }\npub const fn id_const() -> " + pubkey + " { ID_CONST }\n", nil
	}
}

// oneText is the text the arguments are, when they are one string literal.
func oneText(args []tt) (string, bool) {
	if len(args) != 1 || args[0].kind != tkLiteral {
		return "", false
	}
	text, err := stringLiteral(args[0].text)
	return text, err == nil
}

// dieselTable is diesel's table! (diesel_derives' table_proc): per table a module holding the table's unit struct,
// a unit struct per column, the dsl and columns modules, and the impls that make them a Table and its Columns (the
// SQL name of each in Column::NAME and the table's in QuerySource's name). Arguments:
// `[use …;]* ([#[attr]]* [schema.]name [(pk, …)] { ([#[attr]]* column -> Type,)* })*`.
func dieselTable(args []tt) (string, error) {
	var uses []string
	i := 0
	for i < len(args) && args[i].text == "use" {
		j := i
		for j < len(args) && args[j].text != ";" {
			j++
		}
		if j == len(args) {
			return "", fmt.Errorf("table!: a use without its semicolon")
		}
		uses = append(uses, render(args[i:j+1]))
		i = j + 1
	}
	if len(uses) == 0 {
		uses = []string{"use ::diesel::sql_types::*;"}
	}
	var b strings.Builder
	for i < len(args) {
		attrs, sqlName, next := dieselAttrs(args, i)
		i = next
		if i >= len(args) || args[i].kind != tkIdent {
			return "", fmt.Errorf("table!: a table without its name")
		}
		name := args[i].text
		i++
		if i+1 < len(args) && args[i].text == "." && args[i+1].kind == tkIdent { // schema.name
			name = args[i+1].text
			i += 2
		}
		pk := []string{"id"}
		if i < len(args) && args[i].kind == tkGroup && args[i].text == "(" {
			pk = pk[:0]
			for _, t := range args[i].kids {
				if t.kind == tkIdent {
					pk = append(pk, t.text)
				}
			}
			i++
		}
		if i >= len(args) || args[i].kind != tkGroup || args[i].text != "{" {
			return "", fmt.Errorf("table! %s: no column list", name)
		}
		cols, err := dieselColumns(args[i].kids)
		if err != nil {
			return "", fmt.Errorf("table! %s: %w", name, err)
		}
		i++
		if sqlName == "" {
			sqlName = name
		}
		writeDieselTable(&b, attrs, uses, name, sqlName, pk, cols)
	}
	return b.String(), nil
}

// dieselColumn is one column of a table! invocation.
type dieselColumn struct {
	name, sqlName, sqlType string
}

// dieselAttrs reads the outer attributes at i: their text but #[sql_name = "…"], which names the SQL identifier.
func dieselAttrs(ts []tt, i int) (attrs []string, sqlName string, next int) {
	for i+1 < len(ts) && ts[i].text == "#" && ts[i+1].kind == tkGroup && ts[i+1].text == "[" {
		k := ts[i+1].kids
		if len(k) == 3 && k[0].text == "sql_name" && k[1].text == "=" && k[2].kind == tkLiteral {
			sqlName = strings.Trim(k[2].text, `"`)
		} else {
			attrs = append(attrs, render(ts[i:i+2]))
		}
		i += 2
	}
	return attrs, sqlName, i
}

// dieselColumns reads a table's column list: `[#[attr]]* name -> Type,` (the type's commas are inside its <…>).
func dieselColumns(ts []tt) ([]dieselColumn, error) {
	var out []dieselColumn
	i := 0
	for i < len(ts) {
		_, sqlName, next := dieselAttrs(ts, i)
		i = next
		if i+1 >= len(ts) || ts[i].kind != tkIdent || ts[i+1].text != "->" {
			return nil, fmt.Errorf("a column without `name ->`")
		}
		c := dieselColumn{name: ts[i].text, sqlName: sqlName}
		if c.sqlName == "" {
			c.sqlName = strings.TrimPrefix(c.name, "r#")
		}
		i += 2
		depth, j := 0, i
		for ; j < len(ts); j++ {
			t := ts[j].text
			if ts[j].kind == tkPunct {
				depth += strings.Count(t, "<") - strings.Count(t, ">")
			}
			if t == "," && depth == 0 {
				break
			}
		}
		if j == i {
			return nil, fmt.Errorf("column %s without its type", c.name)
		}
		c.sqlType = render(ts[i:j])
		out = append(out, c)
		i = j + 1
	}
	return out, nil
}

// writeDieselTable writes one table's module (diesel_derives' table.rs, its items without bodies).
func writeDieselTable(b *strings.Builder, attrs, uses []string, name, sqlName string, pk []string, cols []dieselColumn) {
	var names, types []string
	for _, c := range cols {
		names = append(names, c.name)
		types = append(types, c.sqlType)
	}
	tuple := func(xs []string) string { return "(" + strings.Join(xs, ", ") + ",)" }
	pkType := pk[0]
	if len(pk) > 1 {
		pkType = tuple(pk)
	}
	fmt.Fprintf(b, "%s\n#[allow(unused_imports, dead_code, non_camel_case_types, non_upper_case_globals)]\npub mod %s {\n", strings.Join(attrs, "\n"), name)
	fmt.Fprintf(b, "%s\npub use self::columns::*;\n", strings.Join(uses, "\n"))
	fmt.Fprintf(b, "pub mod dsl { pub use super::columns::*; pub use super::table as %s; }\n", name)
	fmt.Fprintf(b, "pub type AllColumns = %s;\npub const all_columns: AllColumns = %s;\n", tuple(names), tuple(names))
	b.WriteString("#[derive(Debug, Clone, Copy, Default)]\npub struct table;\n")
	b.WriteString("impl table { pub fn star(&self) -> columns::star; }\n")
	fmt.Fprintf(b, "pub type SqlType = %s;\n", tuple(types))
	fmt.Fprintf(b, "impl ::diesel::QuerySource for table { type FromClause = ::diesel::internal::table_macro::StaticQueryFragmentInstance<table>; "+
		"type DefaultSelection = <Self as ::diesel::Table>::AllColumns; fn from_clause(&self) -> Self::FromClause; "+
		"fn default_selection(&self) -> Self::DefaultSelection; }\n")
	fmt.Fprintf(b, "impl ::diesel::internal::table_macro::StaticQueryFragment for table { type Component = ::diesel::internal::table_macro::Identifier<'static>; "+
		"const STATIC_COMPONENT: &'static Self::Component = &::diesel::internal::table_macro::Identifier(%q); }\n", sqlName)
	fmt.Fprintf(b, "impl ::diesel::Table for table { type PrimaryKey = %s; type AllColumns = AllColumns; "+
		"fn primary_key(&self) -> Self::PrimaryKey; fn all_columns() -> Self::AllColumns; }\n", pkType)
	b.WriteString("impl ::diesel::associations::HasTable for table { type Table = table; fn table() -> Self::Table; }\n")
	b.WriteString("impl ::diesel::query_builder::AsQuery for table { type SqlType = SqlType; " +
		"type Query = ::diesel::internal::table_macro::SelectStatement<::diesel::internal::table_macro::FromClause<Self>>; " +
		"fn as_query(self) -> Self::Query; }\n")
	b.WriteString("impl ::diesel::query_builder::IntoUpdateTarget for table { " +
		"type WhereClause = <<Self as ::diesel::query_builder::AsQuery>::Query as ::diesel::query_builder::IntoUpdateTarget>::WhereClause; " +
		"fn into_update_target(self) -> ::diesel::query_builder::UpdateTarget<Self::Table, Self::WhereClause>; }\n")
	b.WriteString("pub mod columns {\n")
	fmt.Fprintf(b, "%s\nuse super::table;\n", strings.Join(uses, "\n"))
	b.WriteString("#[derive(Debug, Clone, Copy, Default)]\npub struct star;\n")
	for _, c := range cols {
		fmt.Fprintf(b, "#[derive(Debug, Clone, Copy, Default)]\npub struct %s;\n", c.name)
		fmt.Fprintf(b, "impl ::diesel::expression::Expression for %s { type SqlType = %s; }\n", c.name, c.sqlType)
		fmt.Fprintf(b, "impl ::diesel::query_source::Column for %s { type Table = super::table; const NAME: &'static str = %q; }\n", c.name, c.sqlName)
		fmt.Fprintf(b, "impl ::diesel::SelectableExpression<super::table> for %s {}\n", c.name)
		fmt.Fprintf(b, "impl<QS> ::diesel::AppearsOnTable<QS> for %s where QS: ::diesel::query_source::AppearsInFromClause<super::table, "+
			"Count = ::diesel::query_source::Once> {}\n", c.name)
		fmt.Fprintf(b, "impl ::diesel::expression::ValidGrouping<()> for %s { type IsAggregate = ::diesel::expression::is_aggregate::No; }\n", c.name)
	}
	b.WriteString("}\n}\n")
}
