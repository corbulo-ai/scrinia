package run

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// RecordRSS records the process's peak resident memory for the report; the caller reads it from the OS.
func (e *Executor) RecordRSS(bytes int64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.report.r.RSSPeak = max(e.report.r.RSSPeak, bytes)
}

// Close ends the run: it records the outcome, releases the run's cache entries and evicts the cache to its bound
// (cache_space.go), writes the report to Out (also for failed and cancelled runs), closes the ledger,
// removes the scratch and releases the lease.
func (e *Executor) Close(outcome Outcome) (Report, error) {
	var errs []error
	e.emit(Closed{Outcome: outcome, At: e.opt.Clock.Now()})
	if e.opt.Mode != ModePlan && e.opt.Mode != ModeExplain {
		size, evicted, refused, err := e.cache.space.close(e.cache)
		errs = append(errs, err)
		e.report.r.CacheBytes, e.report.r.CacheEvicted, e.report.r.CacheBound = size, evicted, e.cfg.CacheBound
		e.report.r.CacheRefused = refused
	}
	closed := e.opt.Clock.Now()
	e.mu.Lock()
	ids := slices.SortedFunc(maps.Keys(e.profiles), func(a, b UnitID) int {
		return cmp.Or(cmp.Compare(a.Step, b.Step), cmp.Compare(a.Name, b.Name))
	})
	for _, st := range slices.Sorted(maps.Keys(e.phased)) {
		for _, u := range e.phased[st] { // the step's slowest units' phases, slowest first
			e.report.coverage = append(e.report.coverage, u.lines...)
		}
	}
	for _, id := range ids {
		// a unit that has not settled: the run stops with it in a phase (a cancelled run); its profile so far is the
		// only account of where its time went
		e.report.coverage = append(e.report.coverage, e.profiles[id].Unfinished(id.Step, id.Name+" run", closed)...)
	}
	e.report.r.HeapBlobsPeak = capacity.HeapHeldPeak()
	r := e.report.build()
	errs = append(errs, e.err)
	e.mu.Unlock()
	if e.opt.Mode != ModePlan && e.opt.Mode != ModeExplain {
		errs = append(errs, writeReport(e.cfg.Out, r), e.ledger.close(), os.RemoveAll(e.cfg.RunScratch()), e.lease.release())
	}
	if err := errors.Join(errs...); err != nil {
		return r, fmt.Errorf("closing run %s: %w", e.run, err)
	}
	return r, nil
}

func writeReport(out string, r Report) error {
	j, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return fmt.Errorf("encoding report: %w", err)
	}
	return errors.Join(
		writeAtomic(filepath.Join(out, "report.json"), j),
		writeAtomic(filepath.Join(out, "report.txt"), []byte(r.Text())),
	)
}
