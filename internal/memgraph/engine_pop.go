package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The engine's edge record and the arrival of a step (engine.go): what a rule's edge reaches carries, the Pop that
// leaves a callee through the site that entered it, and the step an edge takes by its label (follow).

// edgeAs records the answer edge from → to that stored edge k of adjacency a is, taken by a rule of via and label l;
// a candidate also when cand: a Pop from the start's context, which leaves through every caller as one of its
// candidates, whatever the stored row's own completeness. A Push or Pop edge of a question that matches
// sites also records the site it was taken through (Result.Crossings), its Slot.
func (r *run) edgeAs(from, to uint32, via string, a *Adj, k uint32, cand bool, l Label) {
	if r.tabulating() || r.keeps != nil {
		return // a sub-query's answer is its ends and breaks, not its edges; a kept lane's too
	}
	e := ResEdge{From: from, To: to, Via: via, Fam: a.Fam[k], Kind: a.Kind[k], Against: r.against(a), Candidate: cand || a.candidate(k),
		Made: r.made(a)}.stored(a, k)
	if r.fg != nil {
		r.fg.edge(e)
	}
	r.took(e)
	if l != Plain && r.d.MatchSites {
		r.res.crossed(e, l == Pop, a.Slot[k])
	}
}

// took adds e to the answer's edges, once: the edge the step being taken takes.
func (r *run) took(e ResEdge) {
	k, ok := r.edges[e]
	if !ok {
		k = uint32(len(r.res.Edges))
		r.edges[e] = k
		r.res.Edges = append(r.res.Edges, e)
	}
	if r.routes != nil {
		r.routes.edge = k
	}
}

// routeState is the state being expanded in the run's record of its routes (none kept: 0).
func (r *run) routeState() uint32 {
	if r.routes == nil {
		return 0
	}
	return r.routes.cur
}

// arrival is the read the fact rule ru's edge n → m reaches carries, and false where the rule stops at m: m is named,
// with the ends that need no absence of steps, and not gone on from. A rule that states a break (Rule.Break) stops
// at m with that break and no end: the step is taken, and what follows it is not stored. The break belongs to the
// fact the step is taken for: under an entered site, the caller's fact whose site the edge names (popTo).
func (r *run) arrival(ru *Rule, n, m uint32, lane uint8, read uint32, at entryKey) (uint32, bool) {
	if ru.Break != nil {
		r.name(m)
		if l := r.routes; l != nil && l.keepStops && !r.tabulating() {
			l.at = l.add(r, at, m) // stopped at without a fact of its own
			defer func() { l.at = l.cur }()
		}
		r.brkKey("", ResBreak{At: m, Kind: ru.Break.Kind, Reason: ru.Break.Reason, Detail: ru.Break.Detail, Far: m, NoneStored: true})
		return 0, false
	}
	if ru.Stop {
		r.name(m)
		if l := r.routes; l != nil && !r.tabulating() {
			l.at = l.add(r, at, m) // named without a fact of its own
			defer func() { l.at = l.cur }()
		}
		for i := range r.d.Ends {
			if er := &r.d.Ends[i]; !er.Alone && !er.EntryMade && !er.EntryLibrary && !er.LibraryInput && in(er.InLanes, lane) && er.Context.holds(at) && r.holds(&er.When, m) && (er.MemberZero || ru.Fam != FamUnset) && (!er.MemberZero || ru.Fam == FamUnset) {
				r.end(m, er)
			}
		}
		return 0, false
	}
	if ru.Carry {
		read = n
	}
	if !r.gr.otherCode(m) && !r.keepsCell(read, m) && !r.keepsElement(read, n, m) {
		read = noRead // a read is carried on its other-code chain, a cell on its own function's other chains
	}
	return read, true
}

// name puts node m in the answer's nodes, once: a node a fact is recorded at (reach), or one a step arrives at and
// does not go on from (arrival). A tabulation records facts and holds no answer of its own.
func (r *run) name(m uint32) {
	if !r.tabulating() && !r.reached[m] {
		r.reached[m] = true
		r.res.Nodes = append(r.res.Nodes, m)
	}
}

// popTo takes Pop rule ru's edge k from Pop fact pa to m through the site ent entered by: the return starts at the
// caller's fact, never at the callee's, so another caller's context does not leak into an answer read from this fact.
// Through a hub (Rule.Through), hub is the rule's first hop, from pa's node to the hub, and a, k its second, the
// hop naming the site.
func (r *run) popTo(ru *Rule, a *Adj, k uint32, pa popAt, m uint32, lane uint8, ent incoming, hub *hubHop) {
	src := r.src()
	if r.fg != nil {
		// a cohort's record: the return, its edge and what it names are the caller's fact's, whose site entered the
		// callee (another caller's fact reaching the callee does not lead here)
		r.fg.cur = ent.fact
	}
	if ru.Break != nil {
		r.setSrc(ent.fact) // the break arrival records is the caller's fact's, in a tabulation as in a cohort's record
	}
	if l := r.routes; l != nil && !r.tabulating() {
		edge := l.edge
		l.ret = &returning{exit: pa.state, entry: ent.entry, site: ent.site}
		defer func() { l.edge, l.ret = edge, nil }()
	}
	if hub != nil {
		r.edgeAs(pa.node, m, ru.Via, r.throughRow(ru, a, k, hub.a, hub.k), 0, false, Pop)
	} else {
		r.edgeAs(pa.node, m, ru.Via, a, k, false, Pop)
	}
	read, ok := r.arrival(ru, pa.node, m, lane, pa.read, ent.entry)
	if !ok {
		r.setSrc(src)
		return
	}
	if ru.Fam == FamCellCaller || r.forwardMade(a) {
		read = a.Aux[k] // the caller's cell the step carries (memcaller.go), or the forward step's written cell (memforward.go)
	}
	read = r.memberArrival(ru, fact{node: pa.node, lane: pa.lane, read: pa.read}, pa.node, m, read, r.edgeMember(ru, a, k))
	r.setSrc(ent.fact)
	r.halting = len(r.d.Narrow.Vias) > 0 && !in(r.d.Narrow.Vias, ru.Via)
	carry := r.carry
	r.carry = r.carriedPop(ru, pa, m, read) // a returned value keeps its object (objects.go)
	if r.carry != noObj && r.carry == ent.objIn {
		r.carry = ent.objCaller // the entered object returned through the site that entered it: the caller's own
	}
	r.step(ent.entry, m, lane, read)
	r.carry = carry
	r.halting = false
	r.setSrc(src)
}

// writtenBelow steps the writers of the read's key a call's decision names below the call (callDecision.writers) from
// other-code node n: each is a candidate of the cell's state after the call, and the trajectory goes on through it
// (its stored value and the value's origins, at the followed member: writerFact) while the call's break keeps the answer incomplete. The edge is the
// question's (Made), in family mem-value: the state at n holds what w writes; via says why it is w's.
func (r *run) writtenBelow(n uint32, f fact, writers []uint32, via string) {
	for _, w := range writers {
		if r.mask != nil && !r.mask.edges[maskEdge{from: n, to: w, fam: FamMemValue}] {
			continue // a question on an earlier answer goes only where that answer went
		}
		if !r.tabulating() {
			e := ResEdge{From: n, To: w, Via: via, Fam: FamMemValue, Candidate: true, Made: true}
			if r.fg != nil {
				r.fg.edge(e)
			}
			r.took(e)
		}
		r.step(rootEntry, w, f.lane, r.writerFact(f.read, w))
	}
}

// writtenBelowOnce is writtenBelow at a call's decision for the read f carries, once for all facts that carry it there: the
// writers are stepped to from any caller, so no other entry of the call adds to it. A run that records what each fact
// reaches (a tabulation, a cohort's, one that keeps its routes) or that may stop early takes them for each.
func (r *run) writtenBelowOnce(n uint32, f fact, writers []uint32) {
	if !r.tabulating() && r.fg == nil && r.routes == nil && r.keeps == nil && len(r.d.StopUnlessEnds) == 0 {
		k := belowStep{n, f.read, f.lane}
		if r.memo.below[k] {
			return
		}
		r.memo.below[k] = true
	}
	r.writtenBelow(n, f, writers, viaWrittenBelow)
}

// arrivalEntry is the entry of the fact an edge n → m of label l reaches from entry e, as follow makes it (a Pop under
// an entry arrives through popTo, under the entry of the site that entered it).
func (r *run) arrivalEntry(e entryKey, n, m uint32, l Label) entryKey {
	switch {
	case !r.d.MatchSites || l == Plain:
		if r.gr.Owner[m] != r.gr.Owner[n] || r.gr.Owner[n] == model.NoIndex {
			return rootEntry
		}
		return e
	case l == Push:
		return entryKey{node: m}
	}
	return e
}

// follow takes the edge n → m under entry e with label l through site into lane (a Pop here is from the start's
// context, or of a question that matches no sites: expand takes every other Pop).
func (r *run) follow(e entryKey, n, m uint32, l Label, site uint32, lane uint8, read uint32) {
	gr := r.gr
	if mm := r.memo; mm.recording {
		mm.steps = append(mm.steps, follows{to: m, site: site, read: read, label: l, lane: lane})
		mm.recording = false
		defer mm.resume(true)
	}
	if !r.d.MatchSites {
		l = Plain
	}
	switch l {
	case Plain:
		ne := e
		if gr.Owner[m] != gr.Owner[n] || gr.Owner[n] == model.NoIndex {
			ne = rootEntry
		}
		r.step(ne, m, lane, read)
	case Push:
		// a callee entered for one object is that object's entry; with shared entries, its type's (objects.go)
		caller := r.carry
		r.carry = r.enteredObj(caller)
		defer func() { r.carry = caller }()
		me := entryKey{node: m, lane: lane, obj: r.carry}
		if r.relationTabulation() {
			r.log.rel.checkEntrySubsumers(r, m, lane, read)
		}
		read = r.entrySubsumed(m, lane, read) // an entry a shorter member path already made (memmember.go)
		if r.relationTabulation() {
			r.log.rel.carriedPush(r, read)
		}
		if read != noRead && read&cellBit != 0 {
			me.cell = read // a callee entered for a cell: its summary is that cell's (memcall.go)
		}
		r.enter(me, e, m, site, lane, read)
		r.inc[me] = append(r.inc[me], incoming{entry: e, site: site, fact: r.src(), objIn: me.obj, objCaller: caller})
		r.incoming++
		r.enteredAgain(me)
		r.reresolve(me) // the entry's calls resolved by its entered sites gain this one
		ent := r.inc[me][len(r.inc[me])-1]
		for _, p := range r.summaryOf(me) {
			r.pops(p, ent)
		}
	case Pop:
		r.step(e, m, lane, read)
	}
}

// enter is the step into a callee: to node m under entry me, from entry e through site.
func (r *run) enter(me, e entryKey, m, site uint32, lane uint8, read uint32) {
	l := r.routes
	if l == nil || r.tabulating() {
		r.step(me, m, lane, read)
		return
	}
	l.push, l.last = true, query.NoRoute
	r.step(me, m, lane, read)
	l.push = false
	l.enter(e, site)
}

// hubHop is the first edge of a step through a hub (Rule.Through): row k of adjacency a, into the hub.
type hubHop struct {
	a *Adj
	k uint32
}

// throughEdges visits each two-hop step of rule ru (Rule.Through) from node n: a stored edge n → h of the rule's
// family that holds its edge predicate, then a stored edge h → m of the hop's family that holds the hop's.
func (r *run) throughEdges(ru *Rule, n uint32, visit func(a *Adj, k uint32, b *Adj, j uint32)) {
	gr, hop := r.gr, ru.Through
	gr.eachEdge(gr.adj(ru.Adj), n, ru.Fam, func(a *Adj, k uint32) {
		if !r.holdsEdgeTo(a, &ru.Edge, k, n) {
			return
		}
		h := a.To[k]
		gr.eachEdge(gr.adj(hop.Adj), h, hop.Fam, func(b *Adj, j uint32) {
			if r.holdsEdgeTo(b, &hop.Edge, j, h) {
				visit(a, k, b, j)
			}
		})
	})
}

// throughRow is the one stored row a step through a hub answers as (Hop.As), from the candidate's side's node to the
// node it reaches (an earlier answer's mask and the answer's edge read it): of the hop's answer family, its site
// (Slot) the call side's (sa, sk), its kind, completeness, reason and decision the candidate side's (ca, ck), its Aux
// both sides' bits. The answer shows the step n → m as a one-hop rule's row would, never the hub.
func (r *run) throughRow(ru *Rule, sa *Adj, sk uint32, ca *Adj, ck uint32) *Adj {
	return &Adj{Off: []uint32{0, 1}, To: []uint32{ca.To[ck]}, Fam: []graphaccess.Family{ru.Through.As}, Kind: []model.EdgeKind{ca.Kind[ck]},
		Compl: []model.Completeness{ca.Compl[ck]}, Reason: []model.Reason{ca.Reason[ck]}, Flag: []uint8{ca.Flag[ck]},
		Slot: []uint32{sa.Slot[sk]}, Aux: []uint32{sa.Aux[sk] | ca.Aux[ck]}, rev: r.against(sa)}
}

// throughSides are the hop of a step through a hub naming the call's site (a Push's first, a Pop's second) and the
// hop naming the candidate (the other: its row carries the candidate's decision).
func throughSides(l Label, a *Adj, k uint32, b *Adj, j uint32) (sa *Adj, sk uint32, ca *Adj, ck uint32) {
	if l == Push {
		return a, k, b, j
	}
	return b, j, a, k
}

// expandThrough takes rule ru's steps through a hub (Rule.Through) from fact f into lane: as expand takes a rule's
// edge n → m, each two-hop step n → h → m is one step n → m, its edges both recorded. Under an entry a Pop leaves only
// through the sites that entered it (the second hop's Slot), as a one-hop Pop does.
func (r *run) expandThrough(ru *Rule, f fact, lane uint8, steps *int) {
	gr, d, n, e := r.gr, r.d, f.node, f.entry
	r.throughEdges(ru, n, func(a *Adj, k uint32, b *Adj, j uint32) {
		r.res.Scanned++
		m := b.To[j]
		if br, absent := gr.absentInto(m); absent {
			r.brkKey(br.Detail, br) // what lies past the hop is not stored, whether or not the question takes it
		}
		sa, sk, ca, ck := throughSides(ru.Label, a, k, b, j)
		row := r.throughRow(ru, sa, sk, ca, ck)
		if !r.holds(&ru.To, m) || !in(d.NodeKinds, gr.Kinds[m]) || !r.mask.edge(n, m, row, 0, row.rev) ||
			!r.partHolds(ru.Fam, n, m) || !r.memberHolds(ru, f, n, m) {
			return
		}
		if !ru.Aside {
			*steps++
		}
		if r.leftOut(n, m, ru.Via) || r.candidateLeftOut(n, m, ca, ck, ru.Via) {
			return
		}
		r.candidateGap(n, m, ca, ck)
		if ru.Label == Pop && d.MatchSites && e != rootEntry {
			r.entryAsked()
			pa := popAt{node: n, lane: f.lane, read: f.read, state: r.routeState()} // a step through a hub carries no object (objects.go)
			if pk := (popKey{e, pa}); !r.sumSeen[pk] {
				r.sumSeen[pk] = true
				r.summary[e] = append(r.summary[e], pa)
			}
			r.incomingAt(e, sa.Slot[sk], func(ent incoming) { r.popTo(ru, sa, sk, pa, m, lane, ent, &hubHop{a, k}) })
			return
		}
		// one answer edge n → m, as a one-hop rule's (a Pop here is from the start's context)
		r.edgeAs(n, m, ru.Via, row, 0, ru.Label == Pop && d.MatchSites, ru.Label)
		read, ok := r.arrival(ru, n, m, lane, f.read, r.arrivalEntry(e, n, m, ru.Label))
		if !ok {
			return
		}
		read = r.memberArrival(ru, f, n, m, read, r.edgeMember(ru, sa, sk))
		r.halting = len(d.Narrow.Vias) > 0 && !in(d.Narrow.Vias, ru.Via)
		r.follow(e, n, m, ru.Label, sa.Slot[sk], lane, read)
		r.halting = false
	})
}

// writerFact is what a fact carrying cell read follows in the value writer w stores, a writer of one of the read's keys
// below a call (several keys are the places one collection may live in: each writer writes an element of it): writerPath
// on the cell's member path. noRead, the whole value, where the path is not known there.
func (r *run) writerFact(read, w uint32) uint32 {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.path == "" || c.path == pathUnknown || len(gr.keyNodes(gr.readOf(read))) == 0 {
		return noRead
	}
	return gr.memberFact(r.backPath(gr.writerPath(c.path, c.v.Kind, w)))
}

// writerPath is where the value writer w stores holds what lies at path off an object of a cell of partition kind:
// past the member w writes, or past the element a write through a reference to it replaces; a write through a
// dereference stores the whole path. "" where w's member is not on the path or the write states none.
func (gr *Graph) writerPath(path string, kind model.PartitionKind, w uint32) string {
	acc, name := gr.pathAccessOf(w)
	switch {
	case acc == accessWhole && kind == model.PartitionDeref:
		return path
	case acc == accessWhole && (kind == model.PartitionElem || kind == model.PartitionMapVal):
		name = elemMember
	case acc != accessMember:
		return ""
	}
	of := gr.memberOwner(w)
	for p := path; ; {
		head, owner, rest, ok := pathHeadOwned(p)
		if !ok {
			return ""
		}
		if head == name && (of == "" || owner == "" || of == owner) {
			return rest
		}
		p = rest
	}
}
