package memgraph

import (
	"context"
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's facts for the forward memory follow (memforward_gate.go): a written cell pushed into a callee
// (calleesEntered) is followed there only for what the callee and its own pushes do with it, and they can do two
// things with it alone: a read of its key takes it, and a call of code with no facts handed its object breaks it.
// So the record states, per callable, over the calls such a follow enters (bindCallees: the pushes' own callees),
// bottom-up over their strongly connected components:
//   - Read: the keys of every memory variable an access of it or below it uses, and its objects' key steps (Relate
//     binds a cell to an operand through them): a cell whose key is not among them is read nowhere below;
//   - ReadAny: the same keys over every call below it that is no spawn, bound or not: a call none of whose operands
//     holds a cell (unboundRead) reads it only by a route its operands do not name, which no binding states;
//   - Escapes: per parameter, receiver and capture object, the least reason of the code with no facts (an across
//     gap call, an opaque call) an object handed in through it can reach at or below it: handed to such a call
//     (an operand or a closure callee's capture whose set may name it), or to a callee's parameter or capture that
//     escapes.

// forwardBelow fills rec's Read, ReadAny and Escapes columns, ReadAny over cond (the condensation rec's Set numbers);
// it returns its steps.
func (gr *Graph) forwardBelow(ctx context.Context, rec *model.BelowRecord, cond *callSCCs, mine *belowOwn) (_ int64, err error) {
	n := len(gr.cl.Nodes.Unit)
	var work int64
	keyID := map[varKey]uint32{}
	var keyOf []varKey
	intern := func(k varKey) uint32 {
		if id, ok := keyID[k]; ok {
			return id
		}
		id := uint32(len(keyOf))
		keyID[k], keyOf = id, append(keyOf, k)
		return id
	}
	own := make([][]uint32, n)
	calls := make([][]fwdCall, n)
	succ := make([][]uint32, n)
	for c, f := range gr.fns {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if f == nil || f.absent {
			continue
		}
		var ks []uint32
		for _, vk := range mine.reads[c] { // its partitions' and objects' keys (its unit's portion)
			ks = append(ks, intern(vk))
		}
		work += int64(len(ks))
		sortU32(ks)
		own[c] = dedupSorted(ks)
		calls[c] = gr.fwdCalls(f, &work)
		seen := map[uint32]bool{}
		for _, fc := range calls[c] {
			for _, b := range fc.binds {
				if !seen[b.callee] {
					seen[b.callee] = true
					succ[c] = append(succ[c], b.callee)
				}
			}
		}
	}
	s := gr.sccs(func(v uint32, visit func(w uint32)) {
		for _, w := range succ[v] {
			visit(w)
		}
	})
	// per component its nodes' own keys, over the bound calls' components (Read) and over cond's (ReadAny: every call
	// that is no spawn, the written-below sets' components); the components each calls are its succs
	readOwn, w := compOwn(s, func(v uint32) []uint32 { return own[v] })
	work += w
	anyOwn, w := compOwn(cond, func(v uint32) []uint32 { return own[v] })
	work += w
	var members int64
	for _, ks := range append(slices.Clone(readOwn), anyOwn...) {
		members += int64(len(ks))
	}
	release, err := gr.chargeKeys(int64(len(readOwn)+len(anyOwn)), members)
	if err != nil {
		return 0, err
	}
	defer func() { err = cmpErr(err, release()) }()
	row, w, err := keyRowsOf([][][]uint32{readOwn, anyOwn}, func(k uint32) (string, error) {
		vk := keyOf[k]
		return fmt.Sprintf("%d:%x", vk.kind, vk.key[:]), nil
	}, &rec.ReadKeys)
	if err != nil {
		return 0, err
	}
	work += w
	if w, err = putOwn(readOwn, row, &rec.ReadSets, &rec.ReadMembers); err != nil {
		return 0, err
	}
	work += w
	if w, err = putOwn(anyOwn, row, &rec.ReadAnyOwn, &rec.ReadMembers); err != nil {
		return 0, err
	}
	work += w
	if w, err = putBelow(s, &rec.ReadBelow, &rec.ReadBelowComp); err != nil {
		return 0, err
	}
	work += w
	rec.Read = make([]uint32, n)
	copy(rec.Read, s.comp)
	esc, w := escapesBelow(calls)
	work += w
	rec.Escapes = make([]model.Span, n)
	for x := 0; x < n; x++ {
		off, err := u32(len(rec.EscObj))
		if err != nil {
			return 0, err
		}
		objs := make([]uint32, 0, len(esc[x]))
		for o := range esc[x] {
			objs = append(objs, o)
		}
		sortU32(objs)
		for _, o := range objs {
			rec.EscObj, rec.EscWhy = append(rec.EscObj, o), append(rec.EscWhy, esc[x][o])
		}
		rec.Escapes[x] = model.Span{Off: off, N: uint32(len(objs))}
	}
	return work, nil
}

// dedupSorted is ascending a without repeats.
func dedupSorted(a []uint32) []uint32 {
	out := a[:0]
	for i, v := range a {
		if i == 0 || v != a[i-1] {
			out = append(out, v)
		}
	}
	return out
}

// fwdCall is one call of a callable for the escapes: the objects (parameters, receiver, captures) it is handed, why
// its code has no facts (ReasonInvalid: it has), and the callee objects each handed object binds to.
type fwdCall struct {
	handed []uint32
	why    model.Reason
	binds  []fwdBind
}

// fwdBind is a handed object (from) bound to a callee's parameter or capture object.
type fwdBind struct {
	from, callee, obj uint32
}

// fwdCalls are f's calls that a follow of a written cell of one of f's parameter, receiver or capture objects meets
// as calleesEntered does: an operand from the receiver on (never the callee operand or operand C) or a closure
// callee's capture whose set may name the object.
func (gr *Graph) fwdCalls(f *fnInfo, work *int64) []fwdCall {
	x := f.x
	var ins []uint32
	for m := range x.Objects.Kind {
		if k := x.Objects.Kind[m]; k == model.ObjParam || k == model.ObjCapture {
			ins = append(ins, uint32(m))
		}
	}
	if len(ins) == 0 {
		return nil
	}
	ix := cellbind.NewIndex(x)
	defer func() { *work += ix.Work() }()
	or := &x.Origins
	var out []fwdCall
	for c, k := range f.b.Ops.Kind {
		if k != model.OpCall && k != model.OpOpaqueCall {
			continue
		}
		op := uint32(c)
		fc := fwdCall{why: model.ReasonInvalid}
		slots := map[uint32][]int{} // handed object → the operand slots naming it
		for r := sort.Search(len(or.Op), func(i int) bool { return uint32(or.Op[i]) >= op }); r < len(or.Op) && uint32(or.Op[r]) == op; r++ {
			sl := int(or.Operand[r])
			if sl < cellbind.SlotB || sl == 2 {
				continue
			}
			for _, o := range ins {
				*work++
				if ix.MayNameAny([]uint32{o}, or.Set[r]) {
					slots[o] = append(slots[o], sl)
				}
			}
		}
		type capt struct {
			obj uint32
			cp  cellbind.Capture
		}
		var caps []capt
		if cs, ok := cellbind.OriginSet(x, op, 0); ok && x.Sets.Reason[cs] == model.ReasonInvalid {
			for _, m := range cellbind.Members(x, cs) {
				if x.Objects.Kind[m] != model.ObjClosure {
					continue
				}
				mc := uint32(x.Objects.Op[m])
				for r := range or.Op {
					if uint32(or.Op[r]) != mc || or.Operand[r] < cellbind.SlotExtra {
						continue
					}
					for _, o := range ins {
						*work++
						if ix.MayNameAny([]uint32{o}, or.Set[r]) {
							caps = append(caps, capt{o, cellbind.Capture{Create: mc, Pos: or.Operand[r] - cellbind.SlotExtra}})
						}
					}
				}
			}
		}
		seen := map[uint32]bool{}
		for o := range slots {
			seen[o] = true
		}
		for _, cp := range caps {
			seen[cp.obj] = true
		}
		if len(seen) == 0 {
			continue
		}
		for o := range seen {
			fc.handed = append(fc.handed, o)
		}
		sortU32(fc.handed)
		if why, gap := gapReason(x, op); gap || k == model.OpOpaqueCall {
			if !gap {
				why = model.ReasonOutsideCode
			}
			fc.why = why
			out = append(out, fc)
			continue
		}
		gr.bindCallees(f.value(op), func(to callee) {
			g := to.f
			callee := gr.callableOf(g)
			for _, o := range fc.handed {
				for _, sl := range slots[o] {
					if pm, ok := to.param(sl); ok {
						fc.binds = append(fc.binds, fwdBind{from: o, callee: callee, obj: pm})
					}
				}
			}
			for _, cp := range caps {
				if !gr.closureOf(f, cp.cp.Create, g) {
					continue
				}
				if pm, ok := gr.captureObject(f, g, cp.cp); ok {
					fc.binds = append(fc.binds, fwdBind{from: cp.obj, callee: callee, obj: pm})
				}
			}
		})
		out = append(out, fc)
	}
	return out
}

// escapesBelow is, per callable, its objects that escape below with the least reason: the direct escapes (a call of
// code with no facts handed the object), carried to every object bound to one, until nothing changes (a reason only
// ever falls, so it ends).
func escapesBelow(calls [][]fwdCall) (esc []map[uint32]model.Reason, work int64) {
	esc = make([]map[uint32]model.Reason, len(calls))
	type pair struct{ fn, obj uint32 }
	up := map[pair][]pair{} // a callee object → the caller objects bound to it
	var queue []pair
	set := func(p pair, why model.Reason) bool {
		if esc[p.fn] == nil {
			esc[p.fn] = map[uint32]model.Reason{}
		}
		cur, ok := esc[p.fn][p.obj]
		if next := leastReason(cur, why); !ok || next != cur {
			esc[p.fn][p.obj] = next
			return true
		}
		return false
	}
	for c, fcs := range calls {
		for _, fc := range fcs {
			for _, o := range fc.handed {
				work++
				if fc.why != model.ReasonInvalid && set(pair{uint32(c), o}, fc.why) {
					queue = append(queue, pair{uint32(c), o})
				}
			}
			for _, b := range fc.binds {
				work++
				k := pair{b.callee, b.obj}
				up[k] = append(up[k], pair{uint32(c), b.from})
			}
		}
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		why := esc[p.fn][p.obj]
		for _, q := range up[p] {
			work++
			if set(q, why) {
				queue = append(queue, q)
			}
		}
	}
	return esc, work
}
