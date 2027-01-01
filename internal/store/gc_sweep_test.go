package store

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// deadBlobs stores n blobs no generation references, through a writer that then releases its lease.
func deadBlobs(t *testing.T, root string, n int) []Addr {
	t.Helper()
	d := Dir{Root: root}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	out := make([]Addr, n)
	for i := range out {
		out[i] = putRaw(t, d, fmt.Appendf(nil, "dead %d", i))
	}
	require.NoError(t, pins.Close())
	return out
}

// whole requires every generation of the store to be there with each blob its mark names, and with its part.
func whole(t *testing.T, d Dir) {
	t.Helper()
	ps, err := d.Pointers(context.Background(), "p", "r")
	require.NoError(t, err)
	require.NotEmpty(t, ps)
	for _, p := range ps {
		live := map[Addr]bool{}
		require.NoError(t, d.mark(context.Background(), p, live, true), "generation %d opens", p.Generation)
		require.GreaterOrEqual(t, len(live), 2, "its manifest and its part")
		for a := range live {
			require.True(t, blobExists(d, a), "generation %d has its blob %s", p.Generation, a)
		}
	}
}

// The work of a sweep grows with the blobs plus the pins of the run that sweeps, never with their product: each pin is
// read once, one added meanwhile too, however many blobs are deleted. Before, every delete read all of them (260,987
// pins and 160,000 blobs on one project: half an hour after an indexing of eight minutes).
func TestGCReadsEachPinOnce(t *testing.T) {
	d, _ := writeGens(t, 2)
	const dead, pinned = 300, 500
	gone := deadBlobs(t, d.Root, dead)
	d = leased(t, d, "p")
	for i := range pinned {
		putRaw(t, d, fmt.Appendf(nil, "pinned %d", i))
	}
	late := 0
	gcBeforeDelete = func(Addr) {
		if late < 7 {
			putRaw(t, d, fmt.Appendf(nil, "late %d", late))
			late++
		}
	}
	defer func() { gcBeforeDelete = nil }()
	res, err := d.GC(context.Background(), "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, dead+2, res.Blobs, "the dead blobs, and the manifest and part of the generation dropped")
	require.Equal(t, pinned+7, res.pinsRead)
	for _, a := range gone {
		require.False(t, blobExists(d, a))
	}
	for i := range 7 {
		require.True(t, blobExists(d, AddrOf(fmt.Appendf(nil, "late %d", i))), "pinned while the sweep ran")
	}
	whole(t, d)
}

// Between a sweep's last check of a blob and its delete no writer finds it stored: it either pins it before the check,
// and the blob stays, or finds it gone and writes it again. The writer here asks for the blob at that very moment.
func TestGCDeletesNothingAWriterJustFound(t *testing.T) {
	ctx := context.Background()
	d, _ := writeGens(t, 1)
	dead := deadBlobs(t, d.Root, 40)
	writer := leased(t, Dir{Root: d.Root}, "p")
	type found struct {
		ok  bool
		err error
	}
	answers := map[Addr]chan found{}
	gcDeleting = func(a Addr) {
		c := make(chan found, 1)
		answers[a] = c
		go func() {
			ok, err := writer.Has(ctx, "p", a)
			c <- found{ok, err}
		}()
		// The writer has time to look now. With the gate it answers only once the blob is deleted.
		select {
		case f := <-c:
			c <- f
		case <-time.After(5 * time.Millisecond):
		}
	}
	defer func() { gcDeleting = nil }()
	_, err := d.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Len(t, answers, len(dead))
	for a, c := range answers {
		f := <-c
		require.NoError(t, f.err)
		require.Equal(t, f.ok, blobExists(d, a), "what the writer was told of %s is so", a)
	}
}

// A second index that begins, publishes and ends between two checks of a sweep keeps its whole generation, the blobs
// it reused included, though no lease of it is there any more.
func TestGCKeepsAGenerationPublishedMeanwhile(t *testing.T) {
	d, _ := writeGens(t, 1)
	reused := putDead(t, d.Root, "part of again")
	deadBlobs(t, d.Root, 30)
	done := false
	gcBeforeDelete = func(Addr) {
		if done {
			return
		}
		done = true
		w := Dir{Root: d.Root}
		pins, err := w.OpenPins("p")
		require.NoError(t, err)
		w.Pins = pins
		_, part := publishGen(t, w, "again")
		require.Equal(t, reused, part)
		require.NoError(t, pins.Close())
	}
	defer func() { gcBeforeDelete = nil }()
	_, err := d.GC(context.Background(), "p", 1, 1<<40)
	require.NoError(t, err)
	require.True(t, done)
	require.Equal(t, []int{1, 2}, generations(t, d))
	whole(t, d)
}

// The same for a writer the sweep knew from its start, which publishes after the pointers were listed and ends.
func TestGCKeepsAGenerationOfAWriterThatEnds(t *testing.T) {
	d, _ := writeGens(t, 1)
	putDead(t, d.Root, "part of again") // it reuses a blob the sweep is to delete
	deadBlobs(t, d.Root, 30)
	w := Dir{Root: d.Root}
	pins, err := w.OpenPins("p")
	require.NoError(t, err)
	w.Pins = pins
	at := 0
	gcBeforeDelete = func(Addr) {
		if at++; at == 1 {
			publishGen(t, w, "again")
			require.NoError(t, pins.Close())
		}
	}
	defer func() { gcBeforeDelete = nil }()
	_, err = d.GC(context.Background(), "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{1, 2}, generations(t, d))
	whole(t, d)
}

func putDead(t *testing.T, root, text string) Addr {
	t.Helper()
	d := Dir{Root: root}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	a := putRaw(t, d, []byte(text))
	require.NoError(t, pins.Close())
	return a
}

// A sweep that comes between the creation of a lease and its lock takes it for a dead holder's and removes it. The
// holder then takes another: its lease is always one a sweep sees.
func TestLeaseSweptBeforeItIsLocked(t *testing.T) {
	ctx := context.Background()
	d, parts := writeGens(t, 2)
	times := 0
	leaseCreated = func(string) {
		if times++; times == 1 {
			_, err := d.liveReaders("p")
			require.NoError(t, err)
			w, err := d.watchLeases("p")
			require.NoError(t, err)
			require.NoError(t, w.refresh(ctx))
			require.NoError(t, w.gate.Close())
		}
	}
	defer func() { leaseCreated = nil }()
	g, err := d.OpenReader(ctx, "p", "r", 1)
	require.NoError(t, err)
	require.Equal(t, 2, times, "the first lease was removed")
	times = 0
	w := leased(t, Dir{Root: d.Root}, "p")
	require.Equal(t, 2, times)
	mine := putRaw(t, w, []byte("mine"))
	_, err = d.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.True(t, blobExists(d, parts[1]), "the reader's")
	require.True(t, blobExists(d, mine), "the writer's")
	require.NoError(t, g.Close())
}

// TestHelperKilledSweep is the child of TestGCKilledInTheMiddle: it sweeps the store and stops for good at the fifth
// delete, inside the gate.
func TestHelperKilledSweep(t *testing.T) {
	args := flag.Args()
	if len(args) != 1 {
		t.Skip("child process of TestGCKilledInTheMiddle")
	}
	d := leased(t, Dir{Root: args[0]}, "p")
	putRaw(t, d, []byte("of the killed run"))
	n := 0
	gcDeleting = func(Addr) {
		if n++; n == 5 {
			_, err := os.Stdout.WriteString("sweeping\n")
			require.NoError(t, err)
			select {}
		}
	}
	_, err := d.GC(context.Background(), "p", 1, 1<<40)
	require.NoError(t, err)
}

// An index killed in the middle of its sweep leaves the newest graph and the one somebody reads whole; its locks go
// with it, so a writer and the next sweep go on, and that sweep deletes what the killed one did not come to.
func TestGCKilledInTheMiddle(t *testing.T) {
	ctx := context.Background()
	d, parts := writeGens(t, 4)
	dead := deadBlobs(t, d.Root, 40)
	g, err := d.OpenReader(ctx, "p", "r", 2)
	require.NoError(t, err)
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperKilledSweep$", "--", d.Root)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(out).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "sweeping\n", line)
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait())

	require.Equal(t, []int{2, 4}, generations(t, d))
	whole(t, d)
	left := 0
	for _, a := range dead {
		if blobExists(d, a) {
			left++
		}
	}
	require.Positive(t, left, "it was killed before the end")

	w := leased(t, Dir{Root: d.Root}, "p")
	publishGen(t, w, "next")
	_, err = w.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{2, 5}, generations(t, d))
	whole(t, d)
	require.True(t, blobExists(d, parts[2]))
	for _, a := range append(dead, parts[4], AddrOf([]byte("of the killed run"))) {
		require.False(t, blobExists(d, a))
	}
	require.NoError(t, g.Close())
}

// A reader of a project's graph that took its lease as the sweep dropped the pointer keeps every file of every generation
// the project manifest names: these leases are read again before each delete too.
func TestGCKeepsWhatAProjectReaderLeasedMeanwhile(t *testing.T) {
	ctx := context.Background()
	d := Dir{Root: t.TempDir()}
	pins, err := d.OpenPins("p")
	require.NoError(t, err)
	d.Pins = pins
	_, part := publishGen(t, d, "c1")
	old, err := d.LinkProject(ctx, "p")
	require.NoError(t, err)
	publishGen(t, d, "c2")
	_, err = d.LinkProject(ctx, "p")
	require.NoError(t, err)
	require.NoError(t, pins.Close())
	d.Pins = nil
	var l *ReaderLease
	gcBeforeDelete = func(Addr) {
		if l == nil {
			l, err = d.takeLease("p", "r-*.prj", old.Pointer)
			require.NoError(t, err)
		}
	}
	defer func() { gcBeforeDelete = nil }()
	_, err = d.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.NotNil(t, l)
	manifest, err := ParseAddr(old.Pointer.Manifest)
	require.NoError(t, err)
	require.True(t, blobExists(d, manifest))
	require.True(t, blobExists(d, part))
	require.NoError(t, l.Close())
}
