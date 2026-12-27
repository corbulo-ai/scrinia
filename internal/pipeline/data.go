package pipeline

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/datadoc"
	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/withheld"
)

// dataStep is one format's units. First one unit per data file of the census (files), running the
// format's Read with the catalogue's document-kind rules of the format; its output is the file's fragment. Its key is
// the file's content, the format's version and the digest of every document-kind rule of the format; it reads no other
// file, and a file the format cannot read fails its unit alone. Then the units publishing the files read (dataUnit),
// the last units of the step: a data file holds no function, so the files of a format share a build unit, and the
// steps over code run once per such unit instead of once per file.
func dataStep(f lang.Format, files []lang.File, src lang.Source, cat *catalog.Catalog) (st run.Step, groups [][]int, err error) {
	st = run.Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	rules, digest := cat.Docs(f.Name())
	options := cat.CommandOptions() // in digest
	v := f.Version()
	dv, err := datadoc.Code()
	if err != nil {
		return run.Step{}, nil, err
	}
	config := "data:" + f.Name()
	stamps := store.NewStamps(uint16(f.ID()))
	for _, file := range files {
		key := run.KeyOf([]byte("data file read"), v[:], dv[:], []byte(file.Path), file.Content[:], digest[:])
		st.Units = append(st.Units, run.Spec{
			ID: run.UnitID{Step: model.StageResolve, Kind: run.UnitFile, Name: file.Path + " [" + config + "]"},
			// The file's bytes, its tree (bounded by a small multiple of its bytes) and its fragment.
			Cost: file.Size * 8,
			Key:  func([]run.Result) (run.Key, error) { return key, nil },
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				return dataFile(ctx, f, file, src, rules, options, stamps)
			},
		})
	}
	groups = dataGroups(files, lang.PartCeiling())
	for n, g := range groups {
		name := fmt.Sprintf("%s files %d", f.Name(), n)
		own := make([]lang.File, len(g))
		size := int64(0)
		for i, k := range g {
			own[i] = files[k]
			size += files[k].Size
		}
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageResolve, Kind: run.UnitBuildUnit, Name: name + " [" + config + "]"},
			Deps: g,
			// The files' fragments and the parts they are packed into.
			Cost: size * 8,
			Key: func(deps []run.Result) (run.Key, error) {
				parts := [][]byte{[]byte("data unit"), []byte(name), v[:], dv[:], []byte(strconv.FormatUint(lang.PartCeiling(), 10))}
				for i, d := range deps {
					parts = append(parts, []byte(own[i].Path), []byte{byte(own[i].Class)}, d.Key[:])
					if d.State == run.StateFailed {
						parts = append(parts, []byte("failed"))
					}
				}
				return run.KeyOf(parts...), nil
			},
			Work: func(ctx context.Context, ru run.Unit, deps []run.Result) ([]byte, error) {
				return dataUnit(ctx, ru, f.ID(), name, config, own, deps, stamps)
			},
		})
	}
	return st, groups, nil
}

// dataGroups splits a format's files, in census order, into the units they are published in: a unit closes before
// the file that would take it past ceiling bytes, the size of one stored part, so what a unit holds at once does not
// grow with the repository.
func dataGroups(files []lang.File, ceiling uint64) [][]int {
	var out [][]int
	var size uint64
	for i, f := range files {
		if len(out) == 0 || size+uint64(f.Size) > ceiling {
			out, size = append(out, nil), 0
		}
		out[len(out)-1] = append(out[len(out)-1], i)
		size += uint64(f.Size)
	}
	return out
}

// dataFile reads one data file: the blob of its fragment.
func dataFile(ctx context.Context, f lang.Format, file lang.File, src lang.Source, rules []*catalog.DocRule, options withheld.Options, stamps store.Stamps) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	content, err := src.Read(file.Path)
	if err != nil {
		return nil, &run.ToolError{Err: err}
	}
	if model.Hash(sha256.Sum256(content)) != file.Content {
		return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%s changed during the run", file.Path)
	}
	df, err := f.Read(file, content)
	if err != nil {
		return nil, err
	}
	schema, _ := f.(lang.SchemaReader)
	frag, err := datadoc.Build(file, f.ID(), content, df, rules, options, schema)
	if err != nil {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s: %v", file.Path, err)
	}
	b := store.NewBuilder(store.KindFragment, stamps)
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// dataUnit publishes the data files read (reads[i] is files[i]'s unit) as the build unit name; a file whose read
// failed is not in it. A unit none of whose files was read has no output.
func dataUnit(ctx context.Context, ru run.Unit, id model.LanguageID, name, config string, files []lang.File, reads []run.Result,
	stamps store.Stamps) ([]byte, error) {
	var own []*lang.UnitFile
	entries := int64(0)
	for i, r := range reads {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if r.State == run.StateFailed {
			continue
		}
		frag, err := dataFragment(r.Output)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", files[i].Path, err)
		}
		entries += int64(len(frag.Data.Role))
		own = append(own, &lang.UnitFile{File: files[i], Ord: uint32(len(own)), Size: frag.Header.Size, Lines: uint32(len(frag.LineStarts)),
			NonBlank: frag.Header.NonBlank, Names: map[uint32]string{}, LineOf: map[uint32]uint32{}, Subs: []run.Result{r}})
	}
	if len(own) == 0 {
		return []byte{}, nil
	}
	unitRes, err := ru.Sub(run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: name + " [" + config + "]"},
		run.KeyOf([]byte("data unit fragment"), []byte(name), []byte(config)),
		func() ([]byte, error) {
			ub := model.NewUnitBuilder(id)
			ub.SetPath(name, name)
			u, err := ub.Finish()
			if err != nil {
				return nil, err
			}
			b := store.NewBuilder(store.KindFragment, stamps)
			if err := b.Add(store.SecUnit, 0, 0, u); err != nil {
				return nil, err
			}
			return b.Bytes()
		})
	if err != nil {
		return nil, err
	}
	up := lang.NewUnitParts(lang.UnitHead{ID: name, Label: name, Config: config, Name: name, Dir: ".", Lang: id}, stamps, lang.PartCeiling())
	rec, err := up.Publish(ru, own, unitRes, map[string]int64{"data entries": entries})
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, stamps)
	if err := b.Add(store.SecPublish, 0, 0, rec); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return b.Bytes()
}

// dataFragment is the fragment a data file's read stored.
func dataFragment(output []byte) (*model.FileFragment, error) {
	b, err := store.Parse(output)
	if err != nil {
		return nil, err
	}
	i, ok := b.First(store.SecFile)
	if !ok {
		return nil, errors.New("a data file's read holds no fragment")
	}
	var frag model.FileFragment
	if err := b.View(i, store.SecFile, &frag); err != nil {
		return nil, err
	}
	return &frag, nil
}

// readData runs every format's data step over the census (dataStep) and returns the published data units; complete
// is false when a step was only planned. A failed file is a coverage line naming it, and the run goes on.
func readData(ctx context.Context, exec *run.Executor, formats []lang.Format, census *discover.Census, src lang.Source,
	cat *catalog.Catalog, report func(run.CoverageLine), failed *failureLog) (units []store.UnitOutput, complete bool, err error) {
	complete = true
	for _, f := range formats {
		files := census.Files(f.ID())
		if len(files) == 0 || !exec.Runs(model.StageResolve) {
			continue
		}
		ds, groups, err := dataStep(f, files, src, cat)
		if err != nil {
			return nil, false, err
		}
		res, err := exec.Step(ctx, ds)
		if err != nil {
			return nil, false, err
		}
		if planned(res) {
			complete = false
			continue
		}
		read, failedN := int64(0), int64(0)
		for i, r := range res[:len(files)] {
			if r.State == run.StateFailed {
				// The file fails alone: its census row stays, its facts are absent, and the generation names it.
				failedN++
				failed.add(r, []string{files[i].Path}, nil)
				report(run.CoverageLine{Stage: model.StageResolve, Label: fmt.Sprintf("data file failed: %s: %s %s: %s", files[i].Path,
					r.Err.Class, r.Err.Reason, r.Err.Message), N: 1})
				continue
			}
			read++
		}
		for n, r := range res[len(files):] {
			if r.State == run.StateFailed {
				// The files read are not published: each is absent with the unit's reason.
				var absent []string
				for _, k := range groups[n] {
					if res[k].State != run.StateFailed {
						absent = append(absent, files[k].Path)
					}
				}
				failed.add(r, absent, nil)
				report(run.CoverageLine{Stage: model.StageResolve, Label: fmt.Sprintf("data unit failed: %s: %s %s: %s", r.ID.Name,
					r.Err.Class, r.Err.Reason, r.Err.Message), N: int64(len(absent))})
				continue
			}
			if len(r.Output) > 0 {
				units = append(units, store.UnitOutput{Name: r.ID.Name, Output: r.Output})
			}
		}
		report(run.CoverageLine{Stage: model.StageResolve, Label: "data files read, format " + f.Name(), N: read})
		if failedN > 0 {
			report(run.CoverageLine{Stage: model.StageResolve, Label: "data files failed, format " + f.Name(), N: failedN})
		}
	}
	return units, complete, nil
}
