package memgraph_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// lockPaths is a forward control-flow follow from lock calls to the lock calls among targets, stopping at those and
// at the calls among halt (a path's barrier): detect.ReachedTargets' question, stated with trajectories and ends.
func lockPaths(t *testing.T, trajectories string, past bool) []byte {
	t.Helper()
	rule := func(use string, to any, stop bool, key, val string) map[string]any {
		set := map[string]any{"to": to, key: val}
		if stop {
			set["stop"] = true
		}
		return map[string]any{"use": use, "set": set}
	}
	notHalt := map[string]any{"not": "@halt"}
	end := map[string]any{"name": query.EndTarget, "when": map[string]any{"in": "targets"}}
	if past {
		end["past"] = true
	}
	q := map[string]any{"name": "test-lock-paths", "ask": "follow", "direction": "forward", "matchSites": true,
		"lanes": []string{"value", "after"}, "resultsOnly": true,
		"defs": map[string]any{"halt": map[string]any{"in": "halt"}},
		"rules": []any{rule("cflow-rules", notHalt, false, "lane", "after"), rule("cflow-rules", "@halt", true, "lane", "after"),
			rule("cflow-return", notHalt, false, "context", "entered"), rule("cflow-return", "@halt", true, "context", "entered")},
		"ends":   []any{end},
		"breaks": []any{map[string]any{"use": "cflow-breaks"}}}
	if trajectories != "" {
		q["trajectories"] = trajectories
	}
	text, err := json.Marshal(q)
	require.NoError(t, err)
	return text
}

// TestPerSource_sinksAreEachSourcesOwn: a per-source answer (trajectories per-source:<end>) gives each source the
// sinks its own walk reaches — the follow from that source alone — from one walk from every source: over loops
// (L), recursion (R), calls into callees (A → B, C → helper → B) and a barrier (the unlocks, which stop a path). A
// source that is one of its own sinks reaches itself only through a step (an end stated past): L's lock and R's do,
// A's and B's do not. And the end stated past is refused outside a per-source answer.
func TestPerSource_sinksAreEachSourcesOwn(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "per-source.txtar"))
	require.Empty(t, h.Failed, "the fixture's units index whole")
	ctx := context.Background()
	find := func(key string) *query.Section {
		text, err := json.Marshal(map[string]any{"name": "test-calls", "ask": "find", "matchesOnly": true,
			"start": map[string]any{"kinds": []string{"value"}, "when": map[string]any{"ops": []string{"Call"}, "callee": []string{key}}}})
		require.NoError(t, err)
		s, err := h.Reader.Run(ctx, query.Written{Text: text})
		require.NoError(t, err)
		return s
	}
	locks, unlocks := find("sync.Mutex.Lock"), find("sync.Mutex.Unlock")
	require.Len(t, locks.Result, 6, "A's two, B's, L's, R's and C's")
	halt, err := query.Combine(query.AskUnion, locks, unlocks)
	require.NoError(t, err)
	var starts []string
	name := map[string]string{}
	for _, n := range locks.Nodes {
		if slices.Contains(locks.Result, n.ID) {
			starts = append(starts, n.Handle)
			name[n.ID] = n.Name
		}
	}
	in := map[string]*query.Section{"targets": locks, "halt": halt}

	all, err := h.Reader.Run(ctx, query.Written{Text: lockPaths(t, query.GroupPerSourceOf+query.EndTarget, true), Starts: starts, In: in})
	require.NoError(t, err)
	got := map[string][]string{} // a source's id → its sinks' ids
	for _, g := range all.Nodes {
		if g.Kind != query.NodeGroup {
			continue
		}
		src := ""
		for _, a := range g.Attrs {
			if a.Name == query.TrajAttrStartNode {
				src = a.Value
			}
		}
		require.NotEmpty(t, src, "a per-source group names its source")
		got[src] = []string{}
		for _, e := range all.Edges {
			if e.From == g.ID && e.Family == query.FamilyMember {
				got[src] = append(got[src], e.To)
			}
		}
		slices.Sort(got[src])
	}
	require.Len(t, got, len(starts), "a group for every source")

	self := map[string]bool{}
	for id, n := range name {
		// each source asked alone, the same question without per-source: what its own walk reaches, the source
		// itself aside (alone, a source that is a target is an end at its own start, step or no step)
		one, err := h.Reader.Run(ctx, query.Written{Text: lockPaths(t, "", false), Starts: []string{handleOf(locks, id)}, In: in})
		require.NoError(t, err)
		var want []string
		for _, r := range one.Result {
			if r != id {
				want = append(want, r)
			}
		}
		slices.Sort(want)
		var others []string
		for _, s := range got[id] {
			if s == id {
				self[n] = true
			} else {
				others = append(others, s)
			}
		}
		require.Equal(t, want, others, "%s: the sinks of its own walk", n)
	}
	var reachesItself []string
	for n := range self {
		reachesItself = append(reachesItself, n)
	}
	slices.Sort(reachesItself)
	require.Len(t, reachesItself, 2, "L's lock (the loop) and R's (the recursion) reach themselves in a step: %v", reachesItself)
	for _, n := range reachesItself {
		require.True(t, slices.ContainsFunc([]string{"m.S.L:", "m.S.R:"}, func(p string) bool { return len(n) > len(p) && n[:len(p)] == p }), n)
	}

	_, err = h.Reader.Run(ctx, query.Written{Text: lockPaths(t, "", true), Starts: starts, In: in})
	require.ErrorContains(t, err, "past", "an end stated past outside a per-source answer")
}

// handleOf is the handle of node id of answer s.
func handleOf(s *query.Section, id string) string {
	for _, n := range s.Nodes {
		if n.ID == id {
			return n.Handle
		}
	}
	return ""
}
