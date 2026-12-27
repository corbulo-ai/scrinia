package run

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

// ErrInFlight is returned by Open when another process holds the run's lease: the caller attaches (O4).
var ErrInFlight = errors.New("run is in flight in another process")

// ErrOtherRun is returned by Open when the output directory belongs to a different run identity (S1-1).
var ErrOtherRun = errors.New("output directory belongs to another run")

// lease is the single-flight lock of one run: an exclusive open-file-description lock (fcntl F_OFD_SETLK) on the
// whole of Out/lease, held for the executor's life. The kernel releases it when the process dies, so a killed run
// never leaves a stale lock. An OFD lock, unlike flock, can be tested without being taken (F_OFD_GETLK), so a
// process watching the run (LeaseHeld) never holds a lock a starting run would fail on.
type lease struct {
	f *os.File
}

func takeLease(out, run string) (*lease, error) {
	if err := os.MkdirAll(out, 0o755); err != nil {
		return nil, fmt.Errorf("creating output directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(out, "lease"), os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("opening lease: %w", err)
	}
	if err := unix.FcntlFlock(f.Fd(), unix.F_OFD_SETLK, &unix.Flock_t{Type: unix.F_WRLCK}); err != nil {
		cerr := f.Close()
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EACCES) { // fcntl(2): either means another holds it
			return nil, errors.Join(ErrInFlight, cerr)
		}
		return nil, errors.Join(fmt.Errorf("locking lease: %w", err), cerr)
	}
	held, err := io.ReadAll(f)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("reading lease: %w", err), f.Close())
	}
	if len(held) > 0 && string(held) != run {
		return nil, errors.Join(fmt.Errorf("%w: %s holds %q, this run is %q", ErrOtherRun, out, held, run), f.Close())
	}
	if len(held) == 0 {
		if _, err := f.WriteString(run); err != nil {
			return nil, errors.Join(fmt.Errorf("writing lease: %w", err), f.Close())
		}
		if err := f.Sync(); err != nil {
			return nil, errors.Join(fmt.Errorf("syncing lease: %w", err), f.Close())
		}
	}
	return &lease{f: f}, nil
}

// Hold takes the lease of dir for owner until release is called or the process ends. ErrInFlight: another process has it.
func Hold(dir, owner string) (release func() error, err error) {
	l, err := takeLease(dir, owner)
	if err != nil {
		return nil, err
	}
	return l.release, nil
}

// LeaseHeld reports whether a process holds Out's run lease now (the run is in flight there). It tests the lock
// (F_OFD_GETLK) and takes nothing, so it never makes a starting run see the lease held: a lease file that does not
// exist is held by no one.
func LeaseHeld(out string) (bool, error) {
	f, err := os.Open(filepath.Join(out, "lease"))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("opening lease: %w", err)
	}
	lk := unix.Flock_t{Type: unix.F_WRLCK}
	if err := unix.FcntlFlock(f.Fd(), unix.F_OFD_GETLK, &lk); err != nil {
		return false, errors.Join(fmt.Errorf("testing lease: %w", err), f.Close())
	}
	return lk.Type != unix.F_UNLCK, f.Close()
}

func (l *lease) release() error {
	return errors.Join(unix.FcntlFlock(l.f.Fd(), unix.F_OFD_SETLK, &unix.Flock_t{Type: unix.F_UNLCK}), l.f.Close())
}
