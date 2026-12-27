package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ReaderLease is a reader's lease on one generation: a file <root>/<project>/lease/r-<id>.gen naming
// the generation's pointer, which the reader holds an exclusive lock on for as long as it reads. Retention keeps
// every generation under a live reader lease, whatever its age and the store bound, and collection never deletes
// a blob such a generation references, even after its pointer is gone. Liveness is the kernel's lock, not a clock.
type ReaderLease struct {
	f *os.File
}

func (d Dir) leaseDir(project string) string { return filepath.Join(d.Root, project, "lease") }

// OpenReader takes a reader lease on generation n of the repository (0: the latest) and opens it; closing the
// generation releases the lease. The lease is written and synced before the pointer is read back, so a collection
// that has not yet seen the lease still finds the pointer, and one that removes the pointer after reading the lease
// still keeps the generation's blobs.
func (d Dir) OpenReader(ctx context.Context, project, repository string, n int) (*Generation, error) {
	p, l, err := d.LeaseGeneration(ctx, project, repository, n)
	if err != nil {
		return nil, err
	}
	g, err := ReadGeneration(ctx, d, p)
	if err != nil {
		return nil, errors.Join(err, l.Close())
	}
	g.lease = l
	return g, nil
}

// LeaseGeneration takes a reader lease on generation n of the repository (0: the latest) without opening it, and
// returns its pointer: retention keeps the generation and its blobs until the lease is closed. The lease is written
// and synced before the pointer is read back, so a collection that has not yet seen the lease still finds the
// pointer, and one that removes the pointer after reading the lease still keeps the generation's blobs.
func (d Dir) LeaseGeneration(ctx context.Context, project, repository string, n int) (Pointer, *ReaderLease, error) {
	p, err := Latest(ctx, d, project, repository, n)
	if err != nil {
		return Pointer{}, nil, err
	}
	l, err := d.takeLease(project, "r-*.gen", p)
	if err != nil {
		return Pointer{}, nil, err
	}
	// The pointer must still be there now that the lease is visible: a collection that removed it earlier did not
	// see the lease and may have swept the generation's blobs.
	again, err := Latest(ctx, d, project, repository, p.Generation)
	if err != nil || again.Manifest != p.Manifest {
		return Pointer{}, nil, errors.Join(fmt.Errorf("generation %d of %s/%s was collected while its lease was taken: %w", p.Generation,
			project, repository, err), l.Close())
	}
	return p, l, nil
}

// takeLease writes a locked reader lease named after pattern in the project's lease directory, holding v as JSON
// and a newline (a lease without its newline is still being written and names nothing), synced.
func (d Dir) takeLease(project, pattern string, v any) (*ReaderLease, error) {
	if err := mkdirSynced(d.leaseDir(project)); err != nil {
		return nil, fmt.Errorf("creating lease directory: %w", err)
	}
	f, err := os.CreateTemp(d.leaseDir(project), pattern)
	if err != nil {
		return nil, fmt.Errorf("creating reader lease: %w", err)
	}
	l := &ReaderLease{f: f}
	if err := lockLease(f); err != nil {
		return nil, errors.Join(fmt.Errorf("locking reader lease: %w", err), f.Close(), os.Remove(f.Name()))
	}
	b, err := json.Marshal(v)
	if err == nil {
		_, err = f.Write(append(b, '\n'))
	}
	if err == nil {
		err = f.Sync()
	}
	if err != nil {
		return nil, errors.Join(fmt.Errorf("writing reader lease: %w", err), l.Close())
	}
	return l, nil
}

// Close releases the lease.
func (l *ReaderLease) Close() error {
	if l == nil || l.f == nil {
		return nil
	}
	name := l.f.Name()
	err := errors.Join(os.Remove(name), unlockLease(l.f), l.f.Close())
	l.f = nil
	return err
}

// liveReaders returns the pointers named by the project's live generation reader leases and removes the leases of
// dead readers (their lock is free).
func (d Dir) liveReaders(project string) ([]Pointer, error) {
	var out []Pointer
	err := d.eachLiveLease(project, ".gen", func(b []byte, name string) error {
		var p Pointer
		if err := json.Unmarshal(b, &p); err != nil {
			return fmt.Errorf("%w: reader lease %s: %w", ErrCorrupt, name, err)
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// liveProjectReaders returns the project pointers named by the project's live project reader leases.
func (d Dir) liveProjectReaders(project string) ([]ProjectPointer, error) {
	var out []ProjectPointer
	err := d.eachLiveLease(project, ".prj", func(b []byte, name string) error {
		var p ProjectPointer
		if err := json.Unmarshal(b, &p); err != nil {
			return fmt.Errorf("%w: reader lease %s: %w", ErrCorrupt, name, err)
		}
		out = append(out, p)
		return nil
	})
	return out, err
}

// eachLiveLease calls use with the content of every live reader lease r-*<suffix> whose holder has written it, and
// removes the leases of dead readers.
func (d Dir) eachLiveLease(project, suffix string, use func(b []byte, name string) error) error {
	entries, err := os.ReadDir(d.leaseDir(project))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("listing reader leases: %w", err)
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "r-") || !strings.HasSuffix(e.Name(), suffix) {
			continue
		}
		b, live, err := readReaderLease(filepath.Join(d.leaseDir(project), e.Name()))
		if err != nil {
			return err
		}
		if live {
			if err := use(b, e.Name()); err != nil {
				return err
			}
		}
	}
	return nil
}

// readReaderLease reads one reader lease: its content when its reader holds it; a dead reader's lease is removed.
// A live lease whose content is not written yet (no newline) names nothing (its reader reads its pointer back after
// writing it).
func readReaderLease(path string) (b []byte, live bool, err error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("opening reader lease: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	held, err := leaseHeld(f)
	if err != nil {
		return nil, false, err
	}
	if !held {
		return nil, false, errors.Join(os.Remove(path), unlockLease(f))
	}
	b, err = os.ReadFile(path)
	if err != nil {
		return nil, false, fmt.Errorf("reading reader lease: %w", err)
	}
	if !strings.HasSuffix(string(b), "\n") {
		return nil, false, nil
	}
	return b, true, nil
}
