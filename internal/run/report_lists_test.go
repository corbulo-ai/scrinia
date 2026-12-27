package run

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The report names every failed unit, every unresolved library unit and every unit that ran with its time:
// report.json holds each whole list, slowest first for the times; the text names the first ReportFailures failures and
// unresolved units and the ReportSlowest slowest, and says how many more report.json lists.
func TestReport_listsAreWholeTextNamesTheFirst(t *testing.T) {
	t.Parallel()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 1)
	require.NoError(t, err)
	b := newReportBuilder("p/r/c", ModeRun, model.StageInvalid, capacity.MinClaimBytes(), lim)
	failN, unresolvedN, doneN := int(lim.Value(capacity.ReportFailures))+7, int(lim.Value(capacity.ReportFailures))+3, 40
	at := time.Unix(0, 0)
	unit := func(kind string, i int) UnitID {
		return UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: fmt.Sprintf("%s-%02d", kind, i)}
	}
	for i := range failN {
		b.Emit(UnitFinished{ID: unit("failed", i), State: StateFailed, Ran: true, Start: at, End: at.Add(time.Duration(i+1) * time.Millisecond),
			Err: &UnitError{Class: ClassDeterministic, Reason: model.ReasonParseRecovery, Message: "bad"}})
	}
	for i := range unresolvedN {
		b.Emit(UnitFinished{ID: unit("library", i), State: StateFailed, Ran: true, Library: true, Start: at, End: at,
			Err: &UnitError{Class: ClassInternal, Reason: model.ReasonInternalFailure, Message: "defect"}})
	}
	for i := range doneN {
		b.Emit(UnitFinished{ID: unit("done", i), State: StateDone, Ran: true, Start: at, End: at.Add(time.Duration(100+i) * time.Millisecond)})
	}
	r := b.build()
	require.Len(t, r.Steps, 1)
	s := r.Steps[0]
	require.Len(t, s.Failures, failN, "every failed unit is named")
	require.Len(t, s.UnresolvedUnits, unresolvedN, "every unresolved library unit is named")
	require.Len(t, s.Slowest, failN+unresolvedN+doneN, "every unit that ran is named with its time")
	for i := 1; i < len(s.Slowest); i++ {
		require.GreaterOrEqual(t, s.Slowest[i-1].Duration, s.Slowest[i].Duration, "slowest first")
	}
	require.Equal(t, "done-39", s.Slowest[0].Unit)

	text := r.Text()
	require.Equal(t, int(lim.Value(capacity.ReportFailures)), strings.Count(text, "\nfailed Resolve: failed-"), "the text names the first failures")
	require.Equal(t, int(lim.Value(capacity.ReportFailures)), strings.Count(text, "\nunresolved library unit Resolve: library-"))
	require.Contains(t, text, "failed Resolve: 7 more failed units (report.json names every one)")
	require.Contains(t, text, "unresolved library unit Resolve: 3 more (report.json names every one)")
	slowest := ""
	for _, l := range strings.Split(text, "\n") {
		if strings.HasPrefix(l, "slowest Resolve: ") {
			slowest = l
		}
	}
	require.Equal(t, int(lim.Value(capacity.ReportSlowest)), strings.Count(slowest, " · ")+1, "the text names the slowest few")
	require.Contains(t, slowest, fmt.Sprintf("(of %d units that ran; report.json names every one)", failN+unresolvedN+doneN))
}
