package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// libraryCallsRun stores the generation's library summaries at its calls (link.LibraryCalls),
// made once when the generation is published, from the run's summaries and the generation's call rows. A generation
// whose run summarised nothing stores an empty record. The run failing alone stores an Absent record: every summary
// at a call is then unknown.
func libraryCallsRun(ctx context.Context, exec *run.Executor, src store.Source, next store.Pointer, sums []*lang.LibrarySummary,
	gaps []lang.LibraryEntry, base *catalog.Catalog) ([]run.CoverageLine, error) {
	code, err := link.LibraryCallCode()
	if err != nil {
		return nil, err
	}
	g, err := store.OpenGeneration(ctx, src, next)
	if err != nil {
		return nil, err
	}
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "library calls " + label, N: n, Written: written})
	}
	stored := func() (bool, error) {
		r, ok, err := g.LibraryCalls(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid, err
	}
	digest, err := summariesDigest(sums, gaps)
	if err != nil {
		return nil, errors.Join(err, g.Close())
	}
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "library calls " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()), // a bound: the run reads a part of what a held generation holds
		Key: func([]run.Result) (run.Key, error) {
			cv := base.Version()
			return run.KeyOf([]byte("library calls"), []byte(g.Pointer.Manifest), []byte(store.GenLibraryCallsName(code)), cv[:], digest[:]), nil
		},
		Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			// each repository unit's sites are a sub-unit keyed by that unit's own stored inputs: a one-file edit
			// redoes the edited unit's portion, every other is reused (link.SettlePortion)
			settle := func(_ uint32, name string, key run.Key, work func() ([]byte, error)) ([]byte, bool, error) {
				sub, err := ru.Sub(run.UnitID{Step: model.StagePublish, Kind: run.UnitBuildUnit, Name: name}, key, work)
				if err != nil {
					return nil, false, err
				}
				if sub.State == run.StateFailed {
					return nil, false, run.Fail(sub.Err.Class, sub.Err.Reason, "%s: %s", name, sub.Err.Message)
				}
				return sub.Output, sub.State == run.StateDone, nil
			}
			r, work, err := link.LibraryCalls(ctx, g, sums, gaps, base, settle)
			if err != nil {
				return nil, err
			}
			if _, err := g.PutLibraryCalls(ctx, code, r); err != nil {
				return nil, err
			}
			line("summaries", int64(r.Head.Summaries), true)
			line("sites", int64(r.Head.Sites), true)
			line("entries", int64(len(r.Entries.Unit)), true)
			line("portions run", work.PortionsRun, true)
			line("portions reused", work.PortionsReused, true)
			line("callables read", work.CallablesRead, true)
			line("requirement rows read", work.RequirementRowsRead, true)
			return []byte{1}, nil
		},
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err == nil && len(res) != 1 {
		err = fmt.Errorf("the library-call step returned %d results for its one unit", len(res))
	}
	if err == nil && res[0].State == run.StateFailed {
		_, err = g.PutLibraryCalls(ctx, code, store.AbsentLibraryCalls(res[0].Err.Reason, absentDetail(res[0].Err)))
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
	}
	return lines, errors.Join(err, g.Close())
}

// summariesDigest is the identity of the run's summaries and of the types whose entries are not all known (the record is
// stored from them).
func summariesDigest(sums []*lang.LibrarySummary, gaps []lang.LibraryEntry) ([32]byte, error) {
	b, err := json.Marshal([]any{sums, gaps})
	if err != nil {
		return [32]byte{}, fmt.Errorf("encoding the library summaries: %w", err)
	}
	return sha256.Sum256(b), nil
}
