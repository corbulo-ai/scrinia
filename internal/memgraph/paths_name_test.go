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

// TestSomePath_claimNamesNoAnswer: judging a some-path claim runs the traversal again over the answer's own nodes
// and edges (cleanEnds), and names no answer for it: the answer it runs over is read as a mask only, and naming it
// encoded every node and edge of the paths (on a lock detector's real run, more than the traversal). Before, every
// claimed path question named its answer once.
func TestSomePath_claimNamesNoAnswer(t *testing.T) {
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "reacquire.txtar"))
	require.Empty(t, h.Failed, "the fixture's units index whole")
	ctx := context.Background()
	text, err := json.Marshal(map[string]any{"name": "test-locks", "ask": "find", "start": map[string]any{
		"kinds": []string{string(query.NodeValue)}, "when": map[string]any{"ops": []string{"Call"}, "callee": []string{"sync.Mutex.Lock"}}}})
	require.NoError(t, err)
	found, err := h.Reader.Run(ctx, query.Written{Text: text})
	require.NoError(t, err)
	byID := map[string]query.Node{}
	for _, n := range found.Nodes {
		byID[n.ID] = n
	}
	require.Len(t, found.Result, 2)
	var first, second query.Node
	for _, id := range found.Result {
		l := byID[id]
		if ownerName(ctx, t, h.Reader, l.Handle) == "m.f0" {
			first = l
		} else {
			second = l
		}
	}
	require.NotEmpty(t, first.Handle, "the lock of f0")

	// The target answer: the second lock alone, as the values of its one-hop answer to its block.
	blocks, err := h.Reader.Neighbours(ctx, []string{second.Handle}, []string{"in-block"}, query.Forward)
	require.NoError(t, err)
	tgt, err := h.Reader.On(ctx, blocks, query.Written{Text: []byte(`{"name": "values", "ask": "find", "start": {"kinds": ["value"]}}`)})
	require.NoError(t, err)
	require.Len(t, tgt.Result, 1)

	// A forward some-path claim from the first lock, stopping at the target, over the control-flow rules.
	rule := func(use string, to any, stop bool, key, val string) map[string]any {
		set := map[string]any{"to": to, key: val}
		if stop {
			set["stop"] = true
		}
		return map[string]any{"use": use, "set": set}
	}
	notHalt := map[string]any{"not": "@halt"}
	q, err := json.Marshal(map[string]any{"name": "test-some-path-to", "ask": "follow", "direction": "forward",
		"matchSites": true, "claim": "some-path", "lanes": []string{"value", "after"},
		"defs": map[string]any{"halt": map[string]any{"in": "halt"}},
		"rules": []any{rule("cflow-rules", notHalt, false, "lane", "after"), rule("cflow-rules", "@halt", true, "lane", "after"),
			rule("cflow-return", notHalt, false, "context", "entered"), rule("cflow-return", "@halt", true, "context", "entered")},
		"ends":   []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"in": "targets"}}},
		"breaks": []any{map[string]any{"use": "cflow-breaks"}}})
	require.NoError(t, err)

	count, restore := memgraph.CountAnswerNames()
	defer restore()
	path, err := h.Reader.Run(ctx, query.Written{Text: q, Starts: []string{first.Handle},
		In: map[string]*query.Section{"targets": tgt, "halt": tgt}})
	require.NoError(t, err)
	require.NotNil(t, path.Verdict, "the claim states a verdict")
	require.Equal(t, query.Holds, path.Verdict.Outcome, "f0 holds the lock and calls f1, which takes it")
	require.Equal(t, 0, count(), "answers named to judge the claim")
	// Nor is the answer that a question runs on, where the new answer is whole: only the handle of a cut one names it.
	whole, err := h.Reader.On(ctx, blocks, query.Written{Text: []byte(`{"name": "values", "ask": "find", "start": {"kinds": ["value"]}}`)})
	require.NoError(t, err)
	require.Empty(t, whole.Frontier)
	require.Equal(t, tgt.Result, whole.Result)
	require.Equal(t, 0, count(), "answers named to run a question on one")
}

// ownerName is the name of the one callable owning the node at handle.
func ownerName(ctx context.Context, t *testing.T, r query.Reader, handle string) string {
	t.Helper()
	s, err := r.Neighbours(ctx, []string{handle}, []string{"owns"}, query.Backward)
	require.NoError(t, err)
	var names []string
	for _, n := range s.Nodes {
		if n.Kind == query.NodeCallable {
			names = append(names, n.Name)
		}
	}
	require.Len(t, names, 1, "one callable owns %s", handle)
	return names[0]
}
