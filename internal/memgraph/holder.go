package memgraph

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// HeldKey names one held generation: its project and its manifest address ("Isolation and
// instrumentation": a held generation is keyed by (project, manifest)).
type HeldKey struct {
	Project  string
	Manifest string
}

func (k HeldKey) String() string { return "generation " + k.Project + "/" + k.Manifest }

// Holder holds the generations a process reads: one Graph per (project, generation),
// counted by the work that pins it and dropped when the last pin is released, with no idle retention. A held
// generation's bytes are charged to the process's claim (capacity.Claim) while it is held.
type Holder struct {
	cfg HolderConfig
	// loadMu serializes loads: a load's held bytes are measured as the live heap it adds, which only one load at
	// a time can attribute to itself (each load fans out to the whole width on its own).
	loadMu sync.Mutex
	mu     sync.Mutex
	held   map[HeldKey]*holding
	loads  int
}

// holding is one held generation.
type holding struct {
	ready chan struct{} // closed when the load has ended (gr or err set)
	gr    *Graph
	g     *store.Generation // the generation gr reads; its reader lease keeps it for as long as gr is held
	err   error
	pins  int
	place Held
}

// Held is how a generation is held: the bytes charged to the claim, whether its arrays are spilled to a mapped
// scratch file (and how many bytes), and whether it is held over its claim.
type Held struct {
	Charged    int64
	Spilled    bool
	SpillBytes int64
	OverClaim  bool
}

// HolderConfig is what a holder needs from its process; every field is required.
type HolderConfig struct {
	Limits    *capacity.Limits
	Claim     *capacity.Claim
	Scratch   string           // the directory spill files are made in
	Sink      irun.Sink        // receives a GraphLoaded per load and a QueryAnswered per query
	Now       func() time.Time // the process's clock: event times and durations
	Heartbeat time.Duration    // how often a running query reports its counters
	// Load holds a generation; nil holds it as stored (Profile). held.HolderConfig.PublishRecords holds it with the
	// records this build's publication units make on it instead.
	Load func(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time) (*Graph, *LoadProfile, error)
}

// NewHolder is a holder for a process configured by cfg.
func NewHolder(cfg HolderConfig) (*Holder, error) {
	switch {
	case cfg.Limits == nil || cfg.Claim == nil:
		return nil, errors.New("memgraph: a holder needs the process's limits and claim")
	case cfg.Scratch == "":
		return nil, errors.New("memgraph: a holder needs a scratch directory for spill files")
	case cfg.Sink == nil || cfg.Now == nil:
		return nil, errors.New("memgraph: a holder needs an event sink and a clock")
	case cfg.Heartbeat <= 0:
		return nil, fmt.Errorf("memgraph: a holder's query heartbeat %v must be positive", cfg.Heartbeat)
	}
	return &Holder{cfg: cfg, held: map[HeldKey]*holding{}}, nil
}

// Loads is how many generations the holder has loaded over its life.
func (h *Holder) Loads() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.loads
}

// Pin is one piece of work's hold on a generation: Graph stays held until every pin of it is released.
type Pin struct {
	Graph *Graph
	Key   HeldKey
	Held  Held
	h     *Holder
	own   *store.Generation // this pin's own reader lease when another pin's generation backs the held graph
	once  sync.Once
}

// Pin opens a generation with open (a reader lease, store.Dir.OpenReader) and pins its held graph, loading it
// only when no pin holds it already; pins of a generation being loaded wait for that one load. The holder owns
// the generation open returns and closes it at the pin's (or the holding's last) release; store.Generation.Close is
// idempotent, so an opener that closes its generation itself afterwards is safe.
func (h *Holder) Pin(ctx context.Context, open func(context.Context) (*store.Generation, error)) (*Pin, error) {
	g, err := open(ctx)
	if err != nil {
		return nil, err
	}
	key := HeldKey{Project: g.Pointer.Project, Manifest: g.Pointer.Manifest}
	h.mu.Lock()
	hd, ok := h.held[key]
	if ok {
		hd.pins++
		h.mu.Unlock()
		select {
		case <-hd.ready:
		case <-ctx.Done():
			return nil, errors.Join(ctx.Err(), h.release(key), g.Close())
		}
		if hd.err != nil {
			return nil, errors.Join(hd.err, h.release(key), g.Close())
		}
		return &Pin{Graph: hd.gr, Key: key, Held: hd.place, h: h, own: g}, nil
	}
	hd = &holding{ready: make(chan struct{}), g: g, pins: 1}
	h.held[key] = hd
	h.loads++
	h.mu.Unlock()
	hd.gr, hd.place, hd.err = h.load(ctx, g, key)
	close(hd.ready)
	if hd.err != nil {
		return nil, errors.Join(hd.err, h.release(key))
	}
	return &Pin{Graph: hd.gr, Key: key, Held: hd.place, h: h}, nil
}

// load holds g and places it through the claim (capacity.Claim.Place): its heap bytes are the live heap the load
// added (measured after a collection on each side, loads serialized), never less than the graph's own arrays;
// when they do not fit, the arrays move to a mapped scratch file and only the rest is charged. The load is
// reported to the sink with its phases and placement, and every query of the held graph after it.
func (h *Holder) load(ctx context.Context, g *store.Generation, key HeldKey) (*Graph, Held, error) {
	h.loadMu.Lock()
	defer h.loadMu.Unlock()
	start := h.cfg.Now()
	before := liveHeap()
	hold := h.cfg.Load
	if hold == nil {
		hold = func(ctx context.Context, g *store.Generation, lim *capacity.Limits, now func() time.Time) (*Graph, *LoadProfile, error) {
			return Profile(ctx, g, lim, now, nil)
		}
	}
	gr, prof, err := hold(ctx, g, h.cfg.Limits, h.cfg.Now)
	if err != nil {
		return nil, Held{}, fmt.Errorf("holding %s: %w", key, err)
	}
	arrays := gr.ArrayBytes()
	p, err := h.cfg.Claim.Place(key.String(), max(liveHeap()-before, arrays), arrays)
	if err != nil {
		return nil, Held{}, err
	}
	held := Held{Charged: p.Charged, Spilled: p.Spill, OverClaim: p.OverClaim}
	if p.Spill {
		if err := gr.spill(h.cfg.Scratch); err != nil {
			return nil, Held{}, errors.Join(fmt.Errorf("holding %s: %w", key, err), h.cfg.Claim.Release(key.String()))
		}
		held.SpillBytes = gr.SpillBytes()
	}
	// the lifetime caches its questions make are the holding's too, charged to the claim as they grow and released
	// with it (life_charge.go)
	claim, name := h.cfg.Claim, key.String()
	gr.life.claim = func(n int64) { claim.Grow(name, n) }
	if err := gr.chargeLife(); err != nil {
		return nil, Held{}, errors.Join(err, h.cfg.Claim.Release(name))
	}
	gr.obs = &observer{sink: h.cfg.Sink, now: h.cfg.Now, heartbeat: h.cfg.Heartbeat}
	ev := irun.GraphLoaded{Project: key.Project, Manifest: key.Manifest, Wall: h.cfg.Now().Sub(start), Charged: held.Charged,
		Budget: h.cfg.Claim.Budget(), Spilled: held.Spilled, SpillBytes: held.SpillBytes, OverClaim: held.OverClaim}
	for _, ph := range prof.Phases {
		ev.Phases = append(ev.Phases, irun.LoadPhase{Name: ph.Name, Wall: ph.Wall})
	}
	for _, f := range Families {
		if busy := prof.Family[f]; busy > 0 {
			ev.Rows = append(ev.Rows, irun.LoadRows{Name: FamilyName(f), Busy: busy})
		}
	}
	gr.loadCounts(&ev)
	gr.obs.emit(ev, nil)
	return gr, held, nil
}

// liveHeap is the live heap bytes after a collection.
func liveHeap() int64 {
	runtime.GC()
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return int64(ms.HeapAlloc)
}

// Charged is the bytes the pinned generation's holding is charged now: its placement and its lifetime caches.
func (p *Pin) Charged() int64 { return p.h.cfg.Claim.Of(p.Key.String()) }

// ClaimLeft is the bytes of the holder's claim that no generation and no store blob on the heap holds now: what the
// questions over the pinned generation may hold (capacity.Claim.Left).
func (p *Pin) ClaimLeft() int64 { return p.h.cfg.Claim.Left() }

// Release ends the pin; the last pin of a generation drops its graph, releases its charge and closes the
// generation (its reader lease). Releasing twice is a no-op.
func (p *Pin) Release() error {
	var err error
	p.once.Do(func() {
		err = p.h.release(p.Key)
		if p.own != nil {
			err = errors.Join(err, p.own.Close())
		}
	})
	return err
}

func (h *Holder) release(key HeldKey) error {
	h.mu.Lock()
	hd, ok := h.held[key]
	if !ok {
		h.mu.Unlock()
		return fmt.Errorf("memgraph: %s is not held", key)
	}
	hd.pins--
	if hd.pins > 0 {
		h.mu.Unlock()
		return nil
	}
	// the charge ends before the entry goes: a pin of the same key after the delete loads again and places the same
	// claim name, which must no longer be charged
	var err error
	if hd.err == nil {
		err = errors.Join(h.cfg.Claim.Release(key.String()), hd.gr.unspill())
	}
	hd.gr = nil
	delete(h.held, key)
	h.mu.Unlock()
	return errors.Join(err, hd.g.Close())
}

// ArrayBytes is the bytes of the graph's per-node columns and its two adjacency arrays.
func (gr *Graph) ArrayBytes() int64 {
	return sliceBytes(gr.Kinds) + sliceBytes(gr.Owner) + sliceBytes(gr.Op) + sliceBytes(gr.Flags) + sliceBytes(gr.Why) +
		sliceBytes(gr.Exit) + gr.Fwd.bytes() + gr.Rev.bytes()
}

func (a *Adj) bytes() int64 {
	return sliceBytes(a.Off) + sliceBytes(a.To) + sliceBytes(a.Fam) + sliceBytes(a.Kind) + sliceBytes(a.Compl) +
		sliceBytes(a.Reason) + sliceBytes(a.Flag) + sliceBytes(a.Slot) + sliceBytes(a.Aux)
}

func sliceBytes[T any](s []T) int64 {
	return int64(len(s)) * int64(reflect.TypeFor[T]().Size())
}

// loadCounts are the load's nodes per kind and edges per family (with their bytes, both directions) for its event.
func (gr *Graph) loadCounts(ev *irun.GraphLoaded) {
	for k := KindInvalid + 1; k < kindCount; k++ {
		ev.Nodes = append(ev.Nodes, irun.LoadCount{Name: k.String(), N: gr.Stats.Nodes[k]})
	}
	for _, f := range Families {
		ev.Edges = append(ev.Edges, irun.LoadCount{Name: FamilyName(f), N: gr.Stats.Edges[f], Bytes: int64(2 * edgeBytes * gr.Stats.Edges[f])})
	}
	adj, nodes := gr.heldBytes()
	ev.Callables, ev.Absent, ev.LinkTables = gr.Stats.Callables, gr.Stats.Absent, gr.Stats.LinkTables
	ev.AdjacencyBytes, ev.NodeBytes = int64(adj), int64(nodes)
}
