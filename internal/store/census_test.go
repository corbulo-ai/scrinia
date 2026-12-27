package store

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// The census counts a project's blobs and named records by the kind in each header, with their bytes; a file that
// is no blob is counted as invalid, and a project with no store has an empty census.
func TestDirCensusByKind(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	empty, err := d.Census(ctx, "nothing")
	require.NoError(t, err)
	require.Empty(t, empty)

	body := sampleBlob(t)
	require.NoError(t, d.Put(ctx, "p", AddrOf(body), bytes.NewReader(body)))
	var across [][]byte
	for i := 0; i < 2; i++ {
		bld := NewBuilder(KindAcross, NewStamps(uint16(i+1)))
		require.NoError(t, bld.Add(SecBody, 0, 0, sampleBody(t)))
		b, err := bld.Bytes()
		require.NoError(t, err)
		require.NoError(t, d.Put(ctx, "p", AddrOf(b), bytes.NewReader(b)))
		across = append(across, b)
	}
	rec, err := NewBuilder(KindGenCallLayer, NewStamps(1)).Bytes()
	require.NoError(t, err)
	require.NoError(t, d.PutRecord(ctx, "p", AddrOf(body), "r", rec))
	junk := filepath.Join(d.Root, "p", "blob", "zz")
	require.NoError(t, os.MkdirAll(junk, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(junk, "short"), []byte("abc"), 0o644))

	got, err := d.Census(ctx, "p")
	require.NoError(t, err)
	require.Equal(t, map[Kind]KindSize{
		KindBody:         {Blobs: 1, Bytes: int64(len(body))},
		KindAcross:       {Blobs: 2, Bytes: int64(len(across[0]) + len(across[1]))},
		KindGenCallLayer: {Blobs: 1, Bytes: int64(len(rec))},
		KindInvalid:      {Blobs: 1, Bytes: 3},
	}, got)
}
