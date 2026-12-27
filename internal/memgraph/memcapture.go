package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The entry of a closure for a cell of a captured object (mementry.go callerEntry, ObjCapture): the object is the one
// the maker's creation op captures at that position, a captured variable's own cell where the variable is given
// another value anywhere, else what its one value points to. So the cell's state at the closure's entry is the maker's
// state of the creation operand's objects where the closure runs, never where it is made:
//   - at a call of the closure in the maker, the state at that call. That is every state when the maker does nothing
//     else with the closure (closureUses);
//   - where the maker hands it on (an argument, a spawn, a return, a store), when it runs is not known: the state there
//     and what the maker writes later may each be what it reads. The decision is open (NotBuilt) and names none of
//     them: followed, they brought values of the object's other members, which older steps behind them mix up.
//
// What a captured variable that is given another object refers to is read from its cell, an object of its own kind
// (ObjRead): readObjectEntry, open where a write of the member is undecided.

// captureMakers adds to d the edges from cell c of closure f, over the object its capture op op names, to the makers'
// states, and opens d where they are not all of its states.
func (r *run) captureMakers(f *fnInfo, c cellKey, op uint32, d *callerEntry) {
	gr := r.gr
	if op >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[op] != model.OpCaptureIn {
		d.open(model.ReasonNotBuilt)
		return
	}
	made := false
	gr.Rev.Edges(f.value(op), graphaccess.FamLink, func(e uint32) {
		if gr.Rev.Kind[e] != model.EdgeVCaptureIn {
			return
		}
		made = true
		n := gr.Rev.To[e]
		h := gr.fns[gr.Owner[n]]
		if h == nil || h.absent {
			d.open(model.ReasonNotBuilt)
			return
		}
		set, ok := cellbind.OriginSet(h.x, gr.Local(n), cellbind.SlotExtra+gr.Rev.Aux[e])
		if !ok {
			d.open(model.ReasonNotBuilt)
			return
		}
		r.captureMaker(h, gr.Local(n), set, c, d)
	})
	if !made {
		d.open(model.ReasonNotBuilt)
	}
}

// readsVariable reports whether a use of the local that capture op op of f gives is itself a read of memory, the captured
// variable's cell (its storage is operand 0 of the use, model.AcrossOrigins), not of a value captured by a copy.
func readsVariable(f *fnInfo, op uint32) bool {
	o := &f.b.Ops
	for i, k := range o.Kind {
		if k == model.OpUse && o.A[i] == o.A[op] {
			if _, ok := cellbind.OriginSet(f.x, uint32(i), 0); ok {
				return true
			}
		}
	}
	return false
}

// captureMaker is captureMakers at creation op create of maker h, which captures the objects of set.
func (r *run) captureMaker(h *fnInfo, create uint32, set model.SetID, c cellKey, d *callerEntry) {
	var runs []uint32 // the calls that run the closure, by their own rows
	gr := r.gr
	gr.callerSites(c.owner, func(cs callerSite) {
		if gr.fns[gr.Owner[cs.site]] == h {
			runs = append(runs, gr.Local(cs.site))
		}
	})
	calls, kept := closureUses(h, create, runs)
	for _, call := range calls {
		if why := r.bindSets(h, h.value(call), []model.SetID{set}, false, c, true, 0, d); why != model.ReasonInvalid {
			d.open(why)
		}
	}
	if kept {
		d.open(model.ReasonNotBuilt)
	}
}

// closureUses are what function h does with the closure its op create makes: the calls that run it there, and kept,
// whether it goes anywhere else (an argument, a call that runs it later: a spawn, a deferred call; returned, stored,
// captured by another closure). runs are the calls that run it by their own rows: a call of a method bound to it runs
// it only when it is one of them (a default method of its interface does not). The value is followed through the ops
// that pass it whole and the locals it is given to, whatever their order; any other op that takes it keeps it.
func closureUses(h *fnInfo, create uint32, runs []uint32) (calls []uint32, kept bool) {
	b := h.b
	o := &b.Ops
	vals, locals, methods := map[uint32]bool{create: true}, map[uint32]bool{}, map[uint32]bool{}
	for n := -1; n != len(vals)+len(locals); {
		n = len(vals) + len(locals)
		calls, kept = nil, false
		for i, k := range o.Kind {
			switch {
			case k == model.OpUse && locals[uint32(o.A[i])]:
				vals[uint32(i)] = true
			case k == model.OpAddrLocal && locals[uint32(o.A[i])]:
				kept = true
			case k == model.OpClosure:
				sp := o.Extra[i]
				kept = kept || slices.ContainsFunc(b.Operands[sp.Off:sp.Off+sp.N], func(l model.Operand) bool { return locals[uint32(l)] })
			}
			model.ValueOperands(b, i, func(v model.OpIx, slot uint32) {
				if !vals[uint32(v)] {
					return
				}
				switch {
				case k == model.OpDefine || k == model.OpAssign:
					locals[uint32(o.A[i])] = true
				case k == model.OpMerge || k == model.OpConvert || k == model.OpTypeAssert:
					vals[uint32(i)] = true
				case k == model.OpFuncRef: // its interface's method, bound to it (a Java lambda's)
					vals[uint32(i)], methods[uint32(i)] = true, true
				case k == model.OpCall && slot <= cellbind.SlotB && model.CallMode(o.Sub[i]) == model.CallPlain &&
					(slot == 0 && !methods[uint32(v)] || slices.Contains(runs, uint32(i))):
					calls = append(calls, uint32(i))
				case k != model.OpOperator: // a comparison takes nothing of it
					kept = true
				}
			})
		}
	}
	for _, sp := range b.Blocks.Args {
		kept = kept || slices.ContainsFunc(b.Operands[sp.Off:sp.Off+sp.N], func(v model.Operand) bool { return vals[uint32(v)] })
	}
	return slices.Compact(calls), kept
}
