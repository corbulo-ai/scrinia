// Package held is the public door to published generations: a Store opened on a store root lists
// and retains them, and a Holder pins one in memory for reading, charged to the process's claim, until every pin of
// it is released. A pinned generation is read with package gql (written GraphQL documents) and package detect (the
// detectors).
package held

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/corbulo-ai/scrinia/internal/boundary"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Pointer names a published generation and the versions that wrote it: Format and Model are what a consumer
// compares with the versions its questions need. Check, a writer's test, refuses one another version wrote; a
// reader's Pin refuses only a generation written before named columns (ErrUnnamed).
type Pointer = boundary.Pointer

// Event is one observation of an indexing run or of a held generation; the same type as indexer.Event.
type Event = boundary.Event

// Sink receives events serially; the same type as indexer.Sink.
type Sink = boundary.Sink

// ErrNeedsReindex is wrapped by the refusal of a generation that must be re-indexed: one written before named
// columns (ErrUnnamed), or one whose stored call layer lacks a column naming its nodes; a reader and a writer open a
// generation of any other version by the names it states.
var ErrNeedsReindex = store.ErrNeedsReindex

// ErrUnnamed is wrapped (with ErrNeedsReindex) when a generation predates named columns: nothing states what its
// sections hold, so it is not read.
var ErrUnnamed = store.ErrUnnamed

// ErrUnknownKind is wrapped (with ErrNeedsReindex) when a generation stores, under a name this reader does not know,
// a kind the reader must interpret to hold the graph: the error names the enum and the stored name.
var ErrUnknownKind = store.ErrUnknownKind

// ErrProjectInUse is wrapped when a project is not dropped because a reader or a writer still holds a lease in it.
var ErrProjectInUse = store.ErrProjectInUse

// ErrNotFound is wrapped when a repository has no published generation (or not the one asked for).
var ErrNotFound = store.ErrNotFound

// Store is a store root: per project, content-addressed blobs and the generation pointers of its repositories.
type Store struct {
	dir store.Dir
}

// OpenStore opens the store at root, an absolute, clean path to an existing directory.
func OpenStore(root string) (*Store, error) {
	if !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, fmt.Errorf("held: store root %q must be an absolute, clean path", root)
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("held: opening the store: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("held: store root %s is not a directory", root)
	}
	return &Store{dir: store.Dir{Root: root}}, nil
}

// Latest is the newest published generation of the repository (ErrNotFound when it has none). It is read from the
// pointer only.
func (s *Store) Latest(ctx context.Context, project, repository string) (Pointer, error) {
	p, err := store.Latest(ctx, s.dir, project, repository, 0)
	if err != nil {
		return Pointer{}, fmt.Errorf("held: the latest generation of %s/%s: %w", project, repository, err)
	}
	return boundary.PointerOf(p), nil
}

// Pointers are every retained generation of the repository, oldest first.
func (s *Store) Pointers(ctx context.Context, project, repository string) ([]Pointer, error) {
	ps, err := s.dir.Pointers(ctx, project, repository)
	if err != nil {
		return nil, fmt.Errorf("held: the generations of %s/%s: %w", project, repository, err)
	}
	out := make([]Pointer, len(ps))
	for i, p := range ps {
		out[i] = boundary.PointerOf(p)
	}
	return out, nil
}

// Repositories lists the repositories of the project the store holds generations of, sorted by name (a product
// project's main line and each pull request's own line); a project the store holds nothing of lists
// none. It reads the directory only: Pointers lists a repository's generations.
func (s *Store) Repositories(project string) ([]string, error) {
	rs, err := s.dir.Repositories(project)
	if err != nil {
		return nil, fmt.Errorf("held: the repositories of %s: %w", project, err)
	}
	return rs, nil
}

// GCResult is what retention removed and kept.
type GCResult struct {
	Pointers        int      // generation pointers removed
	Blobs           int      // blobs removed
	Kept            int      // generations kept
	Bytes           int64    // bytes removed
	DroppedForBound int      // generations dropped because keeping them would pass the store bound
	Dropped         []GCDrop // every generation dropped, in drop order
	Leased          int      // generations kept only because a reader lease holds them
	ProjectPointers int      // project manifest pointers removed
	DroppedProjects []int    // the numbers of the project manifests dropped
}

// GCDrop is one generation retention dropped, and why.
type GCDrop struct {
	Repository string
	Generation int
	ForBound   bool // dropped to fit the store bound; otherwise older than the generations kept
	// NotEnumerable: dropped under node pressure, its blobs not listable by this version and a newer generation of
	// this version replacing it.
	NotEnumerable bool
}

// GC applies retention to the project: per repository the newest keep generations stay (the newest always, and
// every one a reader lease holds), older ones go, and while the retained generations pass bound bytes the oldest
// unleased ones go too; blobs no retained generation names are removed. Generations other versions wrote are marked
// by the names they state; while one whose blobs cannot be listed is retained, no blob of the project is removed and
// the error names it (the pointers retention drops still go: the result says which).
func (s *Store) GC(ctx context.Context, project string, keep int, bound int64) (GCResult, error) {
	r, err := s.dir.GC(ctx, project, keep, bound)
	return gcResult(r), retentionErr(project, err)
}

// GCUnderPressure is GC for a node whose disk is short: a retained generation whose blobs cannot be listed goes when
// a newer generation of this version replaced it and no reader holds it, so the rest of the project is swept.
func (s *Store) GCUnderPressure(ctx context.Context, project string, keep int, bound int64) (GCResult, error) {
	r, err := s.dir.GCUnderPressure(ctx, project, keep, bound)
	return gcResult(r), retentionErr(project, err)
}

func retentionErr(project string, err error) error {
	if err != nil {
		return fmt.Errorf("held: retention of project %s: %w", project, err)
	}
	return nil
}

func gcResult(r store.GCResult) GCResult {
	out := GCResult{Pointers: r.Pointers, Blobs: r.Blobs, Kept: r.Kept, Bytes: r.Bytes, DroppedForBound: r.DroppedForBound,
		Leased: r.Leased, ProjectPointers: r.ProjectPointers, DroppedProjects: r.DroppedProjects}
	for _, d := range r.Dropped {
		out.Dropped = append(out.Dropped, GCDrop{Repository: d.Repository, Generation: d.Generation, ForBound: d.ForBound,
			NotEnumerable: d.NotEnumerable})
	}
	return out
}

// Keep takes a reader lease on generation n of the repository without loading it: until release is called, GC
// keeps the generation whatever its age and the store bound, as it keeps one a Holder pins. ErrNotFound is wrapped
// when the repository has no such generation.
func (s *Store) Keep(ctx context.Context, project, repository string, n int) (release func() error, err error) {
	if n <= 0 {
		return nil, fmt.Errorf("held: keeping generation %d of %s/%s: want a generation number", n, project, repository)
	}
	_, lease, err := s.dir.LeaseGeneration(ctx, project, repository, n)
	if err != nil {
		return nil, fmt.Errorf("held: keeping generation %d of %s/%s: %w", n, project, repository, err)
	}
	return lease.Close, nil
}

// DropRepository removes every generation pointer of the repository (a pull request's own line) and
// returns the numbers of the generations it removed; none is an empty list. Blobs stay until GC: it sweeps those no
// retained generation names, and keeps every blob of a generation a reader lease still holds, so a reader pinning one
// of the dropped generations reads on, and its blobs go at the first GC after its last pin is released.
func (s *Store) DropRepository(ctx context.Context, project, repository string) ([]int, error) {
	dropped, err := s.dir.DropRepository(ctx, project, repository)
	if err != nil {
		return dropped, fmt.Errorf("held: dropping %s/%s: %w", project, repository, err)
	}
	return dropped, nil
}

// ReclaimResult is what ReclaimGeneration decided: reclaimed, or kept and why, and when the generation was
// published.
type ReclaimResult struct {
	Reclaimed   bool
	Kept        string
	PublishedAt time.Time
}

// ReclaimGeneration removes the pointer of generation n of the repository, one the product holds no record of, when
// no run can still be recording it: no writer lease of the project is live, no reader holds it, and it was published
// before startedBefore (the start of the earliest index run of the project still in flight; zero when none is). Its
// blobs go at the next GC.
func (s *Store) ReclaimGeneration(ctx context.Context, project, repository string, n int, startedBefore time.Time) (ReclaimResult, error) {
	r, err := s.dir.ReclaimGeneration(ctx, project, repository, n, startedBefore)
	if err != nil {
		return ReclaimResult{}, fmt.Errorf("held: reclaiming generation %d of %s/%s: %w", n, project, repository, err)
	}
	return ReclaimResult{Reclaimed: r.Reclaimed, Kept: r.Kept, PublishedAt: r.PublishedAt}, nil
}

// projectParts are the directories a project's store holds (store.Dir): generation pointers, blobs, named records,
// leases and writers' temporary files. A run writes blobs and records before it publishes its first pointer.
var projectParts = []string{"gen", "blob", "record", "lease", "tmp"}

// Projects lists the projects the store holds anything of (a directory under the root with any of projectParts),
// sorted: a project no run of which ever published (each cancelled or failed before its first pointer) holds blobs
// and records but no generation, and is listed so the sweeps reach them.
func (s *Store) Projects() ([]string, error) {
	entries, err := os.ReadDir(s.dir.Root)
	if err != nil {
		return nil, fmt.Errorf("held: listing the store's projects: %w", err)
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		for _, part := range projectParts {
			st, err := os.Stat(filepath.Join(s.dir.Root, e.Name(), part))
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, fmt.Errorf("held: listing the store's projects: %w", err)
			}
			if err == nil && st.IsDir() {
				out = append(out, e.Name())
				break
			}
		}
	}
	return out, nil
}

// InUse reports whether a reader or a writer holds a live lease in the project: a generation pinned, or a run
// publishing (an index run holds its writer lease from the start of its pipeline to its end).
func (s *Store) InUse(project string) (bool, error) {
	n, err := s.dir.LiveLeases(project)
	if err != nil {
		return false, fmt.Errorf("held: the leases of project %s: %w", project, err)
	}
	return n > 0, nil
}

// DropProject removes everything the store holds of the project: every repository's generations, the blobs and
// the leases. While a reader pins one of its generations or a run is publishing into it, nothing is removed and
// ErrProjectInUse is wrapped. A project the store holds nothing of drops nothing.
func (s *Store) DropProject(ctx context.Context, project string) error {
	if err := s.dir.DropProject(ctx, project); err != nil {
		return fmt.Errorf("held: dropping project %s: %w", project, err)
	}
	return nil
}

// HolderConfig is what a holder needs from its process; every field is required.
type HolderConfig struct {
	Claim     int64            // memory claim in bytes held generations are charged to
	Width     int              // CPU width: the load and the readers' fan-out
	Scratch   string           // the directory spill files are made in (a generation that does not fit the claim)
	Sink      Sink             // receives a graph-loaded event per load and the queries' events
	Now       func() time.Time // the process's clock: event times and durations
	Heartbeat time.Duration    // how often a running query reports its counters
	// ClaimsSince is, by language, the first model version whose generations record what the assertions of its tests claim
	// (detect.ClaimsSince): an older generation answers what a test claims in that language with a gap.
	ClaimsSince map[string]int
	// PublishRecords holds each generation with the reach and below records this build's publication units make on it
	// (value flow, below, reach and the load joined with them: memgraph.Graph.ReachRecords, nothing stored) instead of the
	// ones stored with it, which another build may have made: a reader of this build's reach on a generation its
	// publication did not make. The later units' records (wiring, similarity, network, sync,
	// persisted data) are the stored ones.
	PublishRecords bool
	// Layers are the calls of the program that are a layer over its store (ReadLayers): they are held as store calls. Every graph of the
	// holder is held with them.
	Layers []Layer
}

// ObserveQueries returns ctx carrying s: the queries run under the returned context over a held generation (a gql
// document's, a detector's) report their events to s as well as to the holder's sink: a query-answered event per
// query (its name, the generation, the nodes and edges visited, the breaks by kind, the frontier and the duration)
// and a query-progress heartbeat of a long one's counters. A process that runs several pieces of work over one held
// generation tells by it what each one's own queries visited. s
// receives the events serially; a context that already carries a sink carries both.
func ObserveQueries(ctx context.Context, s Sink) context.Context {
	return boundary.WithQuerySink(ctx, s)
}

// Holder holds the generations a process reads: one in memory per (project, manifest), shared by its concurrent
// pins, loaded once and dropped when the last pin is released.
type Holder struct {
	h   *memgraph.Holder
	lim *capacity.Limits
	// claimsSince is HolderConfig.ClaimsSince
	claimsSince map[string]int
}

// NewHolder is a holder configured by cfg.
func NewHolder(cfg HolderConfig) (*Holder, error) {
	if cfg.Sink == nil {
		return nil, errors.New("held: a holder needs an event sink")
	}
	if cfg.ClaimsSince == nil {
		return nil, errors.New("held: a holder needs the versions the languages' claims are recorded since")
	}
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	if err != nil {
		return nil, fmt.Errorf("held: the holder's claim and width: %w", err)
	}
	mc := memgraph.HolderConfig{Limits: lim, Claim: capacity.NewClaim(lim), Scratch: cfg.Scratch,
		Sink: boundary.RunSink(cfg.Sink, lim), Now: cfg.Now, Heartbeat: cfg.Heartbeat}
	if cfg.PublishRecords {
		mc.Load = func(ctx context.Context, g *store.Generation, lim *capacity.Limits, _ func() time.Time) (*memgraph.Graph, *memgraph.LoadProfile, error) {
			return withPublishedRecords(ctx, g, lim, cfg.Scratch)
		}
	}
	if len(cfg.Layers) > 0 {
		if cfg.PublishRecords {
			return nil, errors.New("held: layers are read with the records that are stored, and not with PublishRecords")
		}
		layers, err := storeLayers(cfg.Layers)
		if err != nil {
			return nil, fmt.Errorf("held: %w", err)
		}
		mc.Load = func(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time) (*memgraph.Graph, *memgraph.LoadProfile, error) {
			return memgraph.ProfileLayers(ctx, g, lim, now, layers)
		}
	}
	h, err := memgraph.NewHolder(mc)
	if err != nil {
		return nil, fmt.Errorf("held: %w", err)
	}
	return &Holder{h: h, lim: lim, claimsSince: cfg.ClaimsSince}, nil
}

// Budget is the bytes held generations may keep on the heap together: the claim less the smallest claim a run
// accepts. A load that does not fit beside what is charged spills its arrays to a mapped scratch file.
func (h *Holder) Budget() int64 { return h.lim.Value(capacity.HeldMemory) }

// Pin pins generation n of the repository in st (0: the latest) under a reader lease that retention honours, loading
// it unless a pin of the same generation holds it already. A generation another format or model version wrote is
// read by the names it states: what it does not store is absent from the answers. Only a generation written before
// named columns, or whose stored call layer lacks a column naming its nodes, is refused (an ErrNeedsReindex).
func (h *Holder) Pin(ctx context.Context, st *Store, project, repository string, n int) (*Pin, error) {
	if n < 0 {
		return nil, fmt.Errorf("held: generation %d: want a generation number, or 0 for the latest", n)
	}
	var ptr store.Pointer
	mp, err := h.h.Pin(ctx, func(ctx context.Context) (*store.Generation, error) {
		g, err := st.dir.OpenReader(ctx, project, repository, n)
		if err != nil {
			return nil, err
		}
		ptr = g.Pointer
		return g, nil
	})
	if err != nil {
		return nil, fmt.Errorf("held: pinning generation %d of %s/%s: %w", n, project, repository, err)
	}
	return &Pin{in: &boundary.Pin{Mem: mp, Reader: memgraph.NewReaderOf(mp.Graph, h.claimsSince), Limits: h.lim,
		Pointer: boundary.PointerOf(ptr)}}, nil
}

// Pin is one piece of work's hold on a generation: it stays held until Release.
type Pin struct {
	in *boundary.Pin
}

// Generation is the pinned generation's pointer: its identity (project, repository, number, commit) and its
// manifest.
func (p *Pin) Generation() Pointer { return p.in.Pointer }

// Charged is the bytes the holder's claim is charged for the pinned generation now: the heap part of its placement
// and the caches its questions made since (charged as they grow), the same bytes the holder places the next load
// beside.
func (p *Pin) Charged() int64 { return p.in.Mem.Charged() }

// ClaimLeft is the bytes of the holder's claim that no held generation and no store blob on the heap holds now: what
// a process's questions over the pinned generation may hold beside them (detect.Filter.AnswerBudget of a process
// that runs its detectors in its own claim).
func (p *Pin) ClaimLeft() int64 { return p.in.Mem.ClaimLeft() }

// Release ends the pin; the last pin of a generation drops it, releases its charge and its reader lease. Releasing
// twice is a no-op.
func (p *Pin) Release() error {
	if err := p.in.Mem.Release(); err != nil {
		return fmt.Errorf("held: releasing generation %d of %s/%s: %w", p.in.Pointer.Generation, p.in.Pointer.Project,
			p.in.Pointer.Repository, err)
	}
	return nil
}

// Internal is the pin's module-internal form, for the module's own readers (gql, detect and the commands); its type
// is internal to the module, so nothing outside it can use what it holds.
func (p *Pin) Internal() *boundary.Pin { return p.in }

// withPublishedRecords holds generation g as publication holds it (with the stored records of the units after the reach
// run) and runs the units the reach join reads on it as this build computes them (memgraph.Graph.ReachRecords: value
// flow, below, reach): the load is then joined with the below and reach records they made, never with stored ones.
// Their relations spill under scratch.
func withPublishedRecords(ctx context.Context, g *store.Generation, lim *capacity.Limits, scratch string) (_ *memgraph.Graph, _ *memgraph.LoadProfile, err error) {
	gr, prof, err := memgraph.LoadPublication(ctx, g, lim)
	if err != nil {
		return nil, nil, err
	}
	dir, err := os.MkdirTemp(scratch, "publish-records-*")
	if err != nil {
		return nil, nil, fmt.Errorf("held: the publication runs' scratch: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	gr.UseRelations(lim, dir)
	defer gr.UseRelations(nil, "")
	if err := gr.ReachRecords(ctx, func(string, any, string) error { return nil }); err != nil {
		return nil, nil, fmt.Errorf("held: this build's reach records: %w", err)
	}
	return gr, prof, nil
}
