package memgraph

import (
	"context"
	"fmt"
)

// ReachRecords runs on gr, a publication load of one generation (LoadPublication or LoadPublicationFresh), the
// publication units the reach join reads, as this build computes them, in publication's order: the value-flow run,
// the below run, the reach run (reading the value-flow record), and the load joined with the below and reach records
// (JoinReachRecords). Nothing is stored; unit is called with each unit's name, its record and a line of its work as
// it ends: value-flow, below, reach, join (no record of its own: nil). The held graph is then any reader's load
// holding this build's reach and below records (pipeline.PublicationRecords goes on with the units after them;
// held.HolderConfig.PublishRecords reads them).
func (gr *Graph) ReachRecords(ctx context.Context, unit func(name string, rec any, work string) error) error {
	flow, flowSteps, err := gr.ValueFlowRun(ctx)
	if err != nil {
		return fmt.Errorf("the value-flow run: %w", err)
	}
	if err := unit("value-flow", flow, fmt.Sprintf("steps %d", flowSteps)); err != nil {
		return err
	}
	below, steps, err := gr.BelowRun(ctx, flow)
	if err != nil {
		return fmt.Errorf("the below run: %w", err)
	}
	if err := unit("below", below, fmt.Sprintf("steps %d", steps)); err != nil {
		return err
	}
	if err := gr.HoldBelow(below); err != nil {
		return err
	}
	rr, st, err := gr.ReachRun(ctx, flow)
	if err != nil {
		return fmt.Errorf("the reach run: %w", err)
	}
	largest := uint32(0)
	for _, sp := range rr.CreationCalls {
		largest = max(largest, sp.N)
	}
	if err := unit("reach", rr, fmt.Sprintf("steps %d, sites %d (closed %d), creation calls %d (most of one creation %d)",
		st.Work, st.Sites, st.Closed, len(rr.CallSites), largest)); err != nil {
		return err
	}
	if _, err := gr.JoinReachRecords(ctx, flow, rr, below); err != nil {
		return fmt.Errorf("joining the reach and below records: %w", err)
	}
	return unit("join", nil, "")
}
