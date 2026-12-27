package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
)

// kindsSchema has an argument of each kind of input the specification has: the graph's own schema asks no Float and no list of lists.
const kindsSchema = `
	type Query {
		f(int: Int, float: Float, string: String, id: ID, bool: Boolean, kind: Kind, ints: [Int!], maybe: [Int], grid: [[Int]], keep: Keep, needed: String! = "x"): Int
	}
	enum Kind { Call Return }
	input Keep { name: String! kinds: [Kind!] below: Keep most: Int limit: Float! = 1.5 }
`

// asked is the arguments of f as a document `query (declared) { f(use) }` asks them with the variables given; or why it is refused.
func asked(t *testing.T, declared, use, variables string) (map[string]any, string) {
	t.Helper()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "kinds.graphql", Input: kindsSchema})
	require.NoError(t, err)
	doc, errs := gql.LoadRequest(schema, fmt.Sprintf(`query (%s) { f(%s) }`, declared, use), &gql.Request{Variables: json.RawMessage(variables)})
	if len(errs) > 0 {
		said := make([]string, len(errs))
		for i, e := range errs {
			said[i] = e.Message
		}
		return nil, strings.Join(said, "\n")
	}
	return doc.Operations[0].SelectionSet[0].(*ast.Field).ArgumentMap(nil), ""
}

// TestLoadRequest_values: a variable's value of each kind of input reaches the argument as the specification coerces it (GraphQL, October 2021, 3.5
// to 3.12), a variable that is left out is no argument, and one given null is null.
func TestLoadRequest_values(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		typ, arg, value string
		want            any
	}{
		{"Int", "int", `7`, int64(7)},
		{"Int", "int", `-2147483648`, int64(-2147483648)},
		{"Int", "int", `7.0`, int64(7)}, // JSON has one kind of number: this one is whole
		{"Float", "float", `1.5`, 1.5},
		{"Float", "float", `1e3`, 1000.0},
		{"Float", "float", `2`, int64(2)}, // an Int is taken for a Float, as the literal 2 is
		{"String", "string", `"a \"b\"\n"`, "a \"b\"\n"},
		{"String", "string", `""`, ""},
		{"ID", "id", `"a3"`, "a3"},
		{"ID", "id", `3`, "3"},
		{"Boolean", "bool", `false`, false},
		{"Kind", "kind", `"Return"`, "Return"},
		{"[Int!]", "ints", `[1, 2]`, []any{int64(1), int64(2)}},
		{"[Int!]", "ints", `[]`, []any(nil)},
		{"[Int!]", "ints", `4`, []any{int64(4)}}, // one value is a list of one
		{"[Int]", "maybe", `[1, null]`, []any{int64(1), nil}},
		{"[[Int]]", "grid", `[[1], [null]]`, []any{[]any{int64(1)}, []any{nil}}},
		{"[[Int]]", "grid", `5`, []any{[]any{int64(5)}}},
		{"Int", "int", `null`, nil},
		{"[Int!]", "ints", `null`, nil},
		{"Keep", "keep", `{"name": "n", "kinds": "Call", "below": {"name": "m", "most": null}, "limit": 2.5}`,
			map[string]any{"name": "n", "kinds": []any{"Call"}, "below": map[string]any{"name": "m", "most": nil}, "limit": 2.5}},
		{"String!", "needed", `"y"`, "y"},
	} {
		args, refused := asked(t, "$v: "+c.typ, c.arg+": $v", `{"v": `+c.value+`}`)
		require.Empty(t, refused, "%s of %s", c.value, c.typ)
		got, given := args[c.arg]
		require.True(t, given, "%s of %s", c.value, c.typ)
		require.Equal(t, c.want, got, "%s of %s", c.value, c.typ)
	}

	// what is left out is no argument, or has a default: the variable's, then the argument's
	for _, none := range []string{``, `null`, `{}`, `{"other": 1}`} {
		args, refused := asked(t, "$v: Int", "int: $v", none)
		require.Empty(t, refused, none)
		require.NotContains(t, args, "int", none)
		args, refused = asked(t, "$v: Int = 9", "int: $v", none)
		require.Empty(t, refused, none)
		require.Equal(t, int64(9), args["int"], none)
	}
	args, refused := asked(t, "$v: Int = 9", "int: $v", `{"v": null}`)
	require.Empty(t, refused)
	require.Contains(t, args, "int")
	require.Nil(t, args["int"], "null is given: the default does not stand for it")
	args, refused = asked(t, `$v: String = "d"`, "needed: $v", `{}`)
	require.Empty(t, refused)
	require.Equal(t, "d", args["needed"])
	args, refused = asked(t, "$a: Int, $b: Int", "maybe: [$a, $b], keep: {name: \"n\", most: $b}", `{"a": 1}`)
	require.Empty(t, refused)
	require.Equal(t, []any{int64(1), nil}, args["maybe"])
	require.Equal(t, map[string]any{"name": "n"}, args["keep"])
}

// TestLoadRequest_wrongValues: a value that is not of its variable's type refuses the document by the variable's name, and says where in the value
// it is; a long value is not repeated.
func TestLoadRequest_wrongValues(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("x", 5000)
	for _, c := range []struct {
		typ, arg, value string
		says            []string
	}{
		{"Int", "int", `1.5`, []string{"1.5"}},
		{"Int", "int", `"7"`, []string{"Int"}},
		{"Int", "int", `2147483648`, []string{"2147483648"}}, // Int has 32 bits
		{"Int", "int", `1e400`, []string{"1e400"}},
		{"Int", "int", `true`, []string{"Int"}},
		{"Int", "int", `[1]`, []string{"Int"}},
		{"Float", "float", `"1.5"`, []string{"Float"}},
		{"Float", "float", `1e400`, []string{"1e400"}},
		{"String", "string", `5`, []string{"String"}},
		{"String", "string", `{"a": 1}`, []string{"String"}},
		{"ID", "id", `1.5`, []string{"ID"}},
		{"ID", "id", `true`, []string{"ID"}},
		{"Boolean", "bool", `"true"`, []string{"Boolean"}},
		{"Boolean", "bool", `0`, []string{"Boolean"}},
		{"Kind", "kind", `"call"`, []string{`"call"`, "Kind"}}, // a name is written as the schema writes it
		{"Kind", "kind", `0`, []string{"Kind"}},
		{"Kind", "kind", `"` + long + `"`, []string{"Kind"}},
		{"[Int!]", "ints", `[1, null]`, []string{"[1]", "null"}},
		{"[Int!]", "ints", `[1, "a"]`, []string{"[1]", "Int"}},
		{"Keep", "keep", `5`, []string{"Keep"}},
		{"Keep", "keep", `{}`, []string{"name"}},
		{"Keep", "keep", `{"name": null}`, []string{"name", "null"}},
		{"Keep", "keep", `{"name": "n", "nope": 1}`, []string{"nope"}},
		{"Keep", "keep", `{"name": "n", "` + long + `": 1}`, []string{"unknown field"}},
		{"Keep", "keep", `{"name": "n", "below": {"name": "m", "kinds": ["Call", "x"]}}`, []string{"below.kinds[1]", `"x"`}},
		{"Int!", "int", `null`, []string{"null"}},
		{"[[Int]]", "grid", `[[1], null]`, []string{"[1]", "null"}}, // refused, not a fault
	} {
		_, refused := asked(t, "$v: "+c.typ, c.arg+": $v", `{"v": `+c.value+`}`)
		require.Contains(t, refused, `"$v"`, "%.80s of %s", c.value, c.typ)
		for _, s := range c.says {
			require.Contains(t, refused, s, "%.80s of %s", c.value, c.typ)
		}
		require.Less(t, len(refused), 300, "%.80s of %s", c.value, c.typ)
	}
	_, refused := asked(t, "$v: Int!, $w: Int!, $x: Int", "int: $v, ints: [$w], maybe: [$x]", `{"x": "a"}`)
	for _, name := range []string{`"$v"`, `"$w"`, `"$x"`} {
		require.Contains(t, refused, name, "each variable is named")
	}
	// a variable that may be null stands where a value is needed, for it has a default: null is refused there, whatever the variable's type allows
	_, refused = asked(t, `$v: String = "d"`, "needed: $v", `{"v": null}`)
	require.Contains(t, refused, `"$v"`)
	_, refused = asked(t, `$v: Int = 1`, "ints: [$v]", `{"v": null}`)
	require.Contains(t, refused, `"$v"`)
	for _, variables := range []string{`[7]`, `"a"`, `7`, `{"v": 1`} {
		_, refused = asked(t, "$v: Int", "int: $v", variables)
		require.Contains(t, refused, "variables", variables)
	}
}

// TestLoadRequest_operation: a document of several operations is asked by the name of one, which alone is answered and alone needs its variables.
func TestLoadRequest_operation(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	const two = `query A($n: String!) { functions(named: $n) { ...t } } query B($n: Int! = 1, $m: String) { files { total } functions(named: $m) { rows(first: $n) { name } } } fragment t on FunctionList { total }`
	run := func(doc, operation, variables string) (string, gql.Stats, error) {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		var stats gql.Stats
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Stats: &stats,
			Request: &gql.Request{Operation: operation, Variables: json.RawMessage(variables)}}, doc, gql.JSON)
		return out, stats, err
	}
	out, stats, err := run(two, "A", `{"n": "F"}`)
	require.NoError(t, err, out)
	require.Equal(t, `{"data":{"functions":{"total":1}}}`, out)
	require.Equal(t, "A", stats.Operation)
	require.Equal(t, []string{"functions"}, stats.Fields)
	out, stats, err = run(two, "B", `{"m": "G", "n": 1}`)
	require.NoError(t, err, out)
	require.Contains(t, out, `"rows":[{"name":"example.com/m.G"}]`)
	require.Equal(t, "B", stats.Operation)

	for _, c := range []struct{ doc, operation, says string }{
		{two, "", "A, B"},
		{two, "C", "A, B"},
		{two, "a", "A, B"},
		{`{ functions { total } }`, "A", `"A"`},
		{`query A { functions { total } }`, strings.Repeat("x", 5000), "A"},
		{`fragment t on FunctionList { total }`, "", ""},
	} {
		out, _, err := run(c.doc, c.operation, "")
		require.ErrorIs(t, err, gql.ErrInvalid, c.operation)
		require.NotErrorIs(t, err, gql.ErrUnparsed, c.operation)
		require.Contains(t, strings.ReplaceAll(out, `\"`, `"`), c.says)
		require.Less(t, len(out), 400)
	}
	for _, doc := range []string{`query A { functions { total } }`, `{ functions { total } }`} {
		out, _, err := run(doc, "", "")
		require.NoError(t, err)
		require.Equal(t, `{"data":{"functions":{"total":3}}}`, out)
	}
	_, _, err = run(`mutation M { x }`, "M", "")
	require.ErrorIs(t, err, gql.ErrInvalid)
	_, _, err = run(`{ functions { total }`, "", "")
	require.ErrorIs(t, err, gql.ErrUnparsed)
	require.ErrorIs(t, err, gql.ErrInvalid, "what does not parse is invalid too")
}

// TestLoadRequest_onTheGraph: values of each kind of input the graph's schema has narrow the answer as the same values written in the document do.
func TestLoadRequest_onTheGraph(t *testing.T) {
	t.Parallel()
	pin := pinned(t, chainFiles)
	run := func(doc, variables string) string {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess, Request: &gql.Request{Variables: json.RawMessage(variables)}}, doc, gql.JSON)
		require.NoError(t, err, out)
		return out
	}
	const doc = `query ($name: String!, $callee: [String!], $op: [OpKind!], $first: Int, $tests: Boolean, $id: ID, $keep: OpMatch, $yes: Boolean!) {
		functions(named: $name, calls: $callee, tests: $tests, within: $id) { total rows(first: $first) { name ops(op: $op) { total } flow(keep: $keep) { __typename } } }
		files @include(if: $yes) { total } }`
	written := run(`{ functions(named: "*", calls: ["example.com/m.F", "example.com/m.G"], tests: false) { total rows(first: 1) { name ops(op: [Call]) { total } flow(keep: {callee: ["G"], op: [Call]}) { __typename } } } files { total } }`, "")
	require.Contains(t, written, `"total":2`)
	require.Equal(t, written, run(doc, `{"name": "*", "callee": ["example.com/m.F", "example.com/m.G"], "op": "Call", "first": 1, "tests": false,
		"keep": {"callee": "G", "op": ["Call"]}, "yes": true}`))
	require.NotContains(t, run(doc, `{"name": "*", "yes": false}`), "files")

	// without a request a document has no values, as before
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	out, err := gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `query ($n: String!) { functions(named: $n) { total } }`, gql.JSON)
	require.ErrorIs(t, err, gql.ErrInvalid)
	require.Contains(t, out, "a document is sent without values")
	out, err = gql.Run(context.Background(), gql.Config{Pin: pin, Session: sess}, `query A { functions { total } } query B { functions { total } }`, gql.JSON)
	require.ErrorIs(t, err, gql.ErrInvalid)
	require.Equal(t, `{"errors":[{"message":"a document holds one query operation"}]}`, out)
}
