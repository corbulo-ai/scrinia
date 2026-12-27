package store

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// putManifest stores a manifest of repository r at commit, referencing one part blob of its own, without publishing
// a pointer to it: the state of a publication between its manifest and its pointer.
func putManifest(t *testing.T, d Dir, commit string) Addr {
	t.Helper()
	part := putRaw(t, d, []byte("part of "+commit))
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern(commit), Format: FormatVersion,
		Model: model.ModelVersion}
	m.Parts.Addr = []Addr{part}
	b := NewBuilder(KindManifest, NewStamps(0))
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	data, err := b.Bytes()
	require.NoError(t, err)
	return putRaw(t, d, data)
}

// A generation is either fully readable or absent. The pipeline writes a generation's call layer and
// reach run as named records after its manifest and before its pointer (pipeline.publish). A collection that
// runs in that window, from another process holding no lease of the writer, must not delete those records: once
// the writer publishes the pointer, the generation's call layer and reach run are read.
//
// Control: a record of a manifest no live writer holds and no pointer names is swept (TestGCDeletesRecordsWithTheirGeneration
// covers a dropped generation; here an abandoned manifest of a writer that has released its lease).
func TestGCKeepsRecordsOfGenerationBeingPublished(t *testing.T) {
	ctx := context.Background()
	writer := leased(t, Dir{Root: t.TempDir()}, "p")
	ma := putManifest(t, writer, "c1")
	for _, name := range []string{GenCallLayerName, GenReachName([32]byte{1})} {
		require.NoError(t, writer.PutRecord(ctx, "p", ma, name, []byte(name)))
	}

	collector := Dir{Root: writer.Root}
	_, err := collector.GC(ctx, "p", 3, 1<<40)
	require.NoError(t, err)
	ok, err := collector.Has(ctx, "p", ma)
	require.NoError(t, err)
	require.True(t, ok, "the manifest blob is pinned by the live writer and kept")

	p, err := writer.Publish(ctx, NewPointer("p", "r", "c1", ma))
	require.NoError(t, err)
	pa, err := ParseAddr(p.Manifest)
	require.NoError(t, err)
	for _, name := range []string{GenCallLayerName, GenReachName([32]byte{1})} {
		data, ok, err := collector.Record(ctx, "p", pa, name)
		require.NoError(t, err)
		require.True(t, ok, "record %s of the generation published after the collection", name)
		require.Equal(t, name, string(data))
	}
}

// Control for TestGCKeepsRecordsOfGenerationBeingPublished: once the writer has released its lease without
// publishing, nothing names the manifest and its records go with it.
func TestGCSweepsRecordsOfAbandonedManifest(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	ma := putManifest(t, d, "c1")
	require.NoError(t, d.PutRecord(ctx, "p", ma, GenCallLayerName, []byte("x")))
	require.NoError(t, pins.Close())

	collector := Dir{Root: d.Root}
	_, err = collector.GC(ctx, "p", 3, 1<<40)
	require.NoError(t, err)
	_, ok, err := collector.Record(ctx, "p", ma, GenCallLayerName)
	require.NoError(t, err)
	require.False(t, ok)
}
