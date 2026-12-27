package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// advisoriesRun stores the generation's advisories (link.PlaceAdvisories), made once when the generation
// is published, from the run's OSV report and the generation's library units. The run failing alone stores an Absent
// record: every advisory's place is then unknown.
func advisoriesRun(ctx context.Context, exec *run.Executor, src store.Source, next store.Pointer, advs []osv.Advisory, held string,
	langs []lang.Language) ([]run.CoverageLine, error) {
	code, err := link.AdvisoryCode()
	if err != nil {
		return nil, err
	}
	lcode, err := link.LibraryCallCode()
	if err != nil {
		return nil, err
	}
	report, err := json.Marshal(advs)
	if err != nil {
		return nil, fmt.Errorf("encoding the advisories: %w", err)
	}
	g, err := store.OpenGeneration(ctx, src, next)
	if err != nil {
		return nil, err
	}
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "advisories " + label, N: n, Written: written})
	}
	stored := func() (bool, error) {
		r, ok, err := g.Advisories(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "advisories " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()), // a bound: the run reads a part of what a held generation holds
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("advisories"), []byte(g.Pointer.Manifest), []byte(store.GenAdvisoriesName(code)), report, []byte(held),
				[]byte(store.GenLibraryCallsName(lcode))), nil
		},
		Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			r, err := link.PlaceAdvisories(ctx, g, advs, held, langs)
			if err != nil {
				return nil, err
			}
			lc, ok, err := g.LibraryCalls(ctx, lcode)
			if err != nil {
				return nil, err
			}
			if !ok || lc.Head.Absent != model.ReasonInvalid {
				return nil, fmt.Errorf("advisories: the generation's library summaries at its calls are not stored")
			}
			if err := link.AdvisoryReach(ctx, g, r, lc); err != nil {
				return nil, err
			}
			if _, err := g.PutAdvisories(ctx, code, r); err != nil {
				return nil, err
			}
			placed := map[uint32]bool{}
			for i, a := range r.Targets.Advisory {
				if r.Targets.Unit[i] != model.NoIndex {
					placed[a] = true
				}
			}
			reached, open := map[uint32]bool{}, map[uint32]bool{}
			for i, a := range r.Reach.Advisory {
				if r.Reach.Reached[i] == 1 {
					reached[a] = true
				} else {
					open[a] = true
				}
			}
			line("listed", int64(r.Head.Advisories), true)
			line("placed", int64(len(placed)), true)
			line("reached by a call", int64(len(reached)), true)
			line("possibly reached by a call (open)", int64(len(open)), true)
			return []byte{1}, nil
		},
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err == nil && len(res) != 1 {
		err = fmt.Errorf("the advisory step returned %d results for its one unit", len(res))
	}
	if err == nil && res[0].State == run.StateFailed {
		_, err = g.PutAdvisories(ctx, code, store.AbsentAdvisories(res[0].Err.Reason, absentDetail(res[0].Err)))
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
	}
	return lines, errors.Join(err, g.Close())
}
