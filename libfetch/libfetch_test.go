package libfetch

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const testReport = "testdata/osv-report.json"

func absReport(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs(testReport)
	require.NoError(t, err)
	return p
}

// Fetch gives one result per listed version: a version whose archive fails its hash is Failed and one whose source
// does not fit what the bound leaves is OverBound, each alone; the versions after them are still fetched, and the
// held directory never holds more than its bound, nothing unfinished left in it.
func TestFetch_resultsAndBound(t *testing.T) {
	small := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	big := tgzOf(t, entry{name: "package/index.js", body: strings.Repeat("y", 64<<10)})
	srv := serve(t, map[string][]byte{"/npm/bad/-/bad-1.0.0.tgz": small, "/npm/big/-/big-1.0.0.tgz": big, "/npm/small/-/small-1.0.0.tgz": small})
	list := &List{items: []item{
		{eco: ecoNPM, module: "bad", version: "1.0.0", hash: sri([]byte("other"))},
		{eco: ecoNPM, module: "big", version: "1.0.0", hash: sri(big)},
		{eco: ecoNPM, module: "small", version: "1.0.0", hash: sri(small)},
		{eco: ecoGo, module: "example.com/x", version: "v1.0.0", hash: "h1:x"},
	}}
	held := t.TempDir()
	const bound = 16 << 10
	req := FetchRequest{Client: srv.Client(), Registries: Registries{NPM: srv.URL + "/npm"}, OSVReport: absReport(t), Held: held, Bound: bound, Now: func() time.Time { return time.Unix(0, 0) }}
	got, err := Fetch(context.Background(), req, list)
	require.NoError(t, err)
	require.Len(t, got, 4)
	require.Equal(t, []Outcome{Failed, OverBound, Fetched, Failed}, []Outcome{got[0].Outcome, got[1].Outcome, got[2].Outcome, got[3].Outcome})
	require.Equal(t, Dependency{Ecosystem: "npm", Module: "bad", Version: "1.0.0"}, got[0].Dependency)
	require.ErrorContains(t, got[0].Err, "npm bad@1.0.0: archive sha512")
	require.ErrorIs(t, got[1].Err, ErrOverBound)
	require.ErrorContains(t, got[1].Err, "npm big@1.0.0")
	require.NoError(t, got[2].Err)
	require.Equal(t, "x\n", read(t, filepath.Join(got[2].Dir, "index.js")))
	require.ErrorIs(t, got[3].Err, ErrUsage, "an ecosystem with no registry URL is refused, alone")

	used, err := HeldBytes(held)
	require.NoError(t, err)
	require.Equal(t, got[2].Bytes, used, "only the fetched version's source is held")
	require.LessOrEqual(t, used, int64(bound))
	left, err := os.ReadDir(filepath.Join(held, tmpDir))
	require.NoError(t, err)
	require.Empty(t, left, "no unfinished fetch is left")

	// Again: the held version is Held with no request; a bound the directory already fills fetches nothing more.
	req.Bound = used
	got, err = Fetch(context.Background(), req, &List{items: list.items[1:3]})
	require.NoError(t, err)
	require.Equal(t, []Outcome{OverBound, Held}, []Outcome{got[0].Outcome, got[1].Outcome})
	require.Equal(t, 1, srv.hits["/npm/small/-/small-1.0.0.tgz"])
}

// A fetch without its OSV report, its client or an absolute held directory is refused: an unscanned list is never
// fetched.
func TestFetch_refusesAnIncompleteRequest(t *testing.T) {
	_, err := Fetch(context.Background(), FetchRequest{Held: t.TempDir()}, &List{})
	require.ErrorIs(t, err, ErrUsage)
	require.ErrorIs(t, FetchReport(context.Background(), FetchRequest{Held: t.TempDir()}, &List{}, io.Discard), ErrUsage)
}

// A version held before its malicious-package advisory was published is removed from the held directory; the
// versions the report does not name stay.
func TestRemoveMalicious(t *testing.T) {
	pkg := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/a/-/a-1.0.0.tgz": pkg, "/npm/a/-/a-1.0.1.tgz": pkg})
	items := []item{{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pkg)}, {eco: ecoNPM, module: "a", version: "1.0.1", hash: sri(pkg)}}
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held, items, io.Discard))

	removed, err := RemoveMalicious(held, testReport)
	require.NoError(t, err)
	require.Equal(t, []Dependency{{Ecosystem: "npm", Module: "a", Version: "1.0.0"}}, removed)
	require.NoDirExists(t, filepath.Join(held, "npm/a/@v/1.0.0"))
	require.DirExists(t, filepath.Join(held, "npm/a/@v/1.0.1"))

	removed, err = RemoveMalicious(held, testReport)
	require.NoError(t, err)
	require.Empty(t, removed)
}

// A published npm tarball may name one path twice: agent-base 7.1.3 (and nine more packages of the same publisher in
// one lockfile) holds "package/./dist/index.js" and then "package/dist/index.js", one file under two spellings of its
// path. tar's own rule is that the later entry is the file. Such an archive unpacks as data, the later entry's content
// held. An archive whose entries cannot all be files and directories of one tree — a path that is a
// file in one entry and a directory in another — cannot be unpacked as data: that version fails alone, saying which
// entries collide, nothing of it is held, and the versions after it are still fetched.
func TestFetch_archivesNamingAPathTwice(t *testing.T) {
	twice := tgzOf(t, entry{name: "package/./index.js", body: "first\n"}, entry{name: "package/lib/a.js", body: "a\n"},
		entry{name: "package/index.js", body: "second, the longer one\n"})
	fileThenDir := tgzOf(t, entry{name: "package/lib", body: "a file\n"}, entry{name: "package/lib/a.js", body: "a\n"})
	dirThenFile := tgzOf(t, entry{name: "package/lib/a.js", body: "a\n"}, entry{name: "package/lib", body: "a file\n"})
	good := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/twice/-/twice-1.0.0.tgz": twice, "/npm/fd/-/fd-1.0.0.tgz": fileThenDir,
		"/npm/df/-/df-1.0.0.tgz": dirThenFile, "/npm/good/-/good-1.0.0.tgz": good})
	list := &List{items: []item{
		{eco: ecoNPM, module: "twice", version: "1.0.0", hash: sri(twice)},
		{eco: ecoNPM, module: "fd", version: "1.0.0", hash: sri(fileThenDir)},
		{eco: ecoNPM, module: "df", version: "1.0.0", hash: sri(dirThenFile)},
		{eco: ecoNPM, module: "good", version: "1.0.0", hash: sri(good)},
	}}
	held := t.TempDir()
	var ticks time.Duration // a clock that moves a millisecond each time it is read: every timed part takes one
	tick := func() time.Time { ticks += time.Millisecond; return time.Unix(0, 0).Add(ticks) }
	got, err := Fetch(context.Background(), FetchRequest{Client: srv.Client(), Registries: Registries{NPM: srv.URL + "/npm"},
		OSVReport: absReport(t), Held: held, Now: tick}, list)
	require.NoError(t, err)
	require.Len(t, got, 4)
	require.Equal(t, []Outcome{Fetched, Failed, Failed, Fetched}, []Outcome{got[0].Outcome, got[1].Outcome, got[2].Outcome, got[3].Outcome},
		"%v %v", got[1].Err, got[2].Err)
	require.Equal(t, "second, the longer one\n", read(t, filepath.Join(held, "npm/twice/@v/1.0.0/index.js")))
	require.Equal(t, "a\n", read(t, filepath.Join(held, "npm/twice/@v/1.0.0/lib/a.js")))
	require.Equal(t, int64(len("second, the longer one\n")+len("a\n")+len(sri(twice))+1), got[0].Bytes, "the bytes held, the replaced entry's not among them")
	require.Equal(t, Timing{Download: time.Millisecond, Verify: time.Millisecond, Unpack: time.Millisecond, ArchiveBytes: got[0].Timing.ArchiveBytes},
		got[0].Timing, "a fetched version is timed by part, on the caller's clock")
	require.Positive(t, got[0].Timing.ArchiveBytes)
	require.ErrorIs(t, got[1].Err, ErrNotATree)
	require.ErrorContains(t, got[1].Err, `npm fd@1.0.0: archive entry "package/lib/a.js"`)
	require.ErrorIs(t, got[2].Err, ErrNotATree)
	require.ErrorContains(t, got[2].Err, `npm df@1.0.0: archive entry "package/lib"`)
	require.NoDirExists(t, filepath.Join(held, "npm/fd"))
	require.NoDirExists(t, filepath.Join(held, "npm/df"))
	left, err := os.ReadDir(filepath.Join(held, tmpDir))
	require.NoError(t, err)
	require.Empty(t, left, "no unfinished fetch is left")
}

// A checkout whose code imports no dependency plans an empty list: nothing to fetch, nothing refused.
func TestPlan_nothingPlanned(t *testing.T) {
	list, err := Plan(nil, t.TempDir())
	require.NoError(t, err)
	require.Empty(t, list.Lines())
	require.Empty(t, list.Selected)
}

// Prune removes the held versions a checkout's locks no longer select and keeps the ones they do, whatever the
// module path's depth or case; an unfinished fetch's directory is not a version.
func TestPrune(t *testing.T) {
	pkg := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/a/-/a-1.0.0.tgz": pkg, "/npm/a/-/a-1.0.1.tgz": pkg, "/npm/@Scope/b/-/b-2.0.0.tgz": pkg})
	items := []item{{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pkg)}, {eco: ecoNPM, module: "a", version: "1.0.1", hash: sri(pkg)},
		{eco: ecoNPM, module: "@Scope/b", version: "2.0.0", hash: sri(pkg)}}
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held, items, io.Discard))
	require.NoError(t, os.MkdirAll(filepath.Join(held, tmpDir, "fetch-1", "src", "@v", "x"), 0o755))
	before, err := HeldBytes(held)
	require.NoError(t, err)

	removed, freed, err := Prune(held, []Dependency{{Ecosystem: "npm", Module: "a", Version: "1.0.1"}, {Ecosystem: "npm", Module: "@Scope/b", Version: "2.0.0"},
		{Ecosystem: "go", Module: "example.com/never-held", Version: "v1.0.0"}})
	require.NoError(t, err)
	require.Equal(t, 1, removed)
	require.NoDirExists(t, filepath.Join(held, "npm/a/@v/1.0.0"))
	require.DirExists(t, filepath.Join(held, "npm/a/@v/1.0.1"))
	require.DirExists(t, filepath.Join(held, "npm/@!scope/b/@v/2.0.0"))
	require.DirExists(t, filepath.Join(held, tmpDir, "fetch-1"))
	after, err := HeldBytes(held)
	require.NoError(t, err)
	require.Equal(t, before-freed, after)

	removed, _, err = Prune(filepath.Join(held, "absent"), nil)
	require.NoError(t, err)
	require.Zero(t, removed)
}

func TestHeldVersions(t *testing.T) {
	pkg := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/a/-/a-1.0.0.tgz": pkg, "/npm/@Scope/b/-/b-2.0.0.tgz": pkg})
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held,
		[]item{{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pkg)}, {eco: ecoNPM, module: "@Scope/b", version: "2.0.0", hash: sri(pkg)}}, io.Discard))
	require.NoError(t, os.MkdirAll(filepath.Join(held, tmpDir, "fetch-1", "src", "@v", "x"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(held, "npm/unfinished/@v/1.0.0"), 0o755))

	got, err := HeldVersions(held)
	require.NoError(t, err)
	require.Equal(t, []HeldVersion{{Dependency{Ecosystem: "npm", Module: "@Scope/b", Version: "2.0.0"}, filepath.Join(held, "npm/@!scope/b/@v/2.0.0")},
		{Dependency{Ecosystem: "npm", Module: "a", Version: "1.0.0"}, filepath.Join(held, "npm/a/@v/1.0.0")}}, got)

	got, err = HeldVersions(filepath.Join(held, "absent"))
	require.NoError(t, err)
	require.Empty(t, got)
}

// RemoveUnfinished: what a fetch killed before it ended left in the temporary directory counts against the
// bound and nothing reads it; the next fetch, holding the directory, removes it and keeps every held version.
func TestRemoveUnfinished(t *testing.T) {
	pkg := tgzOf(t, entry{name: "package/index.js", body: "x\n"})
	srv := serve(t, map[string][]byte{"/npm/a/-/a-1.0.0.tgz": pkg})
	held := t.TempDir()
	require.NoError(t, fetchAll(context.Background(), srv.Client(), registries{npm: srv.URL + "/npm"}, nil, held,
		[]item{{eco: ecoNPM, module: "a", version: "1.0.0", hash: sri(pkg)}}, io.Discard))
	kept, err := HeldBytes(held)
	require.NoError(t, err)
	left := filepath.Join(held, tmpDir, "fetch-1")
	require.NoError(t, os.MkdirAll(left, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(left, "archive"), make([]byte, 4096), 0o644))

	freed, err := RemoveUnfinished(held)
	require.NoError(t, err)
	require.Equal(t, int64(4096), freed)
	require.NoDirExists(t, filepath.Join(held, tmpDir))
	after, err := HeldBytes(held)
	require.NoError(t, err)
	require.Equal(t, kept, after)
	require.DirExists(t, filepath.Join(held, "npm/a/@v/1.0.0"))

	freed, err = RemoveUnfinished(filepath.Join(held, "absent"))
	require.NoError(t, err)
	require.Zero(t, freed)
}

// A version that names no directory, as a tarball's address in a lock, is held nowhere: it stops nothing.
func TestPrune_versionThatNamesNoDirectory(t *testing.T) {
	held := t.TempDir()
	dir := filepath.Join(held, "npm", "a", "@v", "1.0.0")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	removed, _, err := Prune(held, []Dependency{{Ecosystem: "npm", Module: "@x/y", Version: "https://codeload.github.com/x/y/tar.gz/c95d#path:/y"},
		{Ecosystem: "npm", Module: "a", Version: "1.0.0"}})
	require.NoError(t, err)
	require.Zero(t, removed)
	require.DirExists(t, dir)
}
