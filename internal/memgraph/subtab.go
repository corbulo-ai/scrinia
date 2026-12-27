package memgraph

import (
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A subRun is one sub-query's tabulation within a question: an ordinary run of the sub-query's Desc whose facts,
// callee entries and summaries serve every start the question asks from (the expansion of a fact depends only on
// (entry, node, lane) and the Desc, never on the start). It records each fact's edges (its exploded-supergraph
// edges) and what the fact itself names (ends, breaks), and answers a start by the union over the facts reachable
// from it, memoised per strongly connected component: a value-flow cycle ends in the fact table and in its
// component, with no numeric limit. Callee summaries are kept per entry (node and lane), so a later start never adds
// an edge to an answered fact; logFact fails the question if one ever did, never absorbs it.
type subRun struct {
	r    *run
	at   map[uint32]*SubAnswer // answers by asked node
	from map[uint32]*SubAnswer // answers from a node itself (subFrom)
	// turn, on a view's tabulation (SubShare.view), is held by the one question reading or growing it (take): the
	// view's questions run at once. nil on any other tabulation, which one question at a time asks.
	turn chan struct{}
	// done is a view's tabulation's work as of the last question that held its turn, read without it (workDone)
	done atomic.Int64
	// waiting counts the questions waiting for its turn now
	waiting atomic.Int32
	// share and key are where a view's tabulation is kept, to drop it from there when a question leaves it unfinished
	// (drop)
	share   *SubShare
	key     subShareKey
	dropped atomic.Bool
	// charges are what a view's tabulation was charged, by meter: they end when it is collected (viewTab)
	charges *viewCharges
	// ansBytes are the bytes of the answers at and from hold (subAnswerBytes), charged beside its facts (tab_charge.go)
	ansBytes int64
}

// SubShare holds sub-query tabulations for every question asked with it (RelationConfig.Share, runRec), one per
// sub-query and the code it reads: a tabulation's facts depend only on the sub-query, never on the question asking it (subRun), so a
// caller asking many questions of the same Desc one after another (the network run's parts of each call site's
// argument) expands each fact once rather than once per question. Only a view's share (Shared, viewshare.go) takes
// concurrent questions.
type SubShare struct {
	mu   sync.Mutex // guards tabs and made
	tabs map[subShareKey]*subRun
	// made counts the tabulations the share made
	made int
	// view is set on a view's share (newViewShare): concurrent questions ask it, each tabulation answering one of them
	// at a time (subRun.turn), each charged as it grows to the meter of the question growing it (subRun.charges)
	view bool
	// meter charges the share's tabulations as they grow (NewChargedSubShare; nil: uncharged): they outlive every
	// question asking them
	meter *meter
}

type subShareKey struct {
	q           *SubQuery
	test, every bool // the run's TestCode and everyCandidate, which the tabulation reads
}

// facts is how many facts the share's tabulations hold.
func (sh *SubShare) facts() int64 {
	var n int64
	for _, t := range sh.tabs {
		n += int64(len(t.r.log.facts))
	}
	return n
}

// besideFacts are the bytes the share's tabulations hold beside their facts' cost (subRun.heldBesideFacts).
func (sh *SubShare) besideFacts() int64 {
	var n int64
	for _, t := range sh.tabs {
		n += t.heldBesideFacts()
	}
	return n
}

// nameSetBytes is the heap a set of n names an answer owns holds: its record and its map.
func nameSetBytes(n int) int64 {
	return capacity.SizeOf[nameSet]() + capacity.MapBytes(n, capacity.SlotOf[uint32, bool]())
}

// NewSubShare is an empty share.
func NewSubShare() *SubShare { return &SubShare{tabs: map[subShareKey]*subRun{}} }

// NewChargedSubShare is an empty share whose tabulations grow asks for as they grow (capacity.TabulationCost of their
// facts, and what they hold beside: tab_charge.go): the run they serve holds them for as long as it runs, beside its
// generation.
func NewChargedSubShare(grow func(n int64) error) *SubShare {
	sh := NewSubShare()
	sh.meter = &meter{grow: grow, facts: sh.facts, extra: sh.besideFacts}
	return sh
}

// takeDefects states, in question r, the index-defect breaks answer a of sub-query tabulation s reaches that r has
// not stated: a sub-query's dead end decides what the question steps (a narrowing, a predicate), so the answer
// carries it. Those an answer reaches are the ones met expanding the facts it is the union of, which a question with
// a tabulation of its own met while answering it: a shared tabulation states the same ones.
//
// The defects an answer reaches are found by following its components' links to the components after them that
// reach any (subAns.defectNext), each component at most once per question and sub-query: a component visited before
// has had every defect it reaches stated, so the defects a question states cost the components it reaches, never the
// answers it asks times the defects there are.
//
// In a relation's tabulation a question is each start, and a start's answer is the union over the facts it reaches
// (relation_tab.go): the defects are stated at every fact asking the answer, so each start reaching that fact states
// them, as its demand run does. Stated once per run, the first fact asking took them and every other start reaching
// the answer through another fact went without (a large project's sync: 9,395 event rows' first reason).
func (r *run) takeDefects(q *SubQuery, s *subRun, a *SubAnswer) {
	if len(a.defectFrom) == 0 {
		return
	}
	if r.relationTabulation() {
		found, ok := r.relDefects[a]
		if !ok {
			found = answerDefects(a)
			if r.relDefects == nil {
				r.relDefects = map[*SubAnswer][]uint32{}
			}
			r.relDefects[a] = found
		}
		for _, i := range found {
			b := s.r.log.defects[i]
			b.Detail = "in sub-query " + q.Desc.Name + ": " + b.Detail
			r.brkKey("", b) // at the fact being expanded (relLog.add: once per fact)
		}
		return
	}
	if r.defectsSeen == nil {
		r.defectsSeen = map[*SubQuery]map[*subAns]bool{}
	}
	seen := r.defectsSeen[q]
	if seen == nil {
		seen = map[*subAns]bool{}
		r.defectsSeen[q] = seen
	}
	var found []uint32
	stack := append([]*subAns(nil), a.defectFrom...)
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[c] {
			continue
		}
		seen[c] = true
		found = append(found, c.defects...)
		stack = append(stack, c.defectNext...)
	}
	if len(found) == 0 {
		return
	}
	if r.defectsTaken == nil {
		r.defectsTaken = map[*SubQuery]map[uint32]bool{}
	}
	taken := r.defectsTaken[q]
	if taken == nil {
		taken = map[uint32]bool{}
		r.defectsTaken[q] = taken
	}
	slices.Sort(found) // the tabulation's order (subLog.defects)
	for _, i := range found {
		if taken[i] {
			continue
		}
		taken[i] = true
		b := s.r.log.defects[i]
		b.Detail = "in sub-query " + q.Desc.Name + ": " + b.Detail
		r.brkKey("", b)
	}
}

// answerDefects are the index-defect breaks answer a reaches (indexes of its tabulation's subLog.defects), sorted
// and each once: its components' own and those of the components after them (subAns.defectNext).
func answerDefects(a *SubAnswer) []uint32 {
	seen := map[*subAns]bool{}
	var found []uint32
	stack := append([]*subAns(nil), a.defectFrom...)
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[c] {
			continue
		}
		seen[c] = true
		found = append(found, c.defects...)
		stack = append(stack, c.defectNext...)
	}
	slices.Sort(found)
	return slices.Compact(found)
}

// subLog is a sub-query tabulation's record of its facts.
type subLog struct {
	mode  tabMode // what the tabulation is: a sub-query's, or a whole question's (wholeTab)
	ids   map[factKey]uint32
	facts []subFact
	bit   map[string]uint64 // end name → its bit in subFact.ends
	names []string          // by bit
	src   uint32            // the fact whose edges are being found (noFact: a start)
	clock uint32            // Tarjan's visiting order across answers (0: not visited)
	// copied counts the set members the answers copied (run.work)
	copied int64
	// namedBytes are the bytes of the sets its answers own (a component's names, or a relation's items, merged from
	// more than one set: nameSetBytes): charged beside its facts' cost, which holds none of them (meter)
	namedBytes int64
	// whole is set on a whole question's tabulation (wholeTab): nil on a sub-query's
	whole *wholeLog
	// rel is set on a relation's tabulation (relationTab)
	rel *relLog
	// defects are the index-defect breaks (no_stored_hop: a node no stored hop leaves that is no origin) the
	// tabulation met, in order, each once by node: the question asking the sub-query states them (takeDefects)
	defects  []ResBreak
	defectAt map[uint32]uint32 // node → its index in defects
}

// defect records index-defect break b of the tabulation, once per node, and returns its index in defects.
func (lg *subLog) defect(b ResBreak) uint32 {
	if lg.defectAt == nil {
		lg.defectAt = map[uint32]uint32{}
	}
	i, ok := lg.defectAt[b.At]
	if !ok {
		i = uint32(len(lg.defects))
		lg.defectAt[b.At] = i
		lg.defects = append(lg.defects, b)
	}
	return i
}

const noFact = ^uint32(0)

// subFact is one fact of a sub-query tabulation.
type subFact struct {
	out      []uint32     // facts it leads to (dropped once its answer is known)
	ends     uint64       // end names it names (bits of subLog.bit)
	named    []uint32     // callables its function-value ends create, those values, and the calls its ends name
	defects  []uint32     // the index-defect breaks at it (indexes of subLog.defects)
	brk      bool         // a break at it
	why      model.Reason // the least reason of its breaks
	kind     brkKind      // the least of its breaks by kind, then reason
	idx, low uint32       // Tarjan
	onStack  bool
	ans      *subAns // the answer from this fact: set with its component's, never changed after
}

// subAns is the union of what the facts reachable from a fact name.
type subAns struct {
	ends  uint64
	brk   bool
	why   model.Reason // the least reason of the breaks reachable
	kind  brkKind      // the least of the breaks reachable by kind, then reason
	named *nameSet
	// defects are the index-defect breaks at the component's own facts (indexes of subLog.defects) and defectNext the
	// components after it that reach any: the defects reachable are those of every component defectNext leads to,
	// found only when a question takes them (takeDefects), never copied into each answer
	defects    []uint32
	defectNext []*subAns
	whole      wholeAns // a whole question's tabulation's (wholetab.go)
	rel        relAns   // a relation's tabulation's (relation_tab.go)
}

// nameSet is a set of callables shared read-only by every answer that has exactly it.
type nameSet struct{ m map[uint32]bool }

// subRunOf is the question's tabulation of q, made on first use. A sub-query whose expansion would depend on its
// start (one that asks a sub-query of its own) is refused: its facts could not be shared.
func (r *run) subRunOf(q *SubQuery) (*subRun, error) {
	if s := r.subs[q]; s != nil {
		return s, nil
	}
	key := subShareKey{q: q, test: r.res.TestCode, every: r.everyCandidate}
	if r.share != nil {
		r.share.mu.Lock()
		defer r.share.mu.Unlock()
		if s := r.share.tabs[key]; s != nil {
			if r.subs == nil {
				r.subs = map[*SubQuery]*subRun{}
			}
			if r.subBase == nil {
				r.subBase = map[*SubQuery]int64{}
			}
			r.subs[q] = s
			r.subBase[q] = s.workDone()
			return s, nil
		}
	}
	d := q.Desc
	if descAsksSub(d) {
		return nil, fmt.Errorf("memgraph: sub-query %s asks a sub-query (Narrow or Sub) of its own", d.Name)
	}
	lg, err := newSubLog(d, tabSub)
	if err != nil {
		return nil, err
	}
	sr := r.gr.newRun(d)
	sr.stored, sr.objects = false, false // the sub-query's own answers: the callee query's among them (narrowed's old path)
	sr.res.TestCode = r.res.TestCode     // a sub-query reads the code its question reads
	sr.everyCandidate = r.everyCandidate
	sr.log = lg
	sr.storedCallers = q.StoredCallers
	s := &subRun{r: sr, at: map[uint32]*SubAnswer{}, from: map[uint32]*SubAnswer{}}
	if r.share != nil {
		sr.meter = r.share.meter // the share's charge grows with each of its tabulations
		if r.share.view {
			r.share.viewTab(s, key)
		}
		r.share.tabs[key] = s
		r.share.made++
	}
	if r.subs == nil {
		r.subs = map[*SubQuery]*subRun{}
	}
	r.subs[q] = s
	return s, nil
}

// end names node n with end name at the fact being expanded, and the callables it creates when it is a function
// value.
func (lg *subLog) end(gr *Graph, n uint32, name string) {
	f := &lg.facts[lg.src]
	b := uint64(1) << lg.bit[name]
	if f.ends&b != 0 {
		return
	}
	f.ends |= b
	if lg.mode != tabSub {
		return // a whole question's or a relation's tabulation answers by its own records: an end names nothing more (run.end)
	}
	if gr.Kinds[n] == KindValue && (gr.Op[n] == model.OpClosure || gr.Op[n] == model.OpFuncRef) {
		made := false
		gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
			if t := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 {
				made = true
				if gr.Fn(t) {
					f.named = append(f.named, t)
				}
			}
		})
		if made {
			f.named = append(f.named, n) // the value itself: how it binds a call (its form) is read from it
		}
		gr.creationTargets(n, func(_ uint32, open bool) {
			if open {
				// an interface method value over an open candidate set: the value is known, what it runs is not
				f.brk, f.why, f.kind = true, leastReason(f.why, model.ReasonOpenDispatch), f.kind.least(brkKind{"open_dispatch", model.ReasonOpenDispatch})
			}
		})
	}
	f.named = gr.endSites(n, name, f.named)
}

// src is the fact whose edges are being found, in a sub-query's tabulation.
func (r *run) src() uint32 {
	switch {
	case r.tabulating():
		return r.log.src
	case r.fg != nil:
		return r.fg.cur
	}
	return noFact
}

func (r *run) setSrc(id uint32) {
	switch {
	case r.tabulating():
		r.log.src = id
	case r.fg != nil:
		r.fg.cur = id
	}
}

// fail stops the run with err (the first one).
func (r *run) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// answer is the union of what the facts reachable from fact v name: Tarjan's strongly connected components,
// iterative, each component's answer written to all its facts once its successors' are known.
func (lg *subLog) answer(v uint32) *subAns {
	if a := lg.facts[v].ans; a != nil {
		return a
	}
	type frame struct{ v, next uint32 }
	var stack []uint32
	call := []frame{{v: v}}
	visit := func(x uint32) {
		lg.clock++
		f := &lg.facts[x]
		f.idx, f.low, f.onStack = lg.clock, lg.clock, true
		stack = append(stack, x)
	}
	visit(v)
	for len(call) > 0 {
		top := &call[len(call)-1]
		f := &lg.facts[top.v]
		if int(top.next) < len(f.out) {
			w := f.out[top.next]
			top.next++
			fw := &lg.facts[w]
			switch {
			case fw.ans != nil:
			case fw.idx == 0:
				visit(w)
				call = append(call, frame{v: w})
			case fw.onStack:
				f.low = min(f.low, fw.idx)
			}
			continue
		}
		x := top.v
		call = call[:len(call)-1]
		if len(call) > 0 {
			p := &lg.facts[call[len(call)-1].v]
			p.low = min(p.low, f.low)
		}
		if f.low != f.idx {
			continue
		}
		i := len(stack) - 1
		for stack[i] != x {
			i--
		}
		lg.component(stack[i:])
		stack = stack[:i]
	}
	return lg.facts[v].ans
}

// component writes the answer of one strongly connected component (its successors outside it are answered).
func (lg *subLog) component(members []uint32) {
	a := &subAns{}
	owned := false
	add := func(m map[uint32]bool, set *nameSet) {
		if len(m) == 0 {
			return
		}
		if a.named == nil && set != nil {
			a.named = set
			return
		}
		if a.named != nil && a.named == set {
			return
		}
		if !owned {
			cp := &nameSet{m: make(map[uint32]bool, len(m))}
			if a.named != nil {
				for c := range a.named.m {
					cp.m[c] = true
				}
				lg.copied += int64(len(a.named.m))
			}
			a.named, owned = cp, true
		}
		for c := range m {
			a.named.m[c] = true
		}
		lg.copied += int64(len(m))
	}
	var next map[*subAns]bool
	for _, x := range members {
		f := &lg.facts[x]
		f.onStack = false
		a.defects = append(a.defects, f.defects...)
		a.ends |= f.ends
		a.brk = a.brk || f.brk
		a.why = leastReason(a.why, f.why)
		a.kind = a.kind.least(f.kind)
		if len(f.named) > 0 {
			m := make(map[uint32]bool, len(f.named))
			for _, c := range f.named {
				m[c] = true
			}
			add(m, nil)
		}
		for _, w := range f.out {
			s := lg.facts[w].ans
			if s == nil {
				continue
			}
			a.ends |= s.ends
			a.brk = a.brk || s.brk
			a.why = leastReason(a.why, s.why)
			a.kind = a.kind.least(s.kind)
			if s.named != nil {
				add(s.named.m, s.named)
			}
			if s != a && s.reachesDefect() && !next[s] {
				if next == nil {
					next = map[*subAns]bool{}
				}
				next[s] = true
				a.defectNext = append(a.defectNext, s)
			}
		}
	}
	if owned {
		lg.namedBytes += nameSetBytes(len(a.named.m))
	}
	switch lg.mode {
	case tabWhole:
		a.whole = lg.whole.component(lg, members)
	case tabRelation:
		a.rel = lg.rel.component(lg, members)
	case tabSub:
	}
	for _, x := range members {
		f := &lg.facts[x]
		f.ans, f.out, f.named = a, nil, nil
	}
}

// end names node n with end name: the Result's ends, or, in a sub-query's tabulation, the current fact's.
func (r *run) end(n uint32, er *EndRule) {
	if r.tabulating() {
		if r.relationTabulation() {
			r.log.rel.add(r.log.src, relItem{node: n, text: er.Name})
		}
		r.log.end(r.gr, n, er.Name)
		return
	}
	if r.fg != nil {
		r.fg.end(n, er.Name)
	}
	if r.routes != nil {
		r.routes.end(n)
	}
	r.res.Ends[n] = appendOnce(r.res.Ends[n], er.Name)
	for _, a := range er.States {
		r.endAttr(n, query.Attr{Name: er.Name + "." + a.Name, Value: a.Value})
	}
	for _, c := range er.Carry {
		names := map[uint32]string{}
		for k, v := range c.Held.Vocab() {
			names[v] = k
		}
		for i := range er.When.Attrs {
			if ap := &er.When.Attrs[i]; ap.Attr == c.Held {
				c.Held.Each(r.gr, n, func(v uint32) {
					if slices.Contains(ap.Vals, v) {
						r.endAttr(n, query.Attr{Name: er.Name + "." + c.As, Value: names[v]})
					}
				})
			}
		}
	}
}

// endAttr adds a typed attribute of an end at n, once.
func (r *run) endAttr(n uint32, a query.Attr) {
	if r.res.EndAttrs == nil {
		r.res.EndAttrs = map[uint32][]query.Attr{}
	}
	if !slices.Contains(r.res.EndAttrs[n], a) {
		r.res.EndAttrs[n] = append(r.res.EndAttrs[n], a)
	}
}

// holdsEdgeTo is HoldsEdge with the predicates that read the question: the edge's Narrow sub-query.
func (r *run) holdsEdgeTo(a *Adj, p *EdgePred, k, from uint32) bool {
	r.openRefused = false
	if !a.HoldsEdge(p, k) {
		return false
	}
	if holds, ok := r.objectEdge(a, k); ok {
		return holds // the object the fact follows decides the candidate (objects.go)
	}
	if p.Narrow != nil && a.Kind[k] != model.EdgeKStatic && r.storedOnly() && !candidateRuns(a, k, r.candidateCode()) {
		return true // a candidate the question's code does not run: left out as a step (candidateLeftOut), not decided here
	}
	if p.Narrow != nil && a.Kind[k] != model.EdgeKStatic {
		ok := r.narrowed(a.Kind[k], a.Slot[k], from, a.To[k])
		if ok && p.Narrow.ByName {
			r.res.ByName[a.To[k]] = true // the edge was taken because a name matched
		}
		return ok
	}
	return true
}

// pops replays summary Pop fact pa for the site ent entered by: every Pop rule's edge from it through that site, taken
// as expand takes it from the fact (popTo), its checks, stop, carried read and narrowing included.
func (r *run) pops(pa popAt, ent incoming) {
	gr, p := r.gr, pa.node
	// the Pop fact's object and read decide its edges (objects.go objectArgEdge), and it leaves through a site its
	// entry was entered by
	obj, read, matched := r.factObj, r.factRead, r.matchedPop
	r.factObj, r.factRead, r.matchedPop = pa.obj, pa.read, true
	defer func() { r.factObj, r.factRead, r.matchedPop = obj, read, matched }()
	for i := range r.d.Rules {
		ru := &r.d.Rules[i]
		if ru.Label != Pop || !in(ru.InLanes, pa.lane) || ru.Context == StartContext || !r.holds(&ru.From, p) { // a summary is under an entry
			continue
		}
		lane := pa.lane
		if ru.SetsLane {
			lane = ru.Lane
		}
		if ru.Through != nil {
			// through a hub: the first hop names the candidate, the second the site (Rule.Through)
			r.throughEdges(ru, p, func(a *Adj, k uint32, b *Adj, j uint32) {
				r.res.Scanned++
				m := b.To[j]
				row := r.throughRow(ru, b, j, a, k)
				if b.Slot[j] == ent.site && r.holds(&ru.To, m) && in(r.d.NodeKinds, gr.Kinds[m]) &&
					r.mask.edge(p, m, row, 0, row.rev) && !r.leftOut(p, m, ru.Via) &&
					!r.candidateLeftOut(p, m, a, k, ru.Via) {
					r.popTo(ru, b, j, pa, m, lane, ent, &hubHop{a, k})
				}
			})
			continue
		}
		take := func(a *Adj, k uint32) {
			r.res.Scanned++
			if m := a.To[k]; a.Slot[k] == ent.site && r.holdsEdgeTo(a, &ru.Edge, k, p) && r.holds(&ru.To, m) &&
				in(r.d.NodeKinds, gr.Kinds[m]) && r.mask.edge(p, m, a, k, r.against(a)) && !r.leftOut(p, m, ru.Via) &&
				!r.candidateLeftOut(p, m, a, k, ru.Via) {
				r.popTo(ru, a, k, pa, m, lane, ent, nil)
			}
		}
		a := gr.adj(ru.Adj)
		r.edgesAtSlot(a, p, ru.Fam, ent.site, take) // the edges of the site that entered (a replay per site takes its own)
		r.eachMadeAt(ru.Adj, fact{entry: rootEntry, node: p, lane: pa.lane, read: pa.read}, ru.Fam, ent.site, take)
	}
}

// reachesDefect reports whether an index-defect break is reachable from the component a answers.
func (a *subAns) reachesDefect() bool { return len(a.defects) > 0 || len(a.defectNext) > 0 }
