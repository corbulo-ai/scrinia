package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// NetworkRecord is the network record the publication's network unit makes of gr, a load holding the wiring
// record's routes: the network run, its payloads and its publish-subscribe payloads, sharing the origins answers they
// read (memgraph.Graph.HoldNetworkOrigins).
func NetworkRecord(ctx context.Context, gr *memgraph.Graph, cat *catalog.Catalog) (*model.NetworkRecord, error) {
	releaseOrigins := gr.HoldNetworkOrigins()
	nr, err := gr.NetworkRun(ctx)
	if err == nil {
		err = gr.NetworkPayloads(ctx, nr)
	}
	if err == nil {
		err = gr.PubSubPayloads(ctx, nr, cat.Protocol)
	}
	if err = errors.Join(err, releaseOrigins()); err != nil {
		return nil, fmt.Errorf("the network run: %w", err)
	}
	return nr, nil
}

// PublicationRecords runs every whole-generation publication unit on gr, a publication load of one generation
// (memgraph.LoadPublicationFresh), in the order publication runs them, as this build computes them: the value-flow
// run, the below run,
// the reach run and its site closure, the load joined with those two records (memgraph.Graph.JoinReachRecords), the
// wiring run, the similarity run, the network run over the wiring routes it made (HoldWiringRoutesOf), the sync run
// and the persisted-data run. Each unit reads the records the units before it made on this load, never a stored
// record of another build. Nothing is stored. As each unit ends, unit is called with its name, its
// record and a line of its work: value-flow, below, reach, join (no record of its own: the load joined; nil), wiring,
// similarity, network, sync, persist. What the records are compared on is the publication harness
// (internal/: index-build -publish-record, the e2e INV and ORACLE checks). The
// runs' relations run under lim and spill to scratch (memgraph.Graph.UseRelations).
func PublicationRecords(ctx context.Context, gr *memgraph.Graph, lim *capacity.Limits, scratch string, formats []lang.Format, cat *catalog.Catalog,
	unit func(name string, rec any, work string) error) error {
	gr.UseRelations(lim, scratch)
	defer gr.UseRelations(nil, "")
	var flow *model.ValueFlowRecord // the value-flow run's record, which the sync run reads
	if err := gr.ReachRecords(ctx, func(name string, rec any, work string) error {
		if name == "value-flow" {
			flow, _ = rec.(*model.ValueFlowRecord)
		}
		return unit(name, rec, work)
	}); err != nil {
		return err
	}
	wr, work, alone, _, err := gr.WiringRun(ctx, lim)
	if err != nil {
		return fmt.Errorf("the wiring run: %w", err)
	}
	if err := unit("wiring", wr, fmt.Sprintf("steps %d, router makers run alone %d", work, alone)); err != nil {
		return err
	}
	sim, err := gr.SimilarityRun(ctx, lim)
	if err != nil {
		return fmt.Errorf("the similarity run: %w", err)
	}
	if err := unit("similarity", sim, ""); err != nil {
		return err
	}
	if err := gr.HoldWiringRoutesOf(wr); err != nil {
		return err
	}
	nr, err := NetworkRecord(ctx, gr, cat)
	if err != nil {
		return err
	}
	if err := unit("network", nr, ""); err != nil {
		return err
	}
	sr, err := gr.SyncRun(ctx, flow)
	if err != nil {
		return fmt.Errorf("the sync run: %w", err)
	}
	if err := unit("sync", sr, ""); err != nil {
		return err
	}
	pr, err := PersistRecord(ctx, gr, formats, cat)
	if err != nil {
		return fmt.Errorf("the persisted-data run: %w", err)
	}
	return unit("persist", pr, "")
}
