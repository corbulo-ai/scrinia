package run

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// timedPhase is one phase a unit marks: its name and how long it runs on the run's clock.
type timedPhase struct {
	name string
	took time.Duration
}

// TestUnitPhases_statedOnceQuietAndSlowestInReport: a unit's phases (Unit.Profile) are stated in the ledger only once
// the unit has run UnitPhaseQuiet, and the report carries the phases of its step's ReportSlowest slowest units that ran
// at least that long; a quicker unit adds no record and no line, and a slow one outside the slowest adds no line.
func TestUnitPhases_statedOnceQuietAndSlowestInReport(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	unit := func(name string, phases ...timedPhase) Spec {
		return Spec{ID: UnitID{Step: model.StageLink, Kind: UnitBuildUnit, Name: name},
			Key: func([]Result) (Key, error) { return KeyOf([]byte(name)), nil },
			Work: func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
				at := clock.Now()
				for _, ph := range phases {
					end := u.Profile().Phase(ph.name)
					at = at.Add(ph.took)
					clock.set(at)
					end()
				}
				return []byte(name), nil
			}}
	}
	slowest := int(lim.Value(capacity.ReportSlowest))
	units := []Spec{unit("quick", timedPhase{"touched", 2 * time.Second}, timedPhase{"link", 2 * time.Second})}
	for k := range slowest + 1 { // slow-0 is the quickest of the slow units: outside the step's slowest
		units = append(units, unit(fmt.Sprintf("slow-%d", k), timedPhase{"touched", 6 * time.Second},
			timedPhase{"record", 5 * time.Second}, timedPhase{"link", time.Duration(k+1) * time.Second}))
	}
	for i := range units {
		if i > 0 {
			units[i].Deps = []int{i - 1} // one at a time: each unit's time is its own on the shared clock
		}
	}
	runStep(t, e, Step{Stage: model.StageLink, Memory: capacity.ResolveMemory, Units: units})
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	_, recs := ledgerEvents(t, cfg.Out)
	stated := map[string][]string{}
	for _, r := range recs {
		if r.Event == "progress" && r.UnitPhase != "" {
			stated[r.Unit] = append(stated[r.Unit], r.UnitPhase)
		}
	}
	want := map[string][]string{}
	for k := range slowest + 1 {
		want[fmt.Sprintf("slow-%d", k)] = []string{"link"} // entered 11 s in; touched and record started sooner
	}
	require.Equal(t, want, stated, "a phase is stated once its unit has run UnitPhaseQuiet")

	got := map[string]int64{}
	for _, c := range rep.Coverage {
		if strings.Contains(c.Label, " phase ") && strings.HasSuffix(c.Label, "wall microseconds") {
			got[c.Label] = c.N
		}
	}
	wantLines := map[string]int64{}
	for k := 1; k <= slowest; k++ {
		wantLines[fmt.Sprintf("slow-%d phase touched wall microseconds", k)] = 6_000_000
		wantLines[fmt.Sprintf("slow-%d phase record wall microseconds", k)] = 5_000_000
		wantLines[fmt.Sprintf("slow-%d phase link wall microseconds", k)] = int64(k+1) * 1_000_000
	}
	require.Equal(t, wantLines, got, "the step's ReportSlowest slowest units' phases, none of a quicker unit")
}
