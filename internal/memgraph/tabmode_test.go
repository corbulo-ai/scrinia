package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// Every branch the engine takes for a tabulation reads one mode value (tabMode): a run with no log tabulates
// nothing; a sub-query's log is tabSub; a whole question's is tabWhole; a relation's is tabRelation.
func TestTabulationModes(t *testing.T) {
	t.Parallel()
	r := &run{}
	require.False(t, r.tabulating())
	require.False(t, r.subTabulation())
	require.False(t, r.wholeTabulation())
	require.False(t, r.relationTabulation())
	for _, tt := range []struct {
		mode            tabMode
		sub, whole, rel bool
	}{{tabSub, true, false, false}, {tabWhole, false, true, false}, {tabRelation, false, false, true}} {
		lg, err := newSubLog(&Desc{Name: "modes"}, tt.mode)
		require.NoError(t, err)
		r.log = lg
		require.True(t, r.tabulating())
		require.Equal(t, tt.sub, r.subTabulation())
		require.Equal(t, tt.whole, r.wholeTabulation())
		require.Equal(t, tt.rel, r.relationTabulation())
	}
}
