package memgraph

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// observer reports a held graph's queries to the process's event sink ("Isolation and
// instrumentation"): one QueryAnswered per query, one QueryPlaced per answer it builds (section), and a QueryProgress
// heartbeat of a long query's counters. A query whose context carries a query sink (irun.WithQuerySink) reports to
// that sink too, so the work that asked it is told what its own queries visited.
type observer struct {
	mu        sync.Mutex // the sink receives events serially; queries of one graph may run concurrently
	sink      irun.Sink
	now       func() time.Time
	heartbeat time.Duration
}

// emit delivers ev to the holder's sink and to also, the asking work's sink (nil: none).
func (o *observer) emit(ev irun.Event, also irun.Sink) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sink.Emit(ev)
	if also != nil {
		also.Emit(ev)
	}
}

// liveCounters are a running query's counters as its heartbeat reads them.
type liveCounters struct {
	expanded, scanned atomic.Int64
}

// observed runs query d through do, reporting it when the graph is held with a sink; do receives the counters
// its run keeps current (nil when nothing observes it).
func (gr *Graph) observed(ctx context.Context, d *Desc, do func(live *liveCounters) (*Result, error)) (*Result, error) {
	for _, p := range inPreds(d) {
		if p.set == nil {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: in names answer %q, which is not given", d.Name, p.Answer))
		}
	}
	ask := do
	do = func(live *liveCounters) (*Result, error) { // and the lifetime caches it grew are charged (life_charge.go)
		res, err := ask(live)
		if err != nil {
			return nil, err
		}
		return res, gr.chargeLife()
	}
	o := gr.obs
	if o == nil {
		return do(nil)
	}
	start := o.now()
	also := irun.QuerySinkOf(ctx)
	live := &liveCounters{}
	gen := gr.g.Pointer.Manifest
	stop := capacity.Every(ctx, "memgraph query heartbeat", o.heartbeat, func(context.Context) {
		o.emit(irun.QueryProgress{Query: d.Name, Generation: gen, Expanded: live.expanded.Load(),
			Scanned: live.scanned.Load(), Elapsed: o.now().Sub(start)}, also)
	})
	res, err := do(live)
	err = errors.Join(err, stop())
	ev := irun.QueryAnswered{Query: d.Name, Generation: gen, Breaks: map[string]int{}, Duration: o.now().Sub(start)}
	if res != nil {
		ev.Nodes, ev.Edges, ev.Expanded, ev.Scanned, ev.Frontier = len(res.Nodes), len(res.Edges), res.Expanded,
			res.Scanned, len(res.Frontier)
		ev.StoredTaken, ev.ByIdentity, ev.Refused = res.storedTaken, res.byIdentity, res.refused
		for _, b := range res.Breaks {
			ev.Breaks[b.Kind]++
		}
	}
	if err != nil {
		ev.Err = err.Error()
	}
	o.emit(ev, also)
	return res, err
}

// mark keeps the live counters current after an expansion.
func (r *run) mark() {
	if r.live != nil {
		r.live.expanded.Store(int64(r.res.Expanded))
		r.live.scanned.Store(int64(r.res.Scanned))
	}
}

// work is the run's work so far: the edge rows it and its sub-query tabulations scanned, the set members its
// tabulations' answers copied, its object indexes' steps, the objects its anchor walks anchored, and the steps of
// these counts themselves (every object index and sub-run a count visits: recounted). A count of steps, never time:
// what the publication's runs report. Counting the counting is what makes a repeated pass over the run's state show
// (a count summed at every answer was 79% of a below run's CPU while its steps looked proportionate).
func (r *run) work() int64 {
	r.recounted += int64(len(r.subs)) // the object indexes add to one counter (objWork): no count visits them
	w := int64(r.res.Scanned) + r.recounted + r.anchorSteps
	if r.tabulating() {
		w += r.log.copied
	}
	for q, s := range r.subs {
		w += s.workDone() - r.subBase[q] // a shared tabulation's work before the question attached it is not its
	}
	return w + r.objWork()
}

// scanSteps is the run's scanning so far, read without visiting its object indexes: the edge rows it and its
// sub-query tabulations scanned and the set members their answers copied. A unit reads it before and after one
// question of a shared tabulation (its steps are the difference), as often as it asks, at no cost growing with the
// run.
func (r *run) scanSteps() int64 {
	w := int64(r.res.Scanned)
	if r.tabulating() {
		w += r.log.copied
	}
	for _, s := range r.subs {
		w += s.r.scanSteps()
	}
	return w
}
