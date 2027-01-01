package store

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

// Pins is a writer's lease on the blobs it puts or reuses: a file under
// <project>/lease that the writer holds an exclusive lock on for its life and appends every address to before it
// looks for or writes the blob. A sweep keeps every blob a live lease lists; a lease whose lock it can take belongs
// to a dead writer and is removed. Liveness is the kernel's lock, not a clock.
//
// A pin is written, never synced. What it guarantees is to a sweep running while the writer lives, in another
// process: the sweep reads the lease through the kernel, which serves every byte written to it at once, synced or
// not. That holds because every writer and sweep of a store runs under one kernel (the store is one node's volume, a
// hostPath); a store shared by several nodes (NFS, a ReadWriteMany volume) would need the sync, and the flock, which
// such file systems do not honour alike, too. A crash of the machine ends the writer and releases its lock, and a sweep never reads a lease whose lock is
// free (readLeaseFrom removes it), so no reader depends on a pin surviving a crash. A sync per pin cost an fsync
// under the writer's one lock for every blob a run put or reused (about 60,000 on a 7,000-unit repository's run,
// 10 to 17 ms each).
//
// Pinning a blob and looking for it is one act against a sweep's check and delete of it (pinAndLook, leaseWatch.unlessLive).
type Pins struct {
	mu    sync.Mutex
	f     *os.File
	seen  map[Addr]bool
	order []Addr // the addresses of seen as they were pinned: a sweep of this writer reads those added since it last looked

	gateMu sync.Mutex // one goroutine of the writer is in the gate at a time: the lock is the open file's
	gate   *os.File
}

// gateName is the file in a project's lease directory whose kernel lock keeps "pin a blob, then look for it" (shared)
// and a sweep's "check that nothing holds it, then delete it" (exclusive) apart. Its length counts the writer leases
// ever opened: a sweep sees from it that a writer has come, also one that has gone again. It is never removed.
const gateName = "pins.gate"

// openGate opens the project's gate, made when there is none.
func (d Dir) openGate(project string) (*os.File, error) {
	if err := mkdirSynced(d.leaseDir(project)); err != nil {
		return nil, fmt.Errorf("creating lease directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(d.leaseDir(project), gateName), os.O_RDWR|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening the pins gate of project %s: %w", project, err)
	}
	return f, nil
}

// lockWaiting takes lock how of f, waiting for it in the kernel.
func lockWaiting(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// closeGate keeps every writer from pinning and looking until the gate is unlocked (unlockLease).
func closeGate(gate *os.File) error { return lockWaiting(gate, syscall.LOCK_EX) }

// newLease creates a lease file named after pattern in dir and returns it locked. A sweep that finds it before it is
// locked takes it for a dead holder's and removes it: then another is made.
func newLease(dir, pattern string) (*os.File, error) {
	for {
		f, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, fmt.Errorf("creating lease: %w", err)
		}
		if leaseCreated != nil {
			leaseCreated(f.Name())
		}
		if err := lockWaiting(f, syscall.LOCK_EX); err != nil {
			return nil, errors.Join(fmt.Errorf("locking lease: %w", err), f.Close(), os.Remove(f.Name()))
		}
		mine, err := f.Stat()
		if err != nil {
			return nil, errors.Join(fmt.Errorf("checking lease: %w", err), f.Close())
		}
		there, err := os.Stat(f.Name())
		if err == nil && os.SameFile(mine, there) {
			return f, nil
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, errors.Join(fmt.Errorf("checking lease: %w", err), f.Close())
		}
		if err := f.Close(); err != nil {
			return nil, fmt.Errorf("closing a swept lease: %w", err)
		}
	}
}

// leaseCreated, when set (tests only), runs between the creation of a lease file and its lock.
var leaseCreated func(path string)

// OpenPins takes a new writer lease in the project's lease directory.
func (d Dir) OpenPins(project string) (*Pins, error) {
	dir := filepath.Join(d.Root, project, "lease")
	if err := mkdirSynced(dir); err != nil {
		return nil, fmt.Errorf("creating lease directory: %w", err)
	}
	gate, err := d.openGate(project)
	if err != nil {
		return nil, err
	}
	f, err := newLease(dir, "writer-*.pins")
	if err != nil {
		return nil, errors.Join(fmt.Errorf("taking a writer lease: %w", err), gate.Close())
	}
	p := &Pins{f: f, seen: map[Addr]bool{}, gate: gate}
	// Counted once the lease is there and before the writer does anything: a sweep that reads the new count finds the
	// lease, or the writer has gone (leaseWatch.refresh).
	if _, err := gate.WriteString("w"); err != nil {
		return nil, errors.Join(fmt.Errorf("counting the writer lease: %w", err), p.Close())
	}
	return p, nil
}

// pinAndLook pins a and then calls look, which says whether the blob is stored. No sweep deletes a between the two: it
// either sees the pin, or has deleted the blob before look.
func (p *Pins) pinAndLook(a Addr, look func() error) error {
	if p == nil {
		return look()
	}
	p.mu.Lock()
	seen := p.seen[a]
	p.mu.Unlock()
	if seen {
		return look() // every sweep's check since the pin has seen it
	}
	p.gateMu.Lock()
	defer p.gateMu.Unlock()
	if err := lockWaiting(p.gate, syscall.LOCK_SH); err != nil {
		return fmt.Errorf("entering the pins gate: %w", err)
	}
	err := p.pin(a)
	if err == nil {
		err = look()
	}
	return errors.Join(err, unlockLease(p.gate))
}

// since are the addresses pinned after the first n, and how many there are now.
func (p *Pins) since(n int) ([]Addr, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.order[n:len(p.order):len(p.order)], len(p.order)
}

func (p *Pins) pin(a Addr) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.seen[a] {
		return nil
	}
	if _, err := p.f.WriteString(a.String() + "\n"); err != nil {
		return fmt.Errorf("pinning blob %s: %w", a, err)
	}
	p.seen[a] = true
	p.order = append(p.order, a)
	return nil
}

// Close releases the lease: its blobs are now kept only by the generations that reference them.
func (p *Pins) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	name := p.f.Name()
	return errors.Join(os.Remove(name), unlockLease(p.f), p.f.Close(), p.gate.Close())
}

// readLeaseFrom adds the addresses a live writer lease lists past byte off to live and returns how far it read
// (to the last complete line); a lease whose writer is gone (its lock is free) is removed and adds nothing more.
// held is false for one that is gone.
func readLeaseFrom(path string, off int64, live map[Addr]bool) (next int64, held bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return off, false, nil
	}
	if err != nil {
		return off, false, fmt.Errorf("opening writer lease: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	if lerr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); lerr == nil {
		return off, false, errors.Join(os.Remove(path), syscall.Flock(int(f.Fd()), syscall.LOCK_UN))
	} else if !errors.Is(lerr, syscall.EWOULDBLOCK) {
		return off, false, fmt.Errorf("probing writer lease: %w", lerr)
	}
	if _, err := f.Seek(off, io.SeekStart); err != nil {
		return off, true, fmt.Errorf("reading writer lease: %w", err)
	}
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if errors.Is(err, io.EOF) {
			return off, true, nil // a line without its end is still being written: read it next time
		}
		if err != nil {
			return off, true, fmt.Errorf("reading writer lease: %w", err)
		}
		off += int64(len(line))
		a, perr := ParseAddr(strings.TrimSpace(line))
		if perr != nil {
			return off, true, fmt.Errorf("%w: writer lease %s: %w", ErrCorrupt, filepath.Base(path), perr)
		}
		live[a] = true
	}
}

// name is the writer's lease name (its tmp directory's name).
func (p *Pins) name() string {
	return strings.TrimSuffix(filepath.Base(p.f.Name()), ".pins")
}

// leaseLive reports whether a lease file exists and its writer holds its lock.
func leaseLive(path string) (bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("opening writer lease: %w", err)
	}
	lerr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	switch {
	case lerr == nil:
		return false, errors.Join(syscall.Flock(int(f.Fd()), syscall.LOCK_UN), f.Close())
	case errors.Is(lerr, syscall.EWOULDBLOCK):
		return true, f.Close()
	}
	return false, errors.Join(fmt.Errorf("probing writer lease: %w", lerr), f.Close())
}

// sweepLeaseName is the project's sweep lease in its lease directory: the one file every collection of the project
// holds the lock of while it runs. It is never removed, so every collection locks the same file.
const sweepLeaseName = "sweep.lease"

// sweepLease takes the project's sweep lease and returns its release, waiting in the kernel while another collection
// holds it: the lock is a lease's kernel lock, taken blocking (no clock), and released when its holder's process ends,
// so two collections of one project, in one process or two, run one after the other. The wait ends when the other
// collection does, which no context can shorten; ctx is checked before it.
func (d Dir) sweepLease(ctx context.Context, project string) (release func() error, err error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("taking the sweep lease of project %s: %w", project, err)
	}
	if err := mkdirSynced(d.leaseDir(project)); err != nil {
		return nil, fmt.Errorf("creating lease directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(d.leaseDir(project), sweepLeaseName), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening the sweep lease of project %s: %w", project, err)
	}
	for {
		lerr := syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
		if lerr == nil {
			return func() error { return errors.Join(unlockLease(f), f.Close()) }, nil
		}
		if !errors.Is(lerr, syscall.EINTR) {
			return nil, errors.Join(fmt.Errorf("locking the sweep lease of project %s: %w", project, lerr), f.Close())
		}
	}
}

// lockLease takes the exclusive lock a lease's holder keeps for its life.
func lockLease(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) }

// unlockLease releases a lease's lock.
func unlockLease(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }

// leaseHeld reports whether a lease file opened as f is held by a live holder. When it is not, the probe has taken
// the lock, and the caller removes the lease and releases it.
func leaseHeld(f *os.File) (bool, error) {
	lerr := lockLease(f)
	switch {
	case lerr == nil:
		return false, nil
	case errors.Is(lerr, syscall.EWOULDBLOCK):
		return true, nil
	}
	return false, fmt.Errorf("probing lease: %w", lerr)
}
