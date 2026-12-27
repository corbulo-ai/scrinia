package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// belowRun writes the below run (memgraph.BelowRun: per call-layer node the keys written at or below it and what
// there is not known, the read-below keys and the escapes) of the generation p names, before its reach run, which
// reads it, as one unit of a publication step of its own, as the reach run is (reachRun), within the run's limits
// (QuestionMemory its step's budget, the held generation its cost, capacity.GenerationCost). It reads the value-flow
// record (valueFlowRun, made before it: the callee sets of calls through a function value). Its key is the manifest
// and the code that computes the record (the record's name, store.GenBelowName); a record the manifest has under that
// name is reused. A unit that fails, fails alone, and so does one whose key sets and tabulations would
// take it past its step's budget (run.Spec.StopAtBudget: it never holds more than the claim allows): the generation
// gets an Absent below record with the failure's class and reason (absentDetail: Budget names the limit), every
// answer that decides a call is incomplete, and the publication goes on. Its lines: the record's nodes with a
// non-empty key set, its distinct key sets and keys, or its absence (the generation's), and whether this run made
// it, the run's microseconds and steps (memgraph's work count, never time).
//
// held is a generation already held (its publication load), nil when none is; items is how many wiring items it
// holds (-1: not known). Only when held is nil does this unit load the generation, which it then hands on (with its
// wiring items) to the runs after it, so the generation is loaded once per publication. The held graph holds
// the record once the wiring run joins it with the reach record (memgraph.Graph.JoinReach); the below run reads the
// value-flow record from the store, not from the load, so it runs over the publication load as it is.
func belowRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph, items int) (lines []run.CoverageLine, out *memgraph.Graph, outItems int, err error) {
	out, outItems = held, items
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "below run " + label, N: n, Written: written})
	}
	code := memgraph.BelowCode()
	stored := func() (bool, error) {
		r, ok, err := g.Below(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "below " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		// what it holds beyond its generation is charged as it is made (UseCharge); past its step's budget it stops,
		// and the generation's below record is Absent with reason Budget
		StopAtBudget: true,
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("below run"), []byte(g.Pointer.Manifest), []byte(store.GenBelowName(code))), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			start := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			endLoad := prof.Phase("load")
			gr := out
			if gr == nil {
				var err error
				// fresh: a record an earlier publication of this manifest stored (a retry's) is no input of this one's
				// runs, which make or reuse each record in order (memgraph.LoadPublicationFresh)
				if gr, _, err = memgraph.LoadPublicationFresh(ctx, g, lim); err != nil {
					return nil, err
				}
				out, outItems = gr, gr.WiringItems()
			}
			endLoad()
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u) // its tabulations and key sets are the unit's
			// each build unit's portion is a sub-unit keyed by that unit's own stored inputs and the below code: a
			// one-function edit remakes the edited unit's portion, every other is reused
			gr.UsePortions(unitPortions(g, u, "below", code))
			gr.UseRelations(lim, exec.Scratch())
			// the callee sets of calls through a function value are the generation's value-flow record, made first
			// (valueFlowRun); an Absent one (its unit failed alone) fails this unit with its reason (memgraph.Graph.BelowRun)
			flow, ok, err := g.ValueFlow(ctx, memgraph.ValueFlowCode())
			if err != nil {
				gr.UseRelations(nil, "")
				gr.UsePortions(nil)
				gr.UseCharge(nil, nil)
				gr.UseProfile(nil)
				return nil, err
			}
			if !ok {
				flow = nil
			}
			r, work, err := gr.BelowRun(ctx, flow)
			gr.UseRelations(nil, "")
			gr.UsePortions(nil)
			gr.UseCharge(nil, nil)
			gr.UseProfile(nil)
			var ue *run.UnitError
			if errors.As(err, &ue) && ue.Reason == model.ReasonBudget && ue.Limit == "" {
				// the value-flow record it reads stopped at its budget, the step's budget this unit runs under too
				ue.Limit = lim.Get(capacity.QuestionMemory).Name
			}
			if err != nil {
				return nil, err
			}
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutBelow(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			built = 1
			line("microseconds", ran.Sub(start).Microseconds(), true)
			line("steps", work, true)
			lines = append(lines, prof.Lines(model.StagePublish, "below run")...)
			return []byte{1}, nil
		}),
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err != nil {
		return nil, nil, items, err
	}
	if len(res) != 1 {
		return nil, nil, items, fmt.Errorf("the below step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		r := store.AbsentBelow(res[0].Err.Reason, absentDetail(res[0].Err))
		if _, err := g.PutBelow(ctx, code, r); err != nil {
			return nil, nil, items, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, out, outItems, nil
	}
	r, ok, err := g.Below(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the below unit settled but the generation has no below record %s", store.ErrCorrupt, store.GenBelowName(code))
	}
	if err != nil {
		return nil, nil, items, err
	}
	var withKeys int64
	for _, sp := range r.Sets {
		if sp.N != 0 {
			withKeys++
		}
	}
	line("key components", int64(len(r.Sets)), false)
	line("key components writing keys", withKeys, false)
	line("keys", int64(r.Keys.Len()), false)
	line("made this run (0: reused)", built, true)
	return lines, out, outItems, nil
}
