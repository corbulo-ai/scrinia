package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// Dir is the local-directory source: the durable copy and the node-local cache at once.
// <root>/<project>/blob/<aa>/<address> holds raw blobs; <root>/<project>/gen/<repository>/<generation>.ptr the
// pointers; <root>/<project>/tmp the writes in flight; <root>/names/<layout> the names of every stored layout
// (Dir.PutNames).
type Dir struct {
	Root string
	Pins *Pins // when set, every blob this writer puts or reuses is pinned against a concurrent sweep
}

func (d Dir) blobPath(project string, a Addr) string {
	s := a.String()
	return filepath.Join(d.Root, project, "blob", s[:2], s)
}

// ErrNoLease is returned by a write through a Dir without a writer lease: every writer holds one,
// so no write in flight is ever in a directory a sweep may take.
var ErrNoLease = errors.New("store: a write needs a writer lease (Dir.Pins)")

// tmp creates a temporary file in this writer's own directory of the project's tmp (named after its lease), so a
// sweep by another run never removes a write in flight. A writer without a lease is refused.
func (d Dir) tmp(project string) (*os.File, error) {
	if d.Pins == nil {
		return nil, ErrNoLease
	}
	dir := filepath.Join(d.Root, project, "tmp", d.Pins.name())
	if err := mkdirSynced(dir); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, "put-*")
}

// Sweep removes writes left in flight by killed processes: the tmp directory of every writer whose lease is
// gone or no longer locked; a live writer's (another run of the project) is kept. Run at the start of a run.
func (d Dir) Sweep(project string) error {
	dir := filepath.Join(d.Root, project, "tmp")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing %s: %w", dir, err)
	}
	for _, e := range entries {
		live, err := leaseLive(filepath.Join(d.Root, project, "lease", e.Name()+".pins"))
		if err != nil {
			return err
		}
		if live {
			continue // a live writer's writes in flight (or our own, empty before the run starts)
		}
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return fmt.Errorf("sweeping %s: %w", e.Name(), err)
		}
	}
	return nil
}

// Has reports whether the blob is stored.
func (d Dir) Has(_ context.Context, project string, a Addr) (ok bool, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	// Pin before looking: a sweep that runs between the look and a later pin could take the blob away
	// A pin of an absent blob only keeps nothing.
	if err := d.Pins.pin(a); err != nil {
		return false, err
	}
	_, err = os.Stat(d.blobPath(project, a))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("checking blob %s: %w", a, err)
	}
	return true, nil
}

// Put stores the blob through a synced temporary file and a rename; its bytes must hash to a.
func (d Dir) Put(ctx context.Context, project string, a Addr, r io.Reader) (err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	if ok, err := d.Has(ctx, project, a); err != nil || ok {
		return err
	}
	var got Addr
	tmp, err := d.writeTemp(project, func(w io.Writer) error {
		h := sha256.New()
		if _, err := io.Copy(io.MultiWriter(w, h), r); err != nil {
			return fmt.Errorf("writing blob %s: %w", a, err)
		}
		got = Addr(h.Sum(nil))
		return nil
	})
	if err != nil {
		return err
	}
	if got != a {
		return errors.Join(fmt.Errorf("%w: bytes for %s hash to %s", ErrAddress, a, got), os.Remove(tmp))
	}
	return d.rename(tmp, d.blobPath(project, a))
}

// writeTemp writes a synced temporary file in the project's tmp directory and returns its path; on failure the
// file is removed.
func (d Dir) writeTemp(project string, write func(io.Writer) error) (string, error) {
	f, err := d.tmp(project)
	if err != nil {
		return "", err
	}
	err = write(f)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", errors.Join(err, os.Remove(f.Name()))
	}
	return f.Name(), nil
}

// rename moves a written temporary file into place (atomic on one file system) and syncs the directory it entered,
// so the entry survives a crash (the file itself was synced before).
func (d Dir) rename(tmp, dst string) error {
	if err := mkdirSynced(filepath.Dir(dst)); err != nil {
		return errors.Join(err, os.Remove(tmp))
	}
	if err := os.Rename(tmp, dst); err != nil {
		return errors.Join(fmt.Errorf("storing %s: %w", dst, err), os.Remove(tmp))
	}
	return syncDir(filepath.Dir(dst))
}

// mkdirSynced creates dir and every missing directory above it, top down, and syncs each one's parent once it
// exists, so a directory the store creates is durably in its parent before any entry is placed in it (a blob's
// <aa>, a repository's pointer directory, a generation's record directory; CAPABILITIES row 84). A directory a
// concurrent writer created between the look and the Mkdir is synced into its parent too. Directories that
// already existed are not synced again: their creator synced them.
func mkdirSynced(dir string) error {
	var missing []string
	for p := dir; ; p = filepath.Dir(p) {
		_, err := os.Stat(p)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("checking %s: %w", p, err)
		}
		if filepath.Dir(p) == p {
			return fmt.Errorf("creating %s: no existing directory above it", dir)
		}
		missing = append(missing, p)
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := os.Mkdir(missing[i], 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("creating %s: %w", missing[i], err)
		}
		if err := syncDir(filepath.Dir(missing[i])); err != nil {
			return err
		}
	}
	return nil
}

// syncDir syncs a directory's entries to disk; tests replace it to record the order of syncs.
var syncDir = func(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("opening %s to sync it: %w", path, err)
	}
	if err := f.Sync(); err != nil {
		return errors.Join(fmt.Errorf("syncing %s: %w", path, err), f.Close())
	}
	return f.Close()
}

// Open maps the blob read-only (Linux mmap) and parses it.
func (d Dir) Open(_ context.Context, project string, a Addr) (m *Mapped, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	return mapFile(d.blobPath(project, a), a)
}

// Delete removes a blob.
func (d Dir) Delete(_ context.Context, project string, a Addr) (err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	err = os.Remove(d.blobPath(project, a))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("deleting blob %s: %w", a, err)
	}
	return nil
}

func (d Dir) genDir(project, repository string) string {
	return filepath.Join(d.Root, project, "gen", repository)
}

// Pointers lists a repository's generations, oldest first.
func (d Dir) Pointers(_ context.Context, project, repository string) (_ []Pointer, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	entries, err := os.ReadDir(d.genDir(project, repository))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing generations: %w", err)
	}
	var out []Pointer
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".ptr")
		if !ok {
			continue
		}
		if _, err := strconv.Atoi(n); err != nil {
			continue
		}
		b, err := os.ReadFile(filepath.Join(d.genDir(project, repository), e.Name()))
		if err != nil {
			return nil, fmt.Errorf("reading pointer %s: %w", e.Name(), err)
		}
		var p Pointer
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("%w: pointer %s: %w", ErrCorrupt, e.Name(), err)
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Generation < out[j].Generation })
	return out, nil
}

// Publish writes the pointer (a synced file linked into place, which fails when the name exists): the generation
// is visible exactly when it is, and a concurrent publish of the same number takes the next one instead of
// overwriting it.
func (d Dir) Publish(ctx context.Context, p Pointer) (_ Pointer, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	// The names this code's blobs are read by are kept before any pointer to them is (Dir.PutNames).
	if err := d.PutNames(p.Project, mustHex(LayoutHash), ownNames); err != nil {
		return Pointer{}, err
	}
	for {
		ps, err := d.Pointers(ctx, p.Project, p.Repository)
		if err != nil {
			return Pointer{}, err
		}
		if n := len(ps); n > 0 && ps[n-1].Manifest == p.Manifest && ps[n-1].Commit == p.Commit {
			return ps[n-1], nil
		}
		p.Generation = 1
		if n := len(ps); n > 0 {
			p.Generation = ps[n-1].Generation + 1
		}
		b, err := json.MarshalIndent(p, "", "  ")
		if err != nil {
			return Pointer{}, fmt.Errorf("encoding pointer: %w", err)
		}
		taken, err := d.linkPointer(ctx, p.Project, d.genDir(p.Project, p.Repository), p.Generation, b)
		if err != nil {
			return Pointer{}, err
		}
		if !taken {
			return p, nil
		}
	}
}

// storeSource: every exported method of Dir that reads or writes the store marks its error as the store's
// (run.SourceStore) in a deferred call. A unit failing on it failed on the environment, never on its input (an
// evicted blob's ENOENT included), so the failure is transient and never cached.

// Mapped is a blob mapped read-only; views of its sections are valid until Close.
type Mapped struct {
	*Blob
	data []byte
	heap int64 // the bytes of a blob read onto the heap, held against the claim until Close (capacity.HoldHeap)
}

// Close unmaps the blob (or releases a heap-read blob's charge); no view of it may be used after.
func (m *Mapped) Close() error {
	if m.heap > 0 {
		n := m.heap
		m.heap = 0
		return capacity.ReleaseHeap(n)
	}
	if m.data == nil {
		return nil
	}
	err := syscall.Munmap(m.data)
	m.data = nil
	mappedBlobs.Add(-1)
	if err != nil {
		return fmt.Errorf("unmapping blob: %w", err)
	}
	return nil
}

func mapFile(path string, a Addr) (m *Mapped, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%w: blob %s", ErrNotFound, a)
	}
	if err != nil {
		return nil, fmt.Errorf("opening blob %s: %w", a, err)
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err, m = fmt.Errorf("closing blob %s: %w", a, cerr), nil
		}
	}()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat blob %s: %w", a, err)
	}
	if st.Size() == 0 || st.Size() > int64(^uint(0)>>1) {
		return nil, corrupt("blob %s has %d bytes", a, st.Size())
	}
	budget, err := mapBudget()
	if err != nil {
		return nil, err
	}
	if mappedBlobs.Add(1) > budget {
		// past the process's mapping budget the blob is read onto the heap: the same bytes, parsed the same way,
		// held by the views that point into them (nothing to unmap)
		mappedBlobs.Add(-1)
		data := make([]byte, st.Size())
		if _, err := io.ReadFull(f, data); err != nil {
			return nil, fmt.Errorf("reading blob %s: %w", a, err)
		}
		b, err := Parse(data)
		if err != nil {
			return nil, fmt.Errorf("blob %s: %w", a, err)
		}
		// heap bytes of the claim while the blob is open: the shared admission leaves them out of every budget
		if err := capacity.HoldHeap(st.Size()); err != nil {
			return nil, err
		}
		return &Mapped{Blob: b, heap: st.Size()}, nil
	}
	data, err := syscall.Mmap(int(f.Fd()), 0, int(st.Size()), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		mappedBlobs.Add(-1)
		return nil, fmt.Errorf("mapping blob %s: %w", a, err)
	}
	b, err := Parse(data)
	if err != nil {
		mappedBlobs.Add(-1)
		return nil, errors.Join(fmt.Errorf("blob %s: %w", a, err), syscall.Munmap(data))
	}
	return &Mapped{Blob: b, data: data}, nil
}

// ReadAhead reads the mapped blob from its store file in one sequential pass (the kernel's read-ahead over the whole
// mapping, then each page touched in order), so the reads of its sections that follow find it resident instead of
// faulting it in a page at a time, in whatever order they come (a run's units reading their outputs out of one pack). A blob read onto the heap is resident already. It returns the bytes it read.
func (m *Mapped) ReadAhead() (int64, error) {
	if len(m.data) == 0 {
		return 0, nil
	}
	if err := syscall.Madvise(m.data, syscall.MADV_WILLNEED); err != nil {
		return 0, fmt.Errorf("read-ahead of a mapped blob: %w", err)
	}
	page := syscall.Getpagesize()
	var sum byte
	for i := 0; i < len(m.data); i += page {
		sum += m.data[i]
	}
	readAheadSink.Add(int64(sum)) // keeps the loads: a sum nothing reads would be optimised away
	return int64(len(m.data)), nil
}

// readAheadSink holds the sum of ReadAhead's loads, which nothing reads.
var readAheadSink atomic.Int64

// mappedBlobs counts the blobs the process holds mapped (mapFile, Mapped.Close).
var mappedBlobs atomic.Int64

// mapBudget is how many blobs the process may hold mapped at once: three quarters of the kernel's limit on a
// process's memory mappings (vm.max_map_count, 65,530 by default), leaving the rest to the Go heap, the parsers' C
// heap, thread stacks and the spill files. Each mapped blob is one mapping, held while its generation is open: a
// call layer over MCPJam inspector's 152,596 blobs passed the limit at 3.3 GB RSS ("mapping blob …: cannot
// allocate memory"), and Web3Bugs's held generation left the Go heap no mapping to grow into ("runtime: out of
// memory" at 8.3 GB of a 24 GB cap). Blobs past the budget are read onto the heap.
var mapBudget = sync.OnceValues(func() (int64, error) {
	b, err := os.ReadFile("/proc/sys/vm/max_map_count")
	if err != nil {
		return 0, fmt.Errorf("reading the process's mapping limit: %w", err)
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("the process's mapping limit %q is no positive count", strings.TrimSpace(string(b)))
	}
	return n / 4 * 3, nil
})
