package run

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestGrow_aBudgetStopNamesTheClaimItNeeds: a unit stopped at its budget records what it needed (what it held and the
// growth it asked past the budget) and the claim that holds it, above the claim it ran under; the run report names
// the stop and the claim the project's next run needs (Report.NeededClaim), in report.txt too. The same at widths 1,
// 2, 4 and 8. Before, the stop recorded only the limit's name, so the next run's claim never grew past it.
func TestGrow_aBudgetStopNamesTheClaimItNeeds(t *testing.T) {
	var got []string
	for _, width := range []int{1, 2, 4, 8} {
		cfg := testConfig(t, t.TempDir())
		cfg.Width = width
		e := open(t, cfg, ModeRun)
		budget := e.lim.Value(capacity.QuestionMemory)
		chunk := budget / 64
		res, err := e.Step(context.Background(), growStep(t, []int64{budget / 8, 2 * budget, budget / 8, budget / 4}, chunk, -1))
		require.NoError(t, err)
		rep, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		stop := res[1].Err
		require.True(t, stop.StoppedAtBudget())
		require.Greater(t, stop.Needs, budget, "width %d: it needs more than the budget it stopped at", width)
		require.LessOrEqual(t, stop.Needs, budget+chunk, "width %d: it needs what it held and the growth it asked", width)
		want, err := capacity.ClaimHolding(capacity.QuestionMemory, stop.Needs)
		require.NoError(t, err)
		require.Equal(t, want, stop.NeedsClaim)
		require.Greater(t, stop.NeedsClaim, cfg.Claim, "width %d: the claim it needs is above the one it ran under", width)
		require.Equal(t, []BudgetStop{{Unit: "grow 1", Limit: "QuestionMemory", Needs: stop.Needs, NeedsClaim: stop.NeedsClaim}},
			rep.Steps[0].BudgetStops)
		require.Equal(t, stop.NeedsClaim, rep.NeededClaim)
		require.Equal(t, "Publish grow 1", rep.NeededBy)
		text := rep.Text()
		require.Contains(t, text, fmt.Sprintf("stopped at budget Publish: grow 1 needs %d bytes of QuestionMemory: a claim of %d bytes holds it",
			stop.Needs, stop.NeedsClaim))
		require.Contains(t, text, fmt.Sprintf("needed claim: %d bytes, for Publish grow 1", stop.NeedsClaim))
		got = append(got, fmt.Sprint(stop.Needs, stop.NeedsClaim))
	}
	require.Equal(t, strings.Repeat(got[0]+" ", 4), strings.Join(got, " ")+" ", "every width records the same need")
}

// TestGrow_aRunWithNoBudgetStopNeedsNoClaim: a run whose units all fit names no stop and no needed claim.
func TestGrow_aRunWithNoBudgetStopNeedsNoClaim(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	budget := e.lim.Value(capacity.QuestionMemory)
	_, err := e.Step(context.Background(), growStep(t, []int64{budget / 8, budget / 4}, budget/64, -1))
	require.NoError(t, err)
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Empty(t, rep.Steps[0].BudgetStops)
	require.Zero(t, rep.NeededClaim)
	require.NotContains(t, rep.Text(), "needed claim")
}

// TestGrow_aUnitCostingMoreThanTheBudgetNeedsItsCost: a unit whose cost is above its step's whole budget is
// admitted at the budget and runs alone; when it stops at its first growth, it needs its cost and that growth, and
// the claim that holds them, not the budget it was clamped to plus the growth. Keycloak's publication units each
// cost more than the 3.26 GB QuestionMemory of a 4.35 GB claim and named a claim 1.1% above it: a run at that claim
// stops them again. The same at widths 1, 2, 4 and 8.
func TestGrow_aUnitCostingMoreThanTheBudgetNeedsItsCost(t *testing.T) {
	var got []string
	for _, width := range []int{1, 2, 4, 8} {
		cfg := testConfig(t, t.TempDir())
		cfg.Width = width
		e := open(t, cfg, ModeRun)
		budget := e.lim.Value(capacity.QuestionMemory)
		chunk := budget / 64
		s := growStep(t, []int64{budget / 8, budget / 4}, chunk, -1)
		cost := 3 * budget
		s.Units[1].Cost = cost
		res, err := e.Step(context.Background(), s)
		require.NoError(t, err)
		_, err = e.Close(OutcomeCompleted)
		require.NoError(t, err)
		stop := res[1].Err
		require.True(t, stop.StoppedAtBudget(), "width %d", width)
		require.Equal(t, cost+chunk, stop.Needs, "width %d: it needs its cost and the growth it asked", width)
		want, err := capacity.ClaimHolding(capacity.QuestionMemory, cost+chunk)
		require.NoError(t, err)
		require.Equal(t, want, stop.NeedsClaim, "width %d", width)
		got = append(got, fmt.Sprint(stop.Needs, stop.NeedsClaim))
	}
	require.Equal(t, strings.Repeat(got[0]+" ", 4), strings.Join(got, " ")+" ", "every width records the same need")
}

// TestGrow_aUnitWhoseInputStoppedNamesThatInput: a unit that fails with the Budget stop of a record it reads
// (pipeline below and reach after value-flow stopped) is listed among the stops with no need of its own, and the
// report says its input stopped; before, it read "needs 0 bytes of QuestionMemory: a claim of 0 bytes holds it".
func TestGrow_aUnitWhoseInputStoppedNamesThatInput(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	budget := e.lim.Value(capacity.QuestionMemory)
	s := growStep(t, []int64{2 * budget}, budget/64, -1)
	s.Units = append(s.Units, Spec{
		ID:           UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "reads 0"},
		Key:          func([]Result) (Key, error) { return KeyOf([]byte("reads 0")), nil },
		StopAtBudget: true,
		Work: func(context.Context, Unit, []Result) ([]byte, error) {
			return nil, &UnitError{Class: ClassTransient, Reason: model.ReasonBudget, Limit: "QuestionMemory",
				Message: "the generation's value-flow record is Absent (Budget)"}
		},
	})
	_, err := e.Step(context.Background(), s)
	require.NoError(t, err)
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Len(t, rep.Steps[0].BudgetStops, 2)
	require.Equal(t, "Publish grow 0", rep.NeededBy, "the unit that grew past its budget sizes the claim")
	text := rep.Text()
	require.Contains(t, text, "stopped at budget Publish: reads 0: a record it reads stopped at its budget (QuestionMemory)")
	require.NotContains(t, text, "a claim of 0 bytes")
}
