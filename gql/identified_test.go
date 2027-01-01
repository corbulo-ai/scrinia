package gql_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// without takes what an identified document asks in addition out of its answer.
func without(v any) any {
	switch v := v.(type) {
	case []any:
		for i := range v {
			v[i] = without(v[i])
		}
	case map[string]any:
		for name, of := range v {
			if strings.HasPrefix(name, "identity") {
				delete(v, name)
				continue
			}
			v[name] = without(of)
		}
	}
	return v
}

// TestIdentified: an identified document gets the answer that its author's gets, with each object that has an id or a place
// saying which one it is, also below an alias, a fragment and a condition.
func TestIdentified(t *testing.T) {
	t.Parallel()
	pin := pinned(t, indexFiles(3))
	ask := func(doc string) map[string]any {
		sess, err := gql.OpenSession("")
		require.NoError(t, err)
		out, err := gql.Run(t.Context(), gql.Config{Reader: pin.Internal().Reader, Session: sess}, doc, gql.JSON)
		require.NoError(t, err, out)
		var data map[string]any
		require.NoError(t, json.Unmarshal([]byte(out), &data))
		require.Empty(t, data["errors"])
		return data["data"].(map[string]any)
	}
	const doc = `query { divides: ops(op: [Operator], mayPanic: [DivideByZero]) { total complete rows(first: 10) { ...where ... on Op { sub } } }
		functions(named: "E1") { total rows { name flow { edges { rows { kind condition { kind } } } } } } }
		fragment where on Op { place operands { slot op { id } } }`
	identified, err := gql.Identified(doc)
	require.NoError(t, err)
	got := ask(identified)
	rows := got["divides"].(map[string]any)["rows"].([]any)
	require.Len(t, rows, 3)
	var op map[string]any
	for _, r := range rows { // E<i> is alone in e<i>.go, and the rows are in no order that a document may rest on
		op = r.(map[string]any)
		require.Equal(t, "Op", op[gql.IdentityType])
		require.NotEmpty(t, op[gql.IdentityID])
		require.Equal(t, op["place"], op[gql.IdentityPlace])
		in := op[gql.IdentityIn].(map[string]any)
		require.Equal(t, "Function", in[gql.IdentityType])
		number := strings.TrimPrefix(in[gql.IdentityName].(string), "example.com/m.E")
		require.Equal(t, "e"+number+".go:4", op["place"], "the function that a row is in is the one of its file")
		require.Contains(t, in[gql.IdentityPlace], "e"+number+".go:")
		require.NotEmpty(t, in[gql.IdentityKey])
	}
	operand := op["operands"].([]any)[0].(map[string]any)
	require.NotContains(t, operand, gql.IdentityType, "an operand is no object of its own, what it takes is")
	require.Equal(t, operand["op"].(map[string]any)["id"], operand["op"].(map[string]any)[gql.IdentityID])
	require.NotContains(t, got["divides"], gql.IdentityType)
	require.Equal(t, ask(doc), without(got))

	_, err = gql.Identified(`{ nothing }`)
	require.ErrorIs(t, err, gql.ErrInvalid)
}

// TestClaims: the fields that answer whether something holds, by the names the document gives them.
func TestClaims(t *testing.T) {
	t.Parallel()
	got, err := gql.Claims(`{ functions { rows { name ...on Function { reachable { result } } } } ops { rows { place ...caught } } }
		fragment caught on Op { safe: recovered { result } }`)
	require.NoError(t, err)
	require.Equal(t, []string{"reachable", "safe"}, got)
	_, err = gql.Claims(`{ nothing }`)
	require.ErrorIs(t, err, gql.ErrInvalid)
}
