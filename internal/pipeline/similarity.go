package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// similarityRun writes the similarity layer (memgraph.Graph.SimilarityRun) of the generation g, after
// its call layer, as one unit of a publication step of its own, as the reach run is (reachRun), over held: the
// generation the publication's runs hold. Only when they hold none (the reach record was reused) does this unit load
// the generation. Its key is the manifest and the code that computes the record (the record's name,
// store.GenSimilarityName); a record the manifest has under that name is reused. A unit that fails, fails alone: the generation gets an Absent similarity record with the
// failure's class and reason (absentDetail), every answer that needs it is incomplete, and the publication goes on. Its lines:
// the record's shaped callables, unknown shapes, classes, members and open classes, or its absence (the
// generation's), and whether this run made it and in how many microseconds (the run's).
func similarityRun(ctx context.Context, exec *run.Executor, g *store.Generation, lim *capacity.Limits, held *memgraph.Graph) ([]run.CoverageLine, error) {
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "similarity run " + label, N: n, Written: written})
	}
	code := memgraph.SimilarityCode()
	stored := func() (bool, error) {
		r, ok, err := g.Similarity(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	built := int64(0)
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "similarity " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()),
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("similarity run"), []byte(g.Pointer.Manifest), []byte(store.GenSimilarityName(code))), nil
		},
		Work: func(ctx context.Context, u run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			start := exec.Now()
			prof := run.NewProfile(exec.Now)                                    // the unit's phases and questions
			prof.Announce(func(phase string) { exec.UnitPhase(u.ID(), phase) }) // where it is while it runs
			exec.UnitProfile(u.ID(), prof)                                      // a run closed before the unit settles reports its phases so far
			endLoad := prof.Phase("load")
			gr := held
			if gr == nil {
				var err error
				if gr, _, err = memgraph.Profile(ctx, g, lim, nil, nil); err != nil {
					return nil, err
				}
			}
			endLoad()
			loaded := exec.Now()
			endRun := prof.Phase("run")
			gr.UseProfile(prof)
			// each build unit's facts are a sub-unit keyed by that unit's stored inputs and member callables and the
			// similarity code, reused while the aliases they read answer the same: a one-function edit collects the
			// edited unit's facts again, every other unit's are reused
			portionKey := func(bu uint32, members []byte) run.Key {
				return run.KeyOf(append([][]byte{[]byte("similarity portion"), code[:], members}, link.UnitInputs(g, bu)...)...)
			}
			portionName := func(bu uint32) string {
				man := &g.Manifest
				us := &man.Units
				return fmt.Sprintf("similarity portion %s [%s %s %s]", man.Strings.At(us.ImportPath[bu]), man.Strings.At(us.Config[bu]),
					man.Strings.At(us.Variant[bu]), man.Strings.At(us.Dir[bu]))
			}
			gr.UseSimilarityPortions(&memgraph.SimilarityPortionSettle{
				Peek: func(bu uint32, members []byte) ([]byte, bool, error) {
					return u.Cached(model.StagePublish, portionKey(bu, members))
				},
				Settle: func(bu uint32, members []byte, holds func([]byte) (bool, error), mk func() ([]byte, error)) ([]byte, bool, error) {
					name := portionName(bu)
					sub, err := u.SubReuse(run.UnitID{Step: model.StagePublish, Kind: run.UnitBuildUnit, Name: name}, portionKey(bu, members), holds, mk)
					if err != nil {
						return nil, false, err
					}
					if sub.State == run.StateFailed {
						return nil, false, run.Fail(sub.Err.Class, sub.Err.Reason, "%s: %s", name, sub.Err.Message)
					}
					return sub.Output, sub.State == run.StateDone, nil
				},
			})
			r, err := gr.SimilarityRun(ctx, lim)
			gr.UseSimilarityPortions(nil)
			gr.UseProfile(nil)
			endRun()
			if err != nil {
				return nil, err
			}
			ran := exec.Now()
			endStore := prof.Phase("store")
			if _, err := g.PutSimilarity(ctx, code, r); err != nil {
				return nil, err
			}
			endStore()
			built = 1
			line("load microseconds", loaded.Sub(start).Microseconds(), true)
			line("microseconds", ran.Sub(loaded).Microseconds(), true)
			lines = append(lines, prof.Lines(model.StagePublish, "similarity run")...)
			return []byte{1}, nil
		},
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
		return nil, errors.Join(fmt.Errorf("the similarity step returned %d results for its one unit", len(res)), g.Close())
	}
	if res[0].State == run.StateFailed {
		if _, err := g.PutSimilarity(ctx, code, store.AbsentSimilarity(res[0].Err.Reason, absentDetail(res[0].Err))); err != nil {
			return nil, err
		}
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
		return lines, nil
	}
	r, ok, err := g.Similarity(ctx, code)
	if err == nil && (!ok || r.Head.Absent != model.ReasonInvalid) {
		err = fmt.Errorf("%w: the similarity unit settled but the generation has no similarity record %s", store.ErrCorrupt, store.GenSimilarityName(code))
	}
	if err != nil {
		return nil, err
	}
	var shaped, unknown, open int64
	for _, b := range r.SignatureBasis {
		switch b {
		case model.SignatureTyped, model.SignatureArity:
			shaped++
		case model.SignatureUnknown:
			unknown++
		case model.SignatureInvalid, model.SignatureNone:
		}
	}
	for _, c := range r.ClassCompl {
		if c != model.CompletenessExact {
			open++
		}
	}
	line("shaped callables", shaped, false)
	line("unknown shapes", unknown, false)
	line("classes", int64(len(r.ClassBasis)), false)
	line("class members", int64(len(r.MemberNode)), false)
	line("open classes", open, false)
	line("made this run (0: reused)", built, true)
	return lines, nil
}
