package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A SubQuery is a question asked from the nodes one hop from a node (Hop), whose answer a predicate reads: the
// ends it reaches, the callables its function-value ends name, whether it is closed. Dispatch narrowing is one:
// what a dispatch or function-value call can call is read from the origins of its receiver and callee operands.
// A question answers each of its sub-queries in one tabulation of its own (subRun), shared by every node it asks
// the sub-query at; nothing is kept on the graph.
type SubQuery struct {
	Hop  []HasEdge
	Desc *Desc
	// Record is the publication record that answers the sub-query in place of Desc and Hop (recordValueFlow: the
	// value-flow record answers the callee query, flowAnswer); "" for a written one
	Record string
	// ByName: a predicate of the sub-query or its hop reads a name (held_names.go)
	ByName bool
	// StoredCallers: the sub-query's tabulation follows a parameter of a callable an indirect call calls back to the
	// argument each such call passes, the calls being the reach record's stored answer (paramFromCallers): an answer
	// of the node alone, the same whatever entry reached it. A break marked UnlessStoredCallers is not recorded there:
	// the calls are stepped, and the callable's caller set decides (ownerOpen). Without it, a sub-query steps no
	// indirect edge.
	StoredCallers bool
	// reads are the families the sub-query and its hop name (Desc.reads)
	reads readSet
}

// SubAnswer is a sub-query's answer at one node.
type SubAnswer struct {
	Ends  map[string]bool // end names reached
	Named map[uint32]bool // callables a function-value end creates (its creation row's target)
	Made  map[uint32]bool // the function values (FuncRef, Closure) the trajectory ends at that a creation row names
	Sites map[uint32]bool // calls the trajectory names: a call its value reaches as the callee, a library call invoking it
	Broke bool            // some trajectory breaks
	Why   model.Reason    // the least reason of its breaks; InternalFailure (no_stored_hop's) when only dead ends break it
	// BreakKind and BreakWhy are one break's kind and reason: the least of its breaks by kind, then reason;
	// no_stored_hop InternalFailure when only dead ends break it
	BreakKind string
	BreakWhy  model.Reason
	Closed    bool // no break (a dead end is one), and every end a known value (closedEnds)
	// Created are the type keys of the objects the creations the trajectory ends at make (an allocation end's made
	// objects' stored Type); CreatedOnly holds when the answer is closed, every end is such a creation and each of
	// them makes only objects whose type is stored: the value is only objects of those types, made in the program.
	Created     map[model.KeyHash]bool
	CreatedOnly bool
	defectFrom  []*subAns // the answers of its starts that reach an index-defect break (takeDefects)
}

// closedEnds are the ends a narrowed call reads as known: values made in the program, and an entry's input (what
// an entry's caller passes is the entry's input, not an unknown callee).
var closedEnds = map[string]bool{"allocation": true, "function": true, "literal": true, "zero_value": true, "absent_argument": true, "entry_input": true}

// sub is sub-query q's answer at node n, in this question's tabulation of q. A sub-query that fails or is
// cancelled is the question's error.
func (r *run) sub(q *SubQuery, n uint32) (*SubAnswer, error) {
	if calleeQuery(q) {
		r.tell(n)
		r.entryAsked()
		a, _ := r.flowAnswer(n, r.factEntry) // the value-flow record's answer (flow_held.go)
		return a, nil
	}
	s, err := r.subRunOf(q)
	if err != nil {
		return nil, err
	}
	h, err := s.take(r.ctx)
	if err != nil {
		return nil, err
	}
	defer h.leave()
	if s.dropped.Load() {
		return nil, errTabulationDropped
	}
	a, err := r.subAt(q, s, &h, n)
	h.ended = err == nil
	return a, err
}

// subAt is sub; the question holds s's turn (h).
func (r *run) subAt(q *SubQuery, s *subRun, h *hold, n uint32) (*SubAnswer, error) {
	if s.r.err != nil {
		return nil, s.r.err
	}
	if a, ok := s.at[n]; ok {
		r.takeDefects(q, s, a)
		return a, nil
	}
	ans, err := r.answerHeld(q, s, h, q.startsAt(r.gr, n, r.candidateCode()))
	if err != nil {
		return nil, err
	}
	s.at[n] = ans
	s.ansBytes += subAnswerBytes(ans) + 16 // and its entry
	r.takeDefects(q, s, ans)
	return ans, nil
}

// startsAt are the nodes q is asked from at node n: one hop (Hop) from it, over the dispatch candidates code runs.
func (q *SubQuery) startsAt(gr *Graph, n uint32, code Code) []uint32 {
	var starts []uint32
	for i := range q.Hop {
		h := &q.Hop[i]
		gr.eachEdgeOf(h.Adj, h.Fam, &h.Edge, n, func(a *Adj, e uint32) {
			if candidateRuns(a, e, code) && a.HoldsEdge(&h.Edge, e) && gr.Holds(&h.To, a.To[e]) {
				starts = append(starts, a.To[e])
			}
		})
	}
	return starts
}

// answer is q's answer from starts in tabulation s.
func (r *run) answer(q *SubQuery, s *subRun, starts []uint32) (*SubAnswer, error) {
	gr := r.gr
	ans := &SubAnswer{Ends: map[string]bool{}, Named: map[uint32]bool{}, Made: map[uint32]bool{}, Sites: map[uint32]bool{},
		Closed: len(starts) > 0, Created: map[model.KeyHash]bool{}}
	typed := true // every creation end makes only objects of a stored type
	if len(starts) > 0 {
		lg := s.r.log
		ids := make([]uint32, 0, len(starts))
		lg.src = noFact
		for _, st := range starts {
			s.r.propagate(rootEntry, st, 0, noRead)
			ids = append(ids, lg.ids[factKey{rootEntry, st, 0, noRead, noObj}])
		}
		if _, err := s.r.loop(r.ctx); err != nil {
			return nil, fmt.Errorf("memgraph: sub-query %s from nodes %v: %w", q.Desc.Name, starts, err)
		}
		brk := false
		for _, id := range ids {
			a := lg.answer(id)
			brk = brk || a.brk
			ans.Why = leastReason(ans.Why, a.why)
			least := brkKind{ans.BreakKind, ans.BreakWhy}.least(a.kind)
			ans.BreakKind, ans.BreakWhy = least.kind, least.why
			for b, name := range lg.names {
				if a.ends&(1<<b) != 0 {
					ans.Ends[name] = true
				}
			}
			if a.reachesDefect() {
				ans.defectFrom = append(ans.defectFrom, a)
			}
			if a.named != nil {
				lg.copied += int64(len(a.named.m))
				for c := range a.named.m {
					switch {
					case gr.Kinds[c] == KindCallable:
						ans.Named[c] = true
					case gr.Kinds[c] == KindValue && (gr.Op[c] == model.OpClosure || gr.Op[c] == model.OpFuncRef):
						ans.Made[c] = true
					case gr.creation(c):
						ts, ok := gr.createdTypes(c)
						typed = typed && ok
						for _, t := range ts {
							ans.Created[t] = true
						}
					default:
						ans.Sites[c] = true
					}
				}
			}
		}
		if brk && ans.Why == model.ReasonInvalid {
			ans.Why = model.ReasonInternalFailure // only dead ends: no stored hop leaves them (engine.go, expand)
		}
		if brk && ans.BreakKind == "" {
			ans.BreakKind, ans.BreakWhy = "no_stored_hop", model.ReasonInternalFailure
		}
		ans.Closed, ans.Broke = !brk, brk
		for name := range ans.Ends {
			ans.Closed = ans.Closed && closedEnds[name]
		}
		ans.CreatedOnly = ans.Closed && typed && len(ans.Created) > 0 && len(ans.Ends) == 1 && ans.Ends[endAllocation]
	}
	return ans, nil
}

// SubPred is a node predicate over a sub-query's answer at the node.
type SubPred struct {
	Query   *SubQuery
	Ends    []string // the answer reaches an end of one of these names
	Only    []string // every end the answer reaches is of one of these names (none reached holds too)
	Closed  Tri
	Created Tri // the answer is only creations of stored types (SubAnswer.CreatedOnly)
}

func (r *run) holdsSub(p *SubPred, n uint32) (bool, error) {
	a, err := r.sub(p.Query, n)
	if err != nil {
		return false, err
	}
	if !tri(p.Closed, a.Closed) || !tri(p.Created, a.CreatedOnly) {
		return false, nil
	}
	if p.Only != nil {
		for e := range a.Ends {
			if !slices.Contains(p.Only, e) {
				return false, nil
			}
		}
	}
	if len(p.Ends) == 0 {
		return true, nil
	}
	for _, e := range p.Ends {
		if a.Ends[e] {
			return true, nil
		}
	}
	return false, nil
}

// narrowed reports whether the callee of the edge from → to at call site (the end not in the site's callable) is
// one the call can run: a function-value call's rows (kind EdgeKFuncValue) are the callables derive across resolved
// inside the calling function, each one the call runs; an indirect call resolved across functions has
// no stored row (its edges are the question's own, indirect.go). A dispatch call through a node whose candidate set is open (FlagOpenDispatch) runs
// none the reader can name when the sub-query is not closed — the receiver is not known, and an unknown is not every
// candidate: the call's open_dispatch break names them — and only the candidates of its
// stored narrowed types when the call has them (FamNarrow, matched to DispatchCandidates.Recv); otherwise any
// candidate unless the sub-query names some.
func (r *run) narrowed(kind model.EdgeKind, site, from, to uint32) bool {
	gr := r.gr
	callee := gr.Owner[to]
	if callee == gr.Owner[site] {
		callee = gr.Owner[from]
	}
	if kind == model.EdgeKFuncValue || kind == model.EdgeVArgParam && gr.givesBases(site) {
		return true // the source says which base's constructor takes the argument, whichever callable the call runs
	}
	ok, narrow, stored := gr.narrowedTypes(kind, site, callee)
	if !stored {
		// the stored rows disagree: an index defect fails alone, a break at the call naming the callee as its
		// candidate (indexDefect), and the edge is not taken
		b := indexDefect(site, narrowedDefect)
		b.Candidates = []ResEdge{{From: site, To: callee, Via: "narrowed callee", Candidate: true}}
		r.brkKey("", b)
		return false
	}
	if narrow {
		return ok
	}
	// the callables the value-flow record says the call runs (flowAnswer): a closed site runs only those, an open one
	// those and others not known; there an unknown receiver is no candidate the question can name (the call's open_dispatch break names them):
	// a candidate of an open dispatch node is not taken, nor known untaken (openRefusedBreak), unless a Pop through a
	// site the fact's entry was entered by (matchedPop) returns from the candidate its Push took; a candidate of a
	// closed node is taken. Entering every candidate of an open node made each question through a widely implemented
	// interface a trajectory through all its implementations (PLAN.md R7-R9).
	if kind != model.EdgeKCallback || gr.candidateOfRecord(site, callee) {
		r.tell(site)
		r.entryAsked()
		a := r.flowAnswerAgain(site, r.factEntry)
		if a.Closed {
			return a.Named[callee]
		}
		if a.Named[callee] { // known of this very receiver, though it may be another object too: that is a gap beside it
			r.storedTaken++
			return true
		}
	} else if gr.callsBackItself(site, callee) {
		return true
	}
	if gr.Flags[site]&FlagOpenDispatch != 0 && !r.matchedPop && !gr.ownOnlyMethod(site, callee) {
		r.openRefused = true
		return false
	}
	r.storedTaken++
	return true
}

// ownOnlyMethod reports whether call site is on the receiver of the function it is in (self.helper()) and method the one candidate known
// of it: what an object made outside the program calls of itself is the method the program gives it, unless a class that is not here puts
// another in its place, which the call's own break says.
func (gr *Graph) ownOnlyMethod(site, method uint32) bool {
	f, i, ok := gr.opOf(site)
	if !ok || f.absent || f.b.Ops.Kind[i] != model.OpCall {
		return false
	}
	set, ok := cellbind.OriginSet(f.x, i, 1)
	if !ok || !cellbind.AllMembers(f.x, set, func(m uint32) bool {
		op := uint32(f.x.Objects.Op[m])
		return f.x.Objects.Kind[m] == model.ObjParam && op < uint32(len(f.b.Ops.Kind)) && model.ParamKind(f.b.Ops.Sub[op]) == model.ParamReceiver
	}) {
		return false
	}
	only, n := false, 0
	gr.bindCallees(site, func(c callee) {
		n++
		only = gr.callableOf(c.f) == method
	})
	return n == 1 && only
}

// flowAnswerAgain is flowAnswer of site under e, for reading only. The edges of one call come one after another, one for each candidate, and
// the answer holds them all: it is made once for them, again where another site has entered e since.
func (r *run) flowAnswerAgain(site uint32, e entryKey) *SubAnswer {
	l := &r.lastFlow
	if l.a == nil || l.site != site || l.e != e || l.entered != len(r.inc[e]) {
		a, _ := r.flowAnswer(site, e)
		*l = lastFlow{site: site, e: e, entered: len(r.inc[e]), a: a}
		r.gr.prof.Count("flow answers made", 1)
	}
	return l.a
}

// lastFlow is the last answer flowAnswerAgain made.
type lastFlow struct {
	site    uint32
	e       entryKey
	entered int // the sites that had entered e
	a       *SubAnswer
}

// openRefusedBreak records the break of a step n → m (row k of a) that narrowed did not take at an open dispatch whose
// receiver nothing names (no stored identity, run.stored; no callee of the callee query's): the call may run the
// callable the step enters or leaves, or another. A step not known untaken is no dead end: the fact's alone ends (no_caller, a parameter no repository call binds) do not hold, and
// the answer is not complete past it. A fact at the call itself has the call's own open_dispatch break
// (calleeOpenBreaks), which names the call's candidates already.
func (r *run) openRefusedBreak(n, m uint32, a *Adj, k uint32, via string) {
	if a.Slot[k] == n {
		return
	}
	r.refused++
	from, to := n, m
	if a.rev {
		from, to = m, n
	}
	r.brkKey("", ResBreak{At: n, Kind: "open_dispatch", Reason: model.ReasonOpenDispatch, Far: a.Slot[k], Paths: 1,
		Detail:     "a step through a call whose dispatch candidate set is open and whose receiver no stored fact names: the call may run this candidate or another",
		Candidates: []ResEdge{{From: from, To: to, Via: via, Candidate: true}}})
}

// narrowedDefect is the detail of the break at a narrowed call one of whose callees no candidate row names.
const narrowedDefect = "a narrowed call's callee is no stored candidate of the call's dispatch node"

// narrowedTypes reports whether dispatch call site has stored narrowed types (FamNarrow: its receiver is only
// objects of these types) and, if so, whether callee is a candidate of one of them: a candidate row of
// the call's dispatch node whose implementer type key (DispatchCandidates.Recv) is a narrowed type. A narrowed call's
// callee with no candidate row of its dispatch node is an index defect: stored is false. The types are the call's own
// receiver's: they decide no method a library calls on another operand (kind EdgeKCallback).
func (gr *Graph) narrowedTypes(kind model.EdgeKind, site, callee uint32) (ok, narrow, stored bool) {
	if kind == model.EdgeKCallback {
		return false, false, true
	}
	var types []model.KeyHash
	gr.Fwd.Edges(site, graphaccess.FamNarrow, func(e uint32) {
		if k, held := gr.Decl(gr.Fwd.To[e]); held {
			types = append(types, k.Key)
		}
	})
	if len(types) == 0 {
		return false, false, true
	}
	rows := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || gr.Fwd.Kind[e] == model.EdgeKCallback || gr.Kinds[x] != KindCallable || gr.Fn(x) {
			return
		}
		for _, t := range gr.candRecv[[2]uint32{x, callee}] {
			rows = true
			ok = ok || slices.Contains(types, t)
		}
		if gr.candUntyped[[2]uint32{x, callee}] {
			rows, ok = true, true // its implementer is not stated: the narrowed call may run it
		}
	})
	return ok, true, rows
}
