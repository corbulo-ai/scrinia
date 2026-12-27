package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The elements write (spec 8 §3.2, a join, no decision): a store into the elements of a collection or channel a
// declaration holds (`registry[k] = v`, `s.ch <- v`) reaches the declaration's elements node from the store's memory
// node of its own variable (the write's first Prev row, cellbind.FirstPrev) — the same node its reads in the storing
// function and the cross-call bindings start from. The stored link row (VElemStore, VChanSend) starts at the op's
// value; FamElemsWrite is that row re-shaped to start at M(MemDef, op, own variable), Kind the link row's. Which reads
// the elements node reaches stays R3's (FamDeclRead, a view over the stored load rows).
//
// A store in a callable whose derived or across facts are absent (a body with a protected region, derive's
// ReasonNotBuilt; a budget) has no memory node: its row starts at the op's value, which carries FlagAbsent, so a
// question crossing the elements node reaches that writer and is open there with the "absent" break (a named Open,
// slice 2.8.5a) — never closed without it.

// elemKinds are the link edge kinds of a store into a declaration's elements.
var elemKinds = map[model.EdgeKind]bool{model.EdgeVElemStore: true, model.EdgeVChanSend: true}

// elemsRow is one VElemStore/VChanSend link row of a store into an elements node.
type elemsRow struct {
	to    uint32
	kind  model.EdgeKind
	compl model.Completeness // the link row's completeness, carried to the FamElemsWrite row
}

// elemsTo are op value v's link rows into elements nodes.
func (gr *Graph) elemsTo(v uint32) []elemsRow {
	var es []elemsRow
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		if to := gr.Fwd.To[k]; elemKinds[gr.Fwd.Kind[k]] && gr.Kinds[to] == KindElems {
			es = append(es, elemsRow{to: to, kind: gr.Fwd.Kind[k], compl: gr.Fwd.Compl[k]})
		}
	})
	return es
}

// elemsWriteRows appends op i's (value node v) FamElemsWrite rows: its own variable's memory node → each elements
// node its VElemStore/VChanSend link rows name. A store with such a row and no such memory node gets no row here
// and fails the load in elemsWriteCheck.
func (gr *Graph) elemsWriteRows(out []row, f *fnInfo, i, v uint32) []row {
	es := gr.elemsTo(v)
	if len(es) == 0 {
		return out
	}
	gr.ownDefNodes(f, i, func(m uint32) {
		for _, e := range es {
			out = append(out, row{from: m, to: e.to, fam: FamElemsWrite, kind: e.kind, compl: e.compl})
		}
	})
	return out
}

// ownDefNodes visits the memory nodes of store op i of f of its own variable (the write's first Prev row,
// cellbind.FirstPrev): where its FamElemsWrite rows start.
func (gr *Graph) ownDefNodes(f *fnInfo, i uint32, visit func(m uint32)) {
	n, ok := cellbind.FirstPrev(f.x, i)
	if !ok {
		return
	}
	part := f.x.Prev.Partition[n]
	gr.Fwd.Edges(f.value(i), FamMemDef, func(d uint32) {
		if gr.Fwd.Slot[d] == part {
			visit(gr.Fwd.To[d])
		}
	})
}

// sentThroughCopy are the rows of family fam the held below record's channel alias decision adds (BelowRecord
// ChanSends), as a stored send row's: FamElemsWrite from memory node n, a send's own variable's node, to the elements
// nodes it sends on through a copy, and FamLink from n, the send op's value (a == gr.Fwd); or into elements node n
// from those sends (a == gr.Rev). Each a candidate (ClosedSet) of kind VChanSend.
func (gr *Graph) sentThroughCopy(a *Adj, n uint32, fam graphaccess.Family, visit func(a *Adj, k uint32)) {
	var tos []uint32
	switch {
	case fam == FamElemsWrite && a == &gr.Rev:
		tos = gr.chanSend[n]
	case fam == FamElemsWrite:
		tos = gr.chanSentTo[n]
	case a == &gr.Rev:
		tos = gr.chanSendOps[n]
	default:
		tos = gr.chanOpSentTo[n]
	}
	for _, to := range tos {
		v := Adj{To: []uint32{to}, Fam: []graphaccess.Family{fam}, Kind: []model.EdgeKind{model.EdgeVChanSend},
			Compl: []model.Completeness{model.CompletenessClosedSet}, Reason: []model.Reason{model.ReasonInvalid},
			Flag: []uint8{0}, Slot: []uint32{0}, Aux: []uint32{0}, rev: a == &gr.Rev}
		visit(&v, 0)
	}
}

// absentRowHooks are the join phase's row hooks of a callable whose derived or across facts are absent: only rows
// that need no derived fact — its stores into declarations' elements.
var absentRowHooks = []func(gr *Graph, out []row, f *fnInfo, clock *famClock) []row{
	(*Graph).absentElemsWriteRows,
}

// rowHooks are callable f's join-phase row hooks: fnRowHooks, or absentRowHooks when its facts are absent.
func rowHooks(f *fnInfo) []func(gr *Graph, out []row, f *fnInfo, clock *famClock) []row {
	if f.absent {
		return absentRowHooks
	}
	return fnRowHooks
}

// absentElemsWriteRows appends the FamElemsWrite rows of absent callable f's stores: from each store op's value
// (FlagAbsent) to each elements node its link rows name — f has no memory node to start from.
func (gr *Graph) absentElemsWriteRows(out []row, f *fnInfo, clock *famClock) []row {
	clock.mark(FamElemsWrite)
	for i := range f.b.Ops.Kind {
		v := f.value(uint32(i))
		for _, e := range gr.elemsTo(v) {
			out = append(out, row{from: v, to: e.to, fam: FamElemsWrite, kind: e.kind, compl: e.compl})
		}
	}
	return out
}

// elemsWriteCheck fails the load at a store whose elements link row has no FamElemsWrite row from one of its memory
// nodes, or from the op's own value when its callable's facts are absent (an index defect, spec 8 §3.2): without it
// the store would be dropped silently, since reach and origins cross the elements node only over that row. A store
// control never reaches (after a call that never returns, in a block no path enters: derive.LiveOf) writes nothing:
// derive across gives it no memory node, and it has no row to have.
func (gr *Graph) elemsWriteCheck() error {
	live := map[*fnInfo][]bool{}
	for v := range gr.Kinds {
		if gr.Kinds[v] != KindValue {
			continue
		}
		var missing []uint32
		gr.Fwd.Edges(uint32(v), graphaccess.FamLink, func(k uint32) {
			to := gr.Fwd.To[k]
			if !elemKinds[gr.Fwd.Kind[k]] || gr.Kinds[to] != KindElems {
				return
			}
			found := false
			if gr.Flags[v]&FlagAbsent != 0 {
				gr.Fwd.Edges(uint32(v), FamElemsWrite, func(w uint32) { found = found || gr.Fwd.To[w] == to })
			} else {
				gr.Fwd.Edges(uint32(v), FamMemDef, func(d uint32) {
					gr.Fwd.Edges(gr.Fwd.To[d], FamElemsWrite, func(w uint32) { found = found || gr.Fwd.To[w] == to })
				})
			}
			if !found {
				missing = append(missing, to)
			}
		})
		if len(missing) > 0 && !gr.deadOp(uint32(v), live) {
			return fmt.Errorf("memgraph: element store %s (op %d) has an elements row to %s but no memory node of its own variable",
				gr.NodeID(uint32(v)), gr.Local(uint32(v)), gr.NodeID(missing[0]))
		}
	}
	return nil
}

// deadOp reports whether value node v is the value of an op control never reaches in its callable with derived
// facts (derive.LiveOf over the stored facts, computed once per callable into live).
func (gr *Graph) deadOp(v uint32, live map[*fnInfo][]bool) bool {
	f, ok := gr.fnAt(v)
	if !ok || f.x == nil {
		return false
	}
	ops, ok := live[f]
	if !ok {
		var w uncharged
		ops = derive.LiveOf(f.b, f.d, derive.FlowOf(f.b, f.d, w), w).Ops
		live[f] = ops
	}
	i := gr.Local(v)
	return int(i) < len(ops) && !ops[i]
}

// uncharged is the work counter of facts recomputed from stored ones at load: the derivation that stored them was
// charged already.
type uncharged struct{}

func (uncharged) Add(int)    {}
func (uncharged) Over() bool { return false }
