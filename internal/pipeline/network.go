package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// networkRun writes the network run (memgraph.NetworkRun) of the generation g names, after its wiring
// run, as one unit of a publication step of its own, as the wiring run is (wiringRun), within the run's limits
// (QuestionMemory its step's budget, the held generation its cost, capacity.GenerationCost). It reads the routes' full paths and handlers, which come from the stored
// wiring record: the generation the earlier runs hold (loaded before the record existed) holds the record's routes
// for it (memgraph.Graph.HoldWiringRoutes), and only when none is held is the generation loaded, with the record. Its key is the manifest, the code that computes the record (the
// record's name, store.GenNetworkName) and the input it goes without (networkLacks); a record the manifest has under
// that name is reused while it lacks no input, or the same one (lacksNow). With the wiring record absent the run goes
// on without its routes: a client call no route can be matched to is unmapped for the wiring record's reason,
// never "no route serves it"; with the reach record absent (the wiring record made without it, or no wiring item) a
// caller set its origins read is Open for the reach record's reason. Either way the record states the input it was
// made without (Head.Lacks). A unit that fails, fails alone: the generation gets an Absent network
// record with the failure's class and reason, and the publication goes on. Its lines: the match rows by form, the
// unmapped calls by reason, the input it was made without, or its absence, and whether this run made it, and how
// many times it loaded the generation.
//
// held is the generation the publication's earlier runs hold (nil when none did: every record before was reused).
// It holds every callable's facts, and so the generation's client calls: with none the network record is the
// empty record and no load is made.
func networkRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph,
	cat *catalog.Catalog) ([]run.CoverageLine, error) {
	if cat == nil {
		return nil, fmt.Errorf("the network run needs the catalogue: names match within a protocol of it")
	}
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "network run " + label, N: n, Written: written})
	}
	code := memgraph.NetworkCode()
	routesHeld := false // the held graph holds the wiring record's routes (an earlier attempt of the unit held them)
	lacks := func() (string, model.Reason, error) {
		w, ok, err := g.Wiring(ctx, memgraph.WiringCode())
		if err != nil {
			return "", model.ReasonInvalid, err
		}
		if !ok {
			return "", model.ReasonInvalid, fmt.Errorf("%w: the network run found no wiring record %s", store.ErrCorrupt, store.GenWiringName(memgraph.WiringCode()))
		}
		rr, ok, err := g.Reach(ctx, memgraph.ReachCode())
		if err != nil {
			return "", model.ReasonInvalid, err
		}
		if !ok {
			return "", model.ReasonInvalid, fmt.Errorf("%w: the network run found no reach record %s", store.ErrCorrupt, store.GenReachName(memgraph.ReachCode()))
		}
		what, why := networkLacks(w, rr)
		return what, why, nil
	}
	stored := func() (bool, error) {
		r, ok, err := g.Network(ctx, code)
		if err != nil || !ok || r.Head.Absent != model.ReasonInvalid {
			return false, err
		}
		_, want, err := lacks()
		return lacksNow(r.Head.Lacks, want), err
	}
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "network " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		// its shared tabulations are charged as they grow (UseCharge); past its step's budget it stops, and the
		// generation's network record is Absent with reason Budget
		StopAtBudget: true,
		Key: func([]run.Result) (run.Key, error) {
			what, without, err := lacks()
			if err != nil {
				return run.Key{}, err
			}
			return run.KeyOf([]byte("network run"), []byte(g.Pointer.Manifest), []byte(store.GenNetworkName(code)),
				[]byte(what), []byte(without.String()), cat.ProtocolsKey()), nil
		},
		Work: attempt(&lines, &built, func(ctx context.Context, u run.Unit, _ []run.Result) (_ []byte, err error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			// over an absent wiring or reach record the run goes on without it (networkLacks), and the record says so
			_, without, err := lacks()
			if err != nil {
				return nil, err
			}
			// each build unit's client, topic, call-site state and keyed calls are a sub-unit keyed by that unit's stored
			// inputs and the network code: a one-function edit remakes the edited unit's portion alone
			portions := unitPortions(g, u, "network", code)
			if held != nil {
				held.UsePortions(portions)
				defer held.UsePortions(nil)
				clients, topics, work, err := held.NetworkCalls(ctx)
				if err != nil {
					return nil, err
				}
				if clients == 0 && topics == 0 {
					// no call a rule labels Network, and none naming a topic: the record is the empty record whatever
					// the wiring routes, as the run over a load with the wiring record gives it, so the generation is
					// not loaded for it
					// it reads no route and no caller set: it lacks no input
					if _, err := g.PutNetwork(ctx, code, &model.NetworkRecord{}); err != nil {
						return nil, err
					}
					built = 1
					line("generation loads", 0, true)
					line("steps", work, true)
					return []byte{1}, nil
				}
			}
			start := exec.Now()
			gr, loads := held, int64(0)
			if gr != nil {
				// the publication's load, joined with the wiring record the wiring run stored: the network run reads the
				// record's routes, which a load holding the record holds as these are held (NetworkRun)
				if !routesHeld { // held once: an attempt the ledger asks to yield runs again on the same graph
					if err := gr.HoldWiringRoutes(ctx); err != nil {
						return nil, err
					}
					routesHeld = true
				}
			} else {
				if gr, _, err = memgraph.Profile(ctx, g, lim, nil, nil); err != nil {
					return nil, err
				}
				gr.UsePortions(portions)
				loads = 1
			}
			loaded := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions; its load is the line above
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			gr.UseProfile(prof)
			chargeUnit(ctx, gr, u) // the runs' shared tabulations are the unit's
			defer gr.UseCharge(nil, nil)
			gr.UseRelations(lim, exec.Scratch()) // the network phases' relations (origins, call-site value calls) spill to the unit's scratch
			defer gr.UseRelations(nil, "")
			releaseOrigins := gr.HoldNetworkOrigins() // the phases read the origins one asked, never asking them again
			defer func() { err = errors.Join(err, releaseOrigins()) }()
			endRun := prof.Phase("run")
			r, err := gr.NetworkRun(ctx)
			endRun()
			if err != nil {
				gr.UseProfile(nil)
				return nil, err
			}
			ran := exec.Now()
			endPayloads := prof.Phase("payloads")
			err = gr.NetworkPayloads(ctx, r)
			endPayloads()
			if err != nil {
				gr.UseProfile(nil)
				return nil, err
			}
			paid := exec.Now()
			endPubSub := prof.Phase("publish-subscribe")
			err = gr.PubSubPayloads(ctx, r, cat.Protocol)
			endPubSub()
			gr.UseProfile(nil)
			if err != nil {
				return nil, err
			}
			// the run's steps (the growth matrix's network row, the IN-1 work check): the portions made and the questions
			_, _, work, err := gr.NetworkCalls(ctx)
			if err != nil {
				return nil, err
			}
			_, _, asked := prof.Slowest()
			prof.Count("steps", work+asked)
			r.Head.Lacks = without
			published := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutNetwork(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			defer func() { lines = append(lines, prof.Lines(model.StagePublish, "network run")...) }()
			built = 1
			line("generation loads", loads, true)
			line("load microseconds", loaded.Sub(start).Microseconds(), true)
			line("microseconds", ran.Sub(loaded).Microseconds(), true)
			line("payload microseconds", paid.Sub(ran).Microseconds(), true)
			line("publish-subscribe microseconds", published.Sub(paid).Microseconds(), true)
			line("payload rows", int64(len(r.Payload.Row)), true)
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
		return nil, err
	}
	if len(res) != 1 {
		return nil, fmt.Errorf("the network step returned %d results for its one unit", len(res))
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutNetwork(ctx, code, store.AbsentNetwork(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, nil
	}
	r, ok, err := g.Network(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the network unit settled but the generation has no network record %s", store.ErrCorrupt, store.GenNetworkName(code))
	}
	if err != nil {
		return nil, err
	}
	if r.Head.Lacks != model.ReasonInvalid {
		what, _, err := lacks()
		if err != nil {
			return nil, err
		}
		line(madeWithout(what, r.Head.Lacks), 1, false)
	}
	forms := map[model.MatchForm]int64{}
	for _, m := range r.Match {
		forms[m]++
	}
	for _, m := range []model.MatchForm{model.MatchConstant, model.MatchTemplate, model.MatchSuffix} {
		line("rows "+m.String(), forms[m], false)
	}
	unmapped := map[model.Reason]int64{}
	for _, why := range r.UnmappedReason {
		unmapped[why]++
	}
	dynamic, open := unmapped[model.ReasonDynamicName], unmapped[model.ReasonOpenDispatch]
	none := int64(len(r.UnmappedReason)) - dynamic - open
	line("unmapped calls, no constant segment", dynamic, false)
	line("unmapped calls, a registration may be behind a call that did not resolve", open, false)
	line("unmapped calls, no route serves them", none, false)
	line("made this run (0: reused)", built, true)
	return lines, nil
}

// networkLacks is the input record a network record made over wiring record w and reach record rr goes without, and
// its Absent reason ("", ReasonInvalid: none): the wiring record when it is Absent (the run reads its routes); else
// the reach record, when the wiring record was made without it or it is Absent (the run's origins read caller sets).
func networkLacks(w *model.WiringRecord, rr *model.ReachRecord) (string, model.Reason) {
	switch {
	case w.Head.Absent != model.ReasonInvalid:
		return "wiring", w.Head.Absent
	case w.Head.Lacks != model.ReasonInvalid:
		return "reach", w.Head.Lacks
	case rr.Head.Absent != model.ReasonInvalid:
		return "reach", rr.Head.Absent
	}
	return "", model.ReasonInvalid
}
