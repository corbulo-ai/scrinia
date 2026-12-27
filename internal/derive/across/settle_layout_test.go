package across

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// reusedUnit settles every sub-unit from what an earlier run cached: the output it holds.
type reusedUnit struct{ output []byte }

func (*reusedUnit) ID() run.UnitID                                    { return run.UnitID{} }
func (*reusedUnit) Profile() *run.Profile                             { return nil }
func (*reusedUnit) Charge(capacity.LimitID, int64) bool               { return true }
func (*reusedUnit) LimitHit(capacity.LimitID, run.LimitOutcome)       {}
func (*reusedUnit) Cached(model.Stage, run.Key) ([]byte, bool, error) { return nil, false, nil }
func (*reusedUnit) Wrote(run.Counter, int64) error                    { return nil }
func (*reusedUnit) Grow(context.Context, int64) error {
	return errors.New("reusedUnit: no memory ledger")
}
func (*reusedUnit) Shrink(int64) error { return errors.New("reusedUnit: no memory ledger") }
func (u *reusedUnit) Sub(id run.UnitID, key run.Key, _ func() ([]byte, error)) (run.Result, error) {
	return run.Result{ID: id, Key: key, State: run.StateReused, Output: u.output}, nil
}
func (u *reusedUnit) SubReuse(id run.UnitID, key run.Key, _ func([]byte) (bool, error), work func() ([]byte, error)) (run.Result, error) {
	return u.Sub(id, key, work)
}

// TestSettleCopiesAGroupOfAnEarlierLayoutInItsOwn: a part analysed again reuses a group's output from an earlier
// run, written by an earlier layout that did not store Gaps.Op. The across blob it is copied into is stamped with this
// layout, so the copied section is in this layout: the column the earlier layout did not store reads its none, as the
// group's own output read by its names does. Before, the section was copied verbatim and the blob read the earlier
// layout's column as Gaps.Op.
func TestSettleCopiesAGroupOfAnEarlierLayoutInItsOwn(t *testing.T) {
	st := store.NewStamps(0)
	st.Layout = earlierLayouts(t, "Gaps.Op")[0]
	ob := store.NewBuilder(store.KindAcross, st)
	x := &model.AcrossFacts{Head: model.AcrossHead{Status: model.DeriveComplete, Work: 2}}
	x.Gaps.Op, x.Gaps.Reason, x.Gaps.Callee = []model.OpIx{3, 4}, []model.Reason{model.ReasonInternalFailure, model.ReasonInternalFailure}, []model.KeyHash{{1}, {2}}
	require.NoError(t, ob.Add(store.SecAcross, 0, 0, x))
	output, err := ob.Bytes()
	require.NoError(t, err)
	reused, err := store.Parse(output)
	require.NoError(t, err)
	var want model.AcrossFacts
	require.NoError(t, reused.View(0, store.SecAcross, &want))
	require.NotEqual(t, x.Gaps.Op, want.Gaps.Op, "the earlier layout stored no Gaps.Op")

	body := store.NewBuilder(store.KindBody, store.NewStamps(0))
	require.NoError(t, body.Add(store.SecBody, 2, 4, &model.Body{}))
	bodyData, err := body.Bytes()
	require.NoError(t, err)
	bb, err := store.Parse(bodyData)
	require.NoError(t, err)
	po, err := newPartOutput(bb)
	require.NoError(t, err)
	g := &group{FunctionGroup: derive.FunctionGroup{File: 2, Rows: []uint32{4}, Label: "f"}, lookups: map[model.KeyHash]model.KeyHash{}}
	require.NoError(t, po.settle(context.Background(), &reusedUnit{output: output}, "u", g, nil, 1<<20, nil))
	data, err := po.blob.Bytes()
	require.NoError(t, err)
	b, err := store.Parse(data)
	require.NoError(t, err)
	i, ok := b.Find(store.SecAcross, 2, 4)
	require.True(t, ok)
	var got model.AcrossFacts
	require.NoError(t, b.View(i, store.SecAcross, &got))
	require.Equal(t, want, got, "the copied section reads as the reused output does, by its names")
}

// earlierLayouts stamps, for each column given ("Decls.Match"), an earlier layout that stored that column under
// another name (Column + "Earlier"): this code's column of that name is one the earlier layout does not store (a
// column added since). The run's store lookup (store.UseNames) gives each layout's names, as a run's store keeps them.
func earlierLayouts(t *testing.T, cols ...string) [][32]byte {
	t.Helper()
	own, err := store.NamesWith()
	require.NoError(t, err)
	names := map[[32]byte][]byte{}
	var out [][32]byte
	for _, c := range cols {
		text := []byte(strings.ReplaceAll(string(own), "\nc "+c+" ", "\nc "+c+"Earlier "))
		require.NotEqual(t, own, text, "no column %s", c)
		l := sha256.Sum256(text)
		names[l], out = text, append(out, l)
	}
	lookup := func(l [32]byte) ([]byte, error) {
		if text, ok := names[l]; ok {
			return text, nil
		}
		return nil, store.ErrNotFound
	}
	store.UseNames(lookup)
	t.Cleanup(func() { store.UseNames(func([32]byte) ([]byte, error) { return nil, store.ErrNotFound }) })
	return out
}
