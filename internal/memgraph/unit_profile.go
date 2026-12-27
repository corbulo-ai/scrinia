package memgraph

import (
	"context"
	"fmt"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// UseProfile has the graph's publication runs account their work into p: each run's phases (wall and CPU
// time) and its questions (time and steps, the slowest kept). nil stops it. A unit sets it before its run and reads
// p's lines after: the profile is the unit's, never part of a record.
func (gr *Graph) UseProfile(p *irun.Profile) { gr.prof = p }

// UseCharge sets what a publication run's memory beyond its held generation is charged to as it is made, and returned
// to when it is dropped (the unit's own growth on its step's ledger, run.Unit.Grow and Shrink): the sub-query
// tabulations its questions share (SubShare) and the below run's key runs (chargeKeys). A grow that fails (the unit
// past its step's budget: a Budget failure) stops the run with its error. Until UseCharge(nil, nil).
// The graph's lifetime caches are charged to the unit too, all they hold at the unit's first charge, and returned when
// the next UseCharge ends the unit's (life_charge.go).
func (gr *Graph) UseCharge(grow, shrink func(n int64) error) {
	gr.useLifeUnit(unitCharge{grow: grow, shrink: shrink})
}

// UseRelations sets the limits and the scratch directory the publication runs' relations run under (Relation: their
// width and budgets, and where their rows spill): a run asking a relation (the sync run's event origins among them)
// refuses to run without them. Until UseRelations(nil, "").
func (gr *Graph) UseRelations(lim *capacity.Limits, scratch string) {
	gr.relations = relationUse{lim: lim, scratch: scratch}
}

// relationUse is what a publication run's relations run under (UseRelations).
type relationUse struct {
	lim     *capacity.Limits
	scratch string
}

// unitCharge is a publication unit's growth (UseCharge); the zero value charges nothing.
type unitCharge struct {
	grow, shrink func(n int64) error
}

// share is a share of sub-query tabulations for one run's questions, charged as UseCharge says.
func (gr *Graph) share() *SubShare { return unitShare(gr.charge) }

// unitShare is an empty share of sub-query tabulations charged to c as they grow (uncharged when c is the zero
// value). Making a share asks no question: the persisted-data and network runs make theirs here, so their tabulations
// are their unit's, where they were made uncharged (NewSubShare) before.
func unitShare(c unitCharge) *SubShare {
	if c.grow == nil {
		return NewSubShare()
	}
	return NewChargedSubShare(c.grow)
}

// dropShare returns to the unit what share sh was charged, once the run that held it drops it (its tabulations are
// garbage from then on).
func (gr *Graph) dropShare(sh *SubShare) error {
	m := sh.meter
	if m == nil || m.charged == 0 {
		return nil
	}
	n := m.charged
	m.charged = 0
	return gr.charge.shrink(n)
}

// phase starts phase name of the running unit's profile and returns its end (a no-op without a profile).
func (gr *Graph) phase(name string) func() { return gr.prof.Phase(name) }

// progress starts phase's progress over total items of the running unit (run.Profile.Progress): each item
// checks ctx, and the unit states its position at a bounded rate. Without a profile it only checks ctx.
func (gr *Graph) progress(ctx context.Context, phase string, total int) *irun.PhaseProgress {
	return gr.prof.Progress(ctx, phase, total)
}

// callableItem names call-layer node c for a phase's progress statement: a repository callable by its package and
// name, a node with no body of the generation (an external callable) by its node id.
func (gr *Graph) callableItem(ctx context.Context, c uint32) func() (string, error) {
	return func() (string, error) {
		if gr.fns[c] == nil {
			return gr.NodeID(c), nil
		}
		pkg, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return "", err
		}
		return pkg + "." + name, nil
	}
}

// SearchWhole has the graph's publication runs compute every key-space search (the persisted-data run's keySpaces)
// and every member search (the network run's memberAlts) whole, sharing no answer between searches: what the
// shared answers are checked against. Off, as a graph is loaded.
func (gr *Graph) SearchWhole(whole bool) { gr.searchesWhole = whole }

// questionStart is the profile's clock reading when a question starts (zero without a profile).
func (gr *Graph) questionStart() time.Time { return gr.prof.Now() }

// question records one question of the running unit, started at start (questionStart): what identifies it (its start
// node's id, computed only with a profile), its steps. A question that is one start's answer in a tabulation the unit
// shares across its starts (a below run's callee query per call site, a reach run's ask per callable) is recorded by
// its unit; every whole question (RunCode, Run) by askedQuestion.
func (gr *Graph) question(start time.Time, node uint32, steps int64) {
	if gr.prof == nil {
		return
	}
	gr.prof.Question(gr.NodeID(node), gr.prof.Now().Sub(start), steps)
}

// askedQuestion records one whole question the running unit asked: the query's name and its start nodes (the first,
// and how many more), its time from asked (questionStart) and its steps.
func (gr *Graph) askedQuestion(asked time.Time, query string, starts []uint32, steps int64) {
	if gr.prof == nil {
		return
	}
	id := query
	if len(starts) > 0 {
		id += " from " + gr.NodeID(starts[0])
	}
	if len(starts) > 1 {
		id += fmt.Sprintf(" and %d more", len(starts)-1)
	}
	gr.prof.Question(id, gr.prof.Now().Sub(asked), steps)
}
