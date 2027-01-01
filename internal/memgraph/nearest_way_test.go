package memgraph_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestNearestWay_gapOnTheWay: Target is called by Short, which the program near calls, and at the end of a longer way from the
// program whole. Where nothing is missing on the nearest way, it is the answer's. Where the graph has a gap at Short, no way goes
// on from there: the answer is then the whole question's, as if the nearest had not been asked for. So it is where no entry leads
// to the function at all.
func TestNearestWay_gapOnTheWay(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "internal/lib/lib.go": `package lib

func Target() {}

func Short() { Target() }

func Long0() { Target() }

func Long1() { Long0() }

func Long2() { Long1() }

func Lonely() {}
`, "near/main.go": "package main\n\nimport \"m/internal/lib\"\n\nfunc main() { lib.Short() }\n",
		"whole/main.go": "package main\n\nimport \"m/internal/lib\"\n\nfunc main() { lib.Long2() }\n"})
	require.Empty(t, h.Failed)
	ctx := context.Background()
	ask := func(name string, gapAt string, nearest bool) *query.Section {
		text, err := json.Marshal(map[string]any{"ask": "find", "start": map[string]any{"kinds": []string{"callable"},
			"when": map[string]any{"name": map[string]any{"of": "callable", "match": "regex", "text": `\.` + name + `$`}}}})
		require.NoError(t, err)
		f, err := h.Reader.Run(ctx, query.Written{Text: text})
		require.NoError(t, err)
		require.Len(t, f.Nodes, 1)
		q := map[string]any{"ask": "follow", "extends": "reachable"}
		if gapAt != "" {
			q["breaks+"] = []any{map[string]any{"kind": "not_modelled", "reason": "NotBuilt", "farKey": "self", "detail": "a gap of the test",
				"far": "none_stored", "when": map[string]any{"kinds": []string{"callable"},
					"name": map[string]any{"of": "callable", "match": "regex", "text": `\.` + gapAt + `$`}}}}
		}
		text, err = json.Marshal(q)
		require.NoError(t, err)
		s, err := h.Reader.Run(ctx, query.Written{Text: text, Starts: []string{f.Nodes[0].Handle}, NearestWay: nearest})
		require.NoError(t, err)
		return s
	}
	calls := func(s *query.Section) []string {
		at := map[string]query.Node{}
		for _, n := range s.Nodes {
			at[n.ID] = n
		}
		var out []string
		for _, id := range s.Verdict.Way {
			require.Contains(t, at, id, "the way's nodes are the answer's")
			if at[id].Kind == query.NodeValue {
				out = append(out, at[id].File)
			}
		}
		return out
	}

	s := ask("Target", "", true)
	require.Equal(t, query.Holds, s.Verdict.Outcome)
	require.Equal(t, []string{"internal/lib/lib.go", "near/main.go"}, calls(s))
	require.False(t, s.Complete, "what else leads to the function was not looked for")

	require.Equal(t, query.Unresolved, ask("Short", "Short", false).Verdict.Outcome, "the test's gap is one that no way goes on from")
	s = ask("Target", "Short", true)
	require.Equal(t, ask("Target", "Short", false), s)
	require.Equal(t, query.Holds, s.Verdict.Outcome)
	require.Equal(t, []string{"internal/lib/lib.go", "internal/lib/lib.go", "internal/lib/lib.go", "whole/main.go"}, calls(s))

	require.Equal(t, ask("Lonely", "", false), ask("Lonely", "", true))
}

// TestNearestWay_onlyOfAClaim: the nearest way is asked of a question whether some path leads to an end; any other is refused.
func TestNearestWay_onlyOfAClaim(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module m\n\ngo 1.25\n", "main.go": "package main\n\nfunc main() {}\n"})
	_, err := h.Reader.Run(context.Background(), query.Written{Text: []byte(`{"ask": "find", "start": {"kinds": ["callable"]}}`), NearestWay: true})
	var refused *query.Refusal
	require.ErrorAs(t, err, &refused)
}
