package pipeline

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// storeUnitOutputs writes the unit-output table of generation next (store.OutputTable): every output the run's units
// settled to, read or written, and, on a generation that is a base (one its own repository's later runs read: the
// main line's), its whole-generation units' sub-units' apart (the publication runs' per-unit portions:
// run.Executor.EachSubOutput, store.UnitSubOutputsName, kept while the generation is its repository's newest), so a
// later run of the project reads its cache misses from it (Publication.Base). An output the base table names (base:
// the table the run read its misses from) keeps that table's blob: an output is stored once, by the first generation
// that made it. It is written after every run of the publication and before the pointer, so a published generation
// has its table. Its lines: the table's rows, the outputs named by the base's rows, by a blob the store held already,
// the packs written, the bytes packed, the blobs the outputs name that their reuse reads (kept while the generation is
// its repository's newest, store.UnitHoldsName), the portions' rows, packs and bytes packed, and the portions left out
// because the cache's bound evicted them first.
func storeUnitOutputs(ctx context.Context, exec *run.Executor, pub *store.Publication, next store.Pointer, base *store.BaseOutputs) ([]run.CoverageLine, error) {
	ma, err := store.ParseAddr(next.Manifest)
	if err != nil {
		return nil, err
	}
	t := store.NewOutputTable(pub.Source, pub.Project, base)
	if err := exec.EachOutput(func(stage model.Stage, key run.Key, output []byte, holds [][32]byte) error {
		return t.Add(ctx, stage, key, output, holds)
	}); err != nil {
		return nil, err
	}
	// only a generation its repository's own later runs read as their base lists its whole-generation units'
	// sub-units: a pull request head (its base another repository's, the main line's) is never one, and its rows of
	// them would be stored and never read
	if pub.Base == pub.Repository {
		if err := exec.EachSubOutput(func(stage model.Stage, key run.Key, output []byte) error {
			return t.AddSub(ctx, stage, key, output)
		}); err != nil {
			return nil, err
		}
	}
	rows, err := t.Finish(ctx, ma)
	if err != nil {
		return nil, err
	}
	line := func(label string, n int64) run.CoverageLine {
		return run.CoverageLine{Stage: model.StagePublish, Label: "unit-output table " + label, N: n, Written: true}
	}
	return []run.CoverageLine{line("rows", int64(rows)), line("outputs named by the base table's row", int64(t.FromBase)),
		line("base rows superseded (the key's unit re-ran with another output)", int64(t.Superseded)),
		line("outputs named by a stored blob", int64(t.Named)),
		line("packs", int64(t.Packs)), line("bytes packed", t.PackedBytes),
		line("blobs the outputs' reuse reads", int64(t.Held())),
		line("publication portion rows (kept while the generation is its repository's newest)", int64(t.SubRows)),
		line("publication portion packs", int64(t.SubPacks)), line("publication portion bytes packed", t.SubPackedBytes),
		line("publication portion outputs evicted from the cache before the table", exec.SubOutputsLost())}, nil
}
