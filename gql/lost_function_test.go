package gql_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/gql"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
)

// TestLostFunctionIsNamed: a function whose body could not be translated is in the lists with its place, an answer that
// its body could change says that it is not complete and names it, and the functions beside it keep all their facts.
func TestLostFunctionIsNamed(t *testing.T) {
	t.Parallel()
	h := heldfixture.HoldRubyFailing(t, map[string]string{
		"door.rb": "class Door\n  def open = turn\n  def broken = turn\n  def close = turn\n  def turn = 1\nend\n"}, "broken")
	require.Equal(t, []string{"Translate: 1 failed"}, h.Failed)
	ask := func(doc string) string {
		out, err := gql.Run(t.Context(), gql.Config{Reader: h.Reader, Session: newSession(t)}, doc, gql.JSON)
		require.NoError(t, err)
		return out
	}
	const lost = "door.rb:Door.broken failed: internal InternalFailure: no translation of its body"
	list := ask(`{ functions(in: "door.rb", synthetic: false) { rows { name place } } }`)
	for _, f := range []string{"open", "broken", "close", "turn"} {
		require.Contains(t, list, `"ruby/program.Door.`+f+`"`)
	}
	callers := ask(`{ function(name: "Door.turn") { function { callers { complete gaps { read } rows { owner { name } } } } } }`)
	require.Contains(t, callers, "Door.open")
	require.Contains(t, callers, "Door.close")
	require.Contains(t, callers, `"complete":false`)
	require.Contains(t, callers, lost)
	own := ask(`{ function(name: "Door.broken") { function { place callees { complete gaps { reason place read } } } } }`)
	require.Contains(t, own, `"place":"door.rb:3"`)
	require.Contains(t, own, `"complete":false`)
	require.Contains(t, own, "InternalFailure")
	require.Contains(t, ask(`{ failures { rows { unit message } } }`), `"unit":"door.rb:Door.broken","message":"no translation of its body"`)
}
