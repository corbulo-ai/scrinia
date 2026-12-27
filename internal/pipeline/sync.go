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

// syncRun writes the sync run (memgraph.SyncRun: per channel send, whether a close of its channel is reachable; per
// event row, the objects it acts on; per access, the locks held there) of the generation g names, after its reach run, whose record the origins it follows read (a parameter's callers),
// as one unit of a publication step of its own, as the network run is (networkRun), within the run's limits
// (QuestionMemory its step's budget, the held generation its cost, capacity.GenerationCost). Its key is the manifest
// and the code that computes the record (the record's name, store.GenSyncName); a record the manifest has under
// that name is reused. A unit that fails, fails alone: the generation gets an Absent sync record with
// the failure's class and reason, every send keeps SendOnClosed with its closer not known, no event names its objects
// and no lock is held, and the publication goes on. With the reach record absent the run goes on without it:
// every caller set is Open for the reach record's reason (a closer or an event's objects not known for it; no lock
// held at a function's entry and no parameter owned, as for any open caller set), and the record states it was made
// without it (Head.Lacks), reused only while the reach record stays absent for that reason (lacksNow). Its lines: the
// sends by decision, the event, held and entry rows, the input it was made without, or its absence, and whether this
// run made it.
//
// held is the generation the publication's earlier runs hold, joined with their reach record (nil when none did:
// every record before was reused); with none, the run loads the generation once, with its stored records.
func syncRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph) ([]run.CoverageLine, error) {
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "sync run " + label, N: n, Written: written})
	}
	code := memgraph.SyncCode()
	// lacks is the reach record's Absent reason: the input a sync record made now goes without
	lacks := func() (model.Reason, error) {
		rr, ok, err := g.Reach(ctx, memgraph.ReachCode())
		if err != nil {
			return model.ReasonInvalid, err
		}
		if !ok {
			return model.ReasonInvalid, fmt.Errorf("%w: the sync run found no reach record %s", store.ErrCorrupt, store.GenReachName(memgraph.ReachCode()))
		}
		return rr.Head.Absent, nil
	}
	stored := func() (bool, error) {
		r, ok, err := g.Sync(ctx, code)
		if err != nil || !ok || r.Head.Absent != model.ReasonInvalid {
			return false, err
		}
		want, err := lacks()
		return lacksNow(r.Head.Lacks, want), err
	}
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "sync " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		// its shared tabulations are charged as they grow (UseCharge); past its step's budget it stops, and the
		// generation's sync record is Absent with reason Budget
		StopAtBudget: true,
		// the key states whether the reach record the run reads is present, as the wiring run's does
		Key: func([]run.Result) (run.Key, error) {
			without, err := lacks()
			if err != nil {
				return run.Key{}, err
			}
			return run.KeyOf([]byte("sync run"), []byte(g.Pointer.Manifest), []byte(store.GenSyncName(code)),
				[]byte(without.String())), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			without, err := lacks()
			if err != nil {
				return nil, err
			}
			start := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			endLoad := prof.Phase("load")
			gr, loads := held, int64(0)
			if gr != nil && !gr.Joined() {
				// the reach run's load, which no wiring run joined (no wiring item): joined here, as a reader's load
				if _, err := gr.JoinReach(ctx); err != nil {
					return nil, err
				}
			}
			if gr == nil {
				var err error
				if gr, _, err = memgraph.Profile(ctx, g, lim, nil, nil); err != nil {
					return nil, err
				}
				loads = 1
			}
			endLoad()
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u) // its relations' tabulations are the unit's
			// each build unit's sends and channel ops are a sub-unit keyed by that unit's stored inputs and the sync code:
			// a one-function edit remakes the edited unit's portion alone
			gr.UsePortions(unitPortions(g, u, "sync", code))
			gr.UseRelations(lim, exec.Scratch())
			// the closers are read from the generation's value-flow record, made first (valueFlowRun); without one
			// (an Absent record) every closer is open for its reason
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
			r, err := gr.SyncRun(ctx, flow)
			gr.UseRelations(nil, "")
			gr.UsePortions(nil)
			gr.UseCharge(nil, nil)
			gr.UseProfile(nil)
			if err != nil {
				return nil, err
			}
			r.Head.Lacks = without
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutSync(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			built = 1
			line("generation loads", loads, true)
			line("microseconds", ran.Sub(start).Microseconds(), true)
			lines = append(lines, prof.Lines(model.StagePublish, "sync run")...)
			return []byte{1}, nil
		}),
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err != nil {
		return nil, err
	}
	if len(res) != 1 {
		return nil, fmt.Errorf("the sync step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutSync(ctx, code, store.AbsentSync(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, nil
	}
	r, ok, err := g.Sync(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the sync unit settled but the generation has no sync record %s", store.ErrCorrupt, store.GenSyncName(code))
	}
	if err != nil {
		return nil, err
	}
	var closed, never, unknown int64
	for i, c := range r.Closed {
		switch {
		case c == 1:
			closed++
		case r.Why[i] == model.ReasonInvalid:
			never++
		default:
			unknown++
		}
	}
	if r.Head.Lacks != model.ReasonInvalid {
		line(madeWithout("reach", r.Head.Lacks), 1, false)
	}
	line("sends closed", closed, false)
	line("sends never closed", never, false)
	line("sends closer unknown", unknown, false)
	line("event rows", int64(r.Head.Events), false)
	line("held rows", int64(r.Head.Held), false)
	line("entry rows", int64(r.Head.Entries), false)
	line("held items", int64(r.Head.Items), false)
	line("made this run (0: reused)", built, true)
	return lines, nil
}
