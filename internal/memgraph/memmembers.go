package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The per-member-kind facts an entry decision reads (spec 8 §2.1a; memcaller.go callerEntry).

// resultEntry decides an ObjResult member made at op: its state is what the result call's callees return in it
// (R1 §1 (b)), decided when every callee is a repository callable with facts whose return sets of the slot are
// closed; Open otherwise: the call's gap, an open dispatch, a callee outside the repository, an open return set. An
// object the callee was itself handed by a call (func take() *T { return pool.Get().(*T) }) is as that call left it: it
// is decided there, by the same rule.
func (gr *Graph) resultEntry(f *fnInfo, op uint32) model.Reason {
	return gr.resultEntryIn(f, op, map[uint32]bool{})
}

// resultEntryIn is resultEntry; seen are the result values being decided (a recursive callee's own adds nothing).
func (gr *Graph) resultEntryIn(f *fnInfo, op uint32, seen map[uint32]bool) model.Reason {
	if seen[f.value(op)] {
		return model.ReasonInvalid
	}
	seen[f.value(op)] = true
	b := f.b
	c := cellbind.ResultCall(b, model.OpIx(op))
	if b.Ops.Kind[c] != model.OpCall {
		return model.ReasonNotBuilt // a value other code hands over at a catch, await or yield
	}
	if why, ok := gapReason(f.x, c); ok {
		return why
	}
	rslot := uint32(0)
	if b.Ops.Kind[op] == model.OpExtract {
		rslot = uint32(b.Ops.B[op])
	}
	why, some := model.ReasonInvalid, false
	callee := func(t uint32) {
		if why != model.ReasonInvalid {
			return
		}
		some = true
		if !gr.Fn(t) || gr.fns[t].absent {
			why = model.ReasonOutsideCode
			if gr.Fn(t) {
				why = model.ReasonNotBuilt
			}
			return
		}
		y := gr.fns[t].x
		for n, rs := range y.Returns.Slot {
			if r := y.Sets.Reason[y.Returns.Set[n]]; rs == rslot && r != model.ReasonInvalid {
				why = r
				return
			}
			if rs != rslot {
				continue
			}
			for _, m := range cellbind.Members(y, y.Returns.Set[n]) {
				if y.Objects.Kind[m] != model.ObjResult {
					continue
				}
				if why = gr.resultEntryIn(gr.fns[t], uint32(y.Objects.Op[m]), seen); why != model.ReasonInvalid {
					return
				}
			}
		}
	}
	gr.Fwd.Edges(f.value(c), graphaccess.FamLink, func(k uint32) {
		t := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[t] != KindCallable {
			return
		}
		if gr.Fn(t) {
			callee(t)
			return
		}
		if kind := gr.cl.Nodes.Kind[t]; kind != model.LinkUnitDispatch && kind != model.LinkUnitFallback {
			callee(t) // a callable outside the repository
			return
		}
		if gr.openDispatch(t) {
			some = true
			if why == model.ReasonInvalid {
				why = model.ReasonOpenDispatch
			}
			return
		}
		gr.callRows(&gr.Fwd, t, gr.codeAt(f.value(c)), func(r uint32) { callee(gr.Fwd.To[r]) })
	})
	if !some {
		return model.ReasonNotBuilt
	}
	return why
}

// declsClosed decides a read of a read object's or a package variable's cell by its declarations (the read's link
// VFieldRead, VElemLoad, VChanRecv and VGlobalRead rows into v): decided (ReasonInvalid) only when it has one and
// every such declaration's writer set is closed (FlagWritersClosed); OutsideCode when one's is open, NotBuilt
// otherwise (no row, an elements node, no accessor set stored).
func (gr *Graph) declsClosed(v uint32) model.Reason {
	var ds []uint32
	gr.Rev.Edges(v, graphaccess.FamLink, func(k uint32) {
		if ek := gr.Rev.Kind[k]; ek == model.EdgeVFieldRead || ek == model.EdgeVElemLoad || ek == model.EdgeVChanRecv || ek == model.EdgeVGlobalRead {
			ds = append(ds, gr.Rev.To[k])
		}
	})
	if len(ds) == 0 {
		return model.ReasonNotBuilt
	}
	why := model.ReasonInvalid
	for _, d := range ds {
		switch {
		case gr.Flags[d]&FlagWritersOpen != 0:
			return model.ReasonOutsideCode
		case gr.Kinds[d] != KindDecl || gr.Flags[d]&FlagWritersClosed == 0:
			why = model.ReasonNotBuilt
		}
	}
	return why
}

// madeEnds are the creating ops whose value states what a made object's unwritten cell holds: a creation (its
// initial or zero value, the allocation end) or a zero or literal value.
var madeEnds = []NodePred{{Origins: []model.OriginKind{model.OriginCreation}}, {Ops: []model.OpKind{model.OpZero, model.OpLiteral}}}

// madeEnd reports whether creating op value v is a node an unwritten cell of its object ends at (spec 8 §2.1a,
// correction A); otherwise its object's entry state is Open.
func (gr *Graph) madeEnd(v uint32) bool {
	for i := range madeEnds {
		if gr.Holds(&madeEnds[i], v) {
			return true
		}
	}
	return false
}

// callersClosed reports whether f's call-layer caller set is closed (Exact or ClosedSet).
func (gr *Graph) callersClosed(f *fnInfo) bool {
	c := gr.cl.Nodes.Compl[gr.callableOf(f)]
	return c == model.CompletenessExact || c == model.CompletenessClosedSet
}

// captureEntry decides an ObjCapture member read through capture op value cv: the captured variable's state at the
// closure's entry is its enclosing functions' definitions of it (FamCapture rows), decided when that is all that
// writes it: no closure sharing the variable assigns it or takes its address, and no enclosing function takes its
// address (a write through the address names no definition). Open (not built) otherwise.
func (gr *Graph) captureEntry(cv uint32) model.Reason {
	if !gr.hasIn(cv, FamCapture) {
		return model.ReasonNotBuilt
	}
	seen := map[uint32]bool{}
	stack := []uint32{cv}
	written := false
	writes := func(n uint32) {
		g := gr.fns[gr.Owner[n]]
		local := g.b.Ops.A[n-g.off[0]]
		for i, k := range g.b.Ops.Kind {
			if g.b.Ops.A[i] != local {
				continue
			}
			if k == model.OpAddrLocal || (gr.Op[n] == model.OpCaptureIn && (k == model.OpAssign || k == model.OpDefine)) {
				written = true
			}
		}
	}
	for len(stack) > 0 && !written {
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[n] {
			continue
		}
		seen[n] = true
		writes(n)
		gr.Rev.Edges(n, FamCapture, func(k uint32) { stack = append(stack, gr.Rev.To[k]) })
		gr.Fwd.Edges(n, FamCapture, func(k uint32) { stack = append(stack, gr.Fwd.To[k]) })
	}
	if written {
		return model.ReasonNotBuilt
	}
	return model.ReasonInvalid
}

// hasIn reports whether node n has an edge of family fam in.
func (gr *Graph) hasIn(n uint32, fam graphaccess.Family) bool {
	found := false
	gr.Rev.Edges(n, fam, func(uint32) { found = true })
	return found
}

// madeByLibrary is what the rule of the library call whose result op of f is states of the field that read reads: unset
// when made (EffectMadeUnset) or a value of the library's own (EffectMadeOwn); EffectRoleInvalid where it states neither, or
// read reads no field.
func (gr *Graph) madeByLibrary(f *fnInfo, op, read uint32) model.EffectRole {
	acc, member := gr.accessOf(read)
	if acc != accessMember {
		return model.EffectRoleInvalid
	}
	call, e := cellbind.ResultCall(f.b, model.OpIx(op)), &f.x.Effects
	for k, c := range e.Call {
		if r := e.Role[k]; uint32(c) == call && e.Field[k] != model.NoStr && (r == model.EffectMadeUnset || r == model.EffectMadeOwn) &&
			strings.HasSuffix(f.x.Strings.At(e.Field[k]), "."+member) {
			return r
		}
	}
	return model.EffectRoleInvalid
}

// libraryMadeAt is madeByLibrary where memory node n is the definition of the library call that makes the object whose field read
// reads: the read's base is that call's result, passed on with no merge, so it is the object the call made last. What the
// chain holds before n was done to other objects. EffectRoleInvalid anywhere else.
func (gr *Graph) libraryMadeAt(read, n uint32) model.EffectRole {
	rd := gr.readOf(read)
	if read == noRead || rd == noRead || gr.Kinds[n] != KindMemory || gr.Owner[rd] != gr.Owner[n] || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return model.EffectRoleInvalid
	}
	f := gr.fns[gr.Owner[n]]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef || mk.ref >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[mk.ref] != model.OpCall {
		return model.EffectRoleInvalid
	}
	base, ok := fieldBase(gr, f, rd)
	for ok && f.b.Ops.Kind[base] == model.OpUse {
		defs := 0
		gr.Rev.Edges(f.value(base), graphaccess.FamDefUse, func(e uint32) {
			defs++
			_, base, ok = gr.opOf(gr.Rev.To[e])
		})
		ok = ok && defs == 1
	}
	if !ok || cellbind.ResultCall(f.b, model.OpIx(base)) != mk.ref {
		return model.EffectRoleInvalid
	}
	return gr.madeByLibrary(f, base, rd)
}

// atMaker reports whether libraryMadeAt holds: nothing of the object read reads is before memory node n.
func (gr *Graph) atMaker(read, n uint32) bool {
	return gr.libraryMadeAt(read, n) != model.EffectRoleInvalid
}

// fieldBase is the op of f whose value is the object read rd reads a field of: a field read's base, or the operand a
// library call reads the field below (roleField).
func fieldBase(gr *Graph, f *fnInfo, rd uint32) (uint32, bool) {
	if gr.Kinds[rd] == KindLibPassed {
		p := f.passed[rd-f.off[8]]
		v, ok := f.b.CallOperand(model.OpIx(p.call), p.from)
		return uint32(v), ok && uint32(v) < uint32(len(f.b.Ops.Kind))
	}
	_, i, ok := gr.opOf(rd)
	if !ok || f.b.Ops.Kind[i] != model.OpFieldRead {
		return 0, false
	}
	v := uint32(f.b.Ops.A[i])
	return v, v < uint32(len(f.b.Ops.Kind))
}

// settledAt reports whether memory node n is the write that put there what library call's read read finds, and nothing else may
// have changed since (model.LibSettled): the read's own chain has no write nearer to it.
func (gr *Graph) settledAt(read, n uint32) bool {
	rd := gr.readOf(read)
	if read == noRead || rd == noRead || gr.Kinds[rd] != KindLibPassed || gr.Kinds[n] != KindMemory || gr.Owner[rd] != gr.Owner[n] {
		return false
	}
	f, ok := gr.fnAt(rd)
	if !ok || f.keys[n-f.off[2]].kind != model.MemDef {
		return false
	}
	row := f.passed[rd-f.off[8]].row
	return row >= 0 && f.x.Library.End[row] == model.EndRead && f.x.Library.Flags[row]&model.LibSettled != 0
}
