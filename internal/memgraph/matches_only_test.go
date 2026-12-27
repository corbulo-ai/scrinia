package memgraph_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestMatchesOnly_noBreakWhereUndecided: a find asked for its matches only (matchesOnly) answers the whole find's
// matches and records no break where its start predicate is undecided (the callee find's break at the call through a
// function parameter, whose callee set is open). It counts each node it left out (undecided_left_out), and an answer
// that left out any is not complete: an undecided node is never a no. The keyed find and the scan of every node
// answer the same. A find whose predicate is decided everywhere answers as the whole find, complete.
func TestMatchesOnly_noBreakWhereUndecided(t *testing.T) {
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "keyed-starts.txtar"))
	require.Empty(t, h.Failed, "the fixture's units index whole")
	ctx := context.Background()
	ask := func(when map[string]any, matchesOnly bool) *query.Section {
		q := map[string]any{"name": "test-matches", "ask": "find", "start": map[string]any{"kinds": []string{"value"}, "when": when}}
		if matchesOnly {
			q["matchesOnly"] = true
		}
		text, err := json.Marshal(q)
		require.NoError(t, err)
		s, err := h.Reader.Run(ctx, query.Written{Text: text})
		require.NoError(t, err)
		return s
	}

	callee := map[string]any{"ops": []string{"Call"}, "callee": []string{"sync.Mutex.Lock"}}
	whole, matches := ask(callee, false), ask(callee, true)
	require.NotEmpty(t, whole.Breaks, "the whole find breaks at the open call")
	require.Equal(t, whole.Result, matches.Result, "the matches")
	require.Empty(t, matches.Breaks, "no break where the predicate is undecided")
	require.Equal(t, len(whole.Breaks), matches.UndecidedLeftOut, "a node left out for each break of the whole find")
	require.False(t, matches.Complete, "an answer that left out an undecided node is not complete")
	restore := memgraph.ScanEveryStart()
	scanned := ask(callee, true)
	restore()
	require.Equal(t, matches, scanned, "the keyed find answers what the scan answers")

	decided := map[string]any{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "link", "adj": "out",
		"to": map[string]any{"name": map[string]any{"of": "callable", "match": "regex", "text": `^(sync\.Mutex\.Lock)$`}}}}}
	whole, matches = ask(decided, false), ask(decided, true)
	require.Empty(t, whole.Breaks)
	require.Equal(t, whole.Result, matches.Result)
	require.Zero(t, matches.UndecidedLeftOut)
	require.True(t, matches.Complete, "a find decided at every node is complete")

	_, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"name":"test-matches-follow","ask":"follow","direction":"forward",` +
		`"matchesOnly":true,"rules":[{"via":"x","family":"operand","adj":"out"}]}`), Starts: whole.Result})
	require.ErrorContains(t, err, "matchesOnly: a find")
}
