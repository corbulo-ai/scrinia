package pipeline

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// valueFlowRun writes the value-flow run (memgraph.ValueFlowRun: per call through a function value, dispatch call,
// range over a function and channel op the creations reaching it, what it runs, and why more may) of the generation
// p names, first of the publication's runs over the held generation, as one unit of a publication step of its own,
// within the run's limits (QuestionMemory its step's budget, the held generation its cost, capacity.GenerationCost).
// It reads no record. Its key is the manifest and the code that computes the record (the record's name,
// store.GenValueFlowName); a record the manifest has under that name is reused, so a generation that has one makes
// nothing and one published before the run (none stored) makes it the next time its publication runs. A unit that
// fails, fails alone, and so does one that would take it past its step's budget (run.Spec.StopAtBudget:
// what it holds is charged as it grows): the generation gets an Absent value-flow record with the failure's class and
// reason, and the publication goes on. Its lines: the record's sites, the closed ones, its distinct sets and escaped
// callables, or its absence, and whether this run made it, the run's microseconds and steps (its work count, never
// time).
//
// held is a generation already held (its publication load), nil when none is; items is how many wiring items it holds
// (-1: not known). Only when held is nil does this unit load the generation, which it then hands on (with its wiring
// items) to the runs after it, so the generation is loaded once per publication.
func valueFlowRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph, items int) (lines []run.CoverageLine, out *memgraph.Graph, outItems int, err error) {
	out, outItems = held, items
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "value-flow run " + label, N: n, Written: written})
	}
	code := memgraph.ValueFlowCode()
	stored := func() (bool, error) {
		r, ok, err := g.ValueFlow(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	built := int64(0)
	spec := run.Spec{
		ID:           run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "value-flow " + g.Pointer.Manifest},
		Cost:         capacity.GenerationCost(g.PartBytes()),
		StopAtBudget: true,
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("value-flow run"), []byte(g.Pointer.Manifest), []byte(store.GenValueFlowName(code))), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			start := exec.Now()
			prof := run.NewProfile(exec.Now)
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) })
			exec.UnitProfile(u.ID(), prof)
			endLoad := prof.Phase("load")
			gr := out
			if gr == nil {
				var err error
				// fresh: a record an earlier publication of this manifest stored (a build stopped at its budget, then
				// built again at a larger claim) is no input of this one's runs, which make or reuse each record
				// in order (memgraph.LoadPublicationFresh); a held wiring record refuses the network run's routes
				if gr, _, err = memgraph.LoadPublicationFresh(ctx, g, lim); err != nil {
					return nil, err
				}
				out, outItems = gr, gr.WiringItems()
			}
			endLoad()
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u)
			r, work, err := gr.ValueFlowRun(ctx)
			gr.UseCharge(nil, nil)
			gr.UseProfile(nil)
			if err != nil {
				return nil, err
			}
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutValueFlow(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			built = 1
			line("microseconds", ran.Sub(start).Microseconds(), true)
			line("steps", work, true)
			lines = append(lines, prof.Lines(model.StagePublish, "value-flow run")...)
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
		return nil, nil, items, fmt.Errorf("the value-flow step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		r := store.AbsentValueFlow(res[0].Err.Reason, absentDetail(res[0].Err))
		if _, err := g.PutValueFlow(ctx, code, r); err != nil {
			return nil, nil, items, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, out, outItems, nil
	}
	r, ok, err := g.ValueFlow(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the value-flow unit settled but the generation has no value-flow record %s", store.ErrCorrupt, store.GenValueFlowName(code))
	}
	if err != nil {
		return nil, nil, items, err
	}
	var closed int64
	for _, why := range r.SiteWhy {
		if why == model.ReasonInvalid {
			closed++
		}
	}
	line("sites", int64(r.Head.Sites), false)
	line("sites closed", closed, false)
	line("distinct sets", int64(r.Head.Sets), false)
	line("escaped callables", int64(r.Head.Escapes), false)
	line("made this run (0: reused)", built, true)
	return lines, out, outItems, nil
}
