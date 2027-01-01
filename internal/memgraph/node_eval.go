package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// Holds reports whether node n satisfies p, a predicate with no Sub: a sub-query's answer belongs to a question, and
// the engine reads it through the question's run (run.holds). A Sub is allowed only where the engine evaluates the
// predicate (a rule's From and To, an end's or break's When, OtherwiseWhen); TestDescSubOnlyWhereTheRunReadsIt rejects
// one anywhere else, and a predicate carrying one does not hold here (a checker outside a question asks it as a
// question: a Desc with the predicate as its one end, run from the node).
func (gr *Graph) Holds(p *NodePred, n uint32) bool {
	return p.Sub == nil && !p.hasSub() && gr.holdsNode(p, n)
}

// hasSub reports whether one of p's has edges reaches a node through a predicate with a Sub: only the question's
// run decides it (run.holds).
func (p *NodePred) hasSub() bool {
	for i := range p.Has {
		if p.Has[i].To.Sub != nil {
			return true
		}
	}
	return false
}

// holdsNode is every part of p but its Sub, where it is decided, over the dispatch candidates n's code runs.
func (gr *Graph) holdsNode(p *NodePred, n uint32) bool {
	return gr.holdsCode(p, n, gr.codeAt(n), nil)
}

// holdsCode is Holds over the dispatch candidates code runs (candidateRuns): a predicate nested in a question's
// reads the question's candidates at every depth.
func (gr *Graph) holdsCode(p *NodePred, n uint32, code Code, held declShapes) bool {
	if p.Sub != nil || p.hasSub() {
		return false
	}
	ok, u := gr.evalNode(p, n, nil, code, held)
	return ok && u == nil
}

// evalNode is whether n satisfies every part of p but its Sub, or why that is not decided: a field that fails
// decides it, else the first undecided attribute or negation. r is the question's run, which reads the attributes
// decoded when tested (nil: they do not hold).
func (gr *Graph) evalNode(p *NodePred, n uint32, r *run, code Code, held declShapes) (bool, *undecided) {
	if !gr.evalFields(p, n, r, code, held) {
		return false, nil
	}
	var und *undecided
	// decided reports whether a part's outcome leaves p open: a part that fails decides it; an undecided one is kept,
	// a hard one (a break) before a soft one
	decided := func(ok bool, u *undecided) bool {
		switch {
		case u != nil && (und == nil || (und.soft && !u.soft)):
			und = u
		case u == nil && !ok:
			return true
		}
		return false
	}
	for i := range p.Names {
		if decided(gr.evalName(&p.Names[i], n)) {
			return false, nil
		}
	}
	for i := range p.Attrs {
		if decided(gr.evalAttr(&p.Attrs[i], n, r)) {
			return false, nil
		}
	}
	if p.In != nil && decided(gr.evalIn(p.In, n)) {
		return false, nil
	}
	if p.Not != nil && decided(gr.evalNot(p, n, r, code, held)) {
		return false, nil
	}
	return und == nil, und
}

// evalNot is p's negation at n: it holds on a node of a kind p.Not does not list when p.Not lists its kinds (a value is
// no block: "not a check" holds on every op a path passes), and where n carries every field p.Not names and p.Not
// does not hold; it is
// undecided where p.Not is (softly where p.Not is softly: an in predicate on an incomplete answer never refutes),
// and where p.Not tests reached on a callable whose caller set is open (a caller outside the stored set may reach
// it).
func (gr *Graph) evalNot(p *NodePred, n uint32, r *run, code Code, held declShapes) (bool, *undecided) {
	q := p.Not
	if len(q.Kinds) > 0 && !in(q.Kinds, gr.Kinds[n]) {
		return true, nil
	}
	if p.NotKinds&kinds(gr.Kinds[n]) == 0 {
		return false, nil
	}
	for i := range q.Attrs {
		if !gr.carries(q.Attrs[i].Attr, n) {
			return false, nil
		}
	}
	ok, u := gr.evalNode(q, n, r, code, held)
	if u != nil || ok {
		return false, u
	}
	for i := range q.Attrs {
		if q.Attrs[i].Attr.Name == reachedAttr && gr.Kinds[n] == KindCallable && (gr.callerSetOpen(n) || gr.onlyImporters(n)) {
			return false, &undecided{kind: "open_caller_set", reason: gr.cl.Nodes.Reason[n],
				detail: "reached is not decided: the caller set is not closed"}
		}
	}
	return true, nil
}

// callerReason is why call-layer node c's caller set is open: the reach run's reason when the generation has one (a
// value that escapes: the reason its trajectories break for), else the call layer's.
func (gr *Graph) callerReason(c uint32) model.Reason {
	if lost := gr.reachLost(); lost != model.ReasonInvalid {
		return lost // the reach run failed alone: whether its callers are all named is not known
	}
	if gr.reach != nil && int(c) < len(gr.reach.Why) && gr.reach.Complete[c] == 0 && gr.reach.Why[c] != model.ReasonInvalid {
		return gr.reach.Why[c]
	}
	return gr.cl.Nodes.Reason[c]
}

// entryCallable reports whether callable c is an entry of the program (main, init, a test, callable from outside,
// a route's handler): code outside the repository calls it.
func (gr *Graph) entryCallable(c uint32) bool {
	if m := gr.entries.Load(); m != nil {
		return (*m)[c]
	}
	return gr.cl.Nodes.Flags[c]&entryFlags != 0 || gr.routeHandlers[c]
}

// callerSetOpen reports whether call-layer node c's stored caller set is open (neither exact nor a closed set).
func (gr *Graph) callerSetOpen(c uint32) bool {
	if gr.reachLost() != model.ReasonInvalid {
		return true // the reach run failed alone: its caller set is not known closed (callerReason)
	}
	if gr.reach != nil && int(c) < len(gr.reach.Complete) {
		return gr.reach.Complete[c] == 0 // the reach run's: every caller named and no value's trajectory breaks
	}
	return !closedCompl(gr.cl.Nodes.Compl[c])
}

// evalFields is every part of p but its held attributes, negation and Sub. r is the question's run (nil: the
// graph form), whose own indirect edges an edge shape also reads; code the dispatch candidates its edge shapes read.
func (gr *Graph) evalFields(p *NodePred, n uint32, r *run, code Code, held declShapes) bool {
	k := gr.Kinds[n]
	fl := gr.Flags[n]
	if (p.All|p.None)&FlagPartCallBound != 0 && k == KindDecl && gr.partCallWrites(n, func(uint32, uint32) {}) {
		fl |= FlagPartCallBound // decided by the question when it asks (memdecl.go)
	}
	if !in(p.Kinds, k) || fl&p.All != p.All || fl&p.None != 0 {
		return false
	}
	if len(p.Ops) > 0 || len(p.NotOps) > 0 || len(p.Sources) > 0 || p.Origin != Any || len(p.Origins) > 0 || p.Merge != Any {
		if k != KindValue {
			return false
		}
		merge := gr.Local(n) >= uint32(len(gr.fns[gr.Owner[n]].b.Ops.Kind))
		if !tri(p.Merge, merge) {
			return false
		}
		if merge {
			if len(p.Ops) > 0 || len(p.Sources) > 0 || p.Origin == Yes || len(p.Origins) > 0 {
				return false
			}
		} else {
			op := gr.Op[n]
			sc, _ := model.OpSchemaOf(op)
			if !in(p.Ops, op) || (len(p.NotOps) > 0 && in(p.NotOps, op)) || !in(p.Sources, sc.Source) ||
				!tri(p.Origin, sc.Origin != model.OriginNone) || !in(p.Origins, sc.Origin) {
				return false
			}
		}
	}
	if len(p.Mem) > 0 || len(p.Parts) > 0 || p.Private != Any || p.Carried != Any {
		if k != KindMemory {
			return false
		}
		mk, _, pk, owner := gr.MemNode(n)
		if !in(p.Mem, mk) || !in(p.Parts, pk) || !tri(p.Private, owner != model.ObjInvalid) ||
			p.Carried != Any && !tri(p.Carried, gr.carriedWrite(n)) {
			return false
		}
	}
	if len(p.Exits) > 0 && (k != KindBlock || !in(p.Exits, gr.Exit[n])) {
		return false
	}
	if p.YieldCall != Any && (k != KindValue || !tri(p.YieldCall, gr.yieldCalls[n])) {
		return false
	}
	if len(p.IterSources) > 0 {
		if k != KindValue || gr.Op[n] != model.OpIterNext {
			return false
		}
		if !in(p.IterSources, model.IterSource(gr.fns[gr.Owner[n]].b.Ops.Sub[gr.Local(n)])) {
			return false
		}
	}
	if p.Repo != Any {
		c, ok := gr.carrierAt(attrKinds["repo"], attrFromOwner["repo"], n)
		if !ok || !tri(p.Repo, gr.Fn(c)) {
			return false
		}
	}
	if len(p.DefOps) > 0 {
		if k != KindMemory {
			return false
		}
		mk, ref, _, _ := gr.MemNode(n)
		f := gr.fns[gr.Owner[n]]
		if mk != model.MemDef || ref >= uint32(len(f.b.Ops.Kind)) || !in(p.DefOps, f.b.Ops.Kind[ref]) || gr.Flags[f.value(ref)]&p.DefNone != 0 {
			return false
		}
	}
	if len(p.DefHasNot) > 0 || len(p.DefHas) > 0 {
		if k != KindMemory {
			return false
		}
		mk, ref, _, _ := gr.MemNode(n)
		f := gr.fns[gr.Owner[n]]
		if mk != model.MemDef || ref >= uint32(len(f.b.Ops.Kind)) {
			return false
		}
		for i := range p.DefHasNot {
			if gr.has(&p.DefHasNot[i], f.value(ref), r, code, held) {
				return false
			}
		}
		for i := range p.DefHas {
			if !gr.has(&p.DefHas[i], f.value(ref), r, code, held) {
				return false
			}
		}
	}
	if p.WiringEntry != Any || len(p.WiringEntries) > 0 || len(p.WiringKinds) > 0 {
		if k != KindWiring {
			return false
		}
		w := &gr.fns[gr.Owner[n]].x.Wiring
		i := gr.Local(n)
		if !tri(p.WiringEntry, w.Entry[i] != model.EntryInvalid) || !in(p.WiringEntries, w.Entry[i]) || !in(p.WiringKinds, w.Kind[i]) {
			return false
		}
	}
	for i := range p.Has {
		if p.Has[i].To.Sub == nil && !gr.has(&p.Has[i], n, r, code, held) { // one reaching a Sub is the run's (run.hasSub)
			return false
		}
	}
	for i := range p.HasNot {
		if gr.has(&p.HasNot[i], n, r, code, held) {
			return false
		}
	}
	if p.OwnerEntry != Any || p.OwnerOpen != Any || p.OwnerLoop != Any {
		c := gr.Owner[n]
		if c == model.NoIndex {
			return false
		}
		if !tri(p.OwnerEntry, gr.entryCallable(c)) || !tri(p.OwnerOpen, gr.callerSetOpen(c)) || !tri(p.OwnerLoop, gr.loopRun[c]) {
			return false
		}
	}
	return true
}

// HoldsEdge reports whether edge k of adjacency a satisfies p.
func (a *Adj) HoldsEdge(p *EdgePred, k uint32) bool {
	return in(p.Kinds, a.Kind[k]) && notIn(p.NotKinds, a.Kind[k]) && in(p.Aux, a.Aux[k]) && a.Aux[k]&p.AuxAll == p.AuxAll && a.Aux[k]&p.AuxNone == 0 && in(p.AuxEnd, model.LibraryEnd(a.Aux[k]>>24)) &&
		tri(p.Flag, a.Flag[k] != 0) && in(p.Slot, a.Slot[k]) && tri(p.Exact, a.Compl[k] == model.CompletenessExact) &&
		tri(p.SlotIsLast, a.Flag[k] != 0)
}

// declShapes are the edge shapes one question tested at declarations, each with whether the declaration has it.
type declShapes map[declShape]bool

type declShape struct {
	shape *HasEdge
	decl  uint32
	code  Code
}

// has reports whether node n has an edge of shape h: a stored one (or one of a view family, eachEdge), or, in question r (nil: none), one of the
// question's indirect edges (an argument or result edge of a call through a function value resolved across
// functions, indirect_edges.go), so a predicate reads the same edges the question steps: over the dispatch
// candidates code runs, at every depth of the predicate.
//
// held (nil: none) keeps the graph form's answer at a declaration for the question: a predicate at every value written
// into a field goes on to the field's declaration, whose edges are all its accesses.
func (gr *Graph) has(h *HasEdge, n uint32, r *run, code Code, held declShapes) (found bool) {
	if r == nil && held != nil && gr.Kinds[n] == KindDecl {
		at := declShape{h, n, code}
		if ok, tested := held[at]; tested {
			return ok
		}
		defer func() { held[at] = found }()
	}
	gr.eachEdgeOf(h.Adj, h.Fam, &h.Edge, n, func(a *Adj, k uint32) {
		if !found && candidateRuns(a, k, code) && a.HoldsEdge(&h.Edge, k) && gr.reachesOwner(h, n, a.To[k]) && gr.eqHolds(h, n, a.To[k]) && gr.holdsCode(&h.To, a.To[k], code, held) {
			found = true
		}
	})
	if !found && r != nil {
		r.eachIndirect(h.Adj, fact{entry: rootEntry, node: n, read: noRead}, h.Fam, func(ia *Adj, k uint32) {
			if !found && ia.HoldsEdge(&h.Edge, k) && gr.reachesOwner(h, n, ia.To[k]) && gr.eqHolds(h, n, ia.To[k]) && gr.holdsCode(&h.To, ia.To[k], code, held) {
				found = true
			}
		})
	}
	return found
}

// reachesOwner reports whether an edge of shape h from node n to node to satisfies its ToOwner: to is the callable
// that owns n (a node no callable owns reaches none).
func (gr *Graph) reachesOwner(h *HasEdge, n, to uint32) bool {
	return !h.ToOwner || (gr.Owner[n] != model.NoIndex && gr.Owner[n] == to)
}

// holds is Holds with the predicate's Sub read from the question's sub-query answer and the attributes decoded when
// tested read by the run; a sub-query or a decoding that fails stops the question with its error (r.err), never
// reads as an answer. Where the predicate is not decided at n (a value not known, a negation over an open caller
// set) the question records that break at n, and the predicate does not hold; where it is softly not decided (in.go)
// it does not hold and records nothing.
func (r *run) holds(p *NodePred, n uint32) bool {
	ok, u := r.gr.evalNode(p, n, r, r.candidateCode(), r.declShapes)
	if u != nil && u.soft {
		return false // not decided, and the answer it rests on is carried (in.go): no break of the question's own
	}
	if u != nil && r.matching {
		r.undecided++ // a find asked for its matches only: the node is left out, counted, no break (Desc.MatchesOnly)
		return false
	}
	if u != nil {
		r.brkKey(u.detail, ResBreak{At: n, Kind: u.kind, Reason: u.reason, Detail: u.detail, Far: n, NoneStored: true})
		return false
	}
	if !ok {
		return false
	}
	if p.Sub != nil {
		ok, err := r.holdsSub(p.Sub, n)
		if err != nil {
			r.fail(err)
			return false
		}
		if !ok {
			return false
		}
	}
	for i := range p.Has {
		if h := &p.Has[i]; h.To.Sub != nil && !r.hasSub(h, n) {
			return false
		}
	}
	if p.ByName || p.boundByName() {
		r.res.ByName[n] = true
	}
	return true
}

// hasSub is Graph.has for an edge shape whose far node's predicate carries a Sub: the far node is tested by the run,
// its sub-query answered in the question's tabulation.
func (r *run) hasSub(h *HasEdge, n uint32) bool {
	found := false
	r.gr.eachEdgeOf(h.Adj, h.Fam, &h.Edge, n, func(a *Adj, k uint32) {
		if !found && r.err == nil && candidateRuns(a, k, r.candidateCode()) && a.HoldsEdge(&h.Edge, k) && r.gr.reachesOwner(h, n, a.To[k]) && r.gr.eqHolds(h, n, a.To[k]) &&
			r.holds(&h.To, a.To[k]) {
			found = true
		}
	})
	return found
}
