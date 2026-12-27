package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"
	"github.com/vektah/gqlparser/v2/parser"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestSchemaTypes: every type of the schema can be had alone, whole and with its description, and nothing else with it.
func TestSchemaTypes(t *testing.T) {
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	seen := 0
	for name, want := range schema.Types {
		if want.BuiltIn {
			continue
		}
		seen++
		text, err := gql.SchemaTypes(name)
		require.NoError(t, err)
		doc, err := parser.ParseSchema(&ast.Source{Name: name, Input: text})
		require.NoError(t, err, "%s:\n%s", name, text)
		require.Len(t, doc.Definitions, 1, name)
		got := doc.Definitions[0]
		require.Equal(t, name, got.Name)
		require.Equal(t, want.Description, got.Description, name)
		for _, f := range got.Fields {
			require.NotNil(t, want.Fields.ForName(f.Name), "%s.%s", name, f.Name)
		}
		require.Len(t, got.EnumValues, len(want.EnumValues), name)
	}
	require.Greater(t, seen, 250)
	both, err := gql.SchemaTypes("op", "Function")
	require.NoError(t, err)
	require.Regexp(t, `(?s)type Op \{.*type Function \{`, both)
	_, err = gql.SchemaTypes("Nowhere")
	require.ErrorContains(t, err, "Nowhere")
}
