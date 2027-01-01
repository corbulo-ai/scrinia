package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// middlewareScopes are the catalogue's use scopes as stored.
var middlewareScopes = map[catalog.UseScope]model.UseScope{catalog.UseLater: model.UseScopeLater, catalog.UseAll: model.UseScopeAll,
	catalog.UseMade: model.UseScopeMade, catalog.UseCall: model.UseScopeCall, catalog.UseEarlier: model.UseScopeEarlier,
	catalog.UseDecorated: model.UseScopeDecorated, catalog.UseUnread: model.UseScopeUnread, catalog.UseHere: model.UseScopeHere, catalog.UseParams: model.UseScopeParams}

// recordWiringOrder writes the registration order of the stored items (rows of x.Wiring, in op order): the
// function's wiring calls are the definitions of one variable, the registration state, each call using it before
// defining it; merges are placed where its definitions meet and a later call uses it (derive.PlaceMerges, as for the
// memory variables). An item's Prev is the item before it of the same call; the first item of a call names what
// reaches the call: the last item of the wiring call before it, a merge, or the entry.
func (a *fn) recordWiringOrder(x *model.AcrossFacts) {
	t := &x.Wiring
	if len(t.Op) == 0 {
		return
	}
	nops := uint32(len(a.b.Ops.Kind))
	last := map[uint32]uint32{} // per wiring call its last item row
	for n, op := range t.Op {
		a.w.Add(1)
		last[uint32(op)] = uint32(n)
	}
	src := memSource{nvars: 1, blocks: make([][]derive.Access, len(a.b.Blocks.Ops))}
	for blk, sp := range a.b.Blocks.Ops {
		a.w.Add(1)
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			a.w.Add(1)
			if _, ok := last[i]; ok {
				src.blocks[blk] = append(src.blocks[blk], derive.Access{Site: derive.Site{Op: i, Pos: model.NoIndex}},
					derive.Access{Def: true, Value: i})
			}
		}
	}
	pl := derive.PlaceMerges(a.flow, src, nops, a.w)
	node := func(v uint32) (model.WiringPrev, uint32) {
		switch {
		case v == model.NoIndex:
			return model.WiringPrevEntry, 0
		case v < nops:
			return model.WiringPrevItem, last[v]
		}
		return model.WiringPrevMerge, v - nops
	}
	reach := map[uint32]uint32{} // per wiring call the value reaching it
	for _, r := range pl.Uses {
		a.w.Add(1)
		reach[r.Site.Op] = r.Value
	}
	for n, op := range t.Op {
		a.w.Add(1)
		kind, ref := model.WiringPrevItem, uint32(n)-1
		if n == 0 || t.Op[n-1] != op {
			v, ok := reach[uint32(op)]
			if !ok {
				v = model.NoIndex
			}
			kind, ref = node(v)
		}
		t.PrevKind, t.Prev = append(t.PrevKind, kind), append(t.Prev, ref)
	}
	for m, blk := range pl.Block {
		a.w.Add(1)
		x.WiringMerges.Block = append(x.WiringMerges.Block, model.BlockIx(blk))
		x.WiringMerges.In = append(x.WiringMerges.In, model.Span{Off: uint32(len(x.WiringMergeIn.From)), N: uint32(len(pl.In[m]))})
		for k, v := range pl.In[m] {
			a.w.Add(1)
			kind, ref := node(v)
			in := &x.WiringMergeIn
			in.From, in.Kind, in.Ref = append(in.From, model.BlockIx(pl.InBlock(a.flow, m, k))), append(in.Kind, kind), append(in.Ref, ref)
		}
	}
}

// itemEntry is how the outside world invokes the handler of an item that is an entry, and whether its activations
// may run at once: a route's or a served handler's is an HTTP route's, a registration's the rule's kind; the runs are
// the rule's, Unstated when it says nothing. An item that is no entry has neither: a registration whose rule names
// no entry kind is a keyed registration only (a listener on the program's own emitter), never an entry.
func itemEntry(kind model.WiringItemKind, wr catalog.Wiring) (model.EntryKind, model.EntryRuns) {
	if !entryKinds[kind] || kind == model.ItemRegister && wr.Entry == model.EntryInvalid {
		return model.EntryInvalid, model.EntryRunsInvalid
	}
	entry := model.EntryHTTPRoute
	if kind == model.ItemRegister {
		entry = wr.Entry
	}
	runs := wr.Runs
	if runs == model.EntryRunsInvalid {
		runs = model.RunsUnstated
	}
	return entry, runs
}
