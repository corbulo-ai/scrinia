package store

import (
	"context"
	"errors"
	"hash/crc32"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// publishParts publishes a generation of repository r whose manifest lists parts: written by this version when format
// is FormatVersion, otherwise as other code wrote it (another model in the pointer and, in a format that stamped blobs, in every stamp, the format
// restamped, its names section ownNames edited by edit, or none when edit is nil, as before NamedFormat).
func publishParts(t *testing.T, d Dir, commit string, format int, edit func(string) string, parts ...Addr) Pointer {
	t.Helper()
	m := &ManifestRecord{}
	in := model.NewInterner(&m.Strings)
	m.Head = ManifestHead{Project: in.Intern("p"), Repository: in.Intern("r"), Commit: in.Intern(commit), Format: FormatVersion,
		Model: model.ModelVersion}
	m.Parts.Addr = parts
	if format == FormatVersion {
		b := NewBuilder(KindManifest, NewStamps(0))
		require.NoError(t, b.Add(SecManifest, 0, 0, m))
		data, err := b.Bytes()
		require.NoError(t, err)
		p, err := d.Publish(context.Background(), NewPointer("p", "r", commit, putRaw(t, d, data)))
		require.NoError(t, err)
		return p
	}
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

// versionStore is a store of project p holding, for repository r, generation 1 written by another version (format,
// names) and generation 2 by this one. Generation 1 lists its own part and one it shares with generation 2; an orphan
// blob no generation names lies beside them. The collector holds no lease.
type versionStore struct {
	d                                Dir
	oldPart, shared, newPart, orphan Addr
	oldManifest                      Addr
	old, current                     Pointer
}

func newVersionStore(t *testing.T, format int, edit func(string) string, withCurrent bool) *versionStore {
	t.Helper()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	s := &versionStore{oldPart: putRaw(t, d, []byte("old part")), shared: putRaw(t, d, []byte("shared part")),
		newPart: putRaw(t, d, []byte("new part")), orphan: putRaw(t, d, []byte("orphan"))}
	s.old = publishParts(t, d, "c1", format, edit, s.oldPart, s.shared)
	s.oldManifest, err = ParseAddr(s.old.Manifest)
	require.NoError(t, err)
	if withCurrent {
		s.current = publishParts(t, d, "c2", FormatVersion, nil, s.newPart, s.shared)
	}
	require.NoError(t, pins.Close())
	s.d = Dir{Root: d.Root}
	return s
}

// renamedAddr is the names of a writer whose manifest called its part address column otherwise: a column this
// reader does not read, so the addresses it holds are not known here.
func renamedAddr(t *testing.T) func(string) string {
	return func(s string) string {
		at := strings.Index(s, "set store.ManifestRecord ")
		out := s[:at] + strings.Replace(s[at:], "\nc Parts.Addr 32\n", "\nc Parts.Location 32\n", 1)
		require.NotEqual(t, s, out)
		return out
	}
}

// A retained generation another version wrote is listed by the names its manifest states: with a retention
// of two, the older-format generation 1 and the current generation 2 stay with every blob either lists, and the
// orphan is swept. Before, the collection refused the whole project and swept nothing.
func TestGCListsARetainedGenerationOfAnotherVersion(t *testing.T) {
	for name, format := range map[string]int{"the format before": FormatVersion - 1, "the first named format": NamedFormat} {
		t.Run(name, func(t *testing.T) {
			s := newVersionStore(t, format, func(n string) string { return n }, true)
			res, err := s.d.GC(context.Background(), "p", 2, 1<<40)
			require.NoError(t, err)
			require.Equal(t, []int{1, 2}, generations(t, s.d))
			require.Empty(t, res.Dropped)
			for _, a := range []Addr{s.oldPart, s.shared, s.newPart, s.oldManifest} {
				require.True(t, blobExists(s.d, a), "a blob a retained generation lists stays")
			}
			require.False(t, blobExists(s.d, s.orphan), "the orphan is swept")
			require.Equal(t, int64(len("orphan")), res.Bytes)
		})
	}
}

// A retained generation whose blobs this version cannot list (it predates named columns, or stores a manifest column
// this version does not read) keeps every blob of its project: the collection says which and sweeps nothing. Under
// node pressure, when a generation of this version replaced it and no reader holds it, it goes: its pointer, its own
// blobs and its manifest are swept, and a blob it shared with the current generation stays.
func TestGCUnderPressureDropsAReplacedGenerationItCannotList(t *testing.T) {
	for name, tt := range map[string]struct {
		format int
		edit   func(string) string
	}{
		"a generation before named columns":          {format: NamedFormat - 1},
		"a manifest column this version cannot read": {format: FormatVersion + 3, edit: renamedAddr(t)},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := newVersionStore(t, tt.format, tt.edit, true)

			res, err := s.d.GC(ctx, "p", 2, 1<<40)
			var ne *NotEnumerableError
			require.ErrorAs(t, err, &ne)
			require.Equal(t, 1, ne.Generation)
			require.ErrorContains(t, err, "no blob of project p is swept")
			require.Equal(t, []int{1, 2}, generations(t, s.d), "without pressure it is retained")
			require.Zero(t, res.Blobs)
			require.True(t, blobExists(s.d, s.orphan), "nothing is swept while it is retained")

			res, err = s.d.GCUnderPressure(ctx, "p", 2, 1<<40)
			require.NoError(t, err)
			require.Equal(t, []int{2}, generations(t, s.d))
			require.Equal(t, []GCDrop{{Repository: "r", Generation: 1, NotEnumerable: true}}, res.Dropped)
			require.False(t, blobExists(s.d, s.oldPart), "its own part is swept")
			require.False(t, blobExists(s.d, s.oldManifest), "its manifest is swept")
			require.False(t, blobExists(s.d, s.orphan))
			require.True(t, blobExists(s.d, s.shared), "a blob the current generation lists stays")
			require.True(t, blobExists(s.d, s.newPart))
		})
	}
}

// Under pressure a generation it cannot list stays when it is its repository's newest (nothing replaced it) or a
// reader holds it; its project's blobs then stay unswept, and the error says why.
func TestGCUnderPressureKeepsAnUnlistableGenerationStillInUse(t *testing.T) {
	ctx := context.Background()
	t.Run("the newest", func(t *testing.T) {
		s := newVersionStore(t, NamedFormat-1, nil, false)
		res, err := s.d.GCUnderPressure(ctx, "p", 1, 1<<40)
		var ne *NotEnumerableError
		require.ErrorAs(t, err, &ne)
		require.Equal(t, []int{1}, generations(t, s.d))
		require.Empty(t, res.Dropped)
		require.True(t, blobExists(s.d, s.orphan))
		require.True(t, blobExists(s.d, s.oldPart))
	})
	t.Run("held by a reader", func(t *testing.T) {
		s := newVersionStore(t, NamedFormat-1, nil, true)
		_, lease, err := s.d.LeaseGeneration(ctx, "p", "r", 1)
		require.NoError(t, err)
		defer func() { require.NoError(t, lease.Close()) }()
		_, err = s.d.GCUnderPressure(ctx, "p", 2, 1<<40)
		require.True(t, errors.As(err, new(*NotEnumerableError)), "%v", err)
		require.Equal(t, []int{1, 2}, generations(t, s.d))
		require.True(t, blobExists(s.d, s.oldPart))
		require.True(t, blobExists(s.d, s.orphan))
	})
}
