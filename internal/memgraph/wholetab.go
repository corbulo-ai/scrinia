package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A whole question's tabulation: one question asked from many start sets, each start set's answer the run of the
// question from it alone would give (its breaks), with every fact expanded once for all of them. It is a sub-query's
// tabulation (subLog: each fact's edges recorded, the answer from a fact the union over the facts it reaches) that
// keeps the question's own semantics: its indirect edges (indirect_edges.go), its breaks as the run records them
// (brkKey, the breaks at a node first reached), no sub-query dead end.
//
// A run's answer is the union of its facts' answers only where a fact's expansion is the same in every run that
// reaches it. Three things of the engine make it depend on the run: a fact's indirect edges resolved by its entry's
// entered sites (the sites the run reached: a pending fact, wholeLog.pend), a read carried into a callee (an entry's
// facts would then depend on which read entered it) and the question's scope or narrowing (a stop that is no break).
// A question with a carried read, a stop rule, a scope or a narrowing is refused (wholeTab); a start set whose facts
// reach a pending fact has no answer here (wholeAns.pend): its own run answers it.

// wholeLog is what a whole tabulation's facts state: per fact, its breaks' least open part outside the rule breaks
// (rule classifies a break), the nodes of its rule breaks, and whether its indirect edges were its entry's sites'.
type wholeLog struct {
	rule  func(ResBreak) bool
	open  map[uint32]openPart
	ruled map[uint32][]uint32
	pend  map[uint32]bool
}

// wholeAns is what the facts reachable from a fact of a whole tabulation state.
type wholeAns struct {
	open  openPart
	ruled *nameSet // the rule breaks' nodes
	pend  bool
}

// broke records break b at fact id.
func (w *wholeLog) broke(id uint32, b ResBreak) {
	if w.rule(b) {
		if !slices.Contains(w.ruled[id], b.At) {
			w.ruled[id] = append(w.ruled[id], b.At)
		}
		return
	}
	o := w.open[id]
	o.add(model.CompletenessOpen, b.Reason, kindOfBreak(b))
	w.open[id] = o
}

// component is the answer of one strongly connected component of lg's facts (its successors outside it answered).
func (w *wholeLog) component(lg *subLog, members []uint32) wholeAns {
	var a wholeAns
	owned := false
	add := func(m map[uint32]bool, set *nameSet) {
		if len(m) == 0 {
			return
		}
		if a.ruled == nil && set != nil {
			a.ruled = set
			return
		}
		if a.ruled != nil && a.ruled == set {
			return
		}
		if !owned {
			cp := &nameSet{m: make(map[uint32]bool, len(m))}
			if a.ruled != nil {
				for n := range a.ruled.m {
					cp.m[n] = true
				}
				lg.copied += int64(len(a.ruled.m))
			}
			a.ruled, owned = cp, true
		}
		for n := range m {
			a.ruled.m[n] = true
		}
		lg.copied += int64(len(m))
	}
	merge := func(o openPart) {
		if o.open {
			a.open.add(model.CompletenessOpen, o.reason, o.kind)
		}
	}
	for _, x := range members {
		merge(w.open[x])
		a.pend = a.pend || w.pend[x]
		if rs := w.ruled[x]; len(rs) > 0 {
			m := make(map[uint32]bool, len(rs))
			for _, n := range rs {
				m[n] = true
			}
			add(m, nil)
		}
		for _, s := range lg.facts[x].out {
			if sa := lg.facts[s].ans; sa != nil {
				merge(sa.whole.open)
				a.pend = a.pend || sa.whole.pend
				if sa.whole.ruled != nil {
					add(sa.whole.ruled.m, sa.whole.ruled)
				}
			}
		}
	}
	return a
}

// wholeTab tabulates question d from every start set of starts at once (wholeLog: rule classifies its breaks) and
// returns each start set's answer, in order, and the tabulation's work. Past fuse (nil: none) it ends with a
// capacity.FuseError.
func (gr *Graph) wholeTab(ctx context.Context, d *Desc, starts [][]uint32, rule func(ResBreak) bool, fuse *capacity.Limit) (answers []wholeAns, facts []int64, work int64, err error) {
	if len(d.Scope.Packages)+len(d.Scope.Files)+len(d.Scope.Functions) > 0 || len(d.Narrow.Vias)+len(d.Narrow.Kinds) > 0 || d.Narrow.Where != nil ||
		d.Barrier != nil || len(d.Sinks) > 0 {
		return nil, nil, 0, fmt.Errorf("memgraph: question %s is scoped, narrowed, barred or asks sinks: its runs are not one tabulation", d.Name)
	}
	for i := range d.Rules {
		if d.Rules[i].Carry || d.Rules[i].Stop {
			return nil, nil, 0, fmt.Errorf("memgraph: question %s carries a read or stops: its runs are not one tabulation", d.Name)
		}
	}
	lg, err := newSubLog(d, tabWhole)
	if err != nil {
		return nil, nil, 0, err
	}
	lg.whole = &wholeLog{rule: rule, open: map[uint32]openPart{}, ruled: map[uint32][]uint32{}, pend: map[uint32]bool{}}
	r := gr.newRun(d)
	r.ctx, r.log, r.fuse = ctx, lg, fuse
	var all []uint32
	for _, ss := range starts {
		all = append(all, ss...)
	}
	r.gateBasic = !d.Content && gr.composite(all)
	ids := make([][]uint32, len(starts))
	facts = make([]int64, len(starts)) // per start group the facts its expansion made first (shared ones count once)
	for i, ss := range starts {
		before := len(lg.facts)
		for _, s := range ss {
			if int(s) >= len(gr.Kinds) {
				return nil, nil, 0, fmt.Errorf("memgraph: start node %d of %d", s, len(gr.Kinds))
			}
			lg.src = noFact
			r.carry = r.startObject(s) // as a run from s alone
			r.propagate(rootEntry, s, 0, noRead)
			ids[i] = append(ids[i], lg.ids[factKey{rootEntry, s, 0, noRead, r.carry}])
			r.carry = noObj
		}
		// each group to its end in turn: the tabulation is the same in any order, and what a group adds is its own
		if _, err := r.loop(ctx); err != nil {
			return nil, nil, 0, fmt.Errorf("memgraph: the tabulation of %s: %w", d.Name, err)
		}
		facts[i] = int64(len(lg.facts) - before)
	}
	out := make([]wholeAns, len(starts))
	for i := range starts {
		var a wholeAns
		set := map[uint32]bool{}
		for _, id := range ids[i] {
			fa := lg.answer(id).whole
			if fa.open.open {
				a.open.add(model.CompletenessOpen, fa.open.reason, fa.open.kind)
			}
			a.pend = a.pend || fa.pend
			if fa.ruled != nil {
				for n := range fa.ruled.m {
					set[n] = true
				}
				lg.copied += int64(len(fa.ruled.m))
			}
		}
		a.ruled = &nameSet{m: set}
		out[i] = a
	}
	return out, facts, r.work(), nil
}
