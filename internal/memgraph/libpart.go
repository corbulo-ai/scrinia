package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// libPart is the library call whose result field read op i of f reads a part of, as the library made it: the read is
// of a variant's payload (its base is of a TypeVariant: a sum-type value, which a call returns by value, so no other
// code holds the value it returns), the read's base set is closed and every object of it is the object one call of f
// gives (ObjResult) — a call with library rows and no repository callee, which made the value —, and every memory row
// of the read is that call's definition or the function's entry, so nothing written after the call is read: a Rust
// match on what env::var returns binds the Ok payload of the Result the library made. Such a read takes a part of
// the call's result: its value is the library's, as a rule's row reading below the result states it
// (Result::unwrap's), never the field's writers anywhere (the declaration's readers are open: the declaration is the
// library's) — the lib-flow row fnFlowRows makes from the call to the read; declTaken takes no declaration-wide edge.
func (gr *Graph) libPart(f *fnInfo, i uint32) (uint32, bool) {
	b, x := f.b, f.x
	if f.absent || x == nil || i >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[i] != model.OpFieldRead {
		return 0, false
	}
	base := uint32(b.Ops.A[i])
	if base >= uint32(len(b.Ops.Kind)) {
		return 0, false
	}
	if t := b.Ops.Type[base]; t == model.NoType || int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != model.TypeVariant {
		return 0, false
	}
	rd, ok := cellbind.ReadRow(x, i)
	if !ok || x.Reads.Compl[rd] == model.CompletenessOpen || x.Reads.Hops[rd].N == 0 {
		return 0, false
	}
	at, slot := cellbind.ReadBase(b, i)
	set, ok := cellbind.OriginSet(x, at, slot)
	if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
		return 0, false
	}
	call := model.NoIndex
	for _, m := range cellbind.Members(x, set) {
		if x.Objects.Kind[m] != model.ObjResult {
			return 0, false
		}
		c := cellbind.ResultCall(b, x.Objects.Op[m])
		if call != model.NoIndex && c != call || c >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[c] != model.OpCall {
			return 0, false
		}
		call = c
	}
	if call == model.NoIndex {
		return 0, false
	}
	if lo, hi := cellbind.LibRows(x, call); lo == hi {
		return 0, false
	}
	repo := false
	gr.bindCallees(f.value(call), func(callee) { repo = true })
	if repo {
		return 0, false
	}
	sp := x.Reads.Hops[rd]
	for h := sp.Off; h < sp.Off+sp.N; h++ {
		if k := x.Hops.Kind[h]; k != model.MemEntry && (k != model.MemDef || x.Hops.Ref[h] != call) {
			return 0, false
		}
	}
	return call, true
}
