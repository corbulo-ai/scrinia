package held_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/indexer"
)

func fixedNow() time.Time { return time.Unix(0, 0).UTC() }

type events struct{ loads int }

func (e *events) Emit(ev held.Event) {
	if ev.Kind == indexer.EventGraphLoaded {
		e.loads++
	}
}

// index publishes the checkout of files at commit into the store under root (repository r of project p), each
// commit its own run directory and checkout.
func index(t *testing.T, root, commit string, files map[string]string) held.Pointer {
	t.Helper()
	return indexInto(t, root, "r", commit, files)
}

// indexInto publishes the checkout of files at commit under repository of project p.
func indexInto(t *testing.T, root, repository, commit string, files map[string]string) held.Pointer {
	t.Helper()
	return indexProject(t, root, "p", repository, commit, files)
}

// indexProject publishes the checkout of files at commit under repository of project.
func indexProject(t *testing.T, root, project, repository, commit string, files map[string]string) held.Pointer {
	t.Helper()
	co := filepath.Join(root, "checkout-"+project+"-"+repository+"-"+commit)
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(co, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(co, p), []byte(c), 0o644))
	}
	cfg := indexer.Config{Checkout: co, Out: filepath.Join(root, "out-"+project+"-"+repository+"-"+commit), Cache: filepath.Join(root, "cache"),
		Scratch: filepath.Join(root, "scratch"), Store: filepath.Join(root, "store"), Project: project, Repository: repository,
		Commit: commit, Claim: 1 << 28, Width: 2, CacheBound: 1 << 40, ScratchBound: 1 << 30, Retain: 1, Now: fixedNow}
	res, err := indexer.Index(context.Background(), cfg, indexer.WalkSource(), &events{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.NotNil(t, res.Pointer)
	return *res.Pointer
}

// TestStoreAndHolder: two published generations of one repository are listed oldest first and the newest is
// latest; a pin holds the generation it was asked for (one load shared by two pins of it); retention keeping one
// generation drops the older, which is no longer pinnable.
func TestStoreAndHolder(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	first := index(t, root, "c1", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n"})
	second := index(t, root, "c2", map[string]string{"go.mod": "module example.com/m\n\ngo 1.22\n", "m.go": "package m\n\n// F returns n + 1.\nfunc F(n int) int { return n + 1 }\n"})
	require.Equal(t, 1, first.Generation)
	require.Equal(t, 2, second.Generation)

	st, err := held.OpenStore(filepath.Join(root, "store"))
	require.NoError(t, err)
	latest, err := st.Latest(ctx, "p", "r")
	require.NoError(t, err)
	require.Equal(t, second, latest)
	ps, err := st.Pointers(ctx, "p", "r")
	require.NoError(t, err)
	require.Equal(t, []held.Pointer{first, second}, ps)
	_, err = st.Latest(ctx, "p", "other")
	require.ErrorIs(t, err, held.ErrNotFound)

	ev := &events{}
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: ev, Now: fixedNow,
		Heartbeat: time.Minute})
	require.NoError(t, err)
	pin, err := h.Pin(ctx, st, "p", "r", 1)
	require.NoError(t, err)
	require.Equal(t, first, pin.Generation())
	again, err := h.Pin(ctx, st, "p", "r", 1)
	require.NoError(t, err)
	require.Equal(t, 1, ev.loads, "a second pin of a held generation shares its load")
	require.NoError(t, again.Release())
	require.NoError(t, pin.Release())
	require.NoError(t, pin.Release(), "releasing twice is a no-op")

	latestPin, err := h.Pin(ctx, st, "p", "r", 0)
	require.NoError(t, err)
	require.Equal(t, second, latestPin.Generation())
	require.NoError(t, latestPin.Release())

	gc, err := st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []held.GCDrop{{Repository: "r", Generation: 1}}, gc.Dropped)
	ps, err = st.Pointers(ctx, "p", "r")
	require.NoError(t, err)
	require.Equal(t, []held.Pointer{second}, ps)
	_, err = h.Pin(ctx, st, "p", "r", 1)
	require.ErrorIs(t, err, held.ErrNotFound)
}

// TestOpenStore refuses a root that is not an absolute, clean path to a directory.
func TestOpenStore(t *testing.T) {
	_, err := held.OpenStore("store")
	require.Error(t, err)
	_, err = held.OpenStore(filepath.Join(t.TempDir(), "missing"))
	require.Error(t, err)
}

// TestStore_DropRepository: dropping a pull request's line removes its generation pointers and leaves the project's
// main line alone; a reader pinning a dropped generation reads on, GC keeps its blobs while the pin lives and sweeps
// them after the pin is released; dropping a repository with nothing published drops nothing.
func TestStore_DropRepository(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mod := "module example.com/m\n\ngo 1.22\n"
	main := indexInto(t, root, "project", "c1", map[string]string{"go.mod": mod, "m.go": "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n"})
	head := indexInto(t, root, "pr-r-7", "c2", map[string]string{"go.mod": mod,
		"m.go": "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n",
		"g.go": "package m\n\n// G calls F.\nfunc G() int { return F(3) }\n"})
	require.Equal(t, 1, head.Generation)

	st, err := held.OpenStore(filepath.Join(root, "store"))
	require.NoError(t, err)
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: &events{}, Now: fixedNow,
		Heartbeat: time.Minute})
	require.NoError(t, err)
	// Blobs the runs wrote that no generation names go first, so the sweeps below count only the dropped line's.
	_, err = st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	pin, err := h.Pin(ctx, st, "p", "pr-r-7", 1)
	require.NoError(t, err)

	dropped, err := st.DropRepository(ctx, "p", "pr-r-7")
	require.NoError(t, err)
	require.Equal(t, []int{1}, dropped)
	ps, err := st.Pointers(ctx, "p", "pr-r-7")
	require.NoError(t, err)
	require.Empty(t, ps)
	_, err = st.Latest(ctx, "p", "pr-r-7")
	require.ErrorIs(t, err, held.ErrNotFound)
	_, err = h.Pin(ctx, st, "p", "pr-r-7", 1)
	require.ErrorIs(t, err, held.ErrNotFound, "a dropped generation is pinned by no new reader")

	leased, err := st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Zero(t, leased.Blobs, "the pinned generation's blobs stay while its reader lease lives")
	require.Equal(t, head, pin.Generation())

	require.NoError(t, pin.Release())
	swept, err := st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Positive(t, swept.Blobs, "the blobs only the dropped generation named are swept once its last pin is released")
	require.Positive(t, swept.Bytes)

	latest, err := st.Latest(ctx, "p", "project")
	require.NoError(t, err)
	require.Equal(t, main, latest, "the main line is untouched")
	mainPin, err := h.Pin(ctx, st, "p", "project", 0)
	require.NoError(t, err, "every blob of the main line survived the sweep")
	require.NoError(t, mainPin.Release())

	again, err := st.DropRepository(ctx, "p", "pr-r-7")
	require.NoError(t, err)
	require.Empty(t, again)
	_, err = st.DropRepository(ctx, "p", "../project")
	require.Error(t, err, "a repository name is one path element")
}

// TestStore_Repositories: a project's store repositories are listed by name, sorted: the main line "project" and a
// pull request's own line "pr-r-7" were published under project p; a dropped line is no longer listed; a project
// the store holds nothing of lists none.
func TestStore_Repositories(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mod := "module example.com/m\n\ngo 1.22\n"
	src := "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n"
	indexInto(t, root, "project", "c1", map[string]string{"go.mod": mod, "m.go": src})
	indexInto(t, root, "pr-r-7", "c2", map[string]string{"go.mod": mod, "m.go": src})

	st, err := held.OpenStore(filepath.Join(root, "store"))
	require.NoError(t, err)
	repos, err := st.Repositories("p")
	require.NoError(t, err)
	require.Equal(t, []string{"pr-r-7", "project"}, repos)

	_, err = st.DropRepository(ctx, "p", "pr-r-7")
	require.NoError(t, err)
	repos, err = st.Repositories("p")
	require.NoError(t, err)
	require.Equal(t, []string{"project"}, repos)

	none, err := st.Repositories("no-such-project")
	require.NoError(t, err)
	require.Empty(t, none)
}

// TestStore_DropProject: dropping a project removes everything the store holds of it — the directory with its
// pointers, blobs and leases — and nothing of another project. Project p holds a main line and a pull request's
// line, project q a main line. While a reader pins a generation of p the drop is refused (ErrProjectInUse) and p is
// intact; once the pin is released the drop removes p's directory: p lists no repository and has no latest
// generation, q's generation is still pinned and read. Dropping p again, or a project the store never held, drops
// nothing; a name that is not one path element is refused.
func TestStore_DropProject(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mod := "module example.com/m\n\ngo 1.22\n"
	src := "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n"
	indexProject(t, root, "p", "project", "c1", map[string]string{"go.mod": mod, "m.go": src})
	indexProject(t, root, "p", "pr-r-7", "c2", map[string]string{"go.mod": mod, "m.go": src})
	other := indexProject(t, root, "q", "project", "c1", map[string]string{"go.mod": mod, "m.go": src})

	st, err := held.OpenStore(filepath.Join(root, "store"))
	require.NoError(t, err)
	h, err := held.NewHolder(held.HolderConfig{ClaimsSince: map[string]int{}, Claim: 1 << 30, Width: 2, Scratch: t.TempDir(), Sink: &events{}, Now: fixedNow,
		Heartbeat: time.Minute})
	require.NoError(t, err)

	pin, err := h.Pin(ctx, st, "p", "project", 0)
	require.NoError(t, err)
	err = st.DropProject(ctx, "p")
	require.ErrorIs(t, err, held.ErrProjectInUse, "a project a reader holds is not dropped")
	repos, err := st.Repositories("p")
	require.NoError(t, err)
	require.Equal(t, []string{"pr-r-7", "project"}, repos, "a refused drop removes nothing")
	require.NoError(t, pin.Release())

	require.NoError(t, st.DropProject(ctx, "p"))
	require.NoDirExists(t, filepath.Join(root, "store", "p"))
	repos, err = st.Repositories("p")
	require.NoError(t, err)
	require.Empty(t, repos)
	_, err = st.Latest(ctx, "p", "project")
	require.ErrorIs(t, err, held.ErrNotFound)

	latest, err := st.Latest(ctx, "q", "project")
	require.NoError(t, err)
	require.Equal(t, other, latest, "another project is untouched")
	otherPin, err := h.Pin(ctx, st, "q", "project", 0)
	require.NoError(t, err, "every blob of the other project is still there")
	require.NoError(t, otherPin.Release())

	require.NoError(t, st.DropProject(ctx, "p"), "dropping a project already dropped drops nothing")
	require.NoError(t, st.DropProject(ctx, "never-held"))
	for _, bad := range []string{"", ".", "..", "../q", "q/gen"} {
		require.Error(t, st.DropProject(ctx, bad), "%q is no project name", bad)
	}
	require.DirExists(t, filepath.Join(root, "store", "q"))
}

// TestStore_Keep: a generation kept by a lease survives a retention that would drop it, without being loaded. The
// repository has generations 1 and 2; with generation 1 kept, GC keeping one generation drops nothing (generation 1
// is held by the lease, generation 2 is the newest); once the lease is released the same GC drops generation 1.
// Keeping a generation the repository has not is ErrNotFound.
func TestStore_Keep(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	mod := "module example.com/m\n\ngo 1.22\n"
	first := index(t, root, "c1", map[string]string{"go.mod": mod, "m.go": "package m\n\n// F returns 1.\nfunc F() int { return 1 }\n"})
	second := index(t, root, "c2", map[string]string{"go.mod": mod, "m.go": "package m\n\n// F returns 2.\nfunc F() int { return 2 }\n"})
	st, err := held.OpenStore(filepath.Join(root, "store"))
	require.NoError(t, err)
	ps, err := st.Pointers(ctx, "p", "r")
	require.NoError(t, err)
	require.Equal(t, []held.Pointer{first, second}, ps, "the runs' own retention (keep 1, no GC) left both")

	release, err := st.Keep(ctx, "p", "r", 1)
	require.NoError(t, err)
	gc, err := st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Empty(t, gc.Dropped)
	require.Equal(t, 1, gc.Leased, "generation 1 is kept only by the lease")
	ps, err = st.Pointers(ctx, "p", "r")
	require.NoError(t, err)
	require.Equal(t, []held.Pointer{first, second}, ps)

	require.NoError(t, release())
	gc, err = st.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []held.GCDrop{{Repository: "r", Generation: 1}}, gc.Dropped)

	_, err = st.Keep(ctx, "p", "r", 1)
	require.ErrorIs(t, err, held.ErrNotFound)
	_, err = st.Keep(ctx, "p", "r", 0)
	require.Error(t, err, "a kept generation is named by its number")
}
