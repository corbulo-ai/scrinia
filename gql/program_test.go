package gql_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vektah/gqlparser/v2"
	"github.com/vektah/gqlparser/v2/ast"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

type gqlRows[T any] struct {
	Total    int  `json:"total"`
	Complete bool `json:"complete"`
	Rows     []T  `json:"rows"`
}

// languageReader reads the graph of a program in the language.
func languageReader(t *testing.T, language string, files map[string]string) query.Reader {
	t.Helper()
	by := heldfixture.Hold
	switch language {
	case "java":
		by = heldfixture.HoldJava
	case "ruby":
		by = heldfixture.HoldRuby
	}
	return by(t, files).Reader
}

func newSession(t *testing.T) *gql.Session {
	t.Helper()
	s, err := gql.OpenSession("")
	require.NoError(t, err)
	return s
}

// askGQL answers doc on rd in session s and decodes its data into v; the answer must hold no errors.
func askGQL(ctx context.Context, t *testing.T, rd query.Reader, s *gql.Session, doc string, v any) {
	t.Helper()
	out, err := gql.Run(ctx, gql.Config{Reader: rd, Session: s}, doc, gql.JSON)
	require.NoError(t, err, out)
	var res struct {
		Data   json.RawMessage `json:"data"`
		Errors []any           `json:"errors"`
	}
	require.NoError(t, json.Unmarshal([]byte(out), &res), out)
	require.Empty(t, res.Errors, out)
	require.NoError(t, json.Unmarshal(res.Data, v), out)
}

// schemaEnum are the values of an enum of the schema.
func schemaEnum(t *testing.T, name string) []string {
	t.Helper()
	schema, err := gqlparser.LoadSchema(&ast.Source{Name: "schema.graphql", Input: gql.SchemaText()})
	require.NoError(t, err)
	require.NotNil(t, schema.Types[name], name)
	var out []string
	for _, v := range schema.Types[name].EnumValues {
		out = append(out, v.Name)
	}
	return out
}

func valueNames[T fmt.Stringer](values []T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = v.String()
	}
	return out
}
