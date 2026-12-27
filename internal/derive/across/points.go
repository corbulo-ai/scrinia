package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// shared is a shared-object result contract at a library call (catalog.Result.Shared): the tuple elements elems of
// the result are each the result's interior object under the declared cell cell.
type shared struct {
	elems map[uint64]bool
	cell  key
}

// ruleShared is the shared-object contracts summary s states, per result slot whose cell a package declares.
func (a *fn) ruleShared(s *catalog.Summary, lib *Library) map[uint32]shared {
	out := map[uint32]shared{}
	for _, r := range s.Results {
		a.w.Add(1)
		sh := r.Shared
		if sh == nil {
			continue
		}
		k, declared := a.cellKey(lib, catalog.Key("field:"+sh.Cell))
		if !declared {
			continue
		}
		c := shared{elems: map[uint64]bool{}, cell: k}
		for _, e := range sh.Elems {
			a.w.Add(1)
			c.elems[uint64(e)] = true
		}
		out[uint32(r.Slot)] = c
	}
	return out
}

// ruleFresh are the result slots summary s says are fresh (catalog.Result.Fresh: made at the call).
func (a *fn) ruleFresh(s *catalog.Summary) map[uint32]bool {
	out := map[uint32]bool{}
	for _, r := range s.Results {
		a.w.Add(1)
		if r.Fresh {
			out[uint32(r.Slot)] = true
		}
	}
	return out
}

// sameShared reports whether two callees state one shared-object contract.
func (a *fn) sameShared(x, y shared) bool {
	if x.cell != y.cell || len(x.elems) != len(y.elems) {
		return false
	}
	for e := range x.elems {
		a.w.Add(1)
		if !y.elems[e] {
			return false
		}
	}
	return true
}

// underOf is the under of an access of a cell depth levels below operand slot of call op i (depthLoads): 0 for
// depth 1, and when no load reaches that level.
func (a *fn) underOf(i int, slot uint32, depth uint8) uint32 {
	if depth <= 1 {
		return 0
	}
	return a.depthAt[[3]uint32{uint32(i), slot, uint32(depth) - 1}]
}

// pointsAt is the address a library call's result is by a points contract end e (catalog.Result.Points): the
// interior object of the objects depth levels below the operand (the operand's own, or the value of the call's last
// load below it) under the declared cell, shared by every op reaching it from one single object by that cell. ok
// false when no load reaches that level.
func (a *fn) pointsAt(i int, e aliasEnd) (setID, bool) {
	base := a.of(a.operand(i, e.slot))
	if e.depth > 1 {
		u := a.underOf(i, e.slot, e.depth)
		if u == 0 {
			return emptySet, false
		}
		base = a.org.xv[i][u-1]
	}
	a.cellObjs[e.cell] = true
	return a.interior(i, base, e.cell), true
}

// pointsLoads makes the loads the points contracts of the function's library calls reach their cells through
// (depthLoads), with the calls' other reads.
func (a *fn) pointsLoads() {
	a.pointsEnds(func(i int, e aliasEnd) { a.depthLoads(i, e.slot, e.depth) })
}

// pointsEnds visits the points contracts of the function's library calls, each with its call op: of the results
// themselves and of the declared cells of results. In no order: visit's outcome must not depend on it.
func (a *fn) pointsEnds(visit func(i int, e aliasEnd)) {
	all := func(at [2]uint32, ends []aliasEnd) {
		for _, e := range ends {
			a.w.Add(1)
			if e.points {
				visit(int(at[0]), e)
			}
		}
	}
	for at, ends := range a.aliases {
		a.w.Add(1)
		all(at, ends)
	}
	for at, cells := range a.held {
		a.w.Add(1)
		for _, ends := range cells {
			a.w.Add(1)
			all(at, ends)
		}
	}
}

// sharedElem is what element read access x finds in result objects of base whose call's rules say the element is
// the shared object (catalog.Result.Shared): per such object R, the interior object of R under the contract's cell
// (one per R: the elements one call hands back are one object). all reports whether every member of base is such
// an object that no other code reached since its call handed it back (heldCell's condition): the read then holds
// nothing else.
func (a *fn) sharedElem(x access, base setID, other uint32) (s setID, all bool) {
	ops := &a.b.Ops
	idx, ok := a.elemIndex(int(x.op))
	if !ok || x.key.kind != model.PartitionElem {
		return emptySet, false
	}
	o := a.org
	s, all = emptySet, true
	for _, r := range o.ss.at(base) {
		a.w.Add(1)
		obj := o.os.rows[r]
		call, slot := obj.op, uint32(0)
		if obj.kind == model.ObjResult && ops.Kind[call] == model.OpExtract {
			call, slot = uint32(ops.A[call]), uint32(ops.B[call])
		}
		c, ok := a.shared[[2]uint32{call, slot}]
		if !ok || !c.elems[idx] || obj.kind != model.ObjResult || ops.Kind[call] != model.OpCall {
			all = false
			continue
		}
		a.cellObjs[c.cell] = true
		s = o.ss.union(s, a.interior(int(x.op), a.one(r), c.cell))
		if x.exposed && other != call {
			all = false // other code may have rewritten the element after the call handed the result back
		}
	}
	return s, all
}

// elemIndex is the constant index element read op i reads at (a tuple pattern's element), ok false for any other op.
func (a *fn) elemIndex(i int) (uint64, bool) {
	ops := &a.b.Ops
	if ops.Kind[i] != model.OpElemRead || model.ElemAccess(ops.Sub[i]) != model.ElemIndex || !a.valid(ops.B[i]) {
		return 0, false
	}
	lit, ok := a.b.AsLiteral(model.OpIx(ops.B[i]))
	if !ok {
		return 0, false
	}
	l := lit.Lit()
	if int(l) >= len(a.b.Lits.Kind) || a.b.Lits.Kind[l] != model.LitInt {
		return 0, false
	}
	return a.b.Lits.Bits[l], true
}
