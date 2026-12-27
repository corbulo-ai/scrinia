package memgraph_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestCompleteOnly_theWholeAnswersCompleteness: a find or follow read for its completeness alone answers the whole
// answer's completeness and breaks, with only the nodes its breaks stand at: the calls follow from every test stopped
// at its first break (the tests call through a function value: an open dispatch), the same follow whole, the calls
// follow from a function whose calls are all known, and a find. A claim is decided past its walk, so it is refused.
func TestCompleteOnly_theWholeAnswersCompleteness(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "complete-only.txtar"))
	require.Empty(t, h.Failed)
	ctx := context.Background()
	find := func(when map[string]any) *query.Section {
		text, err := json.Marshal(map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"}, "when": when}})
		require.NoError(t, err)
		s, err := h.Reader.Run(ctx, query.Written{Text: text})
		require.NoError(t, err)
		return s
	}
	handles := func(s *query.Section) []string {
		var out []string
		for _, n := range s.Nodes {
			out = append(out, n.Handle)
		}
		return out
	}
	tests := handles(find(map[string]any{"repo": "yes", "callableRole": []string{"TestEntry"}}))
	require.Len(t, tests, 4)
	f := handles(find(map[string]any{"repo": "yes", "name": map[string]any{"of": "callable", "match": "regex", "text": `\.F$`}}))
	require.Len(t, f, 1)
	calls := func(stop bool) []byte {
		q := map[string]any{"ask": "follow", "extends": "calls", "resultsOnly": true}
		if stop {
			q["stopAtBreak"] = true
		}
		text, err := json.Marshal(q)
		require.NoError(t, err)
		return text
	}
	findAll, err := json.Marshal(map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"}, "when": map[string]any{"repo": "yes"}}})
	require.NoError(t, err)
	for _, c := range []struct {
		name     string
		w        query.Written
		complete bool
		frontier bool // the whole answer has a frontier (the stopped follow's queued facts)
	}{
		{"tests' calls, stopped at a break", query.Written{Text: calls(true), Starts: tests, TestCode: true}, false, true},
		{"tests' calls, whole", query.Written{Text: calls(false), Starts: tests, TestCode: true}, false, false},
		{"F's calls", query.Written{Text: calls(true), Starts: f}, true, false},
		{"a find", query.Written{Text: findAll}, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			whole, err := h.Reader.Run(ctx, c.w)
			require.NoError(t, err)
			c.w.CompleteOnly = true
			only, err := h.Reader.Run(ctx, c.w)
			require.NoError(t, err)
			require.Equal(t, c.complete, whole.Complete)
			require.Equal(t, c.frontier, len(whole.Frontier) > 0)
			require.Equal(t, whole.Complete, only.Complete)
			require.Equal(t, whole.Breaks, only.Breaks)
			require.Equal(t, whole.Query.Name, only.Query.Name)
			require.Empty(t, only.Result)
			require.Empty(t, only.Frontier)
			at := map[string]bool{}
			for _, b := range only.Breaks {
				at[b.At], at[b.FarKey] = true, true
			}
			for _, n := range only.Nodes {
				require.True(t, at[n.ID], "node %s is where no break stands", n.ID)
			}
		})
	}
	_, err = h.Reader.Run(ctx, query.Written{Name: "reachable", Starts: f, CompleteOnly: true})
	var refusal *query.Refusal
	require.ErrorAs(t, err, &refusal, "a claim is decided past its walk")
	require.Equal(t, query.InvalidArguments, refusal.Code)
}
