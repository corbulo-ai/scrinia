package gql_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// chainFiles is a module of three functions: H calls G, and G calls F.
var chainFiles = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.22\n",
	"m.go":   "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n\n// G calls F.\nfunc G() int { return F(1) }\n\n// H calls G.\nfunc H() int { return G() }\n",
}

// answered is what doc answers on pin, in a session of its own, with how many queries it asked of the reader.
func answered(t *testing.T, pin *held.Pin, doc string, f gql.Format) (string, int) {
	t.Helper()
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	roles, err := gql.NewCallRoleTable(nil, withheld.Options{{Programs: []string{"forge"}, Flags: []string{"--private-key"}}}) // programs are refused without it: what of a command is a secret is then not known
	require.NoError(t, err)
	rd := &countingReader{Reader: pin.Internal().Reader}
	out, err := gql.Run(context.Background(), gql.Config{Reader: rd, Session: sess, CallRoles: roles}, doc, f)
	require.NoError(t, err, "%s: %s", doc, out)
	return out, rd.queries
}

// TestRun_variables: an argument given by a variable narrows by the variable's default. By hand from chainFiles, which has three functions: one is
// named F, one calls F, two call F or G. A variable that needs no value and has none is as if its argument were not written.
func TestRun_variables(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	for doc, total := range map[string]int{
		`query ($n: String = "F") { functions(named: $n) { total } }`:                                         1,
		`query ($n: String! = "F") { functions(named: $n) { total } }`:                                        1,
		`query ($n: String) { functions(named: $n) { total } }`:                                               3,
		`query ($n: String = null) { functions(named: $n) { total } }`:                                        3,
		`query ($f: String! = "example.com/m.F") { functions(calls: [$f]) { total } }`:                        1,
		`query ($f: String! = "example.com/m.F") { functions(calls: [$f, "example.com/m.G"]) { total } }`:     2,
		`query ($fs: [String!] = ["example.com/m.F", "example.com/m.G"]) { functions(calls: $fs) { total } }`: 2,
		`query ($fs: [String!] = "example.com/m.F") { functions(calls: $fs) { total } }`:                      1,
		`query ($n: String = "F") { ...x } fragment x on Query { functions(named: $n) { total } }`:            1,
		`query ($n: String = "F", $m: String = "nothing") { functions(named: $n, in: $m) { total } }`:         0,
	} {
		out, _ := answered(t, pin, doc, gql.JSON)
		require.Equal(t, fmt.Sprintf(`{"data":{"functions":{"total":%d}}}`, total), out, doc)
	}
	// the text writes the question as it was answered
	out, _ := answered(t, pin, `query ($n: String = "F") { functions(named: $n) { total } }`, gql.Text)
	require.Contains(t, out, `functions(named: "F")`)
}

// TestRun_variableWithoutAValue: a document is sent without values, so a variable that needs one and has no default refuses the document, by its name.
func TestRun_variableWithoutAValue(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	for doc, names := range map[string][]string{
		`query ($n: String!) { functions(named: $n) { total } }`:                           {`"$n"`},
		`query ($n: String!, $in: String!) { functions(named: $n, in: $in) { total } }`:    {`"$n"`, `"$in"`},
		`query ($yes: Boolean!) { functions { total complete @include(if: $yes) } }`:       {`"$yes"`},
		`query ($n: String! = null) { functions(named: $n) { total } }`:                    {`null`},
		`query ($yes: Boolean = null) { functions { total complete @include(if: $yes) } }`: {`"$yes"`},
		`query ($a: String = "F") { functions { total } }`:                                 {`"$a"`},
	} {
		var stats gql.Stats
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Stats: &stats}, doc, gql.JSON)
		require.ErrorIs(t, err, gql.ErrInvalid, doc)
		require.Equal(t, gql.Stats{}, stats, "nothing of it was answered")
		require.NotContains(t, out, `"total"`, doc)
		for _, name := range names {
			require.Contains(t, strings.ReplaceAll(out, `\"`, `"`), name, doc)
		}
	}
}

// TestLoadDocument_arguments: an argument whose variable has no value is not there, or has the schema's default; one given null is there, and null.
func TestLoadDocument_arguments(t *testing.T) {
	t.Parallel()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	rows := func(doc string) map[string]any {
		d, errs := gql.LoadDocument(schema, doc)
		require.Empty(t, errs, doc)
		list := d.Operations[0].SelectionSet[0].(*ast.Field)
		return list.SelectionSet[0].(*ast.Field).ArgumentMap(nil)
	}
	require.Equal(t, map[string]any{"first": int64(20)}, rows(`query ($a: String) { functions { rows(after: $a) { name } } }`))
	require.Equal(t, map[string]any{"first": int64(20), "after": nil}, rows(`query ($a: String = null) { functions { rows(after: $a) { name } } }`))
	require.Equal(t, map[string]any{"first": int64(20), "after": "1"}, rows(`query ($a: String = "1") { functions { rows(after: $a) { name } } }`))
	require.Equal(t, map[string]any{"first": int64(20)}, rows(`query ($n: Int) { functions { rows(first: $n) { name } } }`))
	require.Equal(t, map[string]any{"first": nil}, rows(`query ($n: Int = null) { functions { rows(first: $n) { name } } }`))

	// a member of an object is left out like an argument
	kept := func(variables string) any {
		d, errs := gql.LoadDocument(schema, `query (`+variables+`) { function(name: "F") { function { flow(keep: { callee: [$c], field: $f }) { __typename } } } }`)
		require.Empty(t, errs, variables)
		function := d.Operations[0].SelectionSet[0].(*ast.Field).SelectionSet[0].(*ast.Field)
		return function.SelectionSet[0].(*ast.Field).ArgumentMap(nil)["keep"]
	}
	require.Equal(t, map[string]any{"callee": []any{"F"}}, kept(`$c: String! = "F", $f: [String!]`))
	require.Equal(t, map[string]any{"callee": []any{"F"}, "field": nil}, kept(`$c: String! = "F", $f: [String!] = null`))
}

// TestRun_leftOut: a document with a field, an inline fragment or a spread that @include or @skip leaves out answers what the document without it
// answers, as JSON and as text, and asks no more of the reader.
func TestRun_leftOut(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	const plain, whole = `{ functions { total } }`, `{ functions { total complete } }`
	const named, callers = `{ functions { rows { name } } }`, `{ functions { rows { name callers { total } } } }`
	answered(t, pin, callers, gql.JSON) // what is kept for as long as the graph is held (memberCalls) is there for every document below
	for _, c := range []struct{ doc, as string }{
		{`{ functions { total complete @include(if: false) } }`, plain},
		{`{ functions { total complete @skip(if: true) } }`, plain},
		{`{ functions { total complete @include(if: true) } }`, whole},
		{`{ functions { total complete @skip(if: false) } }`, whole},
		{`{ functions { total complete @skip(if: true) @include(if: true) } }`, plain},
		{`{ functions { total complete @skip(if: false) @include(if: false) } }`, plain},
		{`{ functions { total complete @skip(if: false) @include(if: true) } }`, whole},
		{`query ($no: Boolean = false) { functions { total complete @include(if: $no) } }`, plain},
		{`query ($no: Boolean = false) { functions { total complete @skip(if: $no) } }`, whole},
		{`query ($yes: Boolean! = true) { functions { total complete @skip(if: $yes) } }`, plain},
		{`query ($yes: Boolean! = true) { functions { total complete @include(if: $yes) } }`, whole},
		{`{ functions { total ... @include(if: false) { complete } } }`, plain},
		{`{ functions { total ... on FunctionList @skip(if: true) { complete } } }`, plain},
		{`{ functions { total ... @include(if: true) { complete } } }`, whole},
		{`{ functions { total ...x @include(if: false) } } fragment x on FunctionList { complete }`, plain},
		{`{ functions { total ...x @skip(if: false) } } fragment x on FunctionList { complete }`, whole},
		{`{ functions { total ...x } } fragment x on FunctionList { complete @skip(if: true) }`, plain},
		{`{ functions { total } files @include(if: false) { rows { path } } }`, plain},
		{`{ functions { total complete complete @include(if: false) } }`, whole}, // asked beside it
		{`{ functions { rows { name callers @include(if: false) { total } } } }`, named},
		{`{ functions { rows { name callers @skip(if: false) { total } } } }`, callers},
	} {
		for _, f := range []gql.Format{gql.JSON, gql.Text} {
			got, asked := answered(t, pin, c.doc, f)
			want, needed := answered(t, pin, c.as, f)
			require.Equal(t, want, got, c.doc)
			require.Equal(t, needed, asked, "the reader's queries of %s", c.doc)
		}
	}
	// what is left out was worth a query, or the counts above say nothing
	_, without := answered(t, pin, named, gql.JSON)
	_, with := answered(t, pin, callers, gql.JSON)
	require.Greater(t, with, without)

	out, _ := answered(t, pin, `{ functions { total complete @include(if: false) } }`, gql.JSON)
	require.Equal(t, `{"data":{"functions":{"total":3}}}`, out)
	out, _ = answered(t, pin, `{ programs { total complete @include(if: false) } }`, gql.JSON)
	require.Equal(t, `{"data":{"programs":{"total":0}}}`, out)
	out, _ = answered(t, pin, `{ functions { total @skip(if: true) } }`, gql.JSON)
	require.Equal(t, `{"data":{"functions":{}}}`, out)
	// a text's list says how many rows it has and whether they are all, whatever the document asks of it
	out, _ = answered(t, pin, `{ functions { total complete @include(if: false) } }`, gql.Text)
	require.Contains(t, out, "· 3 · complete")
}

// TestRun_statsOfWhatIsLeftOut: a root field that is left out is not among those the document asked.
func TestRun_statsOfWhatIsLeftOut(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	var stats gql.Stats
	_, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Stats: &stats}, `{ functions { total } files @skip(if: true) { total } }`, gql.JSON)
	require.NoError(t, err)
	require.Equal(t, []string{"functions"}, stats.Fields)
}

// TestRun_mergedSelections: what a document selects of one object in several places is one selection: the object has all of it, each name where it
// first stands, and its question is asked once. By hand from chainFiles: three functions, F without a call and G calling F at m.go:7.
func TestRun_mergedSelections(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	const whole = `{ functions { total complete } }`
	const deep = `{ functions(named: "G") { total rows { name ops(op: [Call]) { total rows { place op } } } } }`
	for _, c := range []struct{ doc, as string }{
		{`{ functions { total } functions { complete } }`, whole},
		{`{ functions { total } ...x } fragment x on Query { functions { complete } }`, whole},
		{`{ ...x functions { complete } } fragment x on Query { functions { total } }`, whole},
		{`{ functions { total ...x } ... { functions { ...x } } } fragment x on FunctionList { complete total }`, whole},
		{`{ functions { total total } functions { complete total } }`, whole},
		{`{ functions { total } functions { complete @include(if: true) gaps @include(if: false) { read } } }`, whole},
		{`query ($n: String = "G") { l: functions(named: $n) { total } l: functions(named: $n) { complete } }`, `{ l: functions(named: "G") { total complete } }`},
		{`{ l: functions(calls: ["m.F"], in: "m.go") { total } l: functions(in: "m.go", calls: ["m.F"]) { complete } }`,
			`{ l: functions(calls: ["m.F"], in: "m.go") { total complete } }`},
		// at every depth, in the document and through a fragment
		{`{ functions(named: "G") { total rows { name ops(op: [Call]) { total } } } functions(named: "G") { rows { ops(op: [Call]) { rows { place } } } }
			functions(named: "G") { rows { ops(op: [Call]) { rows { op } } } } }`, deep},
		{`{ functions(named: "G") { total rows { name ...x ops(op: [Call]) { rows { place } } } rows { ...y } } }
			fragment x on Function { ops(op: [Call]) { total } } fragment y on Function { ops(op: [Call]) { rows { op } } }`, deep},
	} {
		for _, f := range []gql.Format{gql.JSON, gql.Text} {
			got, asked := answered(t, pin, c.doc, f)
			want, needed := answered(t, pin, c.as, f)
			require.Equal(t, want, got, c.doc)
			require.Equal(t, needed, asked, "the reader's queries of %s", c.doc)
		}
	}
	out, _ := answered(t, pin, `{ functions { total } functions { complete } }`, gql.JSON)
	require.Equal(t, `{"data":{"functions":{"total":3,"complete":true}}}`, out)
	out, _ = answered(t, pin, deep, gql.JSON)
	require.Contains(t, out, `"ops":{"total":1,"rows":[{"place":"m.go:7","op":"Call"}]}`)

	// an alias keeps two selections of one field apart
	out, _ = answered(t, pin, `{ functions { total } again: functions { complete } }`, gql.JSON)
	require.Equal(t, `{"data":{"functions":{"total":3},"again":{"complete":true}}}`, out)

	// a fragment spread in two places has in each what that place adds, and no more
	out, _ = answered(t, pin, `{ f: functions(named: "F") { ...x rows { place } } g: functions(named: "G") { ...x } } fragment x on FunctionList { rows { name } }`, gql.JSON)
	require.Equal(t, `{"data":{"f":{"rows":[{"name":"example.com/m.F","place":"m.go:4"}]},"g":{"rows":[{"name":"example.com/m.G"}]}}}`, out)
}

// TestLoadDocument_differingArguments: one name for two questions is refused, also where they differ only within a list or an object, which the
// validator's rule does not look into.
func TestLoadDocument_differingArguments(t *testing.T) {
	t.Parallel()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	flow := func(a, b string) string {
		return `{ function(name: "F") { function { flow(keep: ` + a + `) { total: __typename } flow(keep: ` + b + `) { complete } } } }`
	}
	for _, doc := range []string{
		`{ functions(named: "F") { total } functions(named: "G") { complete } }`,
		`{ functions(named: "F") { total } functions { complete } }`,
		`{ functions(calls: ["a"]) { total } functions(calls: ["b"]) { complete } }`,
		`{ functions(calls: ["a"]) { total } ...x } fragment x on Query { functions(calls: ["a", "b"]) { complete } }`,
		`query ($a: String! = "a", $b: String! = "b") { functions(calls: [$a]) { total } functions(calls: [$b]) { complete } }`,
		flow(`{ callee: ["a"] }`, `{ callee: ["b"] }`),
		flow(`{ callee: ["a"] }`, `{ field: ["a"] }`),
	} {
		_, errs := gql.LoadDocument(schema, doc)
		require.NotEmpty(t, errs, doc)
		require.Contains(t, errs.Error(), "differing arguments", doc)
	}
	_, errs := gql.LoadDocument(schema, flow(`{ callee: ["a"], field: ["b"] }`, `{ field: ["b"], callee: ["a"] }`))
	require.Empty(t, errs)
}

// TestLoadDocument_fragmentsWithinFragments: what fragments select under many names is made once, so a short document that names very much is loaded
// at once: each of 40 fragments spreads the next one under two names.
func TestLoadDocument_fragmentsWithinFragments(t *testing.T) {
	t.Parallel()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	var doc strings.Builder
	doc.WriteString(`{ function(name: "F") { function { ...f0 } } }`)
	for i := range 40 {
		fmt.Fprintf(&doc, "\nfragment f%d on Function { callers { rows { owner { ...f%d } } } more: callers { rows { owner { ...f%d } } } }", i, i+1, i+1)
	}
	doc.WriteString("\nfragment f40 on Function { name }")
	_, errs := gql.LoadDocument(schema, doc.String())
	require.Empty(t, errs)
}
