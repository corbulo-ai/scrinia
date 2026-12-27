package store

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func TestFormatVersionMatchesLayout(t *testing.T) {
	require.Equal(t, recordedLayout[FormatVersion], LayoutHash,
		"a stored layout changed: raise FormatVersion and record its LayoutHash")
}

// A blob is read whatever format and model version wrote it ("Versions are the consumer's
// concern"): only its layout decides how it is read. A blob of this code's layout is read as written; one of another
// layout whose names are not bound is not read, with a typed error that does not ask for a re-index.
func TestParseReadsAnyFormat(t *testing.T) {
	other := restamp(t, sampleBlob(t), FormatVersion+1)
	b, err := Parse(other)
	require.NoError(t, err)
	require.Equal(t, uint16(FormatVersion+1), b.Format)
	var got model.Body
	require.NoError(t, b.View(1, SecBody, &got))
	want := sampleBody(t)
	require.Equal(t, want.Ops.Kind, got.Ops.Kind)
	require.Equal(t, want.Locals.Site, got.Locals.Site)
	require.Equal(t, want.Strings.At(0), got.Strings.At(0))

	// a format before unstampedFormat: the header also holds the writing code's versions, another model's here
	stamped := stampedHeader(t, sampleBlob(t), unstampedFormat-1, model.ModelVersion+1, [32]byte{1}, [32]byte{2}, [32]byte{3})
	b, err = Parse(stamped)
	require.NoError(t, err)
	require.NoError(t, b.View(1, SecBody, &got))
	require.Equal(t, want.Ops.Kind, got.Ops.Kind)
	require.Equal(t, NewStamps(1), b.Stamps)
	require.Equal(t, []namedStamp{{"shape", [32]byte{1}}, {"language 1", [32]byte{2}}, {"derive", [32]byte{3}}}, b.writtenVersions())

	foreign := restampLayout(t, sampleBlob(t), [32]byte{7})
	b, err = Parse(foreign)
	require.NoError(t, err)
	_, err = b.Section(0)
	var ue *UnboundError
	require.ErrorAs(t, err, &ue)
	require.Equal(t, [32]byte{7}, ue.Layout)
	require.False(t, errors.Is(err, ErrNeedsReindex), "a blob of another layout is read by its names, never re-indexed")
}

// restampLayout rewrites a blob's layout stamp in its header (and the header's checksum): a blob another layout
// wrote.
func restampLayout(t *testing.T, data []byte, layout [32]byte) []byte {
	t.Helper()
	out := append([]byte(nil), data...)
	copy(out[20:52], layout[:])
	binary.LittleEndian.PutUint32(out[headerFixed:], crc32.Checksum(out[:headerFixed], castagnoli))
	return out
}
