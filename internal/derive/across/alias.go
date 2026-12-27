package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// aliasEnd is one input a library call's result is (catalog.Result.Alias): the operand in slot (Origins.Operand
// numbering), or, below, what that operand points at — the value of the call's read of the cell below it
// (libraryReads), the same load a row from below the operand makes; or, with cell set, the declared cell below the
// operand (an enum's payload: the value inside an Option or a Result) — the value of the call's read of that cell
// (cellAccesses); or, with points, the address of that cell (catalog.Result.Points): the interior object of the
// objects depth levels below the operand under the cell (pointsAt).
type aliasEnd struct {
	slot    uint32
	result  bool // slot is another result slot of the call: the result is that result's object (resultObject)
	below   bool
	cell    key
	hasCell bool
	points  bool
	depth   uint8
}

// libraryAliases records, per (call op, result slot), the inputs the call's result is when its rules say so
// (catalog.Result.Alias), and per (call op, result slot, cell) the inputs a declared cell of the result
// holds (catalog.Result.Cell): only for a call whose every callee is a library callee with a rule stating the
// contract for the slot (and cell) — no Open row, no dispatch node (a repository implementation may run), no callee
// without the contract. Such a result's origins are those inputs' (aliased); any other result is the object the
// callee gives (callResult), and a read of a contracted cell of it holds the inputs (heldCell). A conditional result
// contract (Summary.Conditional) holds only under its condition: not applied.
func (a *fn) libraryAliases(calls Calls, lib *Library) {
	a.aliases = map[[2]uint32][]aliasEnd{}
	a.held = map[[2]uint32]map[key][]aliasEnd{}
	a.shared, a.cellObjs, a.fresh, a.extracts = map[[2]uint32]shared{}, map[key]bool{}, map[[2]uint32]bool{}, nil
	o := &a.b.Ops
	for i, k := range o.Kind {
		a.w.Add(1)
		op := model.OpIx(i)
		if k != model.OpCall || !a.live[i] || calls.Dispatch[op] || len(calls.Open[op]) > 0 || len(calls.LibCall[op]) == 0 {
			continue
		}
		var by map[aliasAt][]aliasEnd // per result slot and cell
		var sh map[uint32]shared      // per result slot
		var fr map[uint32]bool        // per result slot: fresh
		for n, key := range calls.LibCall[op] {
			a.w.Add(1)
			c, ok := calls.Callees[key]
			if !ok {
				by, sh, fr = nil, nil, nil
				break
			}
			rule, _ := lib.Rule(c.Name)
			if rule == nil || rule.Summary == nil || lib.Unapplied(c.Name) {
				by, sh, fr = nil, nil, nil
				break
			}
			fresh := a.ruleFresh(rule.Summary)
			if n == 0 {
				fr = fresh
			}
			for slot := range fr { // fresh only when every callee says so
				a.w.Add(1)
				if !fresh[slot] {
					delete(fr, slot)
				}
			}
			ends := a.ruleAliases(i, rule.Summary, lib)
			if n == 0 {
				by, sh = ends, a.ruleShared(rule.Summary, lib)
				continue
			}
			more := a.ruleShared(rule.Summary, lib)
			for slot, c := range sh { // a slot is shared only when every callee says so, the same way
				a.w.Add(1)
				if m, ok := more[slot]; !ok || !a.sameShared(c, m) {
					delete(sh, slot)
				}
			}
			for at := range by { // a slot is aliased only when every callee says what it is
				a.w.Add(1)
				if more, ok := ends[at]; ok {
					by[at] = append(by[at], more...)
				} else {
					delete(by, at)
				}
			}
		}
		for slot, c := range sh {
			a.w.Add(1)
			a.shared[[2]uint32{uint32(i), slot}] = c
		}
		for slot := range fr {
			a.w.Add(1)
			a.fresh[[2]uint32{uint32(i), slot}] = true
		}
		for at, ends := range by {
			a.w.Add(1)
			k := [2]uint32{uint32(i), at.slot}
			if !at.hasCell {
				a.aliases[k] = ends
				continue
			}
			if a.held[k] == nil {
				a.held[k] = map[key][]aliasEnd{}
			}
			a.held[k][at.cell] = ends
		}
	}
}

// aliasAt is what a result contract is about: result slot slot, or, with hasCell, its declared cell cell.
type aliasAt struct {
	slot    uint32
	cell    key
	hasCell bool
}

// ruleAliases are the inputs summary s says each result slot of call op i is, or each declared cell of it holds: per
// Result with an Alias on the receiver or an argument, its operand slots (operandSlots); an alias on a declared cell
// below an input is that cell's value; an alias on any other field or a part of an input names no object this step
// reaches, so it is not applied.
func (a *fn) ruleAliases(i int, s *catalog.Summary, lib *Library) map[aliasAt][]aliasEnd {
	out := map[aliasAt][]aliasEnd{}
	for _, r := range s.Results {
		a.w.Add(1)
		e, points := r.Alias, false
		if e == nil {
			e, points = r.Points, r.Points != nil
		}
		if e != nil && e.Kind == model.PositionResult && !points && r.Cell == "" && e.Part == catalog.PartWhole && !e.Below &&
			e.Field == "" && e.Index != r.Slot {
			// result r.Slot is the object another result of the same call is (one object handed back twice:
			// NewFuture's future and its settable half)
			at := aliasAt{slot: uint32(r.Slot)}
			out[at] = append(out[at], aliasEnd{slot: uint32(e.Index), result: true})
			continue
		}
		if e == nil || e.Kind == model.PositionResult || e.Part != catalog.PartWhole || points && e.Field == "" {
			continue
		}
		var cell key
		hasCell := false
		if e.Field != "" {
			k, declared := a.cellKey(lib, catalog.Key("field:"+e.Field))
			if !declared || !e.Below {
				continue
			}
			cell, hasCell = k, true
		}
		at := aliasAt{slot: uint32(r.Slot)}
		if r.Cell != "" {
			k, declared := a.cellKey(lib, catalog.Key("field:"+r.Cell))
			if !declared {
				continue
			}
			at.cell, at.hasCell = k, true
		}
		slots := a.operandSlots(i, *e, s)
		if len(slots) == 0 {
			continue
		}
		for _, sl := range slots {
			a.w.Add(1)
			out[at] = append(out[at], aliasEnd{slot: sl, below: e.Below && !hasCell, cell: cell, hasCell: hasCell, points: points, depth: e.Depth})
		}
	}
	return out
}

// aliased is the origins of result slot slot of library call op i when its rules say what inputs it is
// (libraryAliases): the union of those inputs' origins (aliasValue). ok false when the slot is not aliased, or an
// input below an operand has no such read (the operand's type does not say what it points at): the result is then
// the object the callee gives.
func (a *fn) aliased(i int, slot uint32) (setID, bool) {
	ends, ok := a.aliases[[2]uint32{uint32(i), slot}]
	if !ok {
		return emptySet, false
	}
	return a.aliasValue(i, ends)
}

// aliasValue is the union of the origins of the inputs ends of call op i names: an operand's; for an input below an
// operand, the value of the call's read of the cell below it; for a declared cell below an operand, the value of
// the call's read of that cell. ok false when such a read is missing.
func (a *fn) aliasValue(i int, ends []aliasEnd) (setID, bool) {
	s := emptySet
	for _, e := range ends {
		a.w.Add(1)
		if e.result {
			s = a.org.ss.union(s, a.resultObject(i, e.slot))
			continue
		}
		if !e.below && !e.hasCell {
			s = a.org.ss.union(s, a.of(a.operand(i, e.slot)))
			continue
		}
		if e.points {
			v, ok := a.pointsAt(i, e)
			if !ok {
				return emptySet, false
			}
			s = a.org.ss.union(s, v)
			continue
		}
		v, ok := a.loadBelow(i, e)
		if !ok {
			return emptySet, false
		}
		s = a.org.ss.union(s, v)
	}
	return s, true
}

// loadBelow is the value call op i's read below operand slot e.slot gives: of the pointee (libraryReads' formDeref
// read), or of the declared cell e.cell (cellAccesses' read).
func (a *fn) loadBelow(i int, e aliasEnd) (setID, bool) {
	for xi, x := range a.m.acc[i] {
		a.w.Add(1)
		if x.write || x.slot != e.slot || e.hasCell && x.under != a.underOf(i, e.slot, e.depth) {
			continue
		}
		if e.hasCell && x.form == formPart && x.key == e.cell || !e.hasCell && x.form == formDeref && x.under == 0 {
			return a.org.xv[i][xi], true
		}
	}
	return emptySet, false
}

// heldCell is what read access x of a declared cell finds in result objects of base whose call's rules say what that
// cell holds (libraryAliases, catalog.Result.Cell): the union of those inputs' origins at the call. all reports
// whether every member of base is such an object that no other code reached since its call handed it back — the
// read's other-code node (other) is that call, or the read does not use the other-code variable — so no member's
// cell is then read from state.
func (a *fn) heldCell(x access, base setID, other uint32) (s setID, all bool) {
	o := a.org
	ops := &a.b.Ops
	s, all = emptySet, true
	for _, r := range o.ss.at(base) {
		a.w.Add(1)
		obj := o.os.rows[r]
		call, slot := obj.op, uint32(0)
		if obj.kind == model.ObjResult && ops.Kind[call] == model.OpExtract {
			call, slot = uint32(ops.A[call]), uint32(ops.B[call])
		}
		ends, ok := a.held[[2]uint32{call, slot}][x.key]
		if !ok || obj.kind != model.ObjResult || ops.Kind[call] != model.OpCall {
			all = false
			continue
		}
		v, ok := a.aliasValue(int(call), ends)
		if !ok {
			all = false
			continue
		}
		s = o.ss.union(s, v)
		if x.exposed && other != call {
			all = false // other code may have rewritten the cell after the call handed the result back
		}
	}
	return s, all
}

// resultObject is the object result slot of library call op i is when another result is aliased to it: the object
// the op taking the slot gives (callResult of the call, or of the slot's OpExtract), the same interned object that
// op's own value is. A slot no op takes is the call's own object for the slot (no other code names it).
func (a *fn) resultObject(i int, slot uint32) setID {
	if at, ok := a.resultOp(i, slot); ok {
		return a.callResult(int(at))
	}
	return a.callResult(i)
}
