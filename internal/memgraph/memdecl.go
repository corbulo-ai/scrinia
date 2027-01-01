package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamDeclRead is a cell read's declaration-wide edge: the stored link row (VFieldRead, VElemLoad, VChanRecv) from
// the declaration's or the collection's node (every writer in any function) to the read, taken by a question only
// where the read's stored objects do not say what the cell holds (declTaken). It is a view over the stored link
// rows, filtered when a question steps it (eachEdge); nothing of it is stored or made at load. A view edge is a
// candidate (ClosedSet) and carries the link row's kind.
const FamDeclRead graphaccess.Family = 64

func init() {
	Families = append(Families, FamDeclRead)
	familyNames[FamDeclRead] = "decl-read"
}

// eachEdge calls visit with each edge of family fam at node n in direction a (gr.Fwd or gr.Rev): the stored rows,
// for the view family FamDeclRead the stored link rows it views, each through a one-row table of its own, for
// FamElemsWrite and FamLink besides their stored rows the sends through a copy of a channel (sentThroughCopy), or for the view
// families FamGuardOf and FamNearestGuard the rows of the stored guard table (guard_view.go), for FamExitGuard the stored exit facts
// (exit_guard.go), for FamIdentity the stored use identities (value_identity.go), for FamArg and FamRet besides their
// stored rows the dispatched calls' rows the hubs bind (dispatch_hub.go), for FamCreationCall besides them the calls that
// read a field of an object not told apart (field_calls.go).
func (gr *Graph) eachEdge(a *Adj, n uint32, fam graphaccess.Family, visit func(a *Adj, k uint32)) {
	if fam == FamGuardOf || fam == FamNearestGuard {
		gr.guardEdges(fam, a == &gr.Rev, n, visit)
		return
	}
	if fam == FamExitGuard {
		gr.exitGuardEdges(a == &gr.Rev, n, visit)
		return
	}
	if fam == FamIdentity {
		gr.identityEdges(a == &gr.Rev, n, visit)
		return
	}
	if fam == FamElemsWrite || fam == graphaccess.FamLink && gr.chanSendOps != nil {
		a.Edges(n, fam, func(k uint32) { visit(a, k) })
		gr.sentThroughCopy(a, n, fam, visit) // the sends through a copy of a channel (the below run's channel alias decision)
		return
	}
	if fam == FamArg || fam == FamRet {
		a.Edges(n, fam, func(k uint32) { visit(a, k) })
		gr.dispatchEdges(a == &gr.Rev, n, fam, visit) // the dispatched calls' rows (dispatch_hub.go)
		return
	}
	if fam == FamCreationCall {
		a.Edges(n, fam, func(k uint32) { visit(a, k) })
		gr.fieldCallEdges(a == &gr.Rev, n, visit) // the calls of what any object's field holds (field_calls.go)
		return
	}
	if fam != FamDeclRead {
		a.Edges(n, fam, func(k uint32) { visit(a, k) })
		return
	}
	view := func(to uint32, kind model.EdgeKind, alias bool) {
		read := n
		if a == &gr.Fwd {
			read = to
		}
		// a receive through a copy of the channel takes it always: what it receives is sent through the declaration's
		// copies by other code at any time, which no memory follow from the receive's own objects reaches
		if gr.Kinds[read] != KindValue || !alias && !gr.declTaken(read) {
			return
		}
		v := Adj{To: []uint32{to}, Fam: []graphaccess.Family{FamDeclRead}, Kind: []model.EdgeKind{kind},
			Compl: []model.Completeness{model.CompletenessClosedSet}, Reason: []model.Reason{model.ReasonInvalid},
			Flag: []uint8{0}, Slot: []uint32{0}, Aux: []uint32{0}, rev: a == &gr.Rev}
		visit(&v, 0)
	}
	a.Edges(n, graphaccess.FamLink, func(k uint32) {
		if ek := a.Kind[k]; ek == model.EdgeVFieldRead || ek == model.EdgeVElemLoad || ek == model.EdgeVChanRecv {
			view(a.To[k], ek, false)
		}
	})
	// a receive through a copy of a channel the elements node's declaration holds (the below run's channel alias
	// decision, belowrun_chan.go): a receive of its elements as a stored receive row is
	tos := gr.chanRecv[n]
	if a == &gr.Rev {
		tos = gr.chanElemsOf[n]
	}
	for _, to := range tos {
		view(to, model.EdgeVChanRecv, true)
	}
}

// EachEdge calls visit with each edge of family fam at node n in adjacency dir, a view family's included, each with
// the table it stands in (the graph's, or the view's own).
func (gr *Graph) EachEdge(dir Adjacency, n uint32, fam graphaccess.Family, visit func(a *Adj, k uint32)) {
	gr.eachEdge(gr.adj(dir), n, fam, visit)
}

// declTaken reports whether a question takes cell read n's declaration-wide edge (FamDeclRead): where the stored
// objects do not say what the cell holds at the read. That is when its base set is open, its rows have none, or its
// own rows reach the entry and an object of its set entered from where the question follows no binding of its cells:
// read from state (ObjRead, ObjGlobal) other than a package variable's or an instance's object the question follows
// (memglobal.go), a parameter of an entry or of a callable whose callers are not all known, the result of a call with
// an across gap or no repository callee, a capture, or any other object not created here. An object created here, a
// result of a call with a repository callee with facts (memcall.go: the follow enters it) and a parameter of a
// callable whose callers are all known, one call at least passing a closed argument set (memcaller.go: the follow
// goes to it), are followed.
func (gr *Graph) declTaken(n uint32) bool {
	c := gr.Owner[n]
	if c == model.NoIndex || !gr.Fn(c) || gr.fns[c].absent {
		return false
	}
	f := gr.fns[c]
	i := gr.Local(n)
	if i >= uint32(len(f.b.Ops.Kind)) {
		return false
	}
	if k := f.b.Ops.Kind[i]; k != model.OpFieldRead && k != model.OpElemRead && k != model.OpChanRecv && k != model.OpIterElem && k != model.OpIterKey {
		return false
	}
	x, b := f.x, f.b
	rd, ok := cellbind.ReadRow(x, i)
	if !ok || x.Reads.Compl[rd] == model.CompletenessOpen || x.Reads.Hops[rd].N == 0 {
		return true
	}
	if _, part := gr.libPart(f, i); part {
		return false // a part of what a library call made: the call's result says what it holds (libPart)
	}
	at, slot := cellbind.ReadBase(b, i)
	set, ok := cellbind.OriginSet(x, at, slot)
	if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
		return true
	}
	sp := x.Reads.Hops[rd]
	if !reachesEntry(x, x.Hops.Partition[sp.Off], cellbind.Node{Kind: x.Hops.Kind[sp.Off], Ref: x.Hops.Ref[sp.Off]}) {
		return false // the read's own rows end at writes on every path: what it holds is stored here
	}
	members := cellbind.Members(x, set)
	if gr.globalFollowed(f, n, members) {
		return false // a package variable's or an instance's cell: the question follows its writers (memglobal.go)
	}
	if gr.siteValueReads(f, n, members) {
		return false // a call-site state's value (a ref's current): its payload rows are every source of the cell
	}
	// the caller set as the reach run states it (callersOpen): a callable open only because its value is taken is
	// closed once no trajectory of a value of it breaks, its calls through the values named
	paramsBound := gr.cl.Nodes.Flags[c]&EntryFlags == 0 && !gr.callerSetOpen(c)
	if paramsBound {
		paramsBound = gr.someCallerPasses(c)
	}
	for _, m := range members {
		if gr.unfollowed(f, m, paramsBound, 0) {
			return true
		}
	}
	return false
}

// globalFollowed reports whether the question follows field read n of f, whose base set is members, by the writers
// of a package variable's or an instance's cell: a field read every member of whose set is rooted at one with known
// anchors.
func (gr *Graph) globalFollowed(f *fnInfo, n uint32, members []uint32) bool {
	if _, ok := gr.readField(n); !ok || len(members) == 0 {
		return false
	}
	for _, m := range members {
		if !gr.globalRooted(f, m) || gr.globalAnchors(f, m, newAnchorWalk()).open {
			return false
		}
	}
	return true
}

// siteValueReads reports whether read n of f reads a call-site state's value in every object of its base set
// (members): each the result of a call whose rows state the value member n reads (mementry.go siteValueRead).
func (gr *Graph) siteValueReads(f *fnInfo, n uint32, members []uint32) bool {
	x := f.x
	for _, m := range members {
		if x.Objects.Kind[m] != model.ObjResult || !gr.siteValueRead(f, n, cellbind.ResultCall(f.b, x.Objects.Op[m])) {
			return false
		}
	}
	return len(members) > 0
}

// unfollowed reports whether object m of a read of f entered from where the question follows no binding of its
// cells (declTaken).
func (gr *Graph) unfollowed(f *fnInfo, m uint32, paramsBound bool, depth int) bool {
	x, b := f.x, f.b
	switch x.Objects.Init[m] {
	case model.InitZero, model.InitWritten, model.InitOperand:
		return false
	case model.InitParent:
		if depth > len(x.Objects.Kind) {
			return true
		}
		for _, p := range cellbind.Members(x, x.Objects.Parent[m]) {
			if gr.unfollowed(f, p, paramsBound, depth+1) {
				return true
			}
		}
		return false
	case model.InitGiven, model.ObjectInitInvalid:
	}
	if x.Objects.Kind[m] == model.ObjParam {
		return !paramsBound
	}
	if x.Objects.Kind[m] != model.ObjResult {
		return true // read from state, a capture, or any other object not created here
	}
	c := cellbind.ResultCall(b, x.Objects.Op[m])
	if hasGap(x, c) {
		return true
	}
	bound := false
	gr.bindCallees(f.value(c), func(to callee) { bound = bound || to.givesResult() })
	return !bound // no repository callee with facts the follow enters (none in the repository too)
}

// someCallerPasses reports whether a call of callable g passes its arguments where the follow goes on to the caller:
// a caller with facts, no across gap row at the call (memcaller.go bindSite decides each argument's set).
func (gr *Graph) someCallerPasses(g uint32) bool {
	some := false
	gr.callerSites(g, func(cs callerSite) {
		if f := gr.fns[gr.Owner[cs.site]]; f != nil && !f.absent {
			if _, gapped := gapReason(f.x, gr.Local(cs.site)); !gapped {
				some = true
			}
		}
	})
	return some
}

// The part-call writes of a declaration (spec 8 §1.1 B): a link VFieldWrite row with AuxPartCall at a field's
// declaration names a call on the field's implicit address whose callee changes the field in place; each repository
// callee's part writes below its receiver (cellbind.PartWrites) are writers of the field, a candidate always (the
// declaration's own break already says "same object not proven"). The question makes them as FamCellBind edges when
// it reaches the declaration (callee write → declaration, read in, pushed through the call) or a callee's write (read
// out, popped); nothing of them is stored or made at load.

// partCalls are a question's made part-call edges: in at a declaration (reverse rows), out at a callee's memory node,
// each made once per node.
type partCalls struct {
	in, out Adj
	at      map[[2]uint32][]uint32 // (node, direction) → its edges
}

// eachPartCall takes fact f's made part-call edges for a FamCellBind rule.
func (r *run) eachPartCall(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	gr, n := r.gr, f.node
	if fam != FamCellBind || dir == In && gr.Kinds[n] != KindDecl || dir == Out && gr.Kinds[n] != KindMemory {
		return
	}
	if r.pc == nil {
		r.pc = &partCalls{in: Adj{rev: true}, at: map[[2]uint32][]uint32{}}
	}
	pc := r.pc
	a := &pc.out
	if dir == In {
		a = &pc.in
	}
	key := [2]uint32{n, uint32(dir)}
	ks, ok := pc.at[key]
	if !ok {
		add := func(to, site uint32) {
			ks = append(ks, uint32(len(a.To)))
			a.To, a.Fam, a.Kind = append(a.To, to), append(a.Fam, FamCellBind), append(a.Kind, model.EdgeInvalid)
			a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
			a.Slot, a.Aux = append(a.Slot, site), append(a.Aux, 0)
		}
		if dir == In {
			gr.partCallWrites(n, add)
		} else {
			gr.partCallsOf(n, add)
		}
		pc.at[key] = ks
	}
	for _, k := range ks {
		take(a, k)
	}
}

// partCallWrites visits each part-call write of declaration d (from, a callee's memory node, and the call's site), and
// reports whether every part-call row of d delivered one: what each such call's callee wrote below the field is
// followed, so the state_at_call break "a call changes the field in place" does not fire (FlagPartCallBound, set by
// the question). A call with an across gap, or no repository callee with facts, delivers none: its facts are missing
// and the break states them.
func (gr *Graph) partCallWrites(d uint32, visit func(from, site uint32)) bool {
	rows, all := 0, true
	gr.Rev.Edges(d, graphaccess.FamLink, func(e uint32) {
		if gr.Rev.Kind[e] != model.EdgeVFieldWrite || gr.Rev.Aux[e]&model.AuxPartCall == 0 {
			return
		}
		rows++
		site := gr.Rev.To[e]
		got := false
		gr.partCallAt(site, func(from uint32) { got = true; visit(from, site) })
		all = all && got
	})
	return rows > 0 && all
}

// partCallsOf visits each declaration a part-call write at memory node m changes (to) and the call's site: the
// part-call rows at the calls of m's callable whose part writes include m.
func (gr *Graph) partCallsOf(m uint32, visit func(to, site uint32)) {
	g := gr.Owner[m]
	if !gr.Fn(g) || gr.fns[g].absent {
		return
	}
	gr.callerSites(g, func(cs callerSite) {
		site := cs.site
		gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
			if gr.Fwd.Kind[e] != model.EdgeVFieldWrite || gr.Fwd.Aux[e]&model.AuxPartCall == 0 {
				return
			}
			d := gr.Fwd.To[e]
			gr.partCallAt(site, func(from uint32) {
				if from == m {
					visit(d, site)
				}
			})
		})
	})
}

// partCallAt visits the memory nodes of the part writes, below the receiver, of each repository callee of call value
// site (none for a call with an across gap: the no_rule break states the call).
func (gr *Graph) partCallAt(site uint32, visit func(from uint32)) {
	c := gr.Owner[site]
	if !gr.Fn(c) || gr.fns[c].absent || hasGap(gr.fns[c].x, gr.Local(site)) {
		return
	}
	gr.bindCallees(site, func(to callee) {
		g := to.f
		pm, ok := to.param(cellbind.SlotB)
		if !ok {
			return
		}
		cellbind.PartWrites(g.b, g.x, []uint32{pm}, nil, false, func(w, p uint32) {
			if from, ok := g.mem[memKey{model.MemDef, w, p}]; ok {
				visit(g.off[2] + from)
			}
		})
	})
}

// reachesEntry reports whether variable p's rows from node n reach the function's entry on some path: back through
// merges and through each definition that does not replace the cell (Prev rows not Strong).
func reachesEntry(x *model.AcrossFacts, p uint32, n cellbind.Node) bool {
	memo := map[cellbind.Node]bool{}
	var walk func(n cellbind.Node) bool
	walk = func(n cellbind.Node) bool {
		if r, ok := memo[n]; ok {
			return r
		}
		memo[n] = false // a cycle adds no path to the entry
		r := false
		switch n.Kind {
		case model.MemEntry:
			r = true
		case model.MemMerge:
			sp := x.MemMerges.In[n.Ref]
			for k := sp.Off; k < sp.Off+sp.N && !r; k++ {
				r = walk(cellbind.Node{Kind: x.MemIn.Kind[k], Ref: x.MemIn.Ref[k]})
			}
		case model.MemDef:
			if pr, ok := cellbind.PrevRow(x, n.Ref, p); ok && x.Prev.Strong[pr] == 0 {
				r = walk(cellbind.Node{Kind: x.Prev.Kind[pr], Ref: x.Prev.Ref[pr]})
			}
		case model.MemInvalid:
		}
		memo[n] = r
		return r
	}
	return walk(n)
}
