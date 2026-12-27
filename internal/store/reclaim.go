package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Reclaim is what ReclaimGeneration decided about one generation: reclaimed (its pointer removed; the next collection
// sweeps its blobs), or kept and why.
type Reclaim struct {
	Reclaimed   bool
	Kept        string    // why it was kept; "" when reclaimed
	PublishedAt time.Time // when its pointer was published (the pointer file's time)
}

// ReclaimGeneration removes the pointer of generation n of the repository, a generation the product holds no record of
// (a run that published it ended before recording it), when no run can still be recording it: no writer lease of the
// project is live (a run writing now publishes after it), no reader lease holds it, and it was published before
// startedBefore, the start of the earliest index run of the project still in flight (zero: none is). A run publishes
// only generations it started before, so one published earlier is no such run's. It runs under the project's sweep
// lease, so no collection runs meanwhile. A generation already gone is reported kept, as nothing.
func (d Dir) ReclaimGeneration(ctx context.Context, project, repository string, n int, startedBefore time.Time) (_ Reclaim, err error) {
	release, err := d.sweepLease(ctx, project)
	if err != nil {
		return Reclaim{}, err
	}
	defer func() { err = errors.Join(err, release()) }()
	path := filepath.Join(d.genDir(project, repository), strconv.Itoa(n)+".ptr")
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Reclaim{Kept: "the store no longer holds it"}, nil
	}
	if err != nil {
		return Reclaim{}, fmt.Errorf("reading the pointer of generation %d of %s/%s: %w", n, project, repository, err)
	}
	out := Reclaim{PublishedAt: info.ModTime()}
	writers, err := d.liveWriters(project)
	if err != nil {
		return Reclaim{}, err
	}
	if writers > 0 {
		out.Kept = fmt.Sprintf("%d writer leases of the project are live: a run publishing now may be recording it", writers)
		return out, nil
	}
	readers, err := d.liveReaders(project)
	if err != nil {
		return Reclaim{}, err
	}
	for _, p := range readers {
		if p.Repository == repository && p.Generation == n {
			out.Kept = "a reader lease holds it"
			return out, nil
		}
	}
	if !startedBefore.IsZero() && !out.PublishedAt.Before(startedBefore) {
		out.Kept = fmt.Sprintf("it was published at %s, after the earliest index run of the project still in flight started (%s)",
			out.PublishedAt.UTC().Format(time.RFC3339Nano), startedBefore.UTC().Format(time.RFC3339Nano))
		return out, nil
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return Reclaim{}, fmt.Errorf("removing the pointer of generation %d of %s/%s: %w", n, project, repository, err)
	}
	out.Reclaimed = true
	return out, syncDir(d.genDir(project, repository))
}

// liveWriters counts the project's writer leases whose writer is alive (its lock is held).
func (d Dir) liveWriters(project string) (int, error) {
	entries, err := os.ReadDir(d.leaseDir(project))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("listing the leases of project %s: %w", project, err)
	}
	live := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".pins") {
			continue
		}
		held, err := leaseLive(filepath.Join(d.leaseDir(project), e.Name()))
		if err != nil {
			return 0, err
		}
		if held {
			live++
		}
	}
	return live, nil
}
