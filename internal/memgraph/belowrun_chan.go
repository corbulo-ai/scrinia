package memgraph

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's channel alias decision (model.BelowRecord ChanElems, ChanOpen, ChanRecvs): link names a channel by
// the declaration that holds it (a field, a package variable: its elements node, which every send on it and every
// receive from it through that declaration or a local copy of it names). A channel is a reference: the same channel
// is also used through every other copy of it — handed to a parameter, returned, captured, stored into another
// declaration — and a send or receive through such a copy names no elements node. A question crossing the elements
// node (a value sent, followed to the receives; a value received, followed back to the sends) is complete only when
// every send and receive of the channels the declaration holds is known.
//
// Each channel op's channel is read from the generation's value-flow record (flowChanUses: the makes it may be, closed
// or Open), test code included. Per elements node E, its channels are the makes of the ops link names at E:
//   - a receive no link row names whose makes share one of E's is a receive of E's elements through a copy
//     (ChanRecvs): FamDeclRead takes it as it takes E's stored receive rows;
//   - a send no link row names whose makes share one of E's is a send on E's elements through a copy (ChanSends):
//     FamElemsWrite takes it, from the send's own variable's memory node, as it takes E's stored send rows;
//   - E is open (ChanOpen: the held node has neither FlagReadersClosed nor FlagWritersClosed, and a question crossing
//     it breaks there, queries/common.json chan-alias-break-*) when its own ops' channels are open, its
//     declaration's reader or writer set is open (code outside the stored rows may hold one of its channels), or code
//     outside the repository may hold one of its makes (the record's channel escapes, for their reason).

// chanRecvOps are the ops that receive from a channel (model.ChanOperand); chanOps adds the sends.
var (
	chanRecvOps = map[model.OpKind]bool{model.OpChanRecv: true, model.OpIterElem: true}
	chanOps     = map[model.OpKind]bool{model.OpChanSend: true, model.OpChanRecv: true, model.OpIterElem: true}
)

// chanAliases fills rec's channel alias columns from the value-flow record flow (flowChanUses); it returns its steps.
// It asks no question, so it reads nothing of rec but what it writes.
func (gr *Graph) chanAliases(ctx context.Context, rec *model.BelowRecord, flow *model.ValueFlowRecord) (int64, error) {
	uses, outside, err := gr.flowChanUses(flow, "below", chanOps, func(_ uint32, f *fnInfo) []uint32 { return chanCandidates(f, chanOps) })
	if err != nil {
		return 0, err
	}
	var work int64
	at := make(map[uint32]int, len(uses)) // op value node → its row of uses
	byRoot := map[uint32][]int{}          // make → the uses sharing it
	for i, u := range uses {
		at[u.node] = i
		for x := range u.o.roots {
			byRoot[x] = append(byRoot[x], i)
		}
		work++
	}
	in := model.NewInterner(&rec.ChanElems)
	for e, k := range gr.Kinds {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if k != KindElems {
			continue
		}
		named := map[uint32]bool{}
		gr.Fwd.Edges(uint32(e), graphaccess.FamLink, func(x uint32) {
			if gr.Fwd.Kind[x] == model.EdgeVChanRecv {
				named[gr.Fwd.To[x]] = true
			}
		})
		gr.Rev.Edges(uint32(e), graphaccess.FamLink, func(x uint32) {
			if gr.Rev.Kind[x] == model.EdgeVChanSend {
				named[gr.Rev.To[x]] = true
			}
		})
		if len(named) == 0 {
			continue // a collection's elements
		}
		in.Intern(gr.NodeID(uint32(e)))
		why, recvs, sends := gr.chanElems(uint32(e), named, uses, at, byRoot, outside)
		work += int64(len(named) + len(recvs) + len(sends))
		rec.ChanOpen = append(rec.ChanOpen, why)
		rec.ChanRecvs = append(rec.ChanRecvs, model.Span{Off: uint32(len(rec.ChanRecvNode)), N: uint32(len(recvs))})
		for _, x := range recvs {
			rec.ChanRecvNode, rec.ChanRecvOp = append(rec.ChanRecvNode, gr.Owner[x]), append(rec.ChanRecvOp, gr.Local(x))
		}
		rec.ChanSends = append(rec.ChanSends, model.Span{Off: uint32(len(rec.ChanSendNode)), N: uint32(len(sends))})
		for _, x := range sends {
			rec.ChanSendNode, rec.ChanSendOp = append(rec.ChanSendNode, gr.Owner[x]), append(rec.ChanSendOp, gr.Local(x))
		}
	}
	return work, nil
}

// chanClosed are the flags of a channel's elements node whose sends and receives are all known: every receive (its
// readers) and every send (its writers) is a stored row or a receive through a copy the record names.
const chanClosed = FlagReadersClosed | FlagWritersClosed

// holdChanAliases holds the channel alias decision of below record rec: the receives through a copy of each elements
// node's channels (FamDeclRead takes them, eachEdge), and chanClosed on each node whose sends and receives are all
// known. A channel's elements node the record decides nothing of is open (neither flag): without a record (a load
// before the below run stores it), with an Absent one (the run failed), or one written before the decision was
// stored. A callable this load does not hold (a per-scope load) has no receive here.
func (gr *Graph) holdChanAliases(rec *model.BelowRecord) {
	gr.chanRecv, gr.chanElemsOf, gr.chanSend, gr.chanSentTo, gr.chanSendOps, gr.chanOpSentTo = nil, nil, nil, nil, nil, nil
	for e, k := range gr.Kinds {
		if k == KindElems {
			gr.Flags[e] &^= chanClosed
		}
	}
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return
	}
	for i := range rec.ChanElems.Spans {
		e, err := gr.NodeOf(rec.ChanElems.At(model.StrIx(i)))
		if err != nil || gr.Kinds[e] != KindElems {
			continue
		}
		if rec.ChanOpen[i] == model.ReasonInvalid {
			gr.Flags[e] |= chanClosed
		}
		sp := rec.ChanRecvs[i]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			c := rec.ChanRecvNode[k]
			if int(c) >= len(gr.fns) || gr.fns[c] == nil || gr.fns[c].absent {
				continue
			}
			x := gr.fns[c].value(rec.ChanRecvOp[k])
			if gr.chanRecv == nil {
				gr.chanRecv, gr.chanElemsOf = map[uint32][]uint32{}, map[uint32][]uint32{}
			}
			gr.chanRecv[e] = append(gr.chanRecv[e], x)
			gr.chanElemsOf[x] = append(gr.chanElemsOf[x], e)
		}
		sp = rec.ChanSends[i]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			c := rec.ChanSendNode[k]
			if int(c) >= len(gr.fns) || gr.fns[c] == nil || gr.fns[c].absent {
				continue
			}
			if gr.chanSend == nil {
				gr.chanSend, gr.chanSentTo = map[uint32][]uint32{}, map[uint32][]uint32{}
				gr.chanSendOps, gr.chanOpSentTo = map[uint32][]uint32{}, map[uint32][]uint32{}
			}
			x := gr.fns[c].value(rec.ChanSendOp[k])
			gr.chanSendOps[e] = append(gr.chanSendOps[e], x)
			gr.chanOpSentTo[x] = append(gr.chanOpSentTo[x], e)
			// a send control never reaches writes nothing: derive across gives it no memory node, and it has no row
			gr.ownDefNodes(gr.fns[c], rec.ChanSendOp[k], func(m uint32) {
				gr.chanSend[e] = append(gr.chanSend[e], m)
				gr.chanSentTo[m] = append(gr.chanSentTo[m], e)
			})
		}
	}
}

// chanElems decides elements node e, whose stored rows name the sends and receives named: why its channels' sends
// and receives are not all known (ReasonInvalid: they are), and the receives and the sends through a copy of them,
// each in (callable, op) order. A send through a copy whose channel's makes share one of e's is a sender of e's
// elements (it may send on one of e's channels), whatever else it may send on. A send or receive whose channel is open
// opens no other node: what the value-flow record does not name there is no make of the repository's (a make that
// reaches what the run does not follow escapes, and e's own makes escaping open e).
func (gr *Graph) chanElems(e uint32, named map[uint32]bool, uses []chanUse, at map[uint32]int, byRoot map[uint32][]int,
	outside []*chanOrigin) (why model.Reason, recvs, sends []uint32) {
	why = model.ReasonInvalid
	opened := func(r model.Reason) { // the least reason, whatever order the maps are visited in
		if why == model.ReasonInvalid || r < why {
			why = r
		}
	}
	own := &chanOrigin{roots: map[uint32]bool{}}
	for x := range named {
		i, ok := at[x]
		if !ok {
			opened(model.ReasonNotBuilt) // a stored row from an op whose channel was not followed (its facts are absent)
			continue
		}
		o := uses[i].o
		for root := range o.roots {
			own.roots[root] = true
		}
		if o.open {
			opened(o.why)
		}
	}
	switch d, ok := gr.Decl(e); {
	case gr.Flags[e]&FlagOutside != 0:
		opened(model.ReasonOutsideCode)
	case !ok:
		opened(model.ReasonNotBuilt)
	default:
		// a declaration's elements: code outside its stored rows may read or write the declaration. The elements of a
		// channel a make creates (link names the make, cellNodes) have no declaration: its origins are all of it
		d.Plane = KindDecl
		if dn, held := gr.Decls[d]; held && (gr.Flags[dn]&FlagWritersOpen != 0 || gr.Flags[dn]&FlagReadersClosed == 0) {
			opened(model.ReasonOutsideCode)
		}
	}
	seen := map[int]bool{}
	for root := range own.roots {
		for _, i := range byRoot[root] {
			if seen[i] {
				continue
			}
			seen[i] = true
			switch u := uses[i]; {
			case named[u.node]:
			case chanRecvOps[u.kind]:
				recvs = append(recvs, u.node)
			default:
				sends = append(sends, u.node)
			}
		}
	}
	for _, x := range outside {
		if x.shares(own) {
			opened(x.esc) // code outside the repository may hold one of its channels
		}
	}
	byOp := func(a, b uint32) int {
		if c := int(gr.Owner[a]) - int(gr.Owner[b]); c != 0 {
			return c
		}
		return int(gr.Local(a)) - int(gr.Local(b))
	}
	slices.SortFunc(recvs, byOp)
	slices.SortFunc(sends, byOp)
	return why, recvs, sends
}
