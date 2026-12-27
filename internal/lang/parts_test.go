package lang

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// partsUnit is a run.Unit that settles every sub-unit by running its work, and keeps the outputs.
type partsUnit struct {
	ids  []run.UnitID
	keys []run.Key
	outs map[store.Addr][]byte
}

func (*partsUnit) ID() run.UnitID                                    { return run.UnitID{} }
func (*partsUnit) Profile() *run.Profile                             { return nil }
func (*partsUnit) Charge(capacity.LimitID, int64) bool               { return true }
func (*partsUnit) LimitHit(capacity.LimitID, run.LimitOutcome)       {}
func (*partsUnit) Cached(model.Stage, run.Key) ([]byte, bool, error) { return nil, false, nil }
func (*partsUnit) Wrote(run.Counter, int64) error                    { return nil }
func (*partsUnit) Grow(context.Context, int64) error {
	return errors.New("partsUnit: no memory ledger")
}
func (*partsUnit) Shrink(int64) error { return errors.New("partsUnit: no memory ledger") }
func (u *partsUnit) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}
func (u *partsUnit) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
	out, err := work()
	if err != nil {
		return run.Result{}, err
	}
	u.ids, u.keys = append(u.ids, id), append(u.keys, key)
	u.outs[store.AddrOf(out)] = out
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, nil
}

var partsStamps = store.NewStamps(9)

// fileSub is a settled translate sub-unit holding the file fragment (declarations keyed by keys) and one body per
// callable row given.
func fileSub(t *testing.T, key byte, decls []model.KeyHash, rows ...uint32) run.Result {
	t.Helper()
	b := store.NewBuilder(store.KindFragment, partsStamps)
	if decls != nil {
		var f model.FileFragment
		f.Decls.Key = decls
		require.NoError(t, b.Add(store.SecFile, 0, 0, &f))
	}
	for _, r := range rows {
		require.NoError(t, b.Add(store.SecBody, 0, r, &model.Body{}))
	}
	out, err := b.Bytes()
	require.NoError(t, err)
	return run.Result{Key: run.Key{key}, State: run.StateDone, Output: out}
}

func unitSub(t *testing.T) run.Result {
	t.Helper()
	b := store.NewBuilder(store.KindFragment, partsStamps)
	require.NoError(t, b.Add(store.SecUnit, 0, 0, &model.UnitFragment{}))
	out, err := b.Bytes()
	require.NoError(t, err)
	return run.Result{Key: run.Key{0xee}, State: run.StateDone, Output: out}
}

// threeFiles: a.x declares k2, k1 and has callables "zeta" (row 0) and "alpha" (row 1); b.x has no declarations
// file section of its own but a body "mid" (row 0); c.x declares k0 and has no callables.
func threeFiles(t *testing.T) []*UnitFile {
	k := func(b byte) model.KeyHash { return model.KeyHash{b} }
	return []*UnitFile{
		{File: File{Path: "a.x", Content: model.Hash{1}, Class: model.CodeClass(1)}, Ord: 0, Size: 10, Lines: 2, NonBlank: 1,
			Names: map[uint32]string{0: "zeta", 1: "alpha"}, LineOf: map[uint32]uint32{0: 3, 1: 7},
			Subs: []run.Result{fileSub(t, 1, []model.KeyHash{k(2), k(1)}), fileSub(t, 2, nil, 0, 1)}},
		{File: File{Path: "b.x", Content: model.Hash{2}}, Ord: 1, Size: 20, Lines: 4, NonBlank: 3,
			Names: map[uint32]string{0: "mid"}, LineOf: map[uint32]uint32{0: 2},
			Subs: []run.Result{fileSub(t, 3, nil, 0)}},
		{File: File{Path: "c.x", Content: model.Hash{3}}, Ord: 2, Size: 30, Lines: 5, NonBlank: 5,
			Subs: []run.Result{fileSub(t, 4, []model.KeyHash{k(0)})}},
	}
}

func publish(t *testing.T, ceiling uint64, files []*UnitFile, unitRes run.Result) (*store.UnitRecord, *partsUnit) {
	t.Helper()
	ru := &partsUnit{outs: map[store.Addr][]byte{}}
	up := NewUnitParts(UnitHead{ID: "p", Label: "p (dir)", Config: "c", Variant: "v", Name: "n", Dir: "d", Lang: 9}, partsStamps, ceiling)
	rec, err := up.Publish(ru, files, unitRes, map[string]int64{"ops": 5, "callable bodies": 3, "zero": 0})
	require.NoError(t, err)
	return rec, ru
}

// partFiles lists, per part of rec, the files whose sections it holds and whether it holds the unit fragment.
func partFiles(t *testing.T, rec *store.UnitRecord, ru *partsUnit) ([][]uint32, []bool) {
	t.Helper()
	var files [][]uint32
	var unit []bool
	for _, a := range rec.Parts.Addr {
		b, err := store.Parse(ru.outs[a])
		require.NoError(t, err)
		var fs []uint32
		hasUnit := false
		for _, e := range b.Entries() {
			switch e.Kind {
			case store.SecUnit:
				hasUnit = true
			case store.SecFile, store.SecBody:
				if len(fs) == 0 || fs[len(fs)-1] != e.File {
					fs = append(fs, e.File)
				}
			}
		}
		files, unit = append(files, fs), append(unit, hasUnit)
	}
	return files, unit
}

func TestPublishPacksWholeFilesUnderTheCeiling(t *testing.T) {
	rec, ru := publish(t, PartCeiling(), threeFiles(t), unitSub(t))
	files, unit := partFiles(t, rec, ru)
	require.Equal(t, [][]uint32{{0, 1, 2}}, files, "one part under the real ceiling")
	require.Equal(t, []bool{true}, unit, "the unit fragment rides in part 0")
	require.Equal(t, []string{"p (dir)#0 [c]"}, []string{ru.ids[0].Name})
	require.Equal(t, model.StagePublish, ru.ids[0].Step)
	require.Equal(t, run.UnitPart, ru.ids[0].Kind)

	s := func(ix model.StrIx) string { return rec.Strings.At(ix) }
	require.Equal(t, "p", s(rec.Head.ImportPath))
	require.Equal(t, "n", s(rec.Head.Name))
	require.Equal(t, uint16(9), rec.Head.Lang)
	var paths []string
	for _, p := range rec.Files.Path {
		paths = append(paths, s(p))
	}
	require.Equal(t, []string{"a.x", "b.x", "c.x"}, paths)
	require.Equal(t, []uint32{0, 0, 0}, rec.Files.Part)
	require.Equal(t, []uint32{10, 20, 30}, rec.Files.Size)
	require.Equal(t, []uint32{2, 4, 5}, rec.Files.Lines)
	require.Equal(t, []uint32{1, 3, 5}, rec.Files.NonBlank)
	require.Equal(t, []model.CodeClass{1, 0, 0}, rec.Files.Class)
	require.Equal(t, []model.Hash{{1}, {2}, {3}}, rec.Files.Content)

	var names []string
	for _, n := range rec.Callables.Name {
		names = append(names, s(n))
	}
	require.Equal(t, []string{"alpha", "mid", "zeta"}, names, "callables sorted by name")
	require.Equal(t, []uint32{0, 1, 0}, rec.Callables.File)
	require.Equal(t, []uint32{1, 0, 0}, rec.Callables.Row)
	require.Equal(t, []uint32{7, 2, 3}, rec.Callables.Line)

	require.Equal(t, []model.KeyHash{{0}, {1}, {2}}, rec.Decls.Key, "declarations sorted by key")
	require.Equal(t, []uint32{2, 0, 0}, rec.Decls.File)
	require.Equal(t, []uint32{0, 1, 0}, rec.Decls.Decl)

	var labels []string
	for _, l := range rec.Coverage.Label {
		labels = append(labels, s(l))
	}
	require.Equal(t, []string{"callable bodies", "ops"}, labels, "non-zero coverage rows, sorted")
	require.Equal(t, []int64{3, 5}, rec.Coverage.N)
}

func TestPublishSplitsOnFileBoundaries(t *testing.T) {
	rec, ru := publish(t, 1, threeFiles(t), unitSub(t))
	files, unit := partFiles(t, rec, ru)
	require.Equal(t, [][]uint32{{0}, {1}, {2}}, files, "a part closes before a file that would pass the ceiling")
	require.Equal(t, []bool{true, false, false}, unit)
	require.Equal(t, []uint32{0, 1, 2}, rec.Files.Part)
	require.Equal(t, []uint32{0, 1, 0}, rec.Callables.Part, "a callable's part is its file's")
	require.Len(t, rec.Parts.Key, 3)
	require.Equal(t, store.Addr(ru.keys[0]), rec.Parts.Key[0])

	again, _ := publish(t, 1, threeFiles(t), unitSub(t))
	require.Equal(t, rec.Parts, again.Parts, "the same input packs to the same parts")
	whole, _ := publish(t, PartCeiling(), threeFiles(t), unitSub(t))
	require.NotEqual(t, rec.Parts.Key[0], whole.Parts.Key[0], "the ceiling is in a part's key")
}

func TestPublishWithoutUnitFragment(t *testing.T) {
	failed := run.Result{State: run.StateFailed, Err: &run.UnitError{Message: "x"}}
	rec, ru := publish(t, PartCeiling(), threeFiles(t), failed)
	files, unit := partFiles(t, rec, ru)
	require.Equal(t, [][]uint32{{0, 1, 2}}, files)
	require.Equal(t, []bool{false}, unit, "a failed unit fragment is not packed")

	rec, _ = publish(t, PartCeiling(), nil, failed)
	require.Empty(t, rec.Parts.Addr, "a unit with nothing in part 0 has no parts")
	require.Empty(t, rec.Files.Path)
}
