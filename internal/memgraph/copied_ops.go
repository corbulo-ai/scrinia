package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// opWay is which of the operations one piece of source stands for an op is.
type opWay struct {
	first      uint32 // the first of them, the piece's
	number, of int
}

// waysOf are the callable's ops that stand for a piece of source beside others: a front end translates the cleanup of a
// try once for each way that leaves it (model.Regions), so one call in a finally is an op for each. They are of one
// kind, at the same first and last byte, whatever they run: each may have another callee. An op a macro's expansion made, or one the language inserts, has the place of
// what stands for it, and is none of them. Made once per callable, at the first op of it an answer shows.
func (f *fnInfo) waysOf() map[uint32]opWay {
	f.waysOnce.Do(func() {
		type piece struct {
			kind model.OpKind
			sub  uint8
			at   model.Site
		}
		ops := &f.b.Ops
		by := map[piece][]uint32{}
		for i, k := range ops.Kind {
			if at := ops.Site[i]; at.End > at.Start && ops.Flags[i]&(model.OpExpanded|model.OpImplicit) == 0 && !f.madeCall(uint32(i)) {
				p := piece{k, ops.Sub[i], at}
				by[p] = append(by[p], uint32(i))
			}
		}
		for _, is := range by {
			for n, i := range is {
				if len(is) == 1 {
					break
				}
				if f.ways == nil {
					f.ways = map[uint32]opWay{}
				}
				f.ways[i] = opWay{first: is[0], number: n + 1, of: len(is)}
			}
		}
	})
	return f.ways
}

// madeCall says whether op i is a call the language makes of the value of another at the same place, and nobody wrote: the
// promise that an async function's value becomes is made of that value, a call itself. No two of the calls that a piece of
// source stands for are given to each other.
func (f *fnInfo) madeCall(i uint32) bool {
	if f.b.Ops.Kind[i] != model.OpCall {
		return false
	}
	made := false
	model.ValueOperands(f.b, int(i), func(v model.OpIx, _ uint32) {
		made = made || int(v) < len(f.b.Ops.Kind) && f.b.Ops.Kind[v] == model.OpCall && f.b.Ops.Site[v] == f.b.Ops.Site[i]
	})
	return made
}

// wayText is the attribute way of an op: "<number> <of> <the first's node id>".
func (gr *Graph) wayText(f *fnInfo, i uint32) (string, bool) {
	w, ok := f.waysOf()[i]
	if !ok {
		return "", false
	}
	return fmt.Sprintf("%d %d %s", w.number, w.of, gr.NodeID(f.value(w.first))), true
}
