package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A question's indirect edges: the argument and result edges of the indirect calls whose
// callees are not stored rows (FlagIndirect), made per question and never stored. A call's callees are the function
// values the generation's value-flow record says its callee value can be (flowAnswer, flow_held.go); a callable's
// callers through such calls are the calls the record says its values reach as their callee, which the reach run
// stored (storedCalls, reachcalls.go): no question follows a value itself. The edges are FamArg and FamRet edges
// of kind EdgeKFuncValue whose slot is the call: a question steps them as it steps a dispatch node's candidate
// rows, entering a callee through the call and leaving through it (matched sites). An edge is a closed set's member
// when the sub-query is closed, Open otherwise (the call keeps its open_dispatch break, which lists its fallback).
// A range over such a function value is resolved the same way: its loop targets' FamYield edges (yieldFromIterators)
// are from what the iterators the callee query names pass their yield function, sited at the range op; out of a
// yield call's argument, they go to the loop targets of the ranges that alone call its iterator (yieldIntoTargets,
// yield.go).
// A sub-query's own tabulation steps none of them: it is the question's resolution, not a question of its own.

// indirectAdj is a question's indirect edges in both directions, as rows of two Adj-shaped tables (their Off
// unused), with the edges of each (direction, node, family, entry) found once, and per entry the facts whose edges
// were resolved by its entered sites (pending: a site entering it later resolves them again).
type indirectAdj struct {
	fwd, rev  Adj
	at        map[indirectKey][]uint32
	pending   map[entryKey][]fact
	isPending map[factKey]bool
	edges     map[indirectEdge]uint32 // each edge made, by its row
}

type indirectKey struct {
	rev   bool
	n     uint32
	fam   graphaccess.Family
	entry entryKey // the entry whose entered sites resolved the edges; rootEntry when none did
	sites int      // how many sites had entered it then
}

type indirectEdge struct {
	rev          bool
	fam          graphaccess.Family
	from, to, at uint32
}

// against reports whether a holds the edges in the reverse direction (gr.Rev, or the reverse indirect edges).
func (r *run) against(a *Adj) bool {
	return a == &r.gr.Rev || a.rev || r.ind != nil && a == &r.ind.rev
}

// indirectEdges are the question's indirect edges of family fam at fact f's node in direction dir (its table and
// the edges' indexes in it); none in a sub-query's tabulation (a whole question's has them) but a parameter's stored
// callers in one that asks for them (SubQuery.StoredCallers), and none of another family. An indirect call whose
// callee value is only parameters of the callable the question entered through known sites is resolved by the
// arguments those sites pass (computed once per (site, entered site)); f is then pending on its entry,
// so a site entering it later resolves it again (reresolve).
func (r *run) indirectEdges(dir Adjacency, f fact, fam graphaccess.Family) (adj *Adj, edges []uint32) {
	n := f.node
	// a sub-query's tabulation steps only a parameter's stored indirect callers, and only when it asks for them
	// (SubQuery.StoredCallers): their edges are the node's alone, never an entry's
	storedOnly := r.subTabulation() // a sub-query: only its stored callers, when asked
	if storedOnly && (!r.storedCallers || fam != FamArg || dir != In) ||
		fam != FamArg && fam != FamRet && fam != FamCalleeValue && fam != FamCreatedCallee && fam != FamYield ||
		(fam == FamCalleeValue || fam == FamCreatedCallee) && dir != Out ||
		r.gr.Kinds[n] != KindValue && r.gr.Kinds[n] != KindSlot {
		return nil, nil
	}
	if r.ind == nil {
		r.ind = newIndirectAdj()
	}
	k := indirectKey{rev: dir == In, n: n, fam: fam, entry: rootEntry}
	if fam == FamArg && !k.rev || fam == FamRet && k.rev || fam == FamCalleeValue || fam == FamYield && k.rev {
		if f.entry != rootEntry {
			r.entryAsked()
		}
		if e := f.entry; e != rootEntry && r.entered(n, e) {
			k.entry, k.sites = e, len(r.inc[e])
		}
	}
	a := &r.ind.fwd
	if k.rev {
		a = &r.ind.rev
	}
	if ks, ok := r.ind.at[k]; ok {
		return a, ks
	}
	var ks []uint32
	add := func(to, site, aux uint32, closed bool) {
		ie := indirectEdge{rev: k.rev, fam: fam, from: n, to: to, at: site}
		if x, made := r.ind.edges[ie]; made {
			ks = append(ks, x) // made before, under another entry
			return
		}
		compl := model.CompletenessOpen
		if closed {
			compl = model.CompletenessClosedSet
		}
		x := uint32(len(a.To))
		r.ind.edges[ie] = x
		ks = append(ks, x)
		kind := model.EdgeKFuncValue
		switch fam {
		case FamCalleeValue, FamYield:
			kind = model.EdgeInvalid // a value → value step, of no call edge kind
		case FamCreatedCallee:
			kind = model.EdgeKInterface // a dispatch candidate the call runs
		}
		a.To, a.Fam, a.Kind = append(a.To, to), append(a.Fam, fam), append(a.Kind, kind)
		a.Compl, a.Reason, a.Flag = append(a.Compl, compl), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
		a.Slot, a.Aux = append(a.Slot, site), append(a.Aux, aux)
	}
	pending := false
	switch {
	case fam == FamCalleeValue:
		pending = r.calleeValuesOf(n, k.entry, add)
	case fam == FamCreatedCallee:
		r.createdCallees(n, add)
	case fam == FamYield && k.rev:
		pending = r.yieldFromIterators(n, k.entry, add)
	case fam == FamYield:
		r.yieldIntoTargets(n, add)
	case fam == FamArg && !k.rev:
		pending = r.argIntoCallees(n, k.entry, add)
	case fam == FamArg && k.rev:
		r.paramFromCallers(n, add)
	case fam == FamRet && !k.rev:
		r.resultToCallers(n, add)
	default:
		pending = r.callFromCallees(n, k.entry, add)
	}
	if pending {
		r.pendOn(k.entry, f)
	}
	r.ind.at[k] = ks
	return a, ks
}

// newIndirectAdj is a run's empty record of its own indirect edges.
func newIndirectAdj() *indirectAdj {
	return &indirectAdj{at: map[indirectKey][]uint32{}, pending: map[entryKey][]fact{}, isPending: map[factKey]bool{},
		edges: map[indirectEdge]uint32{}}
}

// pendOn makes fact f pending on entry e: its edges were decided by e's entered sites, so a site entering e later
// queues it again (reresolve).
func (r *run) pendOn(e entryKey, f fact) {
	if r.ind == nil {
		r.ind = newIndirectAdj()
	}
	fk := factKey{f.entry, f.node, f.lane, f.read, f.obj}
	if r.ind.isPending[fk] {
		return
	}
	r.ind.isPending[fk] = true
	r.ind.pending[e] = append(r.ind.pending[e], f)
	switch {
	case r.wholeTabulation():
		r.log.whole.pend[f.id] = true // its edges are its entry's sites': no answer from it is one start's
	case r.relationTabulation():
		r.log.rel.taint[f.id] = true
	}
	if r.fg != nil {
		r.fg.pend[f.id] = true // a cohort's start reaching it is walked alone (cohort_alone.go)
	}
}

// entered reports whether node n is in the callable entry e entered (e's node is one of that callable's nodes).
func (r *run) entered(n uint32, e entryKey) bool {
	return e.node != root && r.gr.Owner[n] != model.NoIndex && r.gr.Owner[e.node] == r.gr.Owner[n]
}

// reresolve queues again the facts pending on entry e (their indirect calls were resolved by its entered sites),
// when a site enters e: their expansion adds the edges the new site's arguments give.
func (r *run) reresolve(e entryKey) {
	if r.ind != nil {
		r.queue = append(r.queue, r.ind.pending[e]...)
	}
}

// calleesAt are the function values (FuncRef, Closure nodes) the indirect call at node site calls, whether that
// set is closed, and whether it was resolved by entry e's entered sites (the caller then keeps the fact pending on
// e): the value-flow record's answer (flowAnswer), under e, the call's own callable's entry, refined by the arguments
// the sites that entered e pass where the callee value is only the callable's parameters. A value, not its callable,
// is the answer: how the value binds the call's arguments (a method expression's first argument is the receiver) is
// the value's form.
func (r *run) calleesAt(site uint32, e entryKey) (made map[uint32]bool, closed, byEntry bool) {
	a, byEntry := r.flowAnswer(site, e)
	return a.Made, a.Closed, byEntry
}

// subNamed is the written sub-query of the given name.
func subNamed(name string) (*SubQuery, error) {
	qs, err := Queries()
	if err != nil {
		return nil, err
	}
	q, ok := qs.Subs[name]
	if !ok {
		return nil, fmt.Errorf("memgraph: no written sub-query %q", name)
	}
	return q, nil
}

// indirectCalls visits each indirect call (FlagIndirect) whose argument at operand slot node n is.
func (gr *Graph) indirectCalls(n uint32, visit func(site, slot uint32)) {
	gr.Fwd.Edges(n, graphaccess.FamOperand, func(e uint32) {
		site := gr.Fwd.To[e]
		if gr.Kinds[site] == KindValue && gr.Flags[site]&FlagIndirect != 0 && gr.Op[site] == model.OpCall && gr.Fwd.Slot[e] >= 3 {
			visit(site, gr.Fwd.Slot[e])
		}
	})
}

// argIntoCallees: argument n of an indirect call → the parameter (or, for a method expression, the receiver) each
// callee binds it to. A callee whose facts are absent is bound too: its parameter carries FlagAbsent, whose absent
// break names the failure.
func (r *run) argIntoCallees(n uint32, e entryKey, add func(to, site, aux uint32, closed bool)) (pending bool) {
	gr := r.gr
	gr.indirectCalls(n, func(site, slot uint32) {
		made, closed, byEntry := r.calleesAt(site, e)
		pending = pending || byEntry
		f := gr.fns[gr.Owner[site]]
		sh := shapeOf(f.b, gr.Local(site), false)
		for _, cv := range gr.calleeValues(made) {
			for i, tf := range cv.tfs {
				ok := closed && !cv.open[i]
				shift := argShift(cv.form, tf)
				if shift == 1 && len(sh.args) > 0 && sh.args[0] == slot {
					add(tf.value(tf.recv), site, 0, ok)
				}
				positionalBindings(&sh, tf, shift, func(pos, s, elem uint32, _ bool) {
					if s == slot {
						add(tf.value(tf.params[pos]), site, elem, ok)
					}
				})
			}
		}
	})
	return pending
}

// paramFromCallers: parameter n of a callable ← the argument each indirect call calling it passes, per function
// value of the callable the call runs (its form decides the binding: a method expression's first argument is the
// receiver; an unbound method value binds no receiver, its row is from the value itself, marked AuxUnbound). A
// method value's receiver is bound where the value is made: its stored row.
func (r *run) paramFromCallers(n uint32, add func(to, site, aux uint32, closed bool)) {
	gr := r.gr
	c := gr.Owner[n]
	tf := gr.fns[c]
	if tf == nil || gr.Op[n] != model.OpParam {
		return
	}
	pos, isParam := uint32(0), false
	for p, op := range tf.params {
		if tf.value(op) == n {
			pos, isParam = p, true
		}
	}
	isRecv := tf.recv != model.NoIndex && tf.value(tf.recv) == n
	if !isParam && !isRecv {
		return
	}
	for _, mv := range gr.creations(c) {
		callSites, closed := gr.storedCalls(mv)
		form := model.FuncRefFunction
		if gr.Op[mv] == model.OpFuncRef {
			form = model.FuncRefForm(gr.fns[gr.Owner[mv]].b.Ops.Sub[gr.Local(mv)])
		}
		shift := argShift(form, tf)
		for _, site := range callSites {
			f := gr.fns[gr.Owner[site]]
			sh := shapeOf(f.b, gr.Local(site), false)
			arg := func(slot, elem uint32) {
				if v, ok := f.b.CallOperand(model.OpIx(gr.Local(site)), slot); ok && uint32(v) < uint32(len(f.b.Ops.Kind)) {
					add(f.value(uint32(v)), site, elem, closed)
				}
			}
			switch {
			case isRecv && shift == 1 && len(sh.args) > 0:
				arg(sh.args[0], 0)
			case isRecv && form == model.FuncRefUnbound:
				add(mv, site, AuxUnbound, closed)
			case isParam:
				positionalBindings(&sh, tf, shift, func(p, slot, elem uint32, _ bool) {
					if p == pos {
						arg(slot, elem)
					}
				})
			}
		}
	}
}

// resultToCallers: result slot n of a callable → each value taking it at an indirect call calling the callable.
func (r *run) resultToCallers(n uint32, add func(to, site, aux uint32, closed bool)) {
	gr := r.gr
	if gr.Kinds[n] != KindSlot {
		return
	}
	c := gr.Owner[n]
	tf := gr.fns[c]
	if tf == nil {
		return
	}
	sites, closed := r.callersOf(c)
	for _, site := range sites {
		gr.callTakers(site, n-tf.off[7], func(v uint32) { add(v, site, 0, closed) })
	}
}

// callFromCallees: a value of an indirect call (the call, or an Extract of a slot of it) ← each callee's result slot.
func (r *run) callFromCallees(n uint32, e entryKey, add func(to, site, aux uint32, closed bool)) (pending bool) {
	gr := r.gr
	if gr.Kinds[n] != KindValue {
		return false
	}
	site, j := n, uint32(0)
	if gr.Op[n] == model.OpExtract {
		f := gr.fns[gr.Owner[n]]
		i := gr.Local(n)
		site, j = f.value(uint32(f.b.Ops.A[i])), uint32(f.b.Ops.B[i])
	}
	if gr.Flags[site]&FlagIndirect == 0 || gr.Op[site] != model.OpCall {
		return false
	}
	made, closed, byEntry := r.calleesAt(site, e)
	for _, cv := range gr.calleeValues(made) {
		for i, tf := range cv.tfs {
			if j < tf.n[7] {
				add(tf.off[7]+j, site, 0, closed && !cv.open[i])
			}
		}
	}
	return byEntry
}

// yieldFromIterators: a loop target n (the IterKey or IterElem of a range over a function value resolved across
// functions: FlagIndirect on its IterNext) ← the argument at its position (the op's B) each iterator the callee
// query from the range op names passes its yield function (yieldArgs), as control.go's FamYield rows bind a range
// whose iterators are stored rows.
func (r *run) yieldFromIterators(n uint32, e entryKey, add func(to, site, aux uint32, closed bool)) (pending bool) {
	gr := r.gr
	if gr.Kinds[n] != KindValue || gr.Op[n] != model.OpIterKey && gr.Op[n] != model.OpIterElem {
		return false
	}
	f := gr.fns[gr.Owner[n]]
	i := gr.Local(n)
	it, p := uint32(f.b.Ops.A[i]), uint32(f.b.Ops.B[i])
	if it >= uint32(len(f.b.Ops.Kind)) || p >= 2 || !f.b.Ops.IteratesFunction(int(it)) {
		return false
	}
	site := f.value(it)
	if gr.Flags[site]&FlagIndirect == 0 {
		return false
	}
	made, closed, byEntry := r.calleesAt(site, e)
	for _, cv := range gr.calleeValues(made) {
		for j, tf := range cv.tfs {
			gr.yieldArgs(tf, p, func(a uint32) { add(a, site, 0, closed && !cv.open[j]) })
		}
	}
	return byEntry
}

// sortNodes sorts nodes ascending (an answer's order never depends on map order).
func sortNodes(ns []uint32) { slices.Sort(ns) }

// sortedSet is a set's members, ascending.
func sortedSet(m map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sortNodes(out)
	return out
}

// eachIndirect calls take with each of the question's indirect edges of family fam at fact f in direction dir.
func (r *run) eachIndirect(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	if ia, ks := r.indirectEdges(dir, f, fam); ia != nil {
		for _, k := range ks {
			take(ia, k)
		}
	}
}
