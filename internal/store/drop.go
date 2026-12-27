package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/corbulo-ai/scrinia/internal/run"
)

// DropRepository removes every generation pointer of a repository, then its directory when nothing was published
// into it meanwhile, and returns the generations it removed. It deletes no blob: the next GC sweeps the blobs no
// retained generation names. A reader holding one of the generations keeps reading it: its lease names the
// generation by its pointer, and GC marks every leased generation's blobs live whether or not its pointer is still
// listed (leaseWatch.refreshReaders), so the blobs go only after the last lease ends.
func (d Dir) DropRepository(ctx context.Context, project, repository string) (_ []int, err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	if project == "" || repository == "" || filepath.Base(repository) != repository || repository == "." || repository == ".." {
		return nil, fmt.Errorf("dropping repository %q of project %q: not a repository name", repository, project)
	}
	ps, err := d.Pointers(ctx, project, repository)
	if err != nil {
		return nil, err
	}
	dir := d.genDir(project, repository)
	dropped := make([]int, 0, len(ps))
	for _, p := range ps {
		if err := os.Remove(filepath.Join(dir, strconv.Itoa(p.Generation)+".ptr")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return dropped, fmt.Errorf("removing pointer %d of %s: %w", p.Generation, repository, err)
		}
		dropped = append(dropped, p.Generation)
	}
	// A run publishing into the repository right now keeps its directory (and its pointer): the directory is
	// removed only when empty.
	if err := os.Remove(dir); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTEMPTY) &&
		!errors.Is(err, syscall.EEXIST) {
		return dropped, fmt.Errorf("removing the directory of %s: %w", repository, err)
	}
	if len(dropped) > 0 {
		if err := syncDir(filepath.Dir(dir)); err != nil {
			return dropped, err
		}
	}
	return dropped, nil
}

// DropProject removes everything the store holds of a project: its directory, with the generation pointers of every
// repository, the blobs, the leases and the writes in flight. It is refused (ErrProjectInUse) while a reader or a
// writer holds a live lease in the project, and then removes nothing: a held generation keeps reading, and a run in
// flight keeps publishing. A project the store holds nothing of drops nothing.
func (d Dir) DropProject(ctx context.Context, project string) (err error) {
	defer func() { err = run.FromSource(run.SourceStore, err) }() // the store's error (storeSource)
	if project == "" || filepath.Base(project) != project || project == "." || project == ".." {
		return fmt.Errorf("dropping project %q: not a project name", project)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	live, err := d.LiveLeases(project)
	if err != nil {
		return err
	}
	if live > 0 {
		return fmt.Errorf("dropping project %s: %d live reader or writer leases: %w", project, live, ErrProjectInUse)
	}
	dir := filepath.Join(d.Root, project)
	if _, err := os.Stat(dir); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("removing the directory of project %s: %w", project, err)
	}
	return syncDir(d.Root)
}

// LiveLeases counts the project's leases whose holder is alive (its lock is held): reader leases and writer leases
// alike.
func (d Dir) LiveLeases(project string) (int, error) {
	if project == "" || filepath.Base(project) != project || project == "." || project == ".." {
		return 0, fmt.Errorf("the leases of %q: not a project name", project)
	}
	entries, err := os.ReadDir(d.leaseDir(project))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("listing the leases of project %s: %w", project, err)
	}
	live := 0
	for _, e := range entries {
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
