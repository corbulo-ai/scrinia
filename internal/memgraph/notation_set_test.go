package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A query extending another may set a rule's call context (set ... context): summary-origins takes origins' Pops out
// of a callable only under an entered site; every other rule is origins' own. A set naming no field, or a context
// that is not start or entered, is refused.
func TestSetContext(t *testing.T) {
	t.Parallel()
	qs, err := Queries()
	require.NoError(t, err)
	base, sum := qs.Descs["origins"], qs.Descs["summary-origins"]
	require.NotNil(t, sum)
	require.Len(t, sum.Rules, len(base.Rules))
	for i := range base.Rules {
		want := base.Rules[i].Context
		if v := base.Rules[i].Via; v == "parameter ← argument" || v == "the caller's state at the call" {
			want = EnteredContext
		}
		require.Equal(t, want, sum.Rules[i].Context, base.Rules[i].Via)
	}
	for _, bad := range []string{
		`{"name": "x", "extends": "origins", "ask": "follow", "set": [{"where": {"via": "parameter ← argument"}}]}`,
		`{"name": "x", "extends": "origins", "ask": "follow", "set": [{"where": {"via": "parameter ← argument"}, "context": "sideways"}]}`,
	} {
		_, err := UserQuery([]byte(bad))
		require.Error(t, err, bad)
	}
}

// TestExtendingQueryStatesContent: a query that extends another may say that it follows what its starts hold; it then steps to
// a part of a basic type (typegate.go). It keeps what the query it extends says of that, and says it for itself alone.
func TestExtendingQueryStatesContent(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]bool{
		`{"name": "x", "extends": "reach", "ask": "follow", "content": true}`: true,
		`{"name": "x", "extends": "reach", "ask": "follow"}`:                  false,
	} {
		d, err := UserQuery([]byte(text))
		require.NoError(t, err)
		require.Equal(t, want, d.Content, text)
	}
	base, err := Query("reach")
	require.NoError(t, err)
	require.False(t, base.Content)
}

// TestExtendingQueryAddsBreaks: breaks+ are the extending query's own, after all of the query it extends, whose breaks stay as they
// were; a query that extends none states breaks.
func TestExtendingQueryAddsBreaks(t *testing.T) {
	t.Parallel()
	base, err := Query("reach")
	require.NoError(t, err)
	before := len(base.Breaks)
	require.NotZero(t, before)
	const own = `"breaks+": [{"kind": "not_modelled", "reason": "NotBuilt", "farKey": "self", "detail": "added", "when": {"ops": ["Call"]}, "far": "none_stored"}]`
	d, err := UserQuery([]byte(`{"name": "x", "extends": "reach", "ask": "follow", ` + own + `}`))
	require.NoError(t, err)
	require.Len(t, d.Breaks, before+1)
	require.Equal(t, base.Breaks, d.Breaks[:before])
	require.Equal(t, "added", d.Breaks[before].Detail)
	require.Len(t, base.Breaks, before)
	_, err = UserQuery([]byte(`{"name": "x", "ask": "follow", "direction": "forward", "rules": [{"via": "control flow", "family": "cflow", "adj": "out"}], ` + own + `}`))
	require.ErrorContains(t, err, "need extends")
}
