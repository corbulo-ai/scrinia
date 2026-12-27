package indexer

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// The units' share the claim functions invert is the share capacity gives a step's units (ResolveMemory,
// QuestionMemory): one implementation of the 3/4.
func TestRunClaim_shareIsTheUnitsShare(t *testing.T) {
	for _, claim := range []int64{MinRunClaimBytes(), 16 << 30, 32 << 30, 96 << 30} {
		lim, err := capacity.Effective(claim, 8)
		require.NoError(t, err)
		require.Equal(t, claim/unitShareDen*unitShareNum, lim.Value(capacity.ResolveMemory), "claim %d", claim)
		require.Equal(t, claim/unitShareDen*unitShareNum, lim.Value(capacity.QuestionMemory), "claim %d", claim)
	}
}

func TestRunClaimFromPeak(t *testing.T) {
	const gib = int64(1) << 30
	tests := []struct {
		name        string
		peak, claim int64
		want        int64
		filled      bool
	}{
		{name: "Jupiter Lend: 2.9 GB charged under 32 GiB", peak: 2_900_000_000, claim: 32 * gib,
			want: (2_900_000_000*2*4+2)/3 + MinRunClaimBytes()},
		{name: "a run whose units were all reused charges nothing: the smallest claim", peak: 0, claim: 32 * gib,
			want: MinRunClaimBytes()},
		{name: "Uniswap: 24.6 GB, 95% of the 24 GiB units' share: it filled its claim", peak: 24_600_000_000,
			claim: 32 * gib, want: 32 * gib, filled: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			need, filled, derivation, err := RunClaimFromPeak(tt.peak, tt.claim)
			require.NoError(t, err)
			require.Equal(t, tt.want, need)
			require.Equal(t, tt.filled, filled)
			require.NotEmpty(t, derivation)
		})
	}
	_, _, _, err := RunClaimFromPeak(-1, 32*gib)
	require.Error(t, err)
	_, _, _, err = RunClaimFromPeak(1, 1)
	require.Error(t, err, "a claim below the smallest")
}

func TestRunClaimFromSource(t *testing.T) {
	lim, err := capacity.Effective(MinRunClaimBytes(), 1)
	require.NoError(t, err)
	perByte := max(lim.Value(capacity.ResolveBytesPerSourceByte), lim.Value(capacity.SyntaxTreeBytesPerSourceByte))
	need, derivation, err := RunClaimFromSource(30 << 20)
	require.NoError(t, err)
	require.Equal(t, (int64(30<<20)*perByte*4+2)/3+MinRunClaimBytes(), need)
	require.Contains(t, derivation, "ResolveBytesPerSourceByte")
	need, _, err = RunClaimFromSource(0)
	require.NoError(t, err)
	require.Equal(t, MinRunClaimBytes(), need)
	_, _, err = RunClaimFromSource(-1)
	require.Error(t, err)
}

// the report a caller keeps names every unit stopped at its budget with the claim it needed, step by step, not
// only the most of them (Report.NeededClaim): a run's caller states each unit its generation lacks.
func TestReportOf_namesEveryBudgetStop(t *testing.T) {
	r := run.Report{NeededClaim: 9 << 30, NeededBy: "Publish value-flow m", Steps: []run.StepReport{
		{Stage: model.StageDerive},
		{Stage: model.StagePublish, BudgetStops: []run.BudgetStop{
			{Unit: "value-flow m", Limit: "QuestionMemory", Needs: 6 << 30, NeedsClaim: 9 << 30},
			{Unit: "reach m", Limit: "QuestionMemory", Needs: 5 << 30, NeedsClaim: 7 << 30}}},
	}}
	got := reportOf(r)
	require.Equal(t, []BudgetStop{{Unit: "Publish value-flow m", Claim: 9 << 30}, {Unit: "Publish reach m", Claim: 7 << 30}},
		got.BudgetStops)
	require.Equal(t, int64(9<<30), got.NeededClaim)
}
