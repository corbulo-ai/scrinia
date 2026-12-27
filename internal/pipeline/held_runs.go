package pipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// heldRuns are the publication's runs over the held generation, in order, each a step of its own with its own record
// and its own failure: the value-flow run, which reads no record, then the below run, which reads the value-flow record
// (the callee sets of calls through a function value), then the reach run, which reads the value-flow record and the
// below run's record (its forward follow's gate at calls), then the wiring run, which reads
// the reach run's record (cross-lane ordering is a correctness property), then the similarity run, which reads none,
// then the network run, which reads the wiring record (on a load of its own, made once the wiring record is stored, and
// only when the held generation has a client call: networkRun), then the sync run, which reads the reach record (the
// origins it follows pass a parameter's callers), then the persisted-data run, which reads the reach record too (a
// receiver's origins through an interface). The generation is opened once and held once for all of them (the first
// run's load that makes a record): the held graph maps the generation's blobs, so it stays open until all are done. cat
// is the run's catalogue: the network run matches names within a protocol of it.
func heldRuns(ctx context.Context, exec *run.Executor, src store.Source, next store.Pointer, lim *capacity.Limits,
	formats []lang.Format, cat *catalog.Catalog) ([]run.CoverageLine, error) {
	g, err := store.OpenGeneration(ctx, src, next)
	if err != nil {
		return nil, err
	}
	flow, held, items, err := valueFlowRun(ctx, exec, g, lim, nil, -1)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's value-flow run: %w", err), g.Close())
	}
	below, held, items, err := belowRun(ctx, exec, g, lim, held, items)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's below run: %w", err), g.Close())
	}
	reach, held, items, err := reachRun(ctx, exec, g, lim, held, items)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's reach run: %w", err), g.Close())
	}
	wiring, held, err := wiringRun(ctx, exec, g, lim, held, items)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's wiring run: %w", err), g.Close())
	}
	sim, err := similarityRun(ctx, exec, g, lim, held)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's similarity run: %w", err), g.Close())
	}
	network, err := networkRun(ctx, exec, g, lim, held, cat)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's network run: %w", err), g.Close())
	}
	syncLines, err := syncRun(ctx, exec, g, lim, held)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's sync run: %w", err), g.Close())
	}
	persist, err := persistRun(ctx, exec, g, lim, held, formats, cat)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("the generation's persist run: %w", err), g.Close())
	}
	return slices.Concat(flow, reach, below, wiring, sim, network, syncLines, persist), g.Close()
}

// PublicationRuns runs, on the published generation p, the publication's units that store a record named by this
// build's code: the call layer, then the held runs (heldRuns), in publication's order. A unit whose record the
// generation already holds is reused, so a generation published before a unit's code changed gets that code's record
// (and the records the units after it read) without a re-index of its checkout.
func PublicationRuns(ctx context.Context, exec *run.Executor, src store.Source, p store.Pointer, lim *capacity.Limits,
	formats []lang.Format, cat *catalog.Catalog) ([]run.CoverageLine, error) {
	layer, err := storeCallLayer(ctx, exec, src, p)
	if err != nil {
		return nil, fmt.Errorf("storing the generation's call layer: %w", err)
	}
	runs, err := heldRuns(ctx, exec, src, p, lim, formats, cat)
	if err != nil {
		return nil, err
	}
	return append(layer, runs...), nil
}
