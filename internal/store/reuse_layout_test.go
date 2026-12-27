package store

import (
	"context"
	"encoding/hex"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// TestReusedOutputOfAnotherLayoutIsReadByName: a unit output an earlier generation's table names, written (with the
// pack holding it and the generation itself) by a layout without Locals.Site, is reused by the next run and read by
// that layout's names, which the store keeps: the column it lacks reads empty, the rest as written. Before, the base
// generation of another layout was not read at all, and its output, parsed, gave no section.
func TestReusedOutputOfAnotherLayoutIsReadByName(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	older := [32]byte{3}
	require.NoError(t, d.PutNames("p", older, []byte(strings.Replace(string(ownNames), "\nc Locals.Site 8 ", "\nc Locals.Origin 8 ", 1))))
	stamps := NewStamps(1)
	stamps.Layout = older

	ob := NewBuilder(KindBody, stamps)
	require.NoError(t, ob.Add(SecBody, 0, 0, sampleBody(t)))
	output, err := ob.Bytes()
	require.NoError(t, err)
	pack := NewBuilder(KindUnitOutputs, stamps)
	pack.AddRaw(Entry{Kind: SecUnitOutput, CRC: crc32.Checksum(output, castagnoli)}, output)
	packData, err := pack.Bytes()
	require.NoError(t, err)
	packAddr := putRaw(t, d, packData)

	key := run.Key{7}
	mb := NewBuilder(KindManifest, stamps)
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern("c1"), Indexed: 41}
	require.NoError(t, mb.Add(SecManifest, 0, 0, m))
	data, err := mb.Bytes()
	require.NoError(t, err)
	ma := putRaw(t, d, data)
	require.NoError(t, d.PutRecord(ctx, "p", ma, UnitOutputsName,
		encodeUnitOutputs([]unitOutput{{stage: model.StageTranslate, key: key, blob: packAddr, section: 0}})))
	ptr := NewPointer("p", "r", "c1", ma)
	ptr.Format, ptr.Layout = FormatVersion-1, hex.EncodeToString(older[:])
	_, err = d.Publish(ctx, ptr)
	require.NoError(t, err)

	UseNames(d.Names)
	t.Cleanup(func() { namesLookup.Store(nil); parsedNames.Clear() }) // fake layouts of other tests hold other names
	base, why, err := OpenBaseOutputs(ctx, d, "p", "r")
	require.NoError(t, err)
	require.NotNil(t, base, why)
	defer func() { require.NoError(t, base.Close()) }()
	got, ok, err := base.Output(model.StageTranslate, key)
	require.NoError(t, err)
	require.True(t, ok)
	b, err := Parse(got)
	require.NoError(t, err)
	var body model.Body
	require.NoError(t, b.View(0, SecBody, &body))
	want := sampleBody(t)
	require.Equal(t, want.Locals.Name, body.Locals.Name)
	require.Equal(t, make([]model.Site, len(want.Locals.Site)), body.Locals.Site, "the column the older layout lacks reads empty")
	stored, err := b.storedOf(&body)
	require.NoError(t, err)
	require.False(t, stored("Locals.Site"))
	require.True(t, stored("Locals.Name"))
}
