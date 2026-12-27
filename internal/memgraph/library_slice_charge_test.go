package memgraph

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSliceFactsBytes_isTheirLiveHeap: what the held library summaries are charged (sliceBuild.bytes) is the live heap
// they hold, within 0.95 to 1.2, where one summary's lines are listed at many sites (loadSiteLines lists the same
// strings at each). Before, each site's copy of a line was counted: 333 MB charged on Polygon's persist run, whose
// whole run held 120 MB.
func TestSliceFactsBytes_isTheirLiveHeap(t *testing.T) {
	base := liveAfterGC()
	texts := make([][]string, 50) // the summaries' lines (summaryTexts)
	for i := range texts {
		for j := range 4 {
			texts[i] = append(texts[i], strings.Repeat(fmt.Sprintf("callee pkg.F%d line %d; ", i, j), 4))
		}
	}
	b := newSliceBuild()
	for s := range 40_000 { // sites, each listing one summary's lines and one operand line of its own
		k := [2]uint32{uint32(s), 1}
		b.summary(k, uint32(s%len(texts)), texts[s%len(texts)])
		b.line(k, fmt.Sprintf("operand %d is the receiver", s))
	}
	b.listed = nil // the build's own index, dropped once loaded (loadSiteLines keeps only at)
	live := liveAfterGC() - base
	charged := b.bytes()
	t.Logf("charged %d, live %d (%.2f)", charged, live, float64(charged)/float64(live))
	require.GreaterOrEqual(t, float64(charged), 0.95*float64(live))
	require.LessOrEqual(t, float64(charged), 1.2*float64(live))
}
