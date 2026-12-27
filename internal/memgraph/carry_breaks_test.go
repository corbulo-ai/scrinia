package memgraph_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/query"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestCarryEarlier_eachBreakOnce: a question on an earlier answer of n breaks, half of which it states itself, holds
// each break and each frontier handle once, at 2x1,000 and 2x4,000 breaks (the sizes at which the list scan
// BreakSet replaced was quadratic).
func TestCarryEarlier_eachBreakOnce(t *testing.T) {
	t.Parallel()
	h, archive := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "one-callable.txtar"))
	var fs []uint32
	for file := range archive.Files { // F, in whichever of the archive's files declares it
		in, err := h.Graph.Callables(context.Background(), file, "F")
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		require.NoError(t, err)
		fs = append(fs, in...)
	}
	require.Len(t, fs, 1)
	at := h.Graph.NodeID(fs[0])
	brk := func(i int) query.Break { // breaks told apart by their detail, all at the one node
		return query.Break{At: at, Kind: "absent", Reason: "unresolved", Detail: fmt.Sprint(i), Far: query.FarCandidates,
			FarKey: at, Candidates: []query.Edge{{From: at, To: at, Kind: "k", Evidence: query.Exact}}}
	}
	handle := func(i int) query.Frontier { return query.Frontier{At: at, Handle: fmt.Sprint(i)} }
	for _, n := range []int{1000, 4000} {
		earlier, s := &query.Section{}, &query.Section{}
		for i := range 2 * n {
			earlier.Breaks, earlier.Frontier = append(earlier.Breaks, brk(i)), append(earlier.Frontier, handle(i))
			if i%2 == 0 {
				s.Breaks, s.Frontier = append(s.Breaks, brk(i)), append(s.Frontier, handle(i))
			}
		}
		require.NoError(t, memgraph.CarryEarlier(h.Graph, s, earlier))
		require.Len(t, s.Breaks, 2*n, "each break once")
		require.Len(t, s.Frontier, 2*n, "each frontier handle once")
	}
}
