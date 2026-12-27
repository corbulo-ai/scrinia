package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Dispatched calls' argument and result rows, held once. A call whose call row names a dispatch node binds its
// arguments and results to every candidate of the node. Held as rows, that is site × candidate × position: n sites of
// an interface of n implementations hold n² rows. The candidates are held once, on the dispatch node (the call
// layer's rows: dispatchCandidates), and each such call once, here (its shape, what takes its results); the FamArg
// and FamRet rows binding them are a view, made from the two when a reader steps the family at a node (eachEdge:
// dispatchEdges). The hub is internal: a reader sees the same FamArg and FamRet rows as the held rows it replaces,
// with the same columns (site, candidate kind, completeness, reason, decision, Aux), and no node or family of its own.

// dispatchSite is a call op whose call row names a dispatch node: what binding its arguments and results to a
// candidate reads (callFlowRows made them as held rows).
type dispatchSite struct {
	f   *fnInfo
	i   uint32    // the call op
	sh  callShape // its shape (shapeOf)
	ext []uint32  // its OpExtract ops, in op order: the values taking result slot B (resultConsumers)
}

// dispatchHubs are the generation's dispatch sites by call node, and by argument value the sites it is an argument
// or the receiver of (each site once, in op order).
type dispatchHubs struct {
	site   map[uint32]*dispatchSite
	argsOf map[uint32][]uint32
}

// takers visits the values of site s taking result slot j: the call's own value for slot 0, each Extract of slot j
// (resultConsumers' order).
func (s *dispatchSite) takers(j uint32, visit func(c uint32)) {
	if j == 0 {
		visit(s.f.value(s.i))
	}
	for _, e := range s.ext {
		if uint32(s.f.b.Ops.B[e]) == j {
			visit(s.f.value(e))
		}
	}
}

// operand is the value at operand slot of the site's call op (fnFlowRows' operand).
func (s *dispatchSite) operand(slot uint32) (uint32, bool) {
	v, ok := s.f.b.CallOperand(model.OpIx(s.i), slot)
	if !ok || uint32(v) >= uint32(len(s.f.b.Ops.Kind)) {
		return 0, false
	}
	return s.f.value(uint32(v)), true
}

// dispatchNode reports whether call-layer node x is a node a call row binds through to its candidates: a callable
// with no facts of its own (dispatchCandidates).
func (gr *Graph) dispatchNode(x uint32) bool {
	return gr.Kinds[x] == KindCallable && !gr.Fn(x)
}

// isDispatchSite reports whether call op node v has a call row naming a dispatch node.
func (gr *Graph) isDispatchSite(v uint32) bool {
	found := false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		found = found || callKinds[gr.Fwd.Kind[k]] && gr.dispatchNode(gr.Fwd.To[k])
	})
	return found
}

// holdDispatchSites makes the hubs from the sites fnFlowRows recorded on each callable (fnInfo.dispatch): read by
// eachEdge from here on, as the held rows they replace were read once joined into the CSR.
func (gr *Graph) holdDispatchSites() {
	h := &dispatchHubs{site: map[uint32]*dispatchSite{}, argsOf: map[uint32][]uint32{}}
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		for _, s := range f.dispatch {
			v := f.value(s.i)
			h.site[v] = s
			add := func(slot uint32) {
				a, ok := s.operand(slot)
				if !ok {
					return
				}
				if as := h.argsOf[a]; len(as) == 0 || as[len(as)-1] != v {
					h.argsOf[a] = append(as, v)
				}
			}
			for _, slot := range s.sh.args {
				add(slot)
			}
			if s.sh.recv != noSlot {
				add(s.sh.recv)
			}
			gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
				if b := backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k]); b != noSlot && gr.dispatchNode(gr.Fwd.To[k]) {
					add(b)
				}
			})
		}
	}
	gr.hubs = h
}

// dispatchCall is one candidate a site binds to through a dispatch node: the candidate's callable, the candidate
// row's kind and decision (its Flag), the node's completeness and reason, the call row's reason when that row is
// Open (ReasonInvalid otherwise), and the operand whose method a library calls by that row (backSlot).
type dispatchCall struct {
	back    uint32
	tf      *fnInfo
	kind    model.EdgeKind
	reach   uint8
	compl   model.Completeness
	reason  model.Reason
	openRow model.Reason
	open    bool
}

// dispatchRows visits the FamRet and FamArg rows site s binds to candidate c, as callFlowRows held them: per result
// slot each value taking it, per parameter position the arguments binding it by position (positionalBindings), the
// receiver; of a method the library calls, the receiver alone (rowShape), by the call row's kind. Each carries the
// candidate's decision.
func (s *dispatchSite) dispatchRows(c dispatchCall, visit func(r row)) {
	v, tf := s.f.value(s.i), c.tf
	sh := rowShape(s.sh, c.back)
	if sh.back {
		c.kind = model.EdgeKCallback
	}
	// a call row that is itself Open binds through an unchecked resolution: its argument and result rows carry that
	// row's completeness and reason and the open-row bit (the node's set may still be closed)
	bit, argCompl, argReason := uint32(0), c.compl, c.reason
	if c.open {
		bit, argCompl, argReason = AuxOpenRow, model.CompletenessOpen, c.openRow
	}
	for j := uint32(0); j < tf.n[7] && !sh.back; j++ {
		s.takers(j, func(t uint32) {
			visit(row{from: tf.off[7] + j, to: t, fam: FamRet, slot: v, kind: c.kind, aux: bit, compl: argCompl, reason: argReason, flag: c.reach})
		})
	}
	positionalBindings(&sh, tf, 0, func(pos, slot, elem uint32, candidate bool) {
		if a, ok := s.operand(slot); ok {
			visit(row{from: a, to: tf.value(tf.params[pos]), fam: FamArg, slot: v, kind: c.kind, aux: elem | bit,
				compl: candidateCompl(argCompl, candidate), reason: argReason, flag: c.reach})
		}
	})
	if tf.recv != model.NoIndex && sh.recv != noSlot {
		if a, ok := s.operand(sh.recv); ok {
			visit(row{from: a, to: tf.value(tf.recv), fam: FamArg, slot: v, kind: c.kind, aux: bit, compl: argCompl, reason: argReason, flag: c.reach})
		}
	}
}

// siteCalls visits each candidate the call at node v binds to (dispatchCandidates).
func (gr *Graph) siteCalls(v uint32, visit func(c dispatchCall)) {
	gr.dispatchCandidates(v, func(tf *fnInfo, kind model.EdgeKind, compl model.Completeness, reason, openRow model.Reason, reach uint8, back uint32) {
		visit(dispatchCall{back: back, tf: tf, kind: kind, reach: reach, compl: compl, reason: reason, openRow: openRow, open: openRow != model.ReasonInvalid})
	})
}

// candidateCalls visits each dispatch site binding to callable node c and the call it binds through: per dispatch node
// naming c as a candidate (the call layer's reverse rows), per call row naming that node (link's reverse rows), in
// the order those rows are held.
func (gr *Graph) candidateCalls(c uint32, visit func(s *dispatchSite, dc dispatchCall)) {
	tf := gr.fns[c]
	if tf == nil {
		return
	}
	gr.Rev.Edges(c, graphaccess.FamCall, func(r uint32) {
		x := gr.Rev.To[r]
		if !gr.dispatchNode(x) {
			return
		}
		kind, reach := gr.Rev.Kind[r], gr.Rev.Flag[r]
		compl, reason := gr.cl.Nodes.Compl[x], gr.cl.Nodes.Reason[x]
		gr.Rev.Edges(x, graphaccess.FamLink, func(k uint32) {
			s := gr.hubs.site[gr.Rev.To[k]]
			if s == nil || !callKinds[gr.Rev.Kind[k]] {
				return
			}
			dc := dispatchCall{back: backSlot(gr.Rev.Kind[k], gr.Rev.Aux[k]), tf: tf, kind: kind, reach: reach, compl: compl, reason: reason, openRow: model.ReasonInvalid}
			if gr.Rev.Compl[k] == model.CompletenessOpen {
				dc.open, dc.openRow = true, gr.Rev.Reason[k]
			}
			visit(s, dc)
		})
	})
}

// dispatchEdges visits the FamArg or FamRet rows (fam) at node n in direction reverse that the dispatch hubs bind, each
// through a table of n's rows of its own: forward from an argument (its sites' candidates' parameters) or from a
// candidate's result slot (each site taking it); reverse into a candidate's parameter (each site's argument) or into
// a value taking a site's result (each candidate's result slot).
func (gr *Graph) dispatchEdges(reverse bool, n uint32, fam graphaccess.Family, visit func(a *Adj, k uint32)) {
	h := gr.hubs
	if h == nil || gr.Kinds[n] != KindValue && gr.Kinds[n] != KindSlot {
		return
	}
	var rows []row
	keep := func(r row) {
		if r.fam == fam && (!reverse && r.from == n || reverse && r.to == n) {
			rows = append(rows, r)
		}
	}
	owner := gr.Owner[n]
	switch {
	case fam == FamArg && !reverse:
		for _, v := range h.argsOf[n] {
			s := h.site[v]
			gr.siteCalls(v, func(c dispatchCall) { s.dispatchRows(c, keep) })
		}
	case fam == FamArg && reverse, fam == FamRet && !reverse:
		// into a candidate's parameter or receiver, out of its result slot: the sites binding the callable owning n
		if owner == model.NoIndex || !gr.Fn(owner) {
			return
		}
		gr.prof.Count("dispatched calls' sites listed for a node", 1)
		gr.candidateCalls(owner, func(s *dispatchSite, c dispatchCall) { s.dispatchRows(c, keep) })
	case fam == FamRet && reverse:
		// into the call's own value (slot 0) or an Extract of one of its slots
		v := n
		if owner != model.NoIndex && gr.Fn(owner) && gr.Kinds[n] == KindValue {
			f := gr.fns[owner]
			if i := gr.Local(n); i < uint32(len(f.b.Ops.Kind)) && f.b.Ops.Kind[i] == model.OpExtract && uint32(f.b.Ops.A[i]) < uint32(len(f.b.Ops.Kind)) {
				v = f.value(uint32(f.b.Ops.A[i]))
			}
		}
		if s := h.site[v]; s != nil {
			gr.siteCalls(v, func(c dispatchCall) { s.dispatchRows(c, keep) })
		}
	}
	if len(rows) == 0 {
		return
	}
	m := len(rows)
	t := Adj{To: make([]uint32, m), Fam: make([]graphaccess.Family, m), Kind: make([]model.EdgeKind, m), Compl: make([]model.Completeness, m),
		Reason: make([]model.Reason, m), Flag: make([]uint8, m), Slot: make([]uint32, m), Aux: make([]uint32, m), rev: reverse}
	for k, r := range rows {
		t.To[k] = r.to
		if reverse {
			t.To[k] = r.from
		}
		t.Fam[k], t.Kind[k], t.Compl[k], t.Reason[k], t.Flag[k], t.Slot[k], t.Aux[k] = r.fam, r.kind, r.compl, r.reason, r.flag, r.slot, r.aux
	}
	for k := range rows {
		visit(&t, uint32(k))
	}
}

// eachEdgeOf is eachEdge at node n over family fam in direction adj, for a reader testing each edge with predicate
// p: without the dispatched calls' rows when none of them at n can satisfy p (dispatchMayHold). A predicate tested
// at a parameter of an implementation of a hub interface would otherwise list every call of the hub for each node
// and fact it is tested at (candidateCalls), to find no row with the aux bits it requires (an unbound, an element or
// an open-row binding).
func (gr *Graph) eachEdgeOf(adj Adjacency, fam graphaccess.Family, p *EdgePred, n uint32, visit func(a *Adj, k uint32)) {
	a := gr.adj(adj)
	if (fam == FamArg || fam == FamRet) && !gr.dispatchMayHold(a == &gr.Rev, n, fam, p.AuxAll) {
		a.Edges(n, fam, func(k uint32) { visit(a, k) })
		return
	}
	gr.eachEdge(a, n, fam, visit)
}

// dispatchAuxAt is the union of the aux bits of a callable's dispatched rows (dispatchRows) of family fam at node:
// into the parameter or receiver node (FamArg), out of the result slot node (FamRet).
type dispatchAuxAt struct {
	fam  graphaccess.Family
	node uint32
	aux  uint32
}

// dispatchMayHold reports whether a dispatched row of family fam at node n in direction reverse (dispatchEdges) may
// carry every aux bit of auxAll: false when the rows the sites binding n's callable make at n (candidateCalls) carry
// none with them all, or there are none. Only the directions candidateCalls lists are read so; any other is true.
func (gr *Graph) dispatchMayHold(reverse bool, n uint32, fam graphaccess.Family, auxAll uint32) bool {
	listed := fam == FamArg && reverse || fam == FamRet && !reverse // the directions candidateCalls lists
	if !listed || gr.hubs == nil {
		return true
	}
	owner := gr.Owner[n]
	if owner == model.NoIndex || !gr.Fn(owner) {
		return true
	}
	for _, x := range gr.dispatchAux(owner) {
		if x.fam == fam && x.node == n {
			return x.aux&auxAll == auxAll
		}
	}
	return false
}

// dispatchAux is the union of the aux bits of callable c's dispatched rows by family and node (dispatchAuxAt), listed
// once per callable and held graph (callerSitesMemo, cleared with the callers: the call and link rows candidateCalls
// reads are the adjacency's). Safe for concurrent questions: computed outside the lock, the same by every computation.
func (gr *Graph) dispatchAux(c uint32) []dispatchAuxAt {
	m := &gr.callers
	m.mu.Lock()
	xs, ok := m.aux[c]
	m.mu.Unlock()
	if ok {
		return xs
	}
	xs = []dispatchAuxAt{}
	gr.candidateCalls(c, func(s *dispatchSite, dc dispatchCall) {
		s.dispatchRows(dc, func(r row) {
			node := r.to
			if r.fam == FamRet {
				node = r.from
			}
			for i := range xs {
				if xs[i].fam == r.fam && xs[i].node == node {
					xs[i].aux |= r.aux
					return
				}
			}
			xs = append(xs, dispatchAuxAt{fam: r.fam, node: node, aux: r.aux})
		})
	})
	gr.prof.Count("callables' dispatched rows summarised", 1) // the running unit's record: each callable's once
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.aux == nil {
		m.aux = map[uint32][]dispatchAuxAt{}
	}
	if held, ok := m.aux[c]; ok {
		return held
	}
	m.aux[c] = xs
	n := dispatchAuxEntryBytes(xs)
	m.bytes += n
	gr.lifeGrew(n)
	return xs
}
