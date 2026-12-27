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

// reachRun writes the reach run (memgraph.ReachRun) of the generation p names,
// after its call layer, as one unit of a publication step of its own (the ledger records it, its progress and its
// failure, as any unit's): the held generation is loaded within the run's limits (QuestionMemory its step's budget; it
// is admitted at the generation's cost and charges the run's facts as it makes them, capacity.ReachFactCost, stopping
// at its budget: run.Spec.StopAtBudget) and the reach run once from every entry, reading who calls each function value
// from the generation's value-flow record (made before it, held_runs.go); an Absent value-flow record fails the unit
// alone with its reason. Its key is the manifest and the code that computes the record (the record's
// name, store.GenReachName); a record the manifest has under that name is reused. A unit that fails, fails alone: the generation gets an Absent reach record with the failure's class and reason (absentDetail), every answer
// that needs it is incomplete, and the publication goes on. Its lines: the record's reached, complete and escaping
// callables, or its absence (the generation's), and whether this run made it, the load's and the run's
// microseconds, the run's steps (memgraph's work count, never time) and passes, the facts its tabulation holds and the
// cells its follows made (the entries it retains), and the held bytes (the run's).
//
// The run holds the below run's record first (memgraph.Graph.HoldBelow: the forward follow's gate at calls), which
// the below run stores before it. held is the generation the below run held (its publication load), nil when it held
// none, and items its wiring items (-1: not known); only when held is nil does this unit load the generation. out is
// the generation held after the unit (nil when none was held), outItems its wiring items. The wiring run joins it with
// the record just stored (memgraph.Graph.JoinReach) inside its own unit, so a failure there is the wiring run's and
// never touches the reach record this unit stored; the similarity run reads it after.
func reachRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph, items int) (lines []run.CoverageLine, out *memgraph.Graph, outItems int, err error) {
	out, outItems = held, items
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "reach run " + label, N: n, Written: written})
	}
	code := memgraph.ReachCode()
	var heldBelow *memgraph.Graph // the graph an attempt of the unit has made hold the below record
	stored := func() (bool, error) {
		r, ok, err := g.Reach(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	built := int64(0)
	spec := run.Spec{
		ID: run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "reach " + g.Pointer.Manifest},
		// admitted at what it surely holds, the generation; the run's facts are charged as it makes them
		// (capacity.ReachFactCost), so a run whose facts pass its step's budget stops there (Absent, Budget) and never
		// runs beyond the run's claim
		Cost:         capacity.GenerationCost(g.PartBytes()),
		StopAtBudget: true,
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("reach run"), []byte(g.Pointer.Manifest), []byte(store.GenReachName(code))), nil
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
			}
			below, _, err := g.Below(ctx, memgraph.BelowCode())
			if err != nil {
				return nil, err
			}
			// the whole record: the forward follow's gate at calls reads what runs below a call (memgraph belowAt:
			// a call through a function value runs the callees the record closes), and the run summary's
			// registrations, which the reach from entries steps (memgraph.Graph.JoinRuns)
			if gr != heldBelow { // held once per graph: an attempt the ledger asks to yield runs again on it
				if err := gr.HoldBelow(below); err != nil {
					return nil, err
				}
				heldBelow = gr
			}
			endLoad()
			loaded := exec.Now()
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u) // the run's facts are the unit's
			defer gr.UseCharge(nil, nil)
			// who calls each function value is the generation's value-flow record, made first (valueFlowRun); an Absent
			// one (its unit failed alone) fails this unit with its reason (memgraph.Graph.ReachRun)
			flow, ok, err := g.ValueFlow(ctx, memgraph.ValueFlowCode())
			if err != nil {
				gr.UseProfile(nil)
				return nil, err
			}
			if !ok {
				flow = nil
			}
			r, st, err := gr.ReachRun(ctx, flow)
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
			if _, err := g.PutReach(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			// nothing after the record is stored can fail this unit: a failure would store an Absent record over it
			out, outItems = gr, gr.WiringItems()
			built = 1
			line("load microseconds", loaded.Sub(start).Microseconds(), true)
			line("microseconds", ran.Sub(loaded).Microseconds(), true)
			line("steps", st.Work, true)
			line("facts", st.Facts, true)
			line("members read", st.Members, true)
			line("held array bytes", gr.ArrayBytes(), true)
			line("indirect call sites", int64(st.Sites), true)
			line("indirect call sites closed", int64(st.Closed), true)
			lines = append(lines, prof.Lines(model.StagePublish, "reach run")...)
			return []byte{1}, nil
		}),
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err != nil {
		return nil, nil, outItems, err
	}
	if len(res) != 1 {
		return nil, nil, outItems, fmt.Errorf("the reach step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutReach(ctx, code, store.AbsentReach(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, nil, outItems, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, out, outItems, nil
	}
	r, ok, err := g.Reach(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the reach unit settled but the generation has no reach record %s", store.ErrCorrupt, store.GenReachName(code))
	}
	if err != nil {
		return nil, nil, outItems, err
	}
	var reached, complete, escapes int64
	for i := range r.Reached {
		if r.Reached[i] != 0 {
			reached++
		}
		complete += int64(r.Complete[i])
		escapes += int64(r.Escapes[i])
	}
	line("reached nodes", reached, false)
	line("complete caller sets", complete, false)
	line("escaping values", escapes, false)
	line("made this run (0: reused)", built, true)
	return lines, out, outItems, nil
}

// absentDetail is the text an Absent publication record stores for a unit's failure: its class and reason, which the
// same input fails with every time, and for a unit stopped at its budget the limit it reached (its name, never its bytes). The failure's message stays in the ledger and the report: it may name a temporary
// file, a byte count of the claim or a panic's values, and the record's bytes must not depend on them (the same manifest stores the same bytes under any claim).
func absentDetail(e *run.UnitError) string {
	if e.Reason == model.ReasonBudget && e.Limit != "" {
		return fmt.Sprintf("%v failure (%v, limit %s)", e.Class, e.Reason, e.Limit)
	}
	return fmt.Sprintf("%v failure (%v)", e.Class, e.Reason)
}

// lacksNow reports whether a stored record that lacks input reason lacks (Head.Lacks; ReasonInvalid: none) serves a
// publication whose input is Absent with reason now (ReasonInvalid: present): a record made with every input present
// serves always, and one made without an input only while that input is still absent for the same reason: a
// record made without the reach record is made again once the reach record is present.
func lacksNow(lacks, now model.Reason) bool {
	return lacks == model.ReasonInvalid || lacks == now
}

// madeWithout is the coverage label of a record made without its input record what ("reach", "wiring"), Absent with
// reason (run-inspect prints it under the unit's run).
func madeWithout(what string, reason model.Reason) string {
	return fmt.Sprintf("made without the %s record (%v)", what, reason)
}
