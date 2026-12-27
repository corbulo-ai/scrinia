package store

import (
	"context"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// publishLayout publishes a generation another layout wrote: its manifest stamped with layout and stating the names
// text, its pointer naming that layout.
func publishLayout(t *testing.T, d Dir, commit string, layout [32]byte, names string) Pointer {
	t.Helper()
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern(commit), Indexed: 41}
	m.Parts.Addr = []Addr{putRaw(t, d, []byte("part of "+commit))}
	st := NewStamps(0)
	st.Layout = layout
	b := NewBuilder(KindManifest, st)
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	b.AddRaw(Entry{Kind: SecNames, CRC: crc32.Checksum([]byte(names), castagnoli)}, []byte(names))
	data, err := b.Bytes()
	require.NoError(t, err)
	p := NewPointer("p", "r", commit, putRaw(t, d, data))
	p.Format, p.Layout = FormatVersion+1, "05"
	p, err = d.Publish(context.Background(), p)
	require.NoError(t, err)
	return p
}

// TestPublishStoresItsNames: publishing keeps this code's names under its layout, once per store; the backfill
// keeps the names every retained generation's manifest states under that manifest's layout, and lists a
// generation from before named columns instead of keeping anything for it.
func TestPublishStoresItsNames(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	own := mustHex(LayoutHash)
	_, err := d.Names(own)
	require.ErrorIs(t, err, ErrNotFound)

	publishGen(t, d, "c1")
	got, err := d.Names(own)
	require.NoError(t, err)
	require.Equal(t, ownNames, got)
	publishGen(t, d, "c2") // kept once: a second publish finds them
	got, err = d.Names(own)
	require.NoError(t, err)
	require.Equal(t, ownNames, got)

	other := [32]byte{5}
	edited := renamedAddr(t)(string(ownNames))
	publishLayout(t, d, "c3", other, edited)
	unnamed := publishOther(t, d, "c4", NamedFormat-1, nil)
	_, err = d.Names(other)
	require.ErrorIs(t, err, ErrNotFound, "publishing keeps only this code's names")

	res, err := d.StoreNames(ctx, "p")
	require.NoError(t, err)
	got, err = d.Names(other)
	require.NoError(t, err)
	require.Equal(t, edited, string(got))
	require.Equal(t, 4, res.Manifests)
	require.Equal(t, 2, res.Layouts)
	require.Len(t, res.Unnamed, 1)
	require.True(t, strings.Contains(res.Unnamed[0], unnamed.Manifest), res.Unnamed[0])
	require.Empty(t, res.Unlisted)

	projects, err := d.Projects()
	require.NoError(t, err)
	require.Equal(t, []string{"p"}, projects, "the names are not a project")
	// one layout has one names text: other names for a kept layout are refused
	require.ErrorIs(t, d.PutNames("p", other, []byte(edited+"x")), ErrCorrupt)
	_, err = d.StoreNames(ctx, "p")
	require.NoError(t, err, "the backfill is idempotent")
}
