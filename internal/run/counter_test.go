package run

import (
	"slices"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/stretchr/testify/require"
)

// Every counter up to the last declared has its properties, a non-empty name and a reduction.
func TestCountersDeclared(t *testing.T) {
	require.Len(t, counterSpecs, int(counterEnd-1))
	for c := CounterInvalid + 1; c < counterEnd; c++ {
		require.True(t, c.Valid(), "counter %d has no properties", c)
		require.NotEmpty(t, c.Label("x"))
		require.NotEqual(t, ReduceInvalid, c.Reduce())
	}
	require.False(t, CounterInvalid.Valid())
}

func TestCountsReduceByCounter(t *testing.T) {
	c := Counts{}
	c.Add(CountBodies, "", 2)
	c.Add(CountBodies, "", 3)
	c.Add(CountDeriveLargestBody, "", 7)
	c.Add(CountDeriveLargestBody, "", 4)
	c.Add(CountBodiesAbsent, "Budget", 1)
	c.Add(CountLinkBlobsWritten, "", 5)
	require.Equal(t, int64(5), c[CountKey{CountBodies, ""}])
	require.Equal(t, int64(7), c[CountKey{CountDeriveLargestBody, ""}])
	m := Counts{}
	m.Merge(c)
	m.Merge(c)
	require.Equal(t, int64(10), m[CountKey{CountBodies, ""}])
	require.Equal(t, int64(7), m[CountKey{CountDeriveLargestBody, ""}])
	lines := c.Lines()
	require.Equal(t, []string{"blobs written this run (link)", "bodies", "bodies absent: Budget", "work units of the largest body"},
		[]string{lines[0].Label, lines[1].Label, lines[2].Label, lines[3].Label})
	for _, l := range lines {
		require.Equal(t, l.Label == "blobs written this run (link)", l.Written, l.Label)
	}
}

// Counts is Label's inverse: every counter's printed row is its own; a failed-unit counter's row is no other
// counter's (a reader names the failure by it); a row of another step, a cut name or a wider label is not its row.
func TestCounterCountsItsOwnRows(t *testing.T) {
	failed := []Counter{CountNoReturnFailed, CountDerivePartsFailed, CountAccessorUnitsFailed, CountMergeRangesFailed,
		CountNodesUnitsFailed, CountCallsUnitsFailed, CountLinkScansFailed, CountLinkUnitsFailed, CountImportsUnpublished,
		CountAcrossUnitsFailed, CountAcrossGroupsFailed}
	for c := CounterInvalid + 1; c < counterEnd; c++ {
		for _, detail := range []string{"internal InternalFailure", "example.com/m/a"} {
			label := c.Label(detail)
			if slices.Contains(failed, c) {
				var claims []Counter
				for o := CounterInvalid + 1; o < counterEnd; o++ {
					if _, ok := o.Counts(c.Stage(), label); ok {
						claims = append(claims, o)
					}
				}
				require.Equal(t, []Counter{c}, claims, "the row %q", label)
			}
			got, ok := c.Counts(c.Stage(), label)
			require.True(t, ok)
			if c.Label("") != c.Label("y") {
				require.Equal(t, detail, got)
			}
		}
	}
	tests := []struct {
		name  string
		stage model.Stage
		label string
		want  bool
	}{
		{"its row", model.StageLink, "merge ranges failed: internal InternalFailure", true},
		{"another step", model.StageDerive, "merge ranges failed: internal InternalFailure", false},
		{"its name cut short", model.StageLink, "merge ranges failed", false},
		{"a wider label", model.StageLink, "units: merge ranges failed: x", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, ok := CountMergeRangesFailed.Counts(tt.stage, tt.label)
			require.Equal(t, tt.want, ok)
		})
	}
}
