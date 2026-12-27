package store

import (
	"context"
	"encoding/binary"
	"hash/crc32"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// restamp rewrites a blob's format in its header (and the header's checksum): the blob another format wrote. A
// format before unstampedFormat gets that format's stamped header (stampedHeader) with model 9999 and shape {9}.
func restamp(t *testing.T, data []byte, format uint16) []byte {
	t.Helper()
	if format < unstampedFormat {
		return stampedHeader(t, data, format, 9999, [32]byte{9}, [32]byte{}, [32]byte{})
	}
	out := append([]byte(nil), data...)
	binary.LittleEndian.PutUint16(out[8:], format)
	binary.LittleEndian.PutUint32(out[headerFixed:], crc32.Checksum(out[:headerFixed], castagnoli))
	return out
}

// stampedHeader is blob data as a format before unstampedFormat wrote it: the same kind, language, layout, directory
// and sections behind a header that also holds the writing code's model version, shape, language version and derive
// version (no catalogue stamps), each section's offset moved by the longer header.
func stampedHeader(t *testing.T, data []byte, format uint16, modelVersion uint32, shape, langVersion, derive [32]byte) []byte {
	t.Helper()
	require.Less(t, format, uint16(unstampedFormat))
	b, err := Parse(data)
	require.NoError(t, err)
	out := append([]byte(nil), data[:8]...)
	out = binary.LittleEndian.AppendUint16(out, format)
	out = append(out, data[10], data[11])
	out = binary.LittleEndian.AppendUint32(out, uint32(len(b.Entries())))
	out = binary.LittleEndian.AppendUint32(out, modelVersion)
	out = binary.LittleEndian.AppendUint16(out, b.Stamps.Lang)
	out = binary.LittleEndian.AppendUint16(out, 0)
	out = append(out, shape[:]...)
	out = append(out, b.Stamps.Layout[:]...)
	out = append(out, langVersion[:]...)
	out = append(out, derive[:]...)
	out = binary.LittleEndian.AppendUint32(out, crc32.Checksum(out, castagnoli))
	for len(out)%8 != 0 {
		out = append(out, 0)
	}
	dirAt := pad8(uint64(headerFixed + 4))
	shift := uint64(len(out)) - dirAt
	rest := append([]byte(nil), data[dirAt:]...)
	for i, e := range b.Entries() {
		e.Offset += shift
		putEntry(rest[dirEntry*i:], e)
	}
	return append(out, rest...)
}

// publishOther publishes a generation as other code wrote it: another model version and shape in the pointer and,
// in a format that stamped blobs, in every stamp, format and its manifest's names edited by edit (nil: no names section, as before NamedFormat).
func publishOther(t *testing.T, d Dir, commit string, format int, edit func(string) string) Pointer {
	t.Helper()
	part := putRaw(t, d, []byte("part of "+commit))
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern(commit), Indexed: 41}
	m.Parts.Addr = []Addr{part}
	b := NewBuilder(KindManifest, NewStamps(0))
	require.NoError(t, b.Add(SecManifest, 0, 0, m))
	if edit != nil {
		names := []byte(edit(string(ownNames)))
		b.AddRaw(Entry{Kind: SecNames, CRC: crc32.Checksum(names, castagnoli)}, names)
	}
	data, err := b.Bytes()
	require.NoError(t, err)
	fv, err := u16(format, "format")
	require.NoError(t, err)
	p := NewPointer("p", "r", commit, putRaw(t, d, restamp(t, data, fv)))
	p.Format, p.Model, p.Shape = format, 9999, "09"
	p, err = d.Publish(context.Background(), p)
	require.NoError(t, err)
	return p
}

func otherStore(t *testing.T) Dir {
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	t.Cleanup(func() { require.NoError(t, pins.Close()) })
	return d
}

// TestReaderOpensAnotherVersion: a reader opens a generation another format, layout and model wrote, and reads it by
// the names its manifest states: a column the manifest does not store is absent, one the reader does not know is
// not read, the rest is what was written. The pointer keeps the versions that wrote it.
func TestReaderOpensAnotherVersion(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	// the writer's part table called its address column otherwise: the reader's Parts.Addr is not stored
	publishOther(t, d, "c1", FormatVersion+3, func(s string) string {
		at := strings.Index(s, "set store.ManifestRecord ")
		out := s[:at] + strings.Replace(s[at:], "\nc Parts.Addr 32\n", "\nc Parts.Location 32\n", 1)
		require.NotEqual(t, s, out)
		return out
	})
	g, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, g.Close()) }()
	require.Equal(t, FormatVersion+3, g.Pointer.Format)
	require.Equal(t, 9999, g.Pointer.Model)
	require.Equal(t, "c1", g.Manifest.Strings.At(g.Manifest.Head.Commit))
	require.Equal(t, uint32(41), g.Manifest.Head.Indexed)
	require.Empty(t, g.Manifest.Parts.Addr)
	require.False(t, manifestStores(t, g, "ManifestRecord.Parts.Addr"))
	require.True(t, manifestStores(t, g, "ManifestRecord.Head.Indexed"))
}

// TestWriterOpensAnotherVersion: a writer opens a generation another format, layout or model wrote, as a reader
// does, by the names its manifest states: what it does not store
// is absent, the rest is what was written, and the pointer keeps the versions that wrote it. The manifest blob itself
// is of this code's layout: Parse reads it whatever format and model wrote it.
func TestWriterOpensAnotherVersion(t *testing.T) {
	ctx := context.Background()
	renamed := func(s string) string { // the writer's part table called its address column otherwise
		at := strings.Index(s, "set store.ManifestRecord ")
		return s[:at] + strings.Replace(s[at:], "\nc Parts.Addr 32\n", "\nc Parts.Location 32\n", 1)
	}
	for name, c := range map[string]struct {
		format int
		names  func(string) string
		addr   bool // the generation stores Parts.Addr
	}{
		"another format":             {FormatVersion + 3, func(s string) string { return s }, true},
		"this format, another model": {FormatVersion, func(s string) string { return s }, true},
		"another format and layout":  {FormatVersion + 3, renamed, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := otherStore(t)
			p := publishOther(t, d, "c1", c.format, c.names)
			g, err := OpenGeneration(ctx, d, p)
			require.NoError(t, err)
			defer func() { require.NoError(t, g.Close()) }()
			require.Equal(t, c.format, g.Pointer.Format)
			require.Equal(t, 9999, g.Pointer.Model)
			require.Equal(t, "c1", g.Manifest.Strings.At(g.Manifest.Head.Commit))
			require.Equal(t, uint32(41), g.Manifest.Head.Indexed)
			require.Equal(t, c.addr, manifestStores(t, g, "ManifestRecord.Parts.Addr"))

			a, err := ParseAddr(p.Manifest)
			require.NoError(t, err)
			m, err := d.Open(ctx, "p", a)
			require.NoError(t, err)
			defer func() { require.NoError(t, m.Close()) }()
			_, err = Parse(m.Bytes())
			require.NoError(t, err)
			var rec ManifestRecord
			require.NoError(t, m.View(0, SecManifest, &rec))
			require.Equal(t, uint32(41), rec.Head.Indexed)
		})
	}
}

// TestReaderRefusesUnnamedGeneration: the one generation a reader refuses is one written before named columns, with
// a typed error that says so and asks for a re-index.
func TestReaderRefusesUnnamedGeneration(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	p := publishOther(t, d, "c1", NamedFormat-1, nil)
	var ue *UnnamedError
	require.ErrorAs(t, p.Readable(), &ue)
	require.Equal(t, NamedFormat-1, ue.Format)
	_, err := d.OpenReader(ctx, "p", "r", 0)
	require.ErrorIs(t, err, ErrUnnamed)
	require.ErrorIs(t, err, ErrNeedsReindex)
	require.ErrorContains(t, err, "predates named columns and must be re-indexed")

	// a lease needs the pointer only: retention can still keep the generation a reader does not open, and the
	// refused open left no lease behind
	lp, l, err := d.LeaseGeneration(ctx, "p", "r", 0)
	require.NoError(t, err)
	require.Equal(t, NamedFormat-1, lp.Format)
	leases, err := filepath.Glob(filepath.Join(d.leaseDir("p"), "r-*.gen"))
	require.NoError(t, err)
	require.Len(t, leases, 1)
	require.NoError(t, l.Close())

	// a pointer that claims a named format over an unnamed manifest blob: the blob is refused the same way
	p.Format = NamedFormat
	_, err = ReadGeneration(ctx, d, p)
	require.ErrorAs(t, err, &ue)
}

// TestRecordFoundByKindOnlyByReaders: a reader reads the generation's record of a kind whatever code named it; a
// writer (a run deciding what it reuses) finds a record only under the exact name of its own code.
func TestRecordFoundByKindOnlyByReaders(t *testing.T) {
	ctx := context.Background()
	d := otherStore(t)
	p, _ := publishGen(t, d, "c1")
	w, err := OpenGeneration(ctx, d, p)
	require.NoError(t, err)
	defer func() { require.NoError(t, w.Close()) }()
	stored, mine := [32]byte{1}, [32]byte{2}
	_, err = w.PutReach(ctx, stored, AbsentReach(model.ReasonInternalFailure, "the run failed"))
	require.NoError(t, err)

	_, ok, err := w.Reach(ctx, mine)
	require.NoError(t, err)
	require.False(t, ok, "a writer does not reuse a record another code computed")
	_, ok, err = w.Reach(ctx, stored)
	require.NoError(t, err)
	require.True(t, ok)

	r, err := d.OpenReader(ctx, "p", "r", 0)
	require.NoError(t, err)
	defer func() { require.NoError(t, r.Close()) }()
	rec, ok, err := r.Reach(ctx, mine)
	require.NoError(t, err)
	require.True(t, ok, "a reader reads the generation's reach record whatever code named it")
	require.Equal(t, model.ReasonInternalFailure, rec.Head.Absent)
	_, ok, err = r.Wiring(ctx, mine)
	require.NoError(t, err)
	require.False(t, ok, "no record of the kind")
}

// manifestStores is whether the names g's manifest is read by store leaf of ManifestRecord (the manifest's own
// leaves: Generation.Stores asks every part too).
func manifestStores(t *testing.T, g *Generation, leaf string) bool {
	t.Helper()
	ty, err := leafSet(&g.Manifest, leaf)
	require.NoError(t, err)
	has, err := storesBy(g.names, ty, leaf)
	require.NoError(t, err)
	return has
}
