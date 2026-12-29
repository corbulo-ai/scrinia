package gql_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
)

// TestRules: a field that a word stands at is a rule and no claim, also below a fragment, and the identified document says at the object
// that has it which one it is, and what decides it, whatever its author asks.
func TestRules(t *testing.T) {
	t.Parallel()
	const doc = `{ functions(named: "E1") { rows { name must_leave: then(callee: ["E0"], claim: EveryPath) { answer } ...rest } } }
		fragment rest on Function { never: ops(op: [Call]) { total } reachable { result } mustard: name }`
	got, err := gql.Rules(doc)
	require.NoError(t, err)
	require.Equal(t, []gql.Rule{
		{Name: "must_leave", Word: gql.Must, On: "Function", Field: "then", Type: "Verdict", Text: `must_leave: then(callee: ["E0"], claim: EveryPath)`,
			Arguments: map[string]any{"callee": []any{"E0"}, "claim": "EveryPath"}},
		{Name: "never", Word: gql.Never, On: "Function", Field: "ops", Type: "OpList", Text: "never: ops(op: [Call])", Arguments: map[string]any{"op": []any{"Call"}}},
	}, got)
	claims, err := gql.Claims(doc)
	require.NoError(t, err)
	require.Equal(t, []string{"reachable"}, claims)

	pin := pinned(t, indexFiles(3))
	sess, err := gql.OpenSession("")
	require.NoError(t, err)
	identified, err := gql.Identified(doc)
	require.NoError(t, err)
	out, err := gql.Run(t.Context(), gql.Config{Reader: pin.Internal().Reader, Session: sess}, identified, gql.JSON)
	require.NoError(t, err, out)
	require.NotContains(t, out, `"errors"`, out)
	var data struct {
		Data struct {
			Functions struct{ Rows []map[string]any }
		}
	}
	require.NoError(t, json.Unmarshal([]byte(out), &data), out)
	require.NotEmpty(t, data.Data.Functions.Rows, out)
	row := data.Data.Functions.Rows[0]
	require.Contains(t, row, gql.IdentityRule+"0")
	require.Contains(t, row, gql.IdentityRule+"1")
	require.Equal(t, "Refuted", row["must_leave"].(map[string]any)[gql.RuleResult])
	for _, name := range []string{gql.RuleWitness, gql.RuleGaps, gql.RuleAssumed} {
		require.Contains(t, row["must_leave"], name)
	}

	_, err = gql.Rules(`{ nothing }`)
	require.ErrorIs(t, err, gql.ErrInvalid)
}
