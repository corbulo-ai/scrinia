package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestWork_aRepeatedPassCounts: the step counter counts every pass of engine work, the run's own counts
// included. A count summed at every sub-query answer (every object index and sub-run visited each time) was 79% of a
// below run's CPU while the run's steps did not grow with it; counting the count's visits makes a pass repeated over
// the run's state show as steps. Each count visits two object indexes and one sub-run (which visits nothing of its
// own): repeated, the count grows by three per pass, and stays the same once nothing is visited.
func TestWork_aRepeatedPassCounts(t *testing.T) {
	t.Parallel()
	ix := func() *cellbind.Index { return cellbind.NewIndex(&model.AcrossFacts{}) }
	sub := &run{res: &Result{}}
	r := &run{res: &Result{Scanned: 5}, objs: map[uint32]*objFn{1: {ix: ix()}, 2: {ix: ix()}},
		subs: map[*SubQuery]*subRun{{}: {r: sub}}}
	first := r.work()
	second := r.work()
	third := r.work()
	require.Equal(t, int64(5+1), first, "the scanned rows and the first count's visit of the sub-run")
	require.Equal(t, int64(1), second-first, "a repeated count adds its visit")
	require.Equal(t, int64(1), third-second)

	bare := &run{res: &Result{Scanned: 5}}
	require.Equal(t, bare.work(), bare.work(), "a run with nothing to visit counts its scanning alone")
	require.Equal(t, int64(5), bare.scanSteps())
}
