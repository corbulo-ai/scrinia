package store

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// putRaw stores arbitrary bytes as a blob (collection reads only addresses and manifests).
func putRaw(t *testing.T, d Dir, data []byte) Addr {
	t.Helper()
	a := AddrOf(data)
	require.NoError(t, d.Put(context.Background(), "p", a, bytes.NewReader(data)))
	return a
}

// publishGen publishes a generation of repository r whose manifest references one part blob of its own, and
// returns the part's address.
func publishGen(t *testing.T, d Dir, commit string) (Pointer, Addr) {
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
	p, err := d.Publish(context.Background(), NewPointer("p", "r", commit, putRaw(t, d, data)))
	require.NoError(t, err)
	return p, part
}

// writeGens publishes n generations through a writer that then releases its lease, and returns a collector of
// the store (holding no lease) and each generation's part.
func writeGens(t *testing.T, n int) (Dir, map[int]Addr) {
	t.Helper()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	parts := map[int]Addr{}
	for i := 1; i <= n; i++ {
		p, part := publishGen(t, d, fmt.Sprintf("c%d", i))
		parts[p.Generation] = part
	}
	require.NoError(t, pins.Close())
	return Dir{Root: d.Root}, parts
}

func generations(t *testing.T, d Dir) []int {
	t.Helper()
	ps, err := d.Pointers(context.Background(), "p", "r")
	require.NoError(t, err)
	var out []int
	for _, p := range ps {
		out = append(out, p.Generation)
	}
	return out
}

func blobExists(d Dir, a Addr) bool {
	_, err := os.Stat(d.blobPath("p", a))
	return err == nil
}

// A generation under a reader lease is retained whatever its age: with retention 3, a lease on
// generation 1 of 5 keeps 1, 3, 4 and 5 and its blobs; once the lease is released the next collection drops 1.
func TestGCKeepsLeasedGeneration(t *testing.T) {
	ctx := context.Background()
	d, parts := writeGens(t, 5)
	g, err := d.OpenReader(ctx, "p", "r", 1)
	require.NoError(t, err)
	res, err := d.GC(ctx, "p", 3, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{1, 3, 4, 5}, generations(t, d))
	require.Equal(t, []GCDrop{{Repository: "r", Generation: 2}}, res.Dropped)
	require.Equal(t, 1, res.Leased)
	require.True(t, blobExists(d, parts[1]), "the leased generation's blobs are kept")
	require.False(t, blobExists(d, parts[2]))
	require.NoError(t, g.Close())
	res, err = d.GC(ctx, "p", 3, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{3, 4, 5}, generations(t, d))
	require.Equal(t, []GCDrop{{Repository: "r", Generation: 1}}, res.Dropped)
	require.False(t, blobExists(d, parts[1]))
}

// The store bound never drops the newest generation or a leased one, and every drop is reported: with a bound of one byte, only the newest and the leased generation 2 stay.
func TestStoreBoundKeepsNewestAndLeased(t *testing.T) {
	ctx := context.Background()
	d, _ := writeGens(t, 4)
	g, err := d.OpenReader(ctx, "p", "r", 2)
	require.NoError(t, err)
	defer func() { require.NoError(t, g.Close()) }()
	res, err := d.GC(ctx, "p", 3, 1)
	require.NoError(t, err)
	require.Equal(t, []int{2, 4}, generations(t, d))
	require.Equal(t, []GCDrop{{Repository: "r", Generation: 3, ForBound: true}, {Repository: "r", Generation: 1}}, res.Dropped)
	require.Equal(t, 1, res.DroppedForBound)
}

// Leases are re-read immediately before each delete: a blob a writer pins after the mark (here, while the
// collection is about to delete it) survives, and so does one a writer pins concurrently with the walk.
func TestGCRacesWriter(t *testing.T) {
	ctx := context.Background()
	collector, _ := writeGens(t, 1)
	d := Dir{Root: collector.Root}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	var orphans []Addr
	for i := 0; i < 50; i++ {
		orphans = append(orphans, putRaw(t, d, []byte(fmt.Sprintf("orphan %d", i))))
	}
	require.NoError(t, pins.Close())
	writer := leased(t, Dir{Root: d.Root}, "p")
	gcBeforeDelete = func(a Addr) {
		// A writer reuses every second orphan just as the collection reaches it.
		for i, o := range orphans {
			if o == a && i%2 == 0 {
				ok, err := writer.Has(ctx, "p", a)
				require.NoError(t, err)
				require.True(t, ok)
			}
		}
	}
	defer func() { gcBeforeDelete = nil }()
	res, err := collector.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	for i, o := range orphans {
		require.Equal(t, i%2 == 0, blobExists(collector, o), "orphan %d", i)
	}
	require.Equal(t, 25, res.Blobs)
}

// Every writer holds a lease: a write through a Dir without one is refused, never put in a shared directory.
func TestWriterNeedsLease(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	data := []byte("blob")
	require.ErrorIs(t, d.Put(ctx, "p", AddrOf(data), bytes.NewReader(data)), ErrNoLease)
	_, err := d.Publish(ctx, NewPointer("p", "r", "c", AddrOf(data)))
	require.ErrorIs(t, err, ErrNoLease)
	_, err = os.Stat(filepath.Join(d.Root, "p", "tmp"))
	require.ErrorIs(t, err, os.ErrNotExist, "nothing was written")
}

// A put syncs the blob's directory after the rename, and a publish syncs the pointer directory after the link:
// blob directories first, then the pointer's. Each directory created on the way is synced into its parent before
// anything enters it.
func TestPublishSyncsDirectories(t *testing.T) {
	ctx := context.Background()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	var synced []string
	saved := syncDir
	syncDir = func(path string) error {
		synced = append(synced, path)
		return saved(path)
	}
	defer func() { syncDir = saved }()
	_, part := publishGen(t, d, "c1")
	ps, err := d.Pointers(ctx, "p", "r")
	require.NoError(t, err)
	manifest, err := ParseAddr(ps[0].Manifest)
	require.NoError(t, err)
	project, blob := filepath.Join(d.Root, "p"), filepath.Join(d.Root, "p", "blob")
	require.Equal(t, []string{
		project, filepath.Join(project, "tmp"), // the writer's tmp directory: p/tmp, then p/tmp/<lease>
		project, blob, filepath.Dir(d.blobPath("p", part)), // the part: p/blob, p/blob/<aa> created; the rename's sync
		blob, filepath.Dir(d.blobPath("p", manifest)), // the manifest: its own <aa> created; the rename's sync
		d.Root, filepath.Join(d.Root, "names"), // the names of this code's layout: names created; the link's sync, before the pointer
		project, filepath.Join(project, "gen"), d.genDir("p", "r"), // p/gen, p/gen/r created; the link's sync
	}, synced)
}

// syncEvent is one directory sync and the directories below the root that existed when it was made.
type syncEvent struct {
	path     string
	existing map[string]bool
}

// recordSyncs replaces syncDir for the test with one that records every sync and the directories below root at
// that moment.
func recordSyncs(t *testing.T, root string) *[]syncEvent {
	t.Helper()
	var events []syncEvent
	saved := syncDir
	syncDir = func(path string) error {
		events = append(events, syncEvent{path: path, existing: dirsBelow(t, root)})
		return saved(path)
	}
	t.Cleanup(func() { syncDir = saved })
	return &events
}

func dirsBelow(t *testing.T, root string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	require.NoError(t, filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err == nil && e.IsDir() && p != root {
			out[p] = true
		}
		return err
	}))
	return out
}

// Every directory the store creates (the project, blob/<aa>, gen/<repository>, record/<manifest>, tmp and lease
// directories) has its entry synced into its parent after it exists and before the directory itself is synced for
// an entry renamed or linked into it (CAPABILITIES row 84): a crash never loses a directory a pointer depends on.
// Writing again into the existing directories syncs no parent (creation only).
func TestCreatedDirectoriesAreSyncedIntoTheirParent(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	events := recordSyncs(t, root)
	d := leased(t, Dir{Root: root}, "p")
	p, _ := publishGen(t, d, "c1")
	manifest, err := ParseAddr(p.Manifest)
	require.NoError(t, err)
	require.NoError(t, d.PutRecord(ctx, "p", manifest, "insight-x.v1", []byte("x")))

	created := dirsBelow(t, root)
	for _, dir := range []string{filepath.Join(root, "p"), filepath.Dir(d.blobPath("p", manifest)), d.genDir("p", "r"),
		d.recordDir("p", manifest), d.leaseDir("p"), filepath.Join(root, "p", "tmp", d.Pins.name())} {
		require.True(t, created[dir], "the flow creates %s", dir)
	}
	var unsynced, late []string
	for dir := range created {
		parentSynced, selfSynced := -1, -1
		for i, e := range *events {
			if parentSynced < 0 && e.path == filepath.Dir(dir) && e.existing[dir] {
				parentSynced = i
			}
			if selfSynced < 0 && e.path == dir {
				selfSynced = i
			}
		}
		rel, err := filepath.Rel(root, dir)
		require.NoError(t, err)
		switch {
		case parentSynced < 0:
			unsynced = append(unsynced, rel)
		case selfSynced >= 0 && selfSynced < parentSynced:
			late = append(late, rel)
		}
	}
	sort.Strings(unsynced)
	sort.Strings(late)
	require.Empty(t, unsynced, "%d of %d created directories never synced into their parent", len(unsynced), len(created))
	require.Empty(t, late, "synced into their parent only after an entry was placed in them")

	// Control: writing into directories that exist (another record of the generation, another pointer naming its
	// manifest) syncs only the directory each entry enters, no parent.
	before := len(*events)
	require.NoError(t, d.PutRecord(ctx, "p", manifest, "insight-y.v1", []byte("y")))
	_, err = d.Publish(ctx, NewPointer("p", "r", "c2", manifest))
	require.NoError(t, err)
	var synced []string
	for _, e := range (*events)[before:] {
		synced = append(synced, e.path)
	}
	require.Equal(t, []string{d.recordDir("p", manifest), d.genDir("p", "r")}, synced)
}
