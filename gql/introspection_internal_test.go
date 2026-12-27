package gql

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
)

// TestIntrospection_whatOurSchemaLacks: what the specification has and the graph's schema does not use: interfaces, unions, deprecation, a scalar's
// specification, a repeatable directive, a mutation type, and defaults of every kind.
func TestIntrospection_whatOurSchemaLacks(t *testing.T) {
	t.Parallel()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "small.graphql", Input: `
		type Query { node: Node any: Any f(s: String = "a \"b\"\n<c>", l: [Int!] = [1, 2], in: In = {n: 3, k: [A]}, none: Int = null, x: Float = 1.5, b: Boolean = true): Int }
		type Mutation { m: Int }
		interface Node { id: ID }
		interface Named implements Node { id: ID name: String }
		interface Unused { x: Int }
		type T implements Named & Node { id: ID name: String old: Int @deprecated older: Int @deprecated(reason: "use id") }
		type U { x: Int }
		union Any = U | T
		enum E { A B @deprecated }
		input In { n: Int! = 7 k: [E!] }
		scalar Date @specifiedBy(url: "https://example.com/date")
		directive @tag(name: String!) repeatable on OBJECT | FIELD_DEFINITION
	`})
	require.NoError(t, err)
	sess, err := OpenSession("")
	require.NoError(t, err)
	for doc, want := range map[string]string{
		`{ __schema { queryType { name } mutationType { name } subscriptionType { name } description } }`: `{"__schema":{"queryType":{"name":"Query"},"mutationType":{"name":"Mutation"},"subscriptionType":null,"description":null}}`,
		// what an interface may be is its objects, not the interfaces that extend it
		`{ __type(name: "Node") { kind interfaces { name } possibleTypes { name } fields { name } } }`: `{"__type":{"kind":"INTERFACE","interfaces":[],"possibleTypes":[{"name":"T"}],"fields":[{"name":"id"}]}}`,
		`{ __type(name: "Named") { interfaces { name } possibleTypes { name } } }`:                     `{"__type":{"interfaces":[{"name":"Node"}],"possibleTypes":[{"name":"T"}]}}`,
		`{ __type(name: "Unused") { possibleTypes { name } } }`:                                        `{"__type":{"possibleTypes":[]}}`,
		`{ __type(name: "Any") { kind fields { name } interfaces { name } possibleTypes { name } } }`:  `{"__type":{"kind":"UNION","fields":null,"interfaces":null,"possibleTypes":[{"name":"U"},{"name":"T"}]}}`,
		// a deprecated field or value is left out unless it is asked for
		`{ __type(name: "T") { interfaces { name } possibleTypes { name } fields { name isDeprecated deprecationReason } } }`: `{"__type":{"interfaces":[{"name":"Named"},{"name":"Node"}],"possibleTypes":null,` +
			`"fields":[{"name":"id","isDeprecated":false,"deprecationReason":null},{"name":"name","isDeprecated":false,"deprecationReason":null}]}}`,
		`{ __type(name: "T") { fields(includeDeprecated: true) { name isDeprecated deprecationReason } } }`: `{"__type":{"fields":[{"name":"id","isDeprecated":false,"deprecationReason":null},` +
			`{"name":"name","isDeprecated":false,"deprecationReason":null},{"name":"old","isDeprecated":true,"deprecationReason":"No longer supported"},` +
			`{"name":"older","isDeprecated":true,"deprecationReason":"use id"}]}}`,
		`{ __type(name: "E") { enumValues { name } all: enumValues(includeDeprecated: true) { name isDeprecated deprecationReason } } }`: `{"__type":{"enumValues":[{"name":"A"}],` +
			`"all":[{"name":"A","isDeprecated":false,"deprecationReason":null},{"name":"B","isDeprecated":true,"deprecationReason":"No longer supported"}]}}`,
		`{ __type(name: "Date") { kind specifiedByURL } int: __type(name: "Int") { specifiedByURL } }`: `{"__type":{"kind":"SCALAR","specifiedByURL":"https://example.com/date"},"int":{"specifiedByURL":null}}`,
		`{ __type(name: "In") { fields { name } inputFields { name defaultValue type { kind ofType { kind name ofType { name } } } } } }`: `{"__type":{"fields":null,"inputFields":[` +
			`{"name":"n","defaultValue":"7","type":{"kind":"NON_NULL","ofType":{"kind":"SCALAR","name":"Int","ofType":null}}},` +
			`{"name":"k","defaultValue":null,"type":{"kind":"LIST","ofType":{"kind":"NON_NULL","name":null,"ofType":{"name":"E"}}}}]}}`,
		`{ __type(name: "Query") { fields { name args { name defaultValue } } } }`: `{"__type":{"fields":[{"name":"node","args":[]},{"name":"any","args":[]},{"name":"f","args":[` +
			`{"name":"s","defaultValue":"\"a \\\"b\\\"\\n\u003cc\u003e\""},{"name":"l","defaultValue":"[1, 2]"},{"name":"in","defaultValue":"{n: 3, k: [A]}"},` +
			`{"name":"none","defaultValue":"null"},{"name":"x","defaultValue":"1.5"},{"name":"b","defaultValue":"true"}]}]}}`,
		`{ __schema { directives { name isRepeatable locations args { name type { kind } } } } }`: `{"__schema":{"directives":[` +
			`{"name":"defer","isRepeatable":false,"locations":["FRAGMENT_SPREAD","INLINE_FRAGMENT"],"args":[{"name":"if","type":{"kind":"SCALAR"}},{"name":"label","type":{"kind":"SCALAR"}}]},` +
			`{"name":"deprecated","isRepeatable":false,"locations":["FIELD_DEFINITION","ARGUMENT_DEFINITION","INPUT_FIELD_DEFINITION","ENUM_VALUE"],"args":[{"name":"reason","type":{"kind":"SCALAR"}}]},` +
			`{"name":"include","isRepeatable":false,"locations":["FIELD","FRAGMENT_SPREAD","INLINE_FRAGMENT"],"args":[{"name":"if","type":{"kind":"NON_NULL"}}]},` +
			`{"name":"skip","isRepeatable":false,"locations":["FIELD","FRAGMENT_SPREAD","INLINE_FRAGMENT"],"args":[{"name":"if","type":{"kind":"NON_NULL"}}]},` +
			`{"name":"specifiedBy","isRepeatable":false,"locations":["SCALAR"],"args":[{"name":"url","type":{"kind":"NON_NULL"}}]},` +
			`{"name":"tag","isRepeatable":true,"locations":["OBJECT","FIELD_DEFINITION"],"args":[{"name":"name","type":{"kind":"NON_NULL"}}]}]}}`,
	} {
		d, errs := LoadDocument(schema, doc)
		require.Empty(t, errs, doc)
		e := &Engine{schema: schema, sess: sess, format: JSON}
		out, err := e.run(context.Background(), d.Operations[0], JSON)
		require.NoError(t, err, doc)
		require.Equal(t, `{"data":`+want+`}`, out, doc)
	}
}
