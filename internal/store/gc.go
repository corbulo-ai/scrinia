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
)

// GCResult counts what a collection removed and kept, and names every generation it dropped.
type GCResult struct {
	Pointers, Blobs, Kept int
	Bytes                 int64
	DroppedForBound       int      // generations dropped because keeping them would pass the store bound
	Dropped               []GCDrop // every generation dropped, in drop order
	Leased                int      // generations kept only because a reader lease holds them
	ProjectPointers       int      // project manifest pointers removed
	DroppedProjects       []int    // the numbers of the project manifests dropped
	pinsRead              int      // the pins of the collecting writer read: each once, however many blobs are deleted
}

// GCDrop is one generation retention dropped, and why.
type GCDrop struct {
	Repository string
	Generation int
	ForBound   bool // dropped to fit the store bound; otherwise older than the generations kept
	// NotEnumerable: dropped under node pressure because its blobs cannot be listed by this version and a newer
	// generation of this version replaced it (NotEnumerableError).
	NotEnumerable bool
}

// gcBeforeDelete, when set (tests only), runs before each blob delete with the blob's address.
var gcBeforeDelete func(Addr)

// gcDeleting, when set (tests only), runs between the last check of a dead blob and its delete.
var gcDeleting func(Addr)

// GC applies retention to a project: per repository the newest generation and
// every generation under a live reader lease always stay; older ones stay while at most keep are kept and the live
// bytes stay within bound (the bound never drops the newest or a leased one); every drop is reported. The newest
// keep project manifests and every leased one stay with every generation they name. Then every
// blob no retained or leased generation references and no live writer lease pins is deleted. Leases are re-read
// after marking and immediately before each pointer and blob delete, so a reader or writer that took its lease
// meanwhile keeps what it holds, and so does a generation published meanwhile by a writer that has gone again.
// Killed at any point it leaves every retained generation whole (a pointer goes before its blobs), and the next
// collection deletes the rest. It never fails a run: its errors are returned to the caller, which reports them.
//
// A retained generation or project manifest another version wrote is marked by the names its manifest states
// (gc_versions.go). One whose blobs cannot be listed (*NotEnumerableError) keeps every blob of the project: the
// pointers retention drops still go, no blob is swept, and the error names it.
func (d Dir) GC(ctx context.Context, project string, keep int, bound int64) (GCResult, error) {
	return d.gc(ctx, project, keep, bound, false)
}

// GCUnderPressure is GC for a node whose disk is short: a retained generation (or project manifest) whose blobs
// cannot be listed is dropped when a newer one of this version replaced it and no reader lease holds it, and the
// sweep then keeps what the enumerable retained generations reference. One that is its repository's newest, or that
// a reader holds, stays, and so do its project's blobs (the error names it).
func (d Dir) GCUnderPressure(ctx context.Context, project string, keep int, bound int64) (GCResult, error) {
	return d.gc(ctx, project, keep, bound, true)
}

// gc runs one collection of the project under its sweep lease (sweepLease): two collections of one project (a run's
// post-publish sweep and the node disk eviction) run one after the other, never interleaved.
func (d Dir) gc(ctx context.Context, project string, keep int, bound int64, pressure bool) (_ GCResult, err error) {
	if keep < 1 {
		return GCResult{}, fmt.Errorf("retention keeps at least one generation, got %d", keep)
	}
	if bound < 1 {
		return GCResult{}, fmt.Errorf("retention needs a store bound in bytes, got %d", bound)
	}
	release, err := d.sweepLease(ctx, project)
	if err != nil {
		return GCResult{}, err
	}
	defer func() { err = errors.Join(err, release()) }()
	return d.collect(ctx, project, keep, bound, pressure)
}

func (d Dir) collect(ctx context.Context, project string, keep int, bound int64, pressure bool) (res GCResult, err error) {
	w, err := d.watchLeases(project) // before the pointers are listed: a writer that comes later is noticed
	if err != nil {
		return res, err
	}
	defer func() {
		res.pinsRead = w.pinsRead
		err = errors.Join(err, w.gate.Close())
	}()
	repos, err := os.ReadDir(filepath.Join(d.Root, project, "gen"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return res, fmt.Errorf("listing repositories: %w", err)
	}
	var lists [][]Pointer
	for _, r := range repos {
		ps, err := d.Pointers(ctx, project, r.Name())
		if err != nil {
			return res, err
		}
		lists = append(lists, ps)
	}
	var liveBytes int64
	// add marks generation p; holds marks the blobs its unit outputs' reuse reads too (Dir.mark).
	add := func(p Pointer, holds bool) (map[Addr]bool, int64, error) {
		gen := map[Addr]bool{}
		if err := d.mark(ctx, p, gen, holds); err != nil {
			return nil, 0, err
		}
		var n int64
		for a := range gen {
			if w.live[a] {
				continue
			}
			info, err := os.Stat(d.blobPath(project, a))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				return nil, 0, fmt.Errorf("sizing blob %s: %w", a, err)
			}
			if err == nil {
				n += info.Size()
			}
		}
		return gen, n, nil
	}
	keepIt := func(p Pointer, gen map[Addr]bool, n int64) {
		for a := range gen {
			w.live[a] = true
		}
		w.marked[p.Manifest] = true
		liveBytes += n
	}
	leased, err := w.leasedNow()
	if err != nil {
		return res, err
	}
	// unlisted are the retained generations and project manifests whose blobs cannot be listed: while one is
	// retained, no blob of the project is swept. A retained one is marked (by its manifest) so retention neither drops
	// it nor sweeps its records.
	var unlisted []error
	retainUnlisted := func(err error) bool {
		var ne *NotEnumerableError
		if !errors.As(err, &ne) {
			return false
		}
		unlisted = append(unlisted, err)
		return true
	}
	// The newest of every repository and every leased generation first, whatever the bound; then older ones,
	// newest first, round by round.
	for _, ps := range lists {
		for i, p := range ps {
			if i != len(ps)-1 && !leased[p.Manifest] {
				continue
			}
			gen, n, err := add(p, true) // the newest, or one a reader holds
			if retainUnlisted(err) {
				w.marked[p.Manifest] = true
				continue
			}
			if err != nil {
				return res, err
			}
			keepIt(p, gen, n)
			if i != len(ps)-1 {
				res.Leased++
			}
		}
	}
	// Project manifests: the newest keep of them and every one under a live project reader lease stay, and so does
	// every generation they name, pointer and blobs, whatever its age and the bound; older ones' pointers go.
	pps, err := d.ProjectPointers(ctx, project)
	if err != nil {
		return res, err
	}
	leasedP, err := d.liveProjectReaders(project)
	if err != nil {
		return res, err
	}
	heldP := map[string]bool{}
	for _, p := range leasedP {
		heldP[p.Manifest], w.projects[p.Manifest] = true, true // marked below
	}
	dropProject := func(pp ProjectPointer) error {
		// A reader may have leased it since: re-read the leases right before the delete.
		if err := w.refreshReaders(ctx); err != nil {
			return err
		}
		if w.projects[pp.Manifest] {
			return nil
		}
		// One already gone (removed by hand, or by a collection of another process) counts as removed.
		if err := os.Remove(filepath.Join(d.projectDir(project), strconv.Itoa(pp.Number)+".ptr")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing project pointer: %w", err)
		}
		res.ProjectPointers++
		res.DroppedProjects = append(res.DroppedProjects, pp.Number)
		return nil
	}
	for i, pp := range pps {
		if i < len(pps)-keep && !heldP[pp.Manifest] {
			if err := dropProject(pp); err != nil {
				return res, err
			}
			continue
		}
		pr, err := d.openProjectForMark(ctx, pp)
		var ne *NotEnumerableError
		if errors.As(err, &ne) {
			// Under pressure one a newer readable project manifest replaced, and no reader holds, goes.
			if pressure && !heldP[pp.Manifest] && projectReplacedByReadable(pps, i) {
				if err := dropProject(pp); err != nil {
					return res, err
				}
				continue
			}
			unlisted = append(unlisted, err)
			continue
		}
		w.projects[pp.Manifest] = true
		if err != nil {
			return res, fmt.Errorf("retained project manifest %d: %w", pp.Number, err)
		}
		pa, err := ParseAddr(pp.Manifest)
		if err != nil {
			return res, errors.Join(err, pr.Close())
		}
		w.live[pa] = true
		for r := range pr.Manifest.Repos.Repository {
			gp := pr.GenerationPointer(r)
			if w.marked[gp.Manifest] {
				continue
			}
			gen, n, err := add(gp, false)
			if retainUnlisted(err) {
				w.marked[gp.Manifest] = true
				continue
			}
			if err != nil {
				return res, errors.Join(err, pr.Close())
			}
			keepIt(gp, gen, n)
		}
		if err := pr.Close(); err != nil {
			return res, err
		}
	}
	drop := func(repo string, p Pointer, forBound, notEnumerable bool) error {
		// A reader may have leased it since: re-read the leases right before the delete.
		if err := w.refreshReaders(ctx); err != nil {
			return err
		}
		if w.marked[p.Manifest] {
			res.Leased++
			return nil
		}
		// One already gone counts as removed: what was to happen to it has.
		if err := os.Remove(filepath.Join(d.genDir(project, repo), strconv.Itoa(p.Generation)+".ptr")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("removing pointer: %w", err)
		}
		res.Pointers++
		res.Dropped = append(res.Dropped, GCDrop{Repository: repo, Generation: p.Generation, ForBound: forBound, NotEnumerable: notEnumerable})
		if forBound {
			res.DroppedForBound++
		}
		return nil
	}
	for age := 2; ; age++ {
		more := false
		for ri, ps := range lists {
			i := len(ps) - age
			if i < 0 {
				continue
			}
			more = true
			if w.marked[ps[i].Manifest] {
				continue // leased: kept above
			}
			if age > keep {
				if err := drop(repos[ri].Name(), ps[i], false, false); err != nil {
					return res, err
				}
				continue
			}
			gen, n, err := add(ps[i], false)
			var ne *NotEnumerableError
			if errors.As(err, &ne) {
				// Under pressure one a newer readable generation replaced goes (drop keeps it if a reader
				// leased it meanwhile); otherwise it is retained whole.
				if pressure && replacedByReadable(ps, i) {
					before := res.Pointers
					if err := drop(repos[ri].Name(), ps[i], false, true); err != nil {
						return res, err
					}
					if res.Pointers > before {
						continue
					}
				}
				w.marked[ps[i].Manifest] = true
				unlisted = append(unlisted, err)
				continue
			}
			if err != nil {
				return res, err
			}
			if liveBytes+n > bound {
				if err := drop(repos[ri].Name(), ps[i], true, false); err != nil {
					return res, err
				}
				continue
			}
			keepIt(ps[i], gen, n)
		}
		if !more {
			break
		}
	}
	if len(unlisted) > 0 {
		// What a retained generation of unknown blobs references is unknown: nothing is swept.
		return res, fmt.Errorf("no blob of project %s is swept: %w", project, errors.Join(unlisted...))
	}
	if err := w.refresh(ctx); err != nil {
		return res, err
	}
	root := filepath.Join(d.Root, project, "blob")
	err = filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		a, err := ParseAddr(e.Name())
		if err != nil {
			return fmt.Errorf("%s in the blob directory: %w", path, err)
		}
		if d.Sweeping != nil {
			d.Sweeping(res.Kept+res.Blobs, res.Blobs)
		}
		info, err := e.Info()
		if errors.Is(err, fs.ErrNotExist) {
			res.Blobs++ // gone since the listing: removed, its size unknown
			return nil
		}
		if err != nil {
			return err
		}
		if w.live[a] {
			res.Kept++
			return nil
		}
		if gcBeforeDelete != nil {
			gcBeforeDelete(a)
		}
		// A writer may have pinned it, or a reader leased a generation holding it, since the mark.
		deleted, err := w.unlessLive(ctx, a, func() error {
			if gcDeleting != nil {
				gcDeleting(a)
			}
			if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("deleting blob %s: %w", a, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		if !deleted {
			res.Kept++
			return nil
		}
		res.Blobs++
		res.Bytes += info.Size()
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	if err != nil {
		return res, err
	}
	return res, d.sweepRecords(ctx, project, w)
}

// leaseWatch is what a collection keeps: the live blobs, the generations marked (by manifest address), and how far
// each writer's pins were read, so leases are re-read before each delete reading only what was added.
type leaseWatch struct {
	d        Dir // without the collecting writer's pins: what is read for a mark is not pinned
	pins     *Pins
	own      int // how many of the collecting writer's pins were read
	pinsRead int // the reads of one of them
	project  string
	live     map[Addr]bool
	marked   map[string]bool  // manifest addresses of the generations whose blobs are in live
	projects map[string]bool  // manifest addresses of the project manifests in live
	off      map[string]int64 // writer lease path → bytes of it read, for every lease last found held
	gate     *os.File         // the project's pins gate (gateName)
	writers  int64            // the writer leases counted in the gate when it was last read
}

// watchLeases starts a collection's watch: it knows the writers there are, and none of their pins yet.
func (d Dir) watchLeases(project string) (*leaseWatch, error) {
	w := &leaseWatch{d: d, pins: d.Pins, project: project, live: map[Addr]bool{}, marked: map[string]bool{},
		projects: map[string]bool{}, off: map[string]int64{}}
	w.d.Pins = nil
	gate, err := d.openGate(project)
	if err != nil {
		return nil, err
	}
	w.gate = gate
	if w.writers, err = w.counted(); err != nil {
		return nil, errors.Join(err, gate.Close())
	}
	paths, err := w.writerLeases()
	if err != nil {
		return nil, errors.Join(err, gate.Close())
	}
	for _, p := range paths {
		w.off[p] = 0
	}
	return w, nil
}

// counted is how many writer leases of the project were ever opened.
func (w *leaseWatch) counted() (int64, error) {
	info, err := w.gate.Stat()
	if err != nil {
		return 0, fmt.Errorf("reading the pins gate: %w", err)
	}
	return info.Size(), nil
}

// writerLeases are the paths of the other writers' leases.
func (w *leaseWatch) writerLeases() ([]string, error) {
	entries, err := os.ReadDir(w.d.leaseDir(w.project))
	if err != nil {
		return nil, fmt.Errorf("listing writer leases: %w", err)
	}
	var out []string
	for _, e := range entries {
		path := filepath.Join(w.d.leaseDir(w.project), e.Name())
		if strings.HasSuffix(e.Name(), ".pins") && (w.pins == nil || w.pins.f.Name() != path) {
			out = append(out, path)
		}
	}
	return out, nil
}

// unlessLive calls del when, by the leases re-read now, nothing holds blob a, and reports whether it did. No writer
// pins a blob and looks for it meanwhile.
func (w *leaseWatch) unlessLive(ctx context.Context, a Addr, del func() error) (deleted bool, err error) {
	if err := closeGate(w.gate); err != nil {
		return false, fmt.Errorf("closing the pins gate: %w", err)
	}
	defer func() { err = errors.Join(err, unlockLease(w.gate)) }()
	if err := w.refresh(ctx); err != nil {
		return false, err
	}
	if w.live[a] {
		return false, nil
	}
	return true, del()
}

// leasedNow are the manifests of the generations under a live reader lease.
func (w *leaseWatch) leasedNow() (map[string]bool, error) {
	ps, err := w.d.liveReaders(w.project)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, p := range ps {
		out[p.Manifest] = true
	}
	return out, nil
}

// refreshReaders marks every generation and project manifest a live reader lease names that is not marked yet (by the
// lease's pointer: its pointer file may be gone by now).
func (w *leaseWatch) refreshReaders(ctx context.Context) error {
	ps, err := w.d.liveReaders(w.project)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if err := w.markGeneration(ctx, p); err != nil {
			return err
		}
	}
	pps, err := w.d.liveProjectReaders(w.project)
	if err != nil {
		return err
	}
	for _, pp := range pps {
		if w.projects[pp.Manifest] {
			continue
		}
		if err := w.markProject(ctx, pp); err != nil {
			return err
		}
	}
	return nil
}

// markGeneration marks generation p unless it is marked.
func (w *leaseWatch) markGeneration(ctx context.Context, p Pointer) error {
	if w.marked[p.Manifest] {
		return nil
	}
	if err := w.d.mark(ctx, p, w.live, true); err != nil {
		return err
	}
	w.marked[p.Manifest] = true
	return nil
}

// refresh re-reads the reader leases and what every writer lease added since it was last read. A writer that has gone
// since may have published: then the pointers are listed again (markNew).
func (w *leaseWatch) refresh(ctx context.Context) error {
	if err := w.refreshReaders(ctx); err != nil {
		return err
	}
	if w.pins != nil {
		added, n := w.pins.since(w.own)
		for _, a := range added {
			w.live[a] = true
			w.pinsRead++
		}
		w.own = n
	}
	// The count before the leases: the lease of a writer counted is there, or the writer has gone.
	writers, err := w.counted()
	if err != nil {
		return err
	}
	paths, err := w.writerLeases()
	if err != nil {
		return err
	}
	gone := writers != w.writers
	held := make(map[string]int64, len(paths))
	for _, path := range paths {
		off, live, err := readLeaseFrom(path, w.off[path], w.live)
		if err != nil {
			return err
		}
		if live {
			held[path] = off
		}
	}
	for path := range w.off {
		if _, ok := held[path]; !ok {
			gone = true
		}
	}
	if gone {
		if err := w.markNew(ctx); err != nil {
			return err
		}
	}
	w.off, w.writers = held, writers
	return nil
}

// markNew marks every generation and project manifest published since the collection listed them: once retention has
// dropped what it drops, a pointer that is there and not marked is a new one.
func (w *leaseWatch) markNew(ctx context.Context) error {
	repos, err := os.ReadDir(filepath.Join(w.d.Root, w.project, "gen"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("listing repositories: %w", err)
	}
	for _, r := range repos {
		ps, err := w.d.Pointers(ctx, w.project, r.Name())
		if err != nil {
			return err
		}
		for _, p := range ps {
			if err := w.markGeneration(ctx, p); err != nil {
				return err
			}
		}
	}
	pps, err := w.d.ProjectPointers(ctx, w.project)
	if err != nil {
		return err
	}
	for _, pp := range pps {
		if w.projects[pp.Manifest] {
			continue
		}
		if err := w.markProject(ctx, pp); err != nil {
			return err
		}
	}
	return nil
}

// markProject marks project manifest pp and every generation it names.
func (w *leaseWatch) markProject(ctx context.Context, pp ProjectPointer) (err error) {
	pr, err := w.d.openProjectForMark(ctx, pp)
	if err != nil {
		return fmt.Errorf("project manifest %d, new or read by somebody: %w", pp.Number, err)
	}
	defer func() { err = errors.Join(err, pr.Close()) }()
	pa, err := ParseAddr(pp.Manifest)
	if err != nil {
		return err
	}
	w.live[pa] = true
	for r := range pr.Manifest.Repos.Repository {
		if err := w.markGeneration(ctx, pr.GenerationPointer(r)); err != nil {
			return err
		}
	}
	w.projects[pp.Manifest] = true
	return nil
}

// mark adds a retained generation's blobs to live. holds marks the blobs its unit outputs name that their reuse reads
// too (its table's holds, UnitHoldsName); GC sets it for the newest generation of each repository, which the next run
// of the repository reuses from (OpenBaseOutputs reads the latest generation's table), and for a generation a reader
// holds, of which a sweep takes nothing while the lease lives. Older retained generations keep their own blobs only,
// so what a sweep keeps for reuse is one generation's per repository, never every past run's.
//
// A generation another version wrote is listed by the names its manifest states (openForMark); one whose blobs
// cannot be listed is *NotEnumerableError.
func (d Dir) mark(ctx context.Context, p Pointer, live map[Addr]bool, holds bool) error {
	g, err := d.openForMark(ctx, p)
	var ne *NotEnumerableError
	if errors.As(err, &ne) {
		return err
	}
	if err != nil {
		return fmt.Errorf("retained generation %d: %w", p.Generation, err)
	}
	ma, err := ParseAddr(p.Manifest)
	if err != nil {
		return errors.Join(err, g.Close())
	}
	live[ma] = true
	for _, as := range [][]Addr{g.Manifest.Parts.Addr, g.Manifest.Parts.Derived, g.Manifest.Links.Addr, g.Manifest.Parts.Directory,
		g.Manifest.In.Addr, g.Manifest.Index.Addr, g.Manifest.Units.CallFwd, g.Manifest.Rev.Addr, g.Manifest.Parts.Across,
		g.Manifest.Units.FieldSets, g.Manifest.Units.Nodes, g.Manifest.NodeRanges.Addr, g.Manifest.Layouts.Addr, g.Manifest.Units.Aggregate,
		g.Manifest.Hierarchy.Addr, g.Manifest.Consts.Addr, g.Manifest.Values.Addr, g.Manifest.Units.Export} {
		for _, a := range as {
			live[a] = true
		}
	}
	// the blobs its unit-output table names: a later run reads its outputs from them
	outs, err := unitOutputBlobs(ctx, d, p.Project, ma, holds)
	if err != nil {
		return errors.Join(fmt.Errorf("retained generation %d's unit-output table: %w", p.Generation, err), g.Close())
	}
	for _, a := range outs {
		live[a] = true
	}
	delete(live, Addr{})
	return g.Close()
}
