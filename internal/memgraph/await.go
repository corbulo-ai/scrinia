package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// An await of a promise gives the promise's fulfilled value: derive across gives such an await a read of the promise's
// elements under its operand (awaitReads: catalog.PartElem, what resolve, an async return and a then's callback
// write) besides its read of the rejection cell, and a gap row when the operand is not decided a promise (decideGaps):
// what the read finds is then a candidate. An await of a value no then runs on gives the value itself (its operand).
// Any other await gives what a then the index does not follow passes: origins breaks there (FlagThenable), the value
// itself a candidate.

// awaitElemRead is the Reads row of await op i of f when it reads a promise's fulfilled value (a hop on an element
// variable); ok false when it reads none.
func awaitElemRead(f *fnInfo, i uint32) (rd int, ok bool) {
	x := f.x
	rd, ok = cellbind.ReadRow(x, i)
	if !ok {
		return 0, false
	}
	sp := x.Reads.Hops[rd]
	for h := sp.Off; h < sp.Off+sp.N; h++ {
		if x.Partitions.Kind[x.Hops.Partition[h]] == model.PartitionElem {
			return rd, true
		}
	}
	return 0, false
}

// libraryFulfilled are the values the promises await op i of f awaits settle to when a library made every one of them:
// each object of the await's operand (its origin set, closed) is a fresh result of a library call of f whose rows put
// the value the library makes in that result's elements (the call's index object, model.PassIndex: derive across's
// madeFulfilled) — one KindLibPassed node per call. A promise's fulfilled value is settled by the code that made it
// alone (the language gives no other code a way to write it), so no write of the program's memory reaches it. ok
// false when any object is another.
func libraryFulfilled(f *fnInfo, i uint32) ([]uint32, bool) {
	x := f.x
	set, ok := cellbind.OriginSet(x, i, 0)
	if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
		return nil, false
	}
	ms := cellbind.Members(x, set)
	var out []uint32
	for _, m := range ms {
		c := x.Objects.Op[m]
		if x.Objects.Kind[m] != model.ObjResult || x.Objects.Flags[m]&model.ObjFresh == 0 || f.b.Ops.Kind[c] != model.OpCall {
			return nil, false // (a call's result 0: a promise is one result)
		}
		p, ok := f.passedNode(uint32(c), 0, model.PassIndex, -1)
		if !ok {
			return nil, false
		}
		out = append(out, p)
	}
	return out, len(out) > 0
}

// awaitFlags marks f's awaits (after their gap rows are marked, FlagGap): FlagAwaitPromise on one reading a promise's
// fulfilled value, with FlagAwaitRead when its operand is decided a promise (no gap row: derive across's decideGaps);
// FlagThenable on one with no such read that may call a then (model.OpOverloadable).
func (gr *Graph) awaitFlags(f *fnInfo) {
	o := &f.b.Ops
	for i, k := range o.Kind {
		if k != model.OpAwait {
			continue
		}
		v := f.value(uint32(i))
		_, ok := awaitElemRead(f, uint32(i))
		switch {
		case ok:
			gr.Flags[v] |= FlagAwaitPromise
			if gr.Flags[v]&FlagGap == 0 {
				gr.Flags[v] |= FlagAwaitRead
			}
		case o.Flags[i]&model.OpOverloadable != 0:
			gr.Flags[v] |= FlagThenable
		}
	}
}

// awaitLoadRows appends the FamLibLoad rows of await op i of f (node v) that reads its promise's fulfilled value
// (FlagAwaitPromise): from the memory node of each of its read's hop rows but those on a member's variable (the
// rejection cell, which the await raises: caught.go) — the element variable and the context (other code, the
// promise's whole) — to the await. Slot is the await's node. The rows of an await whose operand is not decided a
// promise are candidates: its gap row (FlagGap) breaks origins there. An await of promises a library made, each with
// the value it settles to (libraryFulfilled), gives those values: no code but the library's settles such a promise.
func (gr *Graph) awaitLoadRows(out []row, f *fnInfo, i, v uint32) []row {
	x := f.x
	rd, ok := awaitElemRead(f, i)
	if !ok {
		return out
	}
	if made, ok := libraryFulfilled(f, i); ok {
		for _, p := range made {
			out = append(out, row{from: p, to: v, fam: FamLibLoad, slot: v, compl: model.CompletenessClosedSet})
		}
		return out
	}
	sp := x.Reads.Hops[rd]
	for h := sp.Off; h < sp.Off+sp.N; h++ {
		part := x.Hops.Partition[h]
		if x.Partitions.Kind[part] == model.PartitionField {
			continue
		}
		if m, ok := f.mem[memKey{x.Hops.Kind[h], x.Hops.Ref[h], part}]; ok {
			out = append(out, row{from: f.off[2] + m, to: v, fam: FamLibLoad, slot: v, compl: model.CompletenessClosedSet})
		}
	}
	return out
}
