package pipeline

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// wiringRun writes the wiring run (memgraph.WiringRun) of the generation p names, after its reach run,
// as one unit of a publication step of its own, as the reach run is (reachRun), within the run's limits
// (QuestionMemory its step's budget, the held generation its cost, capacity.GenerationCost), over the generation the reach run held, joined with the reach record it made
// (memgraph.Graph.JoinReach), and the wiring run made once. Its key
// is the manifest and the code that computes the record (the record's name, store.GenWiringName); a record the
// manifest has under that name is reused while it lacks no input, or the same one (lacksNow). A unit that fails,
// fails alone: the generation gets an Absent wiring record with the failure's class and reason
// (absentDetail), every answer that needs it is incomplete, and the publication goes on. With the reach record
// absent the run goes on without it: every decision it reads the reach record for (a caller set: callerReason)
// is Open with the reach record's reason, and the record states it was made without it (Head.Lacks, the reach
// record's reason); the unit's key states the reach record's presence, and such a record is made again once the
// reach record is present. Its lines: the record's items with a router, on an Open router, with open roots and
// mounting another router, the input it was made without, or its absence (the generation's), and whether this run
// made it, the load's and the run's microseconds, the run's steps (memgraph's work count, never time), the router
// makers answered by their own run (memgraph.Graph.WiringRun) and the held bytes (the run's).
//
// held is the generation the reach run held; this unit joins it with the reach record (a failure there is this
// unit's, never the reach run's, and leaves held unusable: joined is then nil, else held). Only when the reach run held
// none (its record was reused, or its unit failed before storing it) does this unit load the generation, so the
// generation is loaded once per publication; with no wiring item (items 0) the record is the empty record, made
// without the graph, and held is not joined.
func wiringRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph, items int) (lines []run.CoverageLine, joined *memgraph.Graph, err error) {
	joined = held
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "wiring run " + label, N: n, Written: written})
	}
	code := memgraph.WiringCode()
	joinedAgain := 0 // the load callables the join decided again (JoinReach), joined by the first attempt
	// lacks is the reach record's Absent reason, the input a wiring record made now goes without (none with no
	// wiring item: the empty record reads no reach record)
	lacks := func() (model.Reason, error) {
		rr, ok, err := g.Reach(ctx, memgraph.ReachCode())
		if err != nil {
			return model.ReasonInvalid, err
		}
		if !ok {
			return model.ReasonInvalid, fmt.Errorf("%w: the wiring run found no reach record %s", store.ErrCorrupt, store.GenReachName(memgraph.ReachCode()))
		}
		if items == 0 {
			return model.ReasonInvalid, nil
		}
		return rr.Head.Absent, nil
	}
	stored := func() (bool, error) {
		r, ok, err := g.Wiring(ctx, code)
		if err != nil || !ok || r.Head.Absent != model.ReasonInvalid {
			return false, err
		}
		want, err := lacks()
		return lacksNow(r.Head.Lacks, want), err
	}
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "wiring " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		// its sub-query tabulations are charged as they grow (UseCharge); past its step's budget it stops, and the
		// generation gets an Absent wiring record (Budget), never a run beyond the claim
		StopAtBudget: true,
		// the key states whether the reach record the run reads is present (its Absent reason, none when present): a
		// wiring run that failed on an absent reach record is not reused once the reach record is present
		Key: func([]run.Result) (run.Key, error) {
			rr, ok, err := g.Reach(ctx, memgraph.ReachCode())
			if err != nil {
				return run.Key{}, err
			}
			if !ok {
				return run.Key{}, fmt.Errorf("%w: the wiring run found no reach record %s", store.ErrCorrupt, store.GenReachName(memgraph.ReachCode()))
			}
			return run.KeyOf([]byte("wiring run"), []byte(g.Pointer.Manifest), []byte(store.GenWiringName(code)),
				[]byte(rr.Head.Absent.String())), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			if items == 0 {
				if _, err := g.PutWiring(ctx, code, &model.WiringRecord{}); err != nil {
					return nil, err
				}
				built = 1
				return []byte{1}, nil
			}
			// the wiring run reads the reach record (its caller sets): over an Absent one it goes on, each caller set
			// Open for the reach record's reason (the joined graph holds it: callerReason), and the record states it
			// lacks the reach record, so it is made again once a later publication stores a present one (stored)
			without, err := lacks()
			if err != nil {
				return nil, err
			}
			start := exec.Now()
			// the generation as a reader's load holds it: the reach run's load joined with the record it stored
			// (memgraph.Graph.JoinReach), or loaded here when the reach run held none
			gr := held
			if held != nil {
				// joined once: an attempt the ledger asks to yield runs again on the joined graph
				if !held.Joined() {
					joined = nil // until it is joined whole: a join that fails or panics leaves held unusable
					if joinedAgain, err = held.JoinReach(ctx); err != nil {
						return nil, err
					}
					joined = held
				}
				line("load callables decided again", int64(joinedAgain), true)
			} else {
				if gr, _, err = memgraph.Profile(ctx, g, lim, nil, nil); err != nil {
					return nil, err
				}
			}
			loaded := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions; its load is the line above
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			endRun := prof.Phase("run")
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u) // the run's tabulations are the unit's
			r, work, alone, makers, err := gr.WiringRun(ctx, lim)
			gr.UseCharge(nil, nil)
			gr.UseProfile(nil)
			endRun()
			if err != nil {
				return nil, err
			}
			r.Head.Lacks = without
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutWiring(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			defer func() { lines = append(lines, prof.Lines(model.StagePublish, "wiring run")...) }()
			built = 1
			line("load microseconds", loaded.Sub(start).Microseconds(), true)
			line("microseconds", ran.Sub(loaded).Microseconds(), true)
			line("steps", work, true)
			line("router makers run alone", int64(alone), true)
			var total int64
			for _, m := range makers {
				total += m.Facts
			}
			line("facts", total, true)
			sort.Slice(makers, func(a, b int) bool { return makers[a].Facts > makers[b].Facts })
			for _, m := range makers[:min(5, len(makers))] {
				line("facts of router maker "+gr.NodeID(m.Maker), m.Facts, true)
			}
			line("held array bytes", gr.ArrayBytes(), true)
			return []byte{1}, nil
		}),
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err != nil {
		return nil, nil, err
	}
	if len(res) != 1 {
		return nil, nil, fmt.Errorf("the wiring step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutWiring(ctx, code, store.AbsentWiring(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, nil, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, joined, nil
	}
	r, ok, err := g.Wiring(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the wiring unit settled but the generation has no wiring record %s", store.ErrCorrupt, store.GenWiringName(code))
	}
	if err != nil {
		return nil, nil, err
	}
	var routed, open, rootsOpen, mounting int64
	for i := range r.OnCompl {
		if r.OnCompl[i] != model.CompletenessInvalid {
			routed++
		}
		if r.OnCompl[i] == model.CompletenessOpen {
			open++
		}
		if r.RootCompl[i] == model.CompletenessOpen {
			rootsOpen++
		}
	}
	mounting = int64(len(r.MountBy))
	if r.Head.Lacks != model.ReasonInvalid {
		line(madeWithout("reach", r.Head.Lacks), 1, false)
	}
	line("items with a router", routed, false)
	line("items on an open router", open, false)
	line("items with open roots", rootsOpen, false)
	line("mounted-by rows", mounting, false)
	line("made this run (0: reused)", built, true)
	return lines, joined, nil
}
