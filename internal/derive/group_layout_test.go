package derive

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestAddGroupCopiesAGroupOfAnEarlierLayoutInItsOwn: a part derived again reuses a group's output from an earlier
// run, written by an earlier layout that did not store Dom.Parent. The derived blob it is copied into is stamped with
// this layout, so the copied section is in this layout: the column the earlier layout did not store reads its none,
// as the group's own output read by its names does. Before, the section was copied verbatim and the blob read the
// earlier layout's column as Dom.Parent.
func TestAddGroupCopiesAGroupOfAnEarlierLayoutInItsOwn(t *testing.T) {
	st := store.NewStamps(0)
	st.Layout = earlierLayouts(t, "Dom.Parent")[0]
	ob := store.NewBuilder(store.KindDerived, st)
	d := &model.Derived{Head: model.DerivedHead{Status: model.DeriveComplete, Work: 3}}
	d.Dom.Parent, d.Dom.Pre, d.Dom.Post = []model.BlockIx{7, 8}, []uint32{0, 1}, []uint32{1, 0}
	require.NoError(t, ob.Add(store.SecDerived, 0, 0, d))
	output, err := ob.Bytes()
	require.NoError(t, err)
	reused, err := store.Parse(output)
	require.NoError(t, err)
	var want model.Derived
	require.NoError(t, reused.View(0, store.SecDerived, &want))
	require.NotEqual(t, d.Dom.Parent, want.Dom.Parent, "the earlier layout stored no Dom.Parent")

	out := store.NewBuilder(store.KindDerived, store.NewStamps(0))
	g := &group{FunctionGroup: FunctionGroup{File: 2, Rows: []uint32{4}, Label: "f"}}
	work, err := addGroup(out, g, run.Result{State: run.StateReused, Output: output}, &fakeUnit{cached: map[run.Key][]byte{}})
	require.NoError(t, err)
	require.Equal(t, int64(3), work)
	data, err := out.Bytes()
	require.NoError(t, err)
	b, err := store.Parse(data)
	require.NoError(t, err)
	i, ok := b.Find(store.SecDerived, 2, 4)
	require.True(t, ok)
	var got model.Derived
	require.NoError(t, b.View(i, store.SecDerived, &got))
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
