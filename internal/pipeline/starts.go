package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// startsRun stores the functions the programs of the generation's configuration files start (link.PlaceStarts), made once when the generation is published: the source a program is made from may be of any unit.
// The run failing alone stores an Absent record: what each program starts is then unknown.
func startsRun(ctx context.Context, exec *run.Executor, src store.Source, next store.Pointer, cat *catalog.Catalog) ([]run.CoverageLine, error) {
	code, err := link.StartCode()
	if err != nil {
		return nil, err
	}
	rules := cat.StartRules()
	text, err := json.Marshal(rules)
	if err != nil {
		return nil, fmt.Errorf("encoding the rules of starts: %w", err)
	}
	digest := model.Hash(sha256.Sum256(text))
	g, err := store.OpenGeneration(ctx, src, next)
	if err != nil {
		return nil, err
	}
	var lines []run.CoverageLine
	line := func(label string, n int64, written bool) {
		lines = append(lines, run.CoverageLine{Stage: model.StagePublish, Label: "program starts " + label, N: n, Written: written})
	}
	stored := func() (bool, error) {
		r, ok, err := g.Starts(ctx, code)
		return ok && r.Head.Absent == model.ReasonInvalid && r.Head.Rules == digest, err
	}
	spec := run.Spec{
		ID:   run.UnitID{Step: model.StagePublish, Kind: run.UnitGeneration, Name: "program starts " + g.Pointer.Manifest},
		Cost: capacity.GenerationCost(g.PartBytes()), // a bound: the run reads the configuration files and the files a program is made from
		Key: func([]run.Result) (run.Key, error) {
			return run.KeyOf([]byte("program starts"), []byte(g.Pointer.Manifest), []byte(store.GenStartsName(code)), digest[:]), nil
		},
		Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
			if ok, err := stored(); err != nil || ok {
				return []byte{1}, err
			}
			r, read, err := link.PlaceStarts(ctx, g, rules)
			if err != nil {
				return nil, err
			}
			r.Head.Rules = digest
			size, err := g.PutStarts(ctx, code, r)
			if err != nil {
				return nil, err
			}
			line("files read", int64(read), true)
			line("programs followed", int64(r.Head.Programs), true)
			line("functions started", int64(len(r.Starts.Path)), true)
			line("gaps", int64(len(r.Gaps.Path)), true)
			line("bytes", int64(size), true)
			return []byte{1}, nil
		},
		Reuse: func([]byte) (run.ReuseCheck, error) {
			ok, err := stored()
			return run.StaleUnless(ok), err
		},
	}
	res, err := exec.Step(ctx, run.Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []run.Spec{spec}})
	if err == nil && len(res) != 1 {
		err = fmt.Errorf("the program start step returned %d results for its one unit", len(res))
	}
	if err == nil && res[0].State == run.StateFailed {
		_, err = g.PutStarts(ctx, code, store.AbsentStarts(res[0].Err.Reason, absentDetail(res[0].Err)))
		line("absent ("+res[0].Err.Reason.String()+")", 1, false)
	}
	return lines, errors.Join(err, g.Close())
}
