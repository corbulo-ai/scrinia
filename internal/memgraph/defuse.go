package memgraph

import (
	"context"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The def-use edges of the other-code chains (model.BelowRecord's Skip and Spawn columns). A cell read's
// memory follow (and a caller's cell's, memcaller.go) goes back along its function's other-code chain, and at each
// call decides whether the call writes the read's key (belowcall.go), enters its callees for the cell (memcall.go) and
// takes the writes its call set lists (memsegment.go). A call none of whose routes can give anything for any key of a
// read is a step that decides nothing, once per read: a long caller's chain was stepped once per read reaching it
// (on a large project one question made 16M facts this way). The below run stores, per other-code definition, the previous
// point on its chain that may give something, over the calls that cannot; the follow of a read with declaration keys
// takes that edge instead of the stored Prev row.
//
// A point is in every key's class when any route at it does not depend on the read's key: its decision may be Open
// whatever the key (an op with no rule, opaque, a gap, a call through a function value, a callee whose below run is
// not known or writes library memory or a variable several objects share), a direct callee writes anything (the
// callee's cell is bound by objects, and its writes of any key may hold the cell's objects: memcall.go boundCells),
// its call set lists a write (a whole variable of any key may name the cell: memsegment.go callerVars), it hands
// objects to other code for the first time (memsegment.go pastCall), it makes a result object (madeByCall), or it has
// a stored edge besides its chain's. A call none of those hold at, whose callees hold no key at or below them (the
// condensation's written-below sets are all empty), writes no key by any route: no key's class holds it. A call that
// synchronises (its catalogue label, or something below it) also takes the writes of the read's key in callables a
// spawn reaches (belowcall.go decideCallWith): it is in the class of the keys such a callable writes (spawnWritten),
// and in no other key's, unless a library memory write runs where a spawn reaches (every key's).
//
// Calls whose only route is a write below their direct callees are kept in every key's class: classing them by the
// keys below would list the condensation's keys flattened per call, as large as the sum over the calls of what is
// below each.

// FamDefUsePrev is the def-use edge as the question takes it: from an other-code definition to the previous point
// of its chain that may write the carried read's key (the below record's Skip or Spawn row). Made by the question
// when it reaches the node from the held record; the "memory before" rule takes it in place of the stored Prev row
// for a read with declaration keys (eachDefUsePrev).
const FamDefUsePrev graphaccess.Family = 147

func init() {
	Families = append(Families, FamDefUsePrev)
	familyNames[FamDefUsePrev] = "def-use-prev"
	familyDecls[FamDefUsePrev] = famDecl{Fanout: PerNode, Pairs: []pair{{KindMemory, KindMemory}}}
}

// pointClass is what a point of an other-code chain gives a read by key.
type pointClass uint8

const (
	pointAny     pointClass = iota // a route at it may give something whatever the read's key
	pointSpawned                   // it synchronises: it gives the writes of a key a spawned callable writes, nothing else
	pointSilent                    // it gives nothing for any key
)

// defUseEdges fills rec's def-use columns from its written-below key sets, its per-node facts and each callable's
// other-code chain, and returns its steps: each chain row and call target visited once.
func (gr *Graph) defUseEdges(ctx context.Context, rec *model.BelowRecord) (work int64, err error) {
	rec.SkipNode, rec.SkipOp, rec.SkipKind, rec.SkipRef, rec.SpawnKind, rec.SpawnRef = nil, nil, nil, nil, nil, nil
	held, w := keysHeldBelow(rec)
	work += w
	writes := map[uint32]bool{} // callable → it defines a variable of its own (writesOwn)
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		work += gr.chainEdges(uint32(c), f, rec, held, writes)
	}
	return work, nil
}

// keysHeldBelow is per component of rec's written-below key sets whether it, or a component at or below it, holds
// a key; components are numbered bottom-up, so one pass in order decides each from those it calls.
func keysHeldBelow(rec *model.BelowRecord) (out []bool, work int64) {
	out = make([]bool, len(rec.Sets))
	for c := range rec.Sets {
		out[c] = rec.Sets[c].N > 0
		if c < len(rec.Below) {
			sp := rec.Below[c]
			for _, d := range rec.BelowComp[sp.Off : sp.Off+sp.N] {
				out[c] = out[c] || out[d]
			}
			work += int64(sp.N)
		}
		work++
	}
	return out, work
}

// writesOwn reports whether callable g defines a variable of its own (a Prev row of a variable other than its
// other-code one): a callee entered for a cell gives only the writes of its own variables.
func writesOwn(g *fnInfo, memo map[uint32]bool, c uint32) bool {
	if w, ok := memo[c]; ok {
		return w
	}
	oc := cellbind.OtherCodeVar(g.x)
	w := false
	for _, p := range g.x.Prev.Partition {
		if p != oc {
			w = true
			break
		}
	}
	memo[c] = w
	return w
}

// chainEdges appends callable c's def-use rows to rec and returns its steps.
func (gr *Graph) chainEdges(c uint32, f *fnInfo, rec *model.BelowRecord, held []bool, writes map[uint32]bool) int64 {
	x := f.x
	oc := cellbind.OtherCodeVar(x)
	if oc == model.NoIndex {
		return 0
	}
	type row struct {
		prev   cellbind.Node
		strong bool
	}
	var defs []uint32 // the other-code definitions, in op order (Prev rows are in op order)
	prev := map[uint32]row{}
	work := int64(len(x.Prev.Def))
	for i, d := range x.Prev.Def {
		if x.Prev.Partition[i] == oc {
			defs = append(defs, uint32(d))
			prev[uint32(d)] = row{cellbind.Node{Kind: x.Prev.Kind[i], Ref: x.Prev.Ref[i]}, x.Prev.Strong[i] != 0}
		}
	}
	made := map[uint32]bool{} // the calls whose result is an object of the function
	for m, k := range x.Objects.Kind {
		if k == model.ObjResult {
			made[cellbind.ResultCall(f.b, x.Objects.Op[m])] = true
		}
	}
	work += int64(len(x.Objects.Kind))
	listed := map[uint32]bool{} // the other-code ops whose call set lists a write
	for _, op := range x.Calls.Op {
		listed[uint32(op)] = true
	}
	// a read's other-code chain ends at the node before a write that replaces its cell (memobject.go chainEnded):
	// the definition before an op placed on the chain that is no call is kept, so no edge passes a chain's end
	for _, d := range defs {
		if p := prev[d].prev; f.b.Ops.Kind[d] != model.OpCall && p.Kind == model.MemDef {
			listed[p.Ref] = true
		}
	}
	class := map[uint32]pointClass{}
	classOf := func(d uint32) pointClass {
		if k, ok := class[d]; ok {
			return k
		}
		k, w := gr.pointClassOf(f, d, oc, prev[d].strong, made[d] || listed[d], rec, held, writes)
		work += w
		class[d] = k
		return k
	}
	// past is the previous point of definition d's chain that is not passed: the stored node before d, past each
	// definition of a class pass passes, resolved once per definition (memo)
	past := func(memo map[uint32]cellbind.Node, d uint32, pass func(pointClass) bool) cellbind.Node {
		var path []uint32
		n := prev[d].prev
		for n.Kind == model.MemDef && pass(classOf(n.Ref)) {
			if m, ok := memo[n.Ref]; ok {
				n = m
				break
			}
			path = append(path, n.Ref)
			n = prev[n.Ref].prev
			work++
		}
		for _, p := range path {
			memo[p] = n
		}
		return n
	}
	quiet, spawn := map[uint32]cellbind.Node{}, map[uint32]cellbind.Node{}
	for _, d := range defs {
		q := past(quiet, d, func(k pointClass) bool { return k != pointAny })
		s := past(spawn, d, func(k pointClass) bool { return k == pointSilent })
		if p := prev[d].prev; q == p && s == p {
			continue
		}
		rec.SkipNode, rec.SkipOp = append(rec.SkipNode, c), append(rec.SkipOp, d)
		rec.SkipKind, rec.SkipRef = append(rec.SkipKind, q.Kind), append(rec.SkipRef, q.Ref)
		rec.SpawnKind, rec.SpawnRef = append(rec.SpawnKind, s.Kind), append(rec.SpawnRef, s.Ref)
	}
	return work
}

// pointClassOf is the class of other-code definition d of f (strong: its chain row replaces; listedOrMade: its call
// set lists a write, it makes a result object, or it is the node before a write on the chain), and its steps.
func (gr *Graph) pointClassOf(f *fnInfo, d, oc uint32, strong, listedOrMade bool, rec *model.BelowRecord, held []bool,
	writes map[uint32]bool) (class pointClass, work int64) {
	x, b := f.x, f.b
	at, ok := f.mem[memKey{model.MemDef, d, oc}]
	if !ok || strong || listedOrMade || b.Ops.Kind[d] != model.OpCall || b.Ops.IteratesFunction(int(d)) || hasGap(x, d) {
		return pointAny, 1
	}
	site := f.value(d)
	if gr.Kinds[site] != KindValue || gr.Op[site] != model.OpCall || gr.Flags[site]&(FlagGap|FlagIndirect) != 0 {
		return pointAny, 1
	}
	if lo, hi := cellbind.LibRows(x, d); lo != hi {
		return pointAny, 1 // a library call: its rule's rows are routes of their own (memlib.go)
	}
	if handsOverAny(x, d) {
		return pointAny, 1
	}
	n := f.off[2] + at
	if gr.Flags[n] != 0 || gr.otherEdges(n) {
		return pointAny, 1
	}
	work = 1
	class = pointSilent
	if gr.syncAt[site] {
		class = pointSpawned
	}
	gr.callTargets(site, func(t uint32) {
		work++
		switch {
		case int(t) >= len(rec.Unknown) || rec.Unknown[t] != model.ReasonInvalid || held[rec.Set[t]],
			rec.Flags[t]&(model.BelowLibWrite|model.BelowWritesShared) != 0:
			class = pointAny
		case gr.Fn(t) && !gr.fns[t].absent && writesOwn(gr.fns[t], writes, t):
			class = pointAny
		case rec.Flags[t]&model.BelowSyncs != 0 && class == pointSilent:
			class = pointSpawned
		}
	})
	gr.bindCallees(site, func(to callee) {
		work++
		if writesOwn(to.f, writes, gr.callableOf(to.f)) {
			class = pointAny
		}
	})
	if class == pointSpawned && rec.Head.LibSpawned != 0 {
		class = pointAny // a library memory write where a spawn reaches carries no key (belowcall.go)
	}
	return class, work
}

// handsOverAny reports whether op c hands objects to other code for the first time: an operand whose origin set is
// closed, exposed to no other code before c and holds an object that is no function's value (a caller's cell is
// hidden past it, memsegment.go pastCall).
func handsOverAny(x *model.AcrossFacts, c uint32) bool {
	lo, hi := cellbind.SortedRun(len(x.Origins.Op), func(i int) uint32 { return uint32(x.Origins.Op[i]) }, c)
	for k := lo; k < hi; k++ {
		set := x.Origins.Set[k]
		if x.Origins.Operand[k] == model.OperandSelf || x.Origins.Before[k] != model.ExposureNone || x.Sets.Reason[set] != model.ReasonInvalid {
			continue
		}
		for _, m := range cellbind.Members(x, set) {
			if x.Objects.Kind[m] != model.ObjFunction {
				return true // (a function's value holds no cell: no cell's objects are among those it hands over)
			}
		}
	}
	return false
}

// otherEdges reports whether memory node n has a stored edge besides its chain's (Prev out and in, Hops, mem-merge
// and mem-def in: no backward rule reads mem-def in): a rule from a definition reads it (memory written, packed values,
// elements copied, library loads).
func (gr *Graph) otherEdges(n uint32) bool {
	for k := gr.Fwd.Off[n]; k < gr.Fwd.Off[n+1]; k++ {
		if gr.Fwd.Fam[k] != graphaccess.FamPrev {
			return true
		}
	}
	for k := gr.Rev.Off[n]; k < gr.Rev.Off[n+1]; k++ {
		switch gr.Rev.Fam[k] {
		case graphaccess.FamPrev, graphaccess.FamHops, graphaccess.FamMemMerge, FamMemDef:
		default:
			return true
		}
	}
	return false
}

// defUseHeld are the held record's def-use edges by memory node: from an other-code definition to the previous
// point for a key no spawned callable writes (quiet) and for one it does (spawn).
type defUseHeld struct {
	quiet, spawn map[uint32]uint32
	// spawnWritten memoises, per key node, whether a callable a spawn reaches writes it
	spawnWritten sync.Map
}

// holdDefUse indexes rec's def-use rows by the held memory nodes; a row of a callable the load does not hold, or
// naming a node it does not hold, is not held (the follow steps the stored Prev row there).
func (gr *Graph) holdDefUse(rec *model.BelowRecord) *defUseHeld {
	h := &defUseHeld{quiet: map[uint32]uint32{}, spawn: map[uint32]uint32{}}
	for i, c := range rec.SkipNode {
		if !gr.Fn(c) || gr.fns[c].absent || gr.fns[c].x == nil {
			continue
		}
		f := gr.fns[c]
		oc := cellbind.OtherCodeVar(f.x)
		from, ok := f.mem[memKey{model.MemDef, rec.SkipOp[i], oc}]
		if !ok {
			continue
		}
		if to, ok := f.mem[memKey{rec.SkipKind[i], rec.SkipRef[i], oc}]; ok {
			h.quiet[f.off[2]+from] = f.off[2] + to
		}
		if to, ok := f.mem[memKey{rec.SpawnKind[i], rec.SpawnRef[i], oc}]; ok {
			h.spawn[f.off[2]+from] = f.off[2] + to
		}
	}
	return h
}

// spawnWritten reports whether a callable a spawn reaches writes key node k (one of its writer rows' owners is
// BelowSpawned).
func (gr *Graph) spawnWritten(k uint32) bool {
	h := gr.below.defUse
	if v, ok := h.spawnWritten.Load(k); ok {
		return v.(bool)
	}
	w := false
	for _, kw := range gr.keyWriterRows(k) {
		if gr.belowFlag(kw.owner, model.BelowSpawned) {
			w = true
			break
		}
	}
	h.spawnWritten.Store(k, w)
	return w
}

// defUseTarget is the def-use edge's end for fact f at other-code definition n (false: the follow steps the stored
// Prev row): f carries a cell read's own read or a caller's cell, whose declaration keys are not empty (a read no key
// names is decided at every call, belowcall.go), and the held record has n's row.
func (r *run) defUseTarget(f fact) (uint32, bool) {
	gr := r.gr
	h := gr.below.defUse
	if h == nil || f.read == noRead || !gr.otherCode(f.node) {
		return 0, false
	}
	read := f.read
	if c, ok := gr.cellAt(read); ok {
		if c.role != cellCaller && c.role != cellOwn || c.read == noRead {
			return 0, false
		}
		read = c.read
	}
	if int(read) >= len(gr.Kinds) || gr.Kinds[read] != KindValue {
		return 0, false
	}
	keys := gr.keyNodes(read)
	if len(keys) == 0 {
		return 0, false
	}
	at := h.quiet
	for _, k := range keys {
		if gr.spawnWritten(k) {
			at = h.spawn
			break
		}
	}
	to, ok := at[f.node]
	return to, ok
}

// eachDefUsePrev takes fact f's def-use edge for the "memory before" rule (prev read out) and reports whether it
// did: the edge replaces the stored Prev row's (made once per node in the question's table, the stored row's Strong
// flag, slot and aux carried).
func (r *run) eachDefUsePrev(f fact, take func(a *Adj, k uint32)) bool {
	to, ok := r.defUseTarget(f)
	if !ok {
		return false
	}
	gr := r.gr
	if r.du == nil {
		r.du = &defUseMade{at: map[[2]uint32]uint32{}}
	}
	key := [2]uint32{f.node, to}
	k, made := r.du.at[key]
	if !made {
		var flag uint8
		var slot, aux uint32
		compl := model.CompletenessExact
		gr.Fwd.Edges(f.node, graphaccess.FamPrev, func(e uint32) {
			flag, slot, aux, compl = gr.Fwd.Flag[e], gr.Fwd.Slot[e], gr.Fwd.Aux[e], gr.Fwd.Compl[e]
		})
		a := &r.du.adj
		k = uint32(len(a.To))
		a.To, a.Fam, a.Kind = append(a.To, to), append(a.Fam, FamDefUsePrev), append(a.Kind, model.EdgeKStatic)
		a.Compl, a.Reason, a.Flag = append(a.Compl, compl), append(a.Reason, model.ReasonInvalid), append(a.Flag, flag)
		a.Slot, a.Aux = append(a.Slot, slot), append(a.Aux, aux)
		r.du.at[key] = k
	}
	take(&r.du.adj, k)
	return true
}

// defUseMade are the def-use edges a question took, one per (node, end).
type defUseMade struct {
	adj Adj
	at  map[[2]uint32]uint32
}
