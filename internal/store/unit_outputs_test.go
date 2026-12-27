package store

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// The unit-output table names an output the store holds as a blob by that blob, packs every other one, and reads each
// back as it was given; a blob gone from the store is no output (Gone counts it); its blobs are what retention keeps.
func TestUnitOutputTable(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	stored := NewBuilder(KindFragment, NewStamps(0))
	require.NoError(t, stored.Add(SecSizes, 0, 0, &SizeRecord{}))
	blob, err := stored.Bytes()
	require.NoError(t, err)
	require.NoError(t, d.Put(ctx, "p", AddrOf(blob), bytes.NewReader(blob)))

	outs := map[run.StageKey][]byte{
		{Stage: model.StagePublish, Key: run.KeyOf([]byte("part"))}:     blob,
		{Stage: model.StageTranslate, Key: run.KeyOf([]byte("body 1"))}: []byte("a body's fragment"),
		{Stage: model.StageResolve, Key: run.KeyOf([]byte("unit"))}:     bytes.Repeat([]byte("x"), 3<<20),
		{Stage: model.StageLink, Key: run.KeyOf([]byte("links"))}:       bytes.Repeat([]byte("y"), 3<<20), // a second pack: 6 MiB do not fit one
		{Stage: model.StageDerive, Key: run.KeyOf([]byte("empty"))}:     {},
	}
	tab := NewOutputTable(d, "p", nil)
	for k, out := range outs {
		require.NoError(t, tab.Add(ctx, k.Stage, k.Key, out, nil))
	}
	manifest := AddrOf([]byte("a manifest"))
	rows, err := tab.Finish(ctx, manifest)
	require.NoError(t, err)
	require.Equal(t, len(outs), rows)
	require.Equal(t, 1, tab.Named, "the part is named by the blob the store holds")
	require.Equal(t, 2, tab.Packs)

	data, ok, err := d.Record(ctx, "p", manifest, UnitOutputsName)
	require.NoError(t, err)
	require.True(t, ok)
	decoded, err := decodeUnitOutputs(data)
	require.NoError(t, err)
	base := &BaseOutputs{src: d, project: "p", rows: map[run.StageKey]unitOutput{}, open: map[Addr]*openBlob{}}
	for _, r := range decoded {
		base.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
	}
	for k, want := range outs {
		got, ok, err := base.Output(k.Stage, k.Key)
		require.NoError(t, err)
		require.True(t, ok, "%v", k.Stage)
		require.Equal(t, want, got, "%v", k.Stage)
	}
	_, ok, err = base.Output(model.StageLink, run.KeyOf([]byte("none")))
	require.NoError(t, err)
	require.False(t, ok)

	blobs, err := unitOutputBlobs(ctx, d, "p", manifest, false)
	require.NoError(t, err)
	require.Len(t, blobs, len(outs))
	require.Contains(t, blobs, AddrOf(blob))

	// the next generation's table over this one as its base stores nothing again: every output is named by the base's
	// row, and one new output is packed
	next := NewOutputTable(d, "p", base)
	for k, out := range outs {
		require.NoError(t, next.Add(ctx, k.Stage, k.Key, out, nil))
	}
	require.NoError(t, next.Add(ctx, model.StageTranslate, run.KeyOf([]byte("body 2")), []byte("a changed body"), nil))
	nextManifest := AddrOf([]byte("the next manifest"))
	_, err = next.Finish(ctx, nextManifest)
	require.NoError(t, err)
	require.Equal(t, len(outs), next.FromBase)
	require.Equal(t, 1, next.Packs)
	require.Equal(t, int64(len("a changed body")), next.PackedBytes)
	nextBlobs, err := unitOutputBlobs(ctx, d, "p", nextManifest, false)
	require.NoError(t, err)
	for _, a := range blobs {
		require.Contains(t, nextBlobs, a, "the next table names the base's blobs")
	}

	// a key whose unit re-ran with another output (a step whose reuse is decided past its key: the catalogue's rules
	// link read) names this run's output, never the base's
	resumed := NewOutputTable(d, "p", base)
	linkKey := run.StageKey{Stage: model.StageLink, Key: run.KeyOf([]byte("links"))}
	rerun := bytes.Repeat([]byte("z"), 3<<20)
	require.NoError(t, resumed.Add(ctx, linkKey.Stage, linkKey.Key, rerun, nil))
	require.NoError(t, resumed.Add(ctx, model.StageTranslate, run.KeyOf([]byte("body 1")), []byte("a body's fragment"), nil))
	resumedManifest := AddrOf([]byte("the resumed manifest"))
	_, err = resumed.Finish(ctx, resumedManifest)
	require.NoError(t, err)
	require.Equal(t, 1, resumed.FromBase, "the unchanged output is the base's row")
	require.Equal(t, 1, resumed.Superseded)
	data, ok, err = d.Record(ctx, "p", resumedManifest, UnitOutputsName)
	require.NoError(t, err)
	require.True(t, ok)
	decoded, err = decodeUnitOutputs(data)
	require.NoError(t, err)
	later := &BaseOutputs{src: d, project: "p", rows: map[run.StageKey]unitOutput{}, open: map[Addr]*openBlob{}}
	for _, r := range decoded {
		later.rows[run.StageKey{Stage: r.stage, Key: r.key}] = r
	}
	got, ok, err := later.Output(linkKey.Stage, linkKey.Key)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, rerun, got, "the table holds the output the run wrote")
	require.NoError(t, later.Close())

	// a pack retention dropped: its outputs are no outputs
	require.NoError(t, base.Close())
	base.open = map[Addr]*openBlob{}
	link := base.rows[run.StageKey{Stage: model.StageLink, Key: run.KeyOf([]byte("links"))}]
	require.NoError(t, d.Delete(ctx, "p", link.blob))
	_, ok, err = base.Output(model.StageLink, run.KeyOf([]byte("links")))
	require.NoError(t, err)
	require.False(t, ok)
	require.Equal(t, int64(1), base.Gone())
	require.NoError(t, base.Close())
}

// The blobs an output names that its reuse reads are recorded once each with the table, and retention marks them only
// when asked (Dir.mark's holds: a repository's newest generation, or one a reader holds).
func TestUnitOutputHolds(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	scan, portion := AddrOf([]byte("a scan")), AddrOf([]byte("a portion"))
	tab := NewOutputTable(d, "p", nil)
	require.NoError(t, tab.Add(ctx, model.StageLink, run.KeyOf([]byte("scan")), []byte("scan output"), [][32]byte{scan}))
	require.NoError(t, tab.Add(ctx, model.StageLink, run.KeyOf([]byte("unit")), []byte("unit output"), [][32]byte{portion, scan}))
	manifest := AddrOf([]byte("a manifest"))
	_, err := tab.Finish(ctx, manifest)
	require.NoError(t, err)
	require.Equal(t, 2, tab.Held())

	newest, err := unitOutputBlobs(ctx, d, "p", manifest, true)
	require.NoError(t, err)
	require.Contains(t, newest, scan)
	require.Contains(t, newest, portion)
	older, err := unitOutputBlobs(ctx, d, "p", manifest, false)
	require.NoError(t, err)
	require.NotContains(t, older, scan)
	require.NotContains(t, older, portion)
}
