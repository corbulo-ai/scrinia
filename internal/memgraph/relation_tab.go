package memgraph

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// A relation's tabulation (tabRelation): one question asked from many starts as one tabulation (subLog: each fact's
// edges recorded, a fact's answer the union over the facts it reaches), so a callee entered from many starts is
// expanded once for all of them. At every branch the engine takes the question's own (demand) behaviour; per fact the
// log records the rows a demand run records where it expands that fact: each end with its text, each break with its
// node, kind and reason. A start's rows are its root fact's answer.
//
// A start's answer is its demand run's only where every fact it reaches expands as in that run. The engine makes three
// things depend on the run (wholetab.go): the question's scope, narrowing and stops at ends or past its starts
// (refused: relationTabulates), a fact whose indirect edges are its entry's entered sites (pending), a read carried
// into a callee (carriedPush) and a member path subsumed by a fact or an entry made first (subsumed, entrySubsumed,
// memmember.go), which in one tabulation may be another start's. A fact that is pending, that pushes a carried read, or
// that reaches a place where a subsuming fact or entry exists in the tabulation, is tainted; a start whose answer
// reaches a taint is answered by its own demand run (Relation, counted).

// relItem is one row's content: an end (node, its end text) or a break (node, kind, reason).
type relItem struct {
	brk    bool
	node   uint32
	text   string
	reason model.Reason
}

// subsumerCheck is a reach whose read had subsumers: the fact it was reached from (noFact: a start's own reach, of
// start node start), and the subsuming facts (or entries) whose existence in the tabulation would make the reach
// another run's.
type subsumerCheck struct {
	fact    uint32
	start   uint32
	facts   []factKey
	entries []entryKey
}

// relLog is what a relation's tabulation's facts state.
type relLog struct {
	ids    map[relItem]uint32
	items  []relItem
	at     map[uint32][]uint32 // fact → its items
	taint  map[uint32]bool     // facts whose expansion may be another run's
	checks []subsumerCheck
	last   uint32 // the fact the last reach logged
}

func newRelLog() *relLog {
	return &relLog{ids: map[relItem]uint32{}, at: map[uint32][]uint32{}, taint: map[uint32]bool{}, last: noFact}
}

// add records item it at fact id.
func (rl *relLog) add(id uint32, it relItem) {
	x, ok := rl.ids[it]
	if !ok {
		x = uint32(len(rl.items))
		rl.ids[it] = x
		rl.items = append(rl.items, it)
	}
	if !slices.Contains(rl.at[id], x) {
		rl.at[id] = append(rl.at[id], x)
	}
}

// reached notes the fact the last reach logged (a start's root fact, read after its propagate).
func (rl *relLog) reached(id uint32) { rl.last = id }

// checkSubsumers records the subsuming facts a reach (e, n, lane, read) could be subsumed by (subsumed).
func (rl *relLog) checkSubsumers(r *run, e entryKey, n uint32, lane uint8, read uint32) {
	if r.d.Direction == query.Backward {
		return // its demand run subsumes none either (ownPaths)
	}
	var ks []factKey
	for _, id := range r.subsumers(n, read) {
		if id != read {
			ks = append(ks, factKey{e, n, lane, id, r.carry})
		}
	}
	if len(ks) > 0 {
		rl.checks = append(rl.checks, subsumerCheck{fact: r.log.src, start: n, facts: ks})
	}
}

// checkEntrySubsumers records the entries a push into m in lane carrying read could be subsumed by (entrySubsumed).
func (rl *relLog) checkEntrySubsumers(r *run, m uint32, lane uint8, read uint32) {
	if r.d.Direction == query.Backward {
		return
	}
	var ks []entryKey
	for _, id := range r.subsumers(m, read) {
		if id == read {
			continue
		}
		cell := uint32(0)
		if id != noRead {
			cell = id
		}
		ks = append(ks, entryKey{node: m, lane: lane, cell: cell, obj: r.carry})
	}
	if len(ks) > 0 {
		rl.checks = append(rl.checks, subsumerCheck{fact: r.log.src, entries: ks})
	}
}

// settle taints the facts of every check whose subsuming fact or entry the tabulation made (r's facts and entries,
// its loop done; starts: each start node's root fact): a start reaching such a fact may have its read subsumed by
// another start's fact.
func (rl *relLog) settle(r *run, starts map[uint32]uint32) {
	for _, c := range rl.checks {
		made := slices.ContainsFunc(c.facts, func(k factKey) bool { _, ok := r.log.ids[k]; return ok }) ||
			slices.ContainsFunc(c.entries, func(k entryKey) bool { _, ok := r.inc[k]; return ok })
		if !made {
			continue
		}
		if c.fact == noFact {
			if id, ok := starts[c.start]; ok {
				rl.taint[id] = true // a start's own reach: its root fact
			}
			continue
		}
		rl.taint[c.fact] = true
	}
	rl.checks = nil
}

// relAns is what the facts reachable from a fact of a relation's tabulation state: its items (shared read-only by
// every answer that has exactly them) and whether a taint is reachable.
type relAns struct {
	items *nameSet
	taint bool
}

// component is the answer of one strongly connected component of lg's facts (its successors outside it answered).
func (rl *relLog) component(lg *subLog, members []uint32) relAns {
	var a relAns
	owned := false
	add := func(m map[uint32]bool, set *nameSet) {
		if len(m) == 0 {
			return
		}
		if a.items == nil && set != nil {
			a.items = set
			return
		}
		if a.items != nil && a.items == set {
			return
		}
		if !owned {
			cp := &nameSet{m: make(map[uint32]bool, len(m))}
			if a.items != nil {
				for x := range a.items.m {
					cp.m[x] = true
				}
				lg.copied += int64(len(a.items.m))
			}
			a.items, owned = cp, true
		}
		for x := range m {
			a.items.m[x] = true
		}
		lg.copied += int64(len(m))
	}
	for _, x := range members {
		a.taint = a.taint || rl.taint[x]
		if its := rl.at[x]; len(its) > 0 {
			m := make(map[uint32]bool, len(its))
			for _, i := range its {
				m[i] = true
			}
			add(m, nil)
		}
		for _, s := range lg.facts[x].out {
			if sa := lg.facts[s].ans; sa != nil {
				a.taint = a.taint || sa.rel.taint
				if sa.rel.items != nil {
					add(sa.rel.items.m, sa.rel.items)
				}
			}
		}
	}
	if owned {
		lg.namedBytes += nameSetBytes(len(a.items.m))
	}
	return a
}

// relationTabulates reports whether question d's runs from many starts can be one tabulation: no scope, no
// narrowing or barrier (a stop that is no break), no sinks, no stop at ends, past the starts or at a break (the demand run's own, which a tabulation
// never takes), no routes. A rule's stop records its ends at the fact taking it, as the demand run does; a read a rule
// carries into a callee taints the fact pushing it (carriedPush).
func relationTabulates(d *Desc) bool {
	if len(d.Scope.Packages)+len(d.Scope.Files)+len(d.Scope.Functions) > 0 || len(d.Narrow.Vias)+len(d.Narrow.Kinds) > 0 || d.Narrow.Where != nil ||
		d.Barrier != nil || len(d.Sinks) > 0 {
		return false // a barrier is a stop that is no break, as a narrowing is; sinks stop the run
	}
	return len(d.StopUnlessEnds) == 0 && !d.StopPastStarts && !d.StopAtBreak && !d.routes()
}

// carriedPush taints the fact pushing into a callee with read when the read is carried (a node, no cell): the
// callee's entry does not tell its reads apart (entryKey), so its summary returns to every site entering it what any
// entering read found, and in one tabulation those may be another start's.
func (rl *relLog) carriedPush(r *run, read uint32) {
	if read != noRead && read&cellBit == 0 {
		rl.taint[r.log.src] = true
	}
}

// relationPart is one partition of a relation's tabulation: a run of its own over a run of consecutive starts, its
// facts charged to the unit as they grow (meter: RelationTabulationCost of its fact table, and what its facts hold
// beside it by its shape, tab_charge.go) and returned when the partition's rows are read (release).
type relationPart struct {
	lg     *subLog
	r      *run
	root   map[uint32]uint32 // start → its root fact
	starts []uint32          // its starts, in the order it ran them
	asked  time.Time         // when it opened (Graph.questionStart)
	// subBase is the facts its run's share of sub-query tabulations held when it opened (a relation's share holds
	// earlier partitions' and runs' facts)
	subBase int64
	// heapAt is the live heap after a collection when it opened, read only for a measurement (MeasureRelations)
	heapAt int64
}

// relationMeasure, when set (MeasureRelations), is told each relation partition's question, facts and the live heap
// it held at its close over what was live when it opened, both read after a forced collection, its rows left out.
var relationMeasure func(query string, facts, liveBytes int64)

// MeasureRelations makes every later relation partition force a collection at its open and close and report what it
// held (relationMeasure): the measurement capacity's relation bytes per fact are derived from. A measurement
// sets it once before running; nil: none.
func MeasureRelations(fn func(query string, facts, liveBytes int64)) { relationMeasure = fn }

// relationStats are what a relation's tabulations did: the partitions they ran and the facts they expanded.
type relationStats struct {
	partitions int64
	expanded   int64
	subFacts   int64 // the facts its partitions' sub-query tabulations held
	// charged is the most one partition was charged (its tabulation and its sub-query tabulations), heapPeak the live
	// heap at the most a meter of it was charged
	charged, heapPeak int64
}

// relationTab tabulates question d from every start of starts (in the order given: condensation order, Relation), in
// partitions: a run follows composite values only when composite, as a demand run from each of them does (typegate.go).
// A partition takes starts in turn, each run to its end, until what it holds costs partBytes or more (its meter's
// cost); its starts' rows are then read and its tabulation released, what it was charged returned
// to the unit (Graph.UseCharge), so what the relation holds at once is one partition's facts, never the whole
// program's. A start alone costing more than partBytes is a partition of its own. The partitions' sub-query
// tabulations are share's, which outlives them: a sub-query's facts are the sub-query's alone (SubShare), so a share
// per partition remade them once per partition. Each start's rows go to sink as its partition closes, the start then
// answered; a start whose answer reaches a taint is not.
func (gr *Graph) relationTab(ctx context.Context, d *Desc, starts []uint32, composite bool, code Code, partBytes int64,
	share *SubShare, st *relationStats, answered map[uint32]bool, sink *rowSink) (err error) {
	var p *relationPart
	open := func() error {
		lg, err := newSubLog(d, tabRelation)
		if err != nil {
			return err
		}
		lg.rel = newRelLog()
		r := gr.newRun(d)
		// the partition's sub-query tabulations (a narrowing's callee query) are the relation's share's: tabulated
		// once for every partition, charged to the unit as they grow (RelationConfig.Share)
		r.ctx, r.log, r.share = ctx, lg, share
		r.res.TestCode = code == WithTestCode
		r.gateBasic = !d.Content && composite
		if gr.charge.grow != nil {
			r.meter = &meter{grow: gr.charge.grow, facts: func() int64 { return int64(len(lg.facts)) }, cost: capacity.RelationTabulationCost,
				extra: func() int64 { return lg.namedBytes + relLogBytes(lg.rel) + tabTables(r) }}
		}
		p = &relationPart{lg: lg, r: r, root: map[uint32]uint32{}, asked: gr.questionStart(), subBase: r.share.facts()}
		if relationMeasure != nil {
			runtime.GC() // a measurement (MeasureRelations): the live heap the partition opens with
			p.heapAt = irun.HeapLive()
		}
		return nil
	}
	release := func() error {
		var err error
		if m := p.r.meter; m != nil && m.charged > 0 {
			err = gr.charge.shrink(m.charged)
			m.charged = 0
		}
		p = nil
		return err
	}
	closePart := func() error {
		if relationMeasure != nil {
			runtime.GC() // its rows left out: read after
			relationMeasure(d.Name, int64(len(p.lg.facts)), irun.HeapLive()-p.heapAt)
		}
		p.lg.rel.settle(p.r, p.root)
		for s, id := range p.root {
			a := p.lg.answer(id).rel
			if a.taint {
				continue
			}
			answered[s] = true
			if err := sink.add(p.lg.rel.rows(s, a.items)); err != nil {
				return err
			}
		}

		// the partition is one question of the running unit's profile: its starts, its time and its steps, as a
		// demand run's (askedQuestion)
		gr.askedQuestion(p.asked, d.Name, p.starts, p.r.work())
		var charged int64
		for _, m := range []*meter{p.r.meter, p.r.share.meter} {
			if m != nil {
				charged += m.charged
				st.heapPeak = max(st.heapPeak, m.heapPeak)
			}
		}
		st.charged = max(st.charged, charged)
		st.partitions++
		st.expanded += int64(p.r.res.Expanded)
		st.subFacts += p.r.share.facts() - p.subBase
		return release()
	}
	defer func() {
		if p != nil { // a failed partition returns its charge too
			err = errors.Join(err, release())
		}
	}()
	for _, s := range starts {
		if int(s) >= len(gr.Kinds) {
			return fmt.Errorf("memgraph: start node %d of %d", s, len(gr.Kinds))
		}
		if p == nil {
			if err := open(); err != nil {
				return err
			}
		}
		if _, ok := p.root[s]; ok {
			continue
		}
		p.starts = append(p.starts, s)
		p.lg.src = noFact
		p.r.carry = p.r.startObject(s) // as a run from s alone
		p.r.propagate(rootEntry, s, 0, noRead)
		p.r.carry = noObj
		p.root[s] = p.lg.rel.last
		// each start to its end in turn: what a start adds is its own
		if _, err := p.r.loop(ctx); err != nil {
			return fmt.Errorf("memgraph: the relation tabulation of %s: %w", d.Name, err)
		}
		if capacity.RelationTabulationCost(int64(len(p.lg.facts)))+p.lg.namedBytes+relLogBytes(p.lg.rel)+tabTables(p.r) >= partBytes {
			if err := closePart(); err != nil {
				return err
			}
		}
	}
	if p != nil {
		if err := closePart(); err != nil {
			return err
		}
	}
	return nil
}

// rows are start s's rows of items: per end node one row of its end texts sorted and joined, per break one row.
func (rl *relLog) rows(s uint32, items *nameSet) []RelationRow {
	out := []RelationRow{}
	if items == nil {
		return out
	}
	ends := map[uint32][]string{}
	for x := range items.m {
		it := rl.items[x]
		if it.brk {
			out = append(out, RelationRow{Start: s, Break: true, Node: it.node, Text: it.text, Reason: it.reason})
			continue
		}
		ends[it.node] = append(ends[it.node], it.text)
	}
	for n, ts := range ends {
		slices.Sort(ts)
		out = append(out, RelationRow{Start: s, Node: n, Text: strings.Join(ts, "; ")})
	}
	slices.SortFunc(out, compareRows)
	return slices.CompactFunc(out, func(a, b RelationRow) bool { return compareRows(a, b) == 0 })
}
