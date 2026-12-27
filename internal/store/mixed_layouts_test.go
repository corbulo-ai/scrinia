package store

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestGenerationMixesLayouts: a generation whose parts were written by two layouts (a part reused from an earlier
// run keeps the layout that wrote it) opens, and each part is read by its own layout's names, kept by the store: the
// older part's column its layout does not store reads empty, and StoresIn says so for that part alone.
func TestGenerationMixesLayouts(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	older := [32]byte{1}
	// the older layout stored no Locals.Site: its column of the same shape was called otherwise
	oldNames := strings.Replace(string(ownNames), "\nc Locals.Site 8 ", "\nc Locals.Origin 8 ", 1)
	require.NotEqual(t, string(ownNames), oldNames)
	require.NoError(t, d.PutNames("p", older, []byte(oldNames)))

	part := func(layout [32]byte) Addr {
		st := NewStamps(1)
		st.Layout = layout
		b := NewBuilder(KindBody, st)
		require.NoError(t, b.Add(SecBody, 0, 0, sampleBody(t)))
		data, err := b.Bytes()
		require.NoError(t, err)
		return putRaw(t, d, data)
	}
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern("c1"), Indexed: 41}
	m.Parts.Addr = []Addr{part(mustHex(LayoutHash)), part(older)}
	b := NewBuilder(KindManifest, NewStamps(0))
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	b.AddNames()
	data, err := b.Bytes()
	require.NoError(t, err)
	_, err = d.Publish(ctx, NewPointer("p", "r", "c1", putRaw(t, d, data)))
	require.NoError(t, err)

	g, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, g.Close()) }()
	want := sampleBody(t)
	require.False(t, g.OtherNames(), "the manifest is this code's")
	for i, site := range [][]model.Site{want.Locals.Site, make([]model.Site, len(want.Locals.Site))} {
		p, err := g.part(ctx, uint32(i))
		require.NoError(t, err, "part %d", i)
		var got model.Body
		require.NoError(t, p.View(0, SecBody, &got))
		require.Equal(t, want.Locals.Name, got.Locals.Name, "part %d", i)
		require.Equal(t, site, got.Locals.Site, "part %d: a column its layout does not store reads empty", i)
		stores, err := g.StoresIn(ctx, uint32(i), &got, "Body.Locals.Site")
		require.NoError(t, err)
		require.Equal(t, i == 0, stores, "part %d", i)
		require.Equal(t, i == 1, g.OtherNames(), "part %d: a part read by another layout's names counts", i)
	}
	for i := range m.Parts.Addr {
		all, err := g.StoresIn(ctx, uint32(i), &model.Body{}, "Body.Locals.Name")
		require.NoError(t, err)
		require.True(t, all, "part %d", i)
	}

	// a layout whose names the store does not keep is not read, and the layout is named
	m.Parts.Addr = []Addr{part([32]byte{2})}
	m.Head.Commit = in.Intern("c2")
	b = NewBuilder(KindManifest, NewStamps(0))
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	b.AddNames()
	data, err = b.Bytes()
	require.NoError(t, err)
	_, err = d.Publish(ctx, NewPointer("p", "r", "c2", putRaw(t, d, data)))
	require.NoError(t, err)
	g2, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, g2.Close()) }()
	_, err = g2.part(ctx, 0)
	require.ErrorIs(t, err, ErrCorrupt)
	require.ErrorContains(t, err, "0200000000000000")
}

// TestOpenPartReadsAPartOfAnEarlierLayoutByItsNames: a generation's part reused from an earlier run, opened apart
// from the parts the generation holds (index-build -verify views every section of every part), is bound to the names
// of the layout that wrote it, as the generation reads it; the blob mapped from the store alone is not.
func TestOpenPartReadsAPartOfAnEarlierLayoutByItsNames(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	older := [32]byte{4}
	require.NoError(t, d.PutNames("p", older, []byte(strings.Replace(string(ownNames), "\nc Locals.Site 8 ", "\nc Locals.Origin 8 ", 1))))
	st := NewStamps(1)
	st.Layout = older
	pb := NewBuilder(KindBody, st)
	require.NoError(t, pb.Add(SecBody, 0, 0, sampleBody(t)))
	data, err := pb.Bytes()
	require.NoError(t, err)
	part := putRaw(t, d, data)
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern("c1"), Indexed: 41}
	m.Parts.Addr = []Addr{part}
	b := NewBuilder(KindManifest, NewStamps(0))
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	b.AddNames()
	data, err = b.Bytes()
	require.NoError(t, err)
	_, err = d.Publish(ctx, NewPointer("p", "r", "c1", putRaw(t, d, data)))
	require.NoError(t, err)
	g, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, g.Close()) }()

	alone, err := d.Open(ctx, "p", part)
	require.NoError(t, err)
	var body model.Body
	require.ErrorAs(t, alone.View(0, SecBody, &body), new(*UnboundError), "mapped alone, nothing binds the part's names")
	require.NoError(t, alone.Close())

	op, err := g.OpenPart(ctx, 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, op.Close()) }()
	require.NoError(t, op.View(0, SecBody, &body))
	want := sampleBody(t)
	require.Equal(t, want.Locals.Name, body.Locals.Name)
	require.Equal(t, make([]model.Site, len(want.Locals.Site)), body.Locals.Site, "the column the earlier layout does not store reads its none")
	_, err = g.OpenPart(ctx, 1)
	require.ErrorIs(t, err, ErrCorrupt)
}
