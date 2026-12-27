package lang

import (
	"crypto/sha256"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// TestPublishCopiesAReusedSubUnitOfAnEarlierLayoutInItsOwn: a unit that runs again (one of its files changed) reuses
// the sub-units of its other files from an earlier run, written by an earlier layout that did not store Decls.Match
// (nor the unit fragment's Syms.Match). The part it settles is stamped with this layout, so every section it copies
// is in this layout: a column the earlier layout did not store reads its none, never the bytes another column held.
// Before, the sections were copied verbatim and the part read the earlier layout's column as Match.
func TestPublishCopiesAReusedSubUnitOfAnEarlierLayoutInItsOwn(t *testing.T) {
	layouts := earlierLayouts(t, "Decls.Match", "Syms.Match")
	fileLayout, unitLayout := layouts[0], layouts[1]
	older := func(layout [32]byte, add func(*store.Builder)) []byte {
		st := partsStamps
		st.Layout = layout
		b := store.NewBuilder(store.KindFragment, st)
		add(b)
		out, err := b.Bytes()
		require.NoError(t, err)
		return out
	}
	// what the earlier layout stored in the column it called Decls.MatchEarlier (and Syms.MatchEarlier)
	stated := []model.StrIx{5, 6}
	fileOut := older(fileLayout, func(b *store.Builder) {
		var f model.FileFragment
		f.Decls.Key, f.Decls.Match = []model.KeyHash{{2}, {1}}, stated
		require.NoError(t, b.Add(store.SecFile, 0, 0, &f))
		require.NoError(t, b.Add(store.SecBody, 0, 0, &model.Body{}))
	})
	unitOut := older(unitLayout, func(b *store.Builder) {
		var u model.UnitFragment
		u.Syms.Name, u.Syms.Match = []model.StrIx{1, 2}, stated
		require.NoError(t, b.Add(store.SecUnit, 0, 0, &u))
	})
	files := []*UnitFile{{File: File{Path: "a.x", Content: model.Hash{1}}, Ord: 0, Size: 10, Lines: 2, NonBlank: 1,
		Names: map[uint32]string{0: "f"}, LineOf: map[uint32]uint32{0: 1},
		Subs: []run.Result{{Key: run.Key{1}, State: run.StateReused, Output: fileOut}}}}
	rec, ru := publish(t, PartCeiling(), files, run.Result{Key: run.Key{0xee}, State: run.StateReused, Output: unitOut})
	require.Len(t, rec.Parts.Addr, 1)

	part, err := store.Parse(ru.outs[rec.Parts.Addr[0]])
	require.NoError(t, err)
	require.Equal(t, store.NewStamps(0).Layout, part.Stamps.Layout, "the part is this layout's")
	f, ok := part.First(store.SecFile)
	require.True(t, ok)
	var frag model.FileFragment
	require.NoError(t, part.View(f, store.SecFile, &frag))
	require.Equal(t, []model.KeyHash{{2}, {1}}, frag.Decls.Key)
	require.Equal(t, []model.StrIx{model.NoStr, model.NoStr}, frag.Decls.Match, "a column the earlier layout did not store reads its none")
	u, ok := part.First(store.SecUnit)
	require.True(t, ok)
	var unit model.UnitFragment
	require.NoError(t, part.View(u, store.SecUnit, &unit))
	require.Equal(t, []model.StrIx{1, 2}, unit.Syms.Name)
	require.Equal(t, []model.StrIx{model.NoStr, model.NoStr}, unit.Syms.Match, "a column the earlier layout did not store reads its none")
	b, ok := part.First(store.SecBody)
	require.True(t, ok)
	require.NoError(t, part.View(b, store.SecBody, &model.Body{}))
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
