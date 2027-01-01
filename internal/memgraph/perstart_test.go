package memgraph_test

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestPerStart_isTheAnswerFromTheStart: a per-start in predicate reads, for each start, the answer of the earlier question
// from that start alone: in the order the starts were asked in, which is not the order of the ids of the objects they
// act on (named: both locks' objects pass one helper; turns: two objects are the subjects of many locks), and nothing
// that only a start beside it reaches. One answer from all of them is refused, as it cannot tell.
func TestPerStart_isTheAnswerFromTheStart(t *testing.T) {
	t.Parallel()
	h := heldfixture.Hold(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": `package m

import "sync"

type box struct{ mu, second sync.Mutex }

func same(m *sync.Mutex) *sync.Mutex { return m }

func named(first, other *sync.Mutex) {
	a, b := same(first), same(other)
	a.Lock()
	b.Lock()
	other.Unlock()
}

func turns(first, other *sync.Mutex) {
	first.Lock()
	other.Lock()
	other.Unlock()
	other.Lock()
	other.Unlock()
	other.Lock()
	other.Unlock()
	other.Lock()
	other.Unlock()
}

func Open() {
	b := &box{}
	named(&b.mu, &b.second)
	turns(&b.mu, &b.second)
}
`})
	require.Empty(t, h.Failed)
	ctx := context.Background()
	locks, err := h.Reader.Run(ctx, query.Written{Text: []byte(`{"name": "locks", "ask": "find", "start": {"kinds": ["value"], "when": {"labels": ["LockAcquire"]}}}`)})
	require.NoError(t, err)
	require.Len(t, locks.Result, 7)
	var starts []string
	for _, id := range locks.Result {
		starts = append(starts, handleOf(locks, id))
	}
	object := query.Written{Text: []byte(`{"name": "object-of", "ask": "follow", "extends": "object", "startSubject": true, "all": "every value of the object is read"}`), Starts: starts}
	together, err := h.Reader.Run(ctx, object)
	require.NoError(t, err)
	each := object
	each.EachStart = true
	asked, err := h.Reader.Run(ctx, each)
	require.NoError(t, err)
	require.False(t, asked.Complete, "nothing was asked yet")
	require.Empty(t, asked.Nodes)

	var subjects []string
	for i, st := range starts {
		one := object
		one.Starts = []string{st}
		alone, err := h.Reader.Run(ctx, one)
		require.NoError(t, err)
		want, err := memgraph.ReadFromStart(ctx, h.Reader, alone, 0)
		require.NoError(t, err)
		got, err := memgraph.ReadFromStart(ctx, h.Reader, asked, i)
		require.NoError(t, err)
		require.Equal(t, alone.Query.Starts, []string{asked.Query.Starts[i]})
		require.Equal(t, want.Result, got.Result)
		require.Equal(t, want.Edges, got.Edges)
		require.Equal(t, want.Breaks, got.Breaks)
		require.Equal(t, want.Complete, got.Complete)
		subjects = append(subjects, asked.Query.Starts[i])
	}
	require.False(t, slices.IsSorted(subjects), "the fixture has its objects in another order than its locks: %v", subjects)

	claim := query.Written{Text: []byte(`{"name": "released", "ask": "follow", "direction": "forward", "matchSites": true, "claim": "some-path",
		"trajectories": "verdict", "lanes": ["value", "after"], "rules": [{"use": "cflow-rules", "set": {"lane": "after"}}],
		"ends": [{"name": "target", "inLanes": ["after"], "when": {"labels": ["LockRelease"], "has": [
			{"family": "operand", "adj": "in", "edge": {"aux": ["RoleBase", "RoleReceiver"]}, "to": {"in": {"answer": "subject", "over": "nodes", "per": "start"}}}]}}],
		"breaks": [{"use": "cflow-breaks"}]}`), Starts: starts, In: map[string]*query.Section{"subject": together}}
	_, err = h.Reader.Run(ctx, claim)
	require.ErrorContains(t, err, "one answer from 7 starts")
	claim.In = map[string]*query.Section{"subject": asked}
	_, err = h.Reader.Run(ctx, claim)
	require.NoError(t, err)
}
