package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A Solidity contract's state is a package variable by another name: every function of the contract runs on one storage
// instance (instance), and what names a cell of it is the declaration of the field. So a value written into a state
// variable stops at that declaration as one written into a package variable's object stops at the variable
// (memglobal_held.go), and goes on to the functions reading the field. The way there is the members from the instance to
// the object holding the field (anchor.keys).

// stateWrite is what is known of a field write of the storage instance: the field's declaration, the ways to the objects
// written, and why reads of it may be missed (ReasonInvalid: none is).
type stateWrite struct {
	decl uint32
	ways []string
	why  model.Reason
}

// stateWriteAt is the state write memory node n's op is; false where it writes no field of the instance's.
func (r *run) stateWriteAt(f *fnInfo, n uint32) (stateWrite, bool) {
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef || f.b.Ops.Kind[mk.ref] != model.OpFieldWrite {
		return stateWrite{}, false
	}
	wv := f.value(mk.ref)
	if w, ok := r.fw.states[wv]; ok {
		return w, len(w.ways) > 0
	}
	gr := r.gr
	var w stateWrite
	found := false
	gr.Fwd.Edges(wv, graphaccess.FamLink, func(k uint32) {
		if gr.Fwd.Kind[k] == model.EdgeVFieldWrite && gr.Fwd.Aux[k]&model.AuxPartCall == 0 && gr.Kinds[gr.Fwd.To[k]] == KindDecl {
			w.decl, found = gr.Fwd.To[k], true
		}
	})
	if set, ok := cellbind.WriteSet(f.b, f.x, mk.ref); found && ok && f.x.Sets.Reason[set] == model.ReasonInvalid {
		walk := newAnchorWalk()
		walk.ctx = r.ctx
		var as anchors
		for _, m := range cellbind.Members(f.x, set) {
			if gr.globalRooted(f, m) {
				as.add(gr.globalAnchors(f, m, walk))
			}
		}
		w.ways = instanceWays(as)
		if as.open || as.loaded {
			w.why = model.ReasonNoPointsTo // an object a pointer reaches: no stored row says every route that reads it
		} else if len(w.ways) > 0 && r.waysOf(w.decl).unread {
			w.why = model.ReasonNotBuilt
		}
		r.anchorSteps += walk.steps
		if walk.err != nil {
			r.fail(walk.err)
		}
	}
	r.fw.states[wv] = w
	r.fw.made += sliceHeld(w.ways)
	for _, way := range w.ways {
		r.fw.made += capacity.AllocBytes(int64(len(way)))
	}
	return w, len(w.ways) > 0
}

// instanceWays are the ways of the anchors that are the storage instance's, each once.
func instanceWays(as anchors) []string {
	var out []string
	for _, a := range as.of {
		if a.inst && !slices.Contains(out, a.keys) {
			out = append(out, a.keys)
		}
	}
	return out
}

// stateWaysOf are the ways of field declaration d's readers from the storage instance: at each, the objects whose field d
// the functions read as it stood at their entry.
func (r *run) stateWaysOf(d uint32) *variableWays {
	gr := r.gr
	vw := &variableWays{byName: map[string]*heldWay{}, start: &heldWay{}}
	walk := newAnchorWalk()
	walk.ctx = r.ctx
	gr.Fwd.Edges(d, graphaccess.FamLink, func(k uint32) {
		rv := gr.Fwd.To[k]
		if gr.Fwd.Kind[k] != model.EdgeVFieldRead || gr.Kinds[rv] != KindValue {
			return
		}
		g := gr.fns[gr.Owner[rv]]
		if g == nil || g.absent {
			vw.unread = true // a reader without facts: what it reads is not stated
			return
		}
		for _, m := range r.stateRead(g, rv) {
			for _, way := range instanceWays(gr.globalAnchors(g, m, walk)) {
				w := vw.byName[way]
				if w == nil {
					w = &heldWay{name: way}
					vw.byName[way] = w
				}
				if p := (heldPlace{gr.callableOf(g), m}); !slices.Contains(w.places, p) {
					w.places = append(w.places, p)
				}
			}
		}
	})
	r.anchorSteps += walk.steps
	if walk.err != nil {
		r.fail(walk.err)
	}
	return vw
}

// stateRead are the objects field read rv of g reads the field of where g's own rows lead to its entry; none for a read
// the declaration-wide row takes (declTaken), or one of an object no package variable or instance holds.
func (r *run) stateRead(g *fnInfo, rv uint32) []uint32 {
	gr := r.gr
	x, i := g.x, gr.Local(rv)
	rd, ok := cellbind.ReadRow(x, i)
	if !ok || x.Reads.Hops[rd].N == 0 || gr.declTaken(rv) {
		return nil
	}
	h := x.Reads.Hops[rd].Off
	if !reachesEntry(x, x.Hops.Partition[h], cellbind.Node{Kind: x.Hops.Kind[h], Ref: x.Hops.Ref[h]}) {
		return nil
	}
	at, slot := cellbind.ReadBase(g.b, i)
	set, ok := cellbind.OriginSet(x, at, slot)
	if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
		return nil
	}
	ms := cellbind.Members(x, set)
	if slices.ContainsFunc(ms, func(m uint32) bool { return !gr.globalRooted(g, m) }) {
		return nil
	}
	return ms
}

// stateReads adds the steps from memory node n, for the written cell id its op wrote into the storage instance, to the
// field's declaration.
func (r *run) stateReads(n, id uint32, add func(to, site, cell uint32)) {
	wc, left, ok := r.written(id, n)
	if !ok || len(left) == 0 || wc.away || wc.held || wc.lib != 0 || wc.v.Kind != model.PartitionField {
		return
	}
	w, ok := r.stateWriteAt(r.gr.fns[wc.owner], n)
	if !ok {
		return
	}
	if w.why != model.ReasonInvalid {
		r.forwardBreak(n, id, w.why, detailGlobalReads)
	}
	for _, way := range w.ways {
		if r.waysOf(w.decl).byName[way] != nil {
			add(w.decl, 0, r.gr.cellOf(cellKey{owner: w.decl, v: wc.v, role: cellVariable, path: wc.path, way: way}))
		}
	}
}
