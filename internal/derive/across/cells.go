package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// cellAccesses gives a library call the accesses of the declared cells its rows name (catalog.Cell): a row whose
// source is the cell below an operand (a load) is a read of that cell under the operand at the call; a row into
// the cell below an operand (a store) is a write of it. The cell's key is the row's Field, element-like when the
// catalogue says so (never definite), a field-like cell otherwise; what the cell holds is not typed in the body, so
// the row is LibDeep. A cell more than one level below its operand (catalog.Endpoint.Depth) is under the objects
// the call's loads below the operand give (depthLoads), made with the reads; a cell no load reaches (a level whose
// type is no pointer) has no access. write selects the stores (true) or the loads.
func (a *fn) cellAccesses(rows []libRow, lib *Library, write bool) {
	seen := map[[3]uint32]map[model.KeyHash]bool{}
	for n := range rows {
		a.w.Add(1)
		r := &rows[n]
		_, declared := lib.cells[r.field]
		if !declared || r.flags&model.LibFieldPath == 0 {
			continue
		}
		slot := r.from
		// a memory row stores into its target's cell, unless the cell is its source's (LibFieldFrom): a load
		isStore := r.end == model.EndMemory && r.flags&model.LibFieldFrom == 0
		if isStore {
			slot = r.to
		} else if r.from == model.NoIndex || r.pass != model.PassBelow && r.pass != model.PassElement && r.pass != model.PassKey {
			continue
		}
		if slot == model.NoIndex {
			continue
		}
		if m := model.CallMode(a.b.Ops.Sub[r.call]); isStore && (m == model.CallDefer || m == model.CallSpawn) {
			continue // the callee runs at the function's exit, or beside it: the store is no definition here
		}
		i := int(r.call)
		under, reached := a.depthLoads(i, slot, r.depth) // the loads are reads: made in the read pass
		if isStore != write {
			continue
		}
		r.flags |= model.LibDeep
		if !reached {
			continue
		}
		k, _ := a.cellKey(lib, r.field)
		at := [3]uint32{uint32(i), slot, under}
		if !write {
			r.reads = append(r.reads, k)
		}
		if seen[at] == nil {
			seen[at] = map[model.KeyHash]bool{}
		}
		if seen[at][r.field] {
			continue
		}
		seen[at][r.field] = true
		x := access{op: uint32(i), write: write, form: formPart, key: k, base: a.operand(i, slot), at: uint32(i), slot: slot,
			cell: model.NoType, under: under, maybe: write && r.candidate}
		if under > 0 {
			x.base = model.NoOperand
		}
		a.libAcc[i] = append(a.libAcc[i], x)
	}
}

// callbackStores gives a library call the writes its callback result rows state (EndCallbackResult into memory):
// the invoked function's result lands below an operand (LibToMemory) or below a result of the call (LibBelowResult:
// a Later invocation settles what the call's object holds, never the call's own value). The write is of the declared
// cell the row names (one level below), or, with no field, of what lies below the base by its type: a pointer's
// pointee, a slice's or array's elements, a map's values. The base is the operand, or the call's result: the call's
// own value, or a tuple slot's OpExtract (no Extract: no code reads the slot, nothing is written). A row into the
// elements or keys of the target (LibPartElem, LibPartKey) writes those cells of it (partStore): a callback's
// result, and a value relation, a write or an external value of the rule into a part (EndMemory below an operand,
// EndResult below a result: Array.prototype.push's argument, Promise.resolve's value, a Map's delete). A row of a
// callee a declared type the run time does not check names (candidate) is a write the call may not make. A field
// path that names no declared cell (its key is no declaration's yet), a cell deeper than one level, and a base whose
// type states nothing below it give no write: the row is LibDeep (the step covers nothing beneath).
func (a *fn) callbackStores(rows []libRow, lib *Library) {
	atMember := map[[2]uint32]bool{} // (call, result slot) whose index object is at a member of the result
	for n := range rows {
		a.w.Add(1)
		if rows[n].pass == model.PassIndex && rows[n].memberPart() {
			atMember[[2]uint32{uint32(rows[n].call), rows[n].to}] = true
		}
	}
	for n := range rows {
		a.w.Add(1)
		r := &rows[n]
		indexMember := r.pass == model.PassIndex && r.memberPart()
		if !indexMember && !model.PartStore(r.end, r.flags) && !wholeStore(r) && (r.end != model.EndCallbackResult || r.flags&(model.LibToMemory|model.LibBelowResult) == 0) ||
			r.to == model.NoIndex {
			continue
		}
		i := int(r.call)
		if m := model.CallMode(a.b.Ops.Sub[i]); m == model.CallDefer || m == model.CallSpawn {
			continue // the callee runs at the function's exit, or beside it: the store is no definition here
		}
		// only an invocation made exactly once before the call returns writes for certain, and only its result: what it
		// raises is written only when it raises (LibRaised)
		maybe := r.end == model.EndCallbackResult && (r.when != model.WhenNow || r.flags&model.LibRaised != 0) || r.candidate ||
			wholeStore(r) // how much of it, a copy's length for one, the rule does not say
		x := access{op: uint32(i), write: true, at: uint32(i), slot: r.to, maybe: maybe}
		var t model.TypeIx
		if r.flags&model.LibToMemory != 0 || r.end == model.EndMemory {
			x.base = a.operand(i, r.to)
			t = a.seenThrough(x.base)
		} else {
			at, ok := a.resultOp(i, r.to)
			if !ok {
				continue
			}
			x.base, x.at, x.slot, t = model.Operand(at), at, model.OperandSelf, a.b.Ops.Type[at]
			if r.end == model.EndIndex && !atMember[[2]uint32{uint32(i), r.to}] {
				// a part of the index object the call puts in the result's elements (its PassIndex row): the cells
				// below the result's elements, by their type
				var ok bool
				if t, ok = a.elemsOf(t); !ok {
					r.flags |= model.LibDeep // the result's type states no elements: nothing is written here
					continue
				}
			} else if r.end == model.EndIndex {
				t = model.NoType // a part of the index object at a member of the result: what it holds is not typed
			}
		}
		if !a.valid(x.base) {
			continue
		}
		if indexMember {
			// the index object the call puts at a member of the result (an element's props): a write of the member
			if a.sem&model.UnitNamedMembers == 0 {
				r.flags |= model.LibDeep // the member's name names no one variable: nothing is written here
				continue
			}
			x.form, x.key, x.cell = formPart, a.memberVar(r.member), model.NoType
			a.libAcc[i] = append(a.libAcc[i], x)
			continue
		}
		if r.memberPart() && r.end == model.EndMemory {
			// a part of a member of the target: under the member's load (libraryReads), what it holds not typed
			ld, ok := a.memberLoad(r, i, r.to)
			if !ok {
				r.flags |= model.LibDeep
				continue
			}
			x.base, x.under, t = model.NoOperand, a.shareLoad(i, ld), model.NoType
		}
		if r.flags&model.LibFieldPath != 0 {
			k, declared := a.cellKey(lib, r.field)
			if !declared || r.depth > 1 {
				r.flags |= model.LibDeep
				continue
			}
			x.form, x.key, x.cell = formPart, k, model.NoType
			r.flags |= model.LibDeep
			if _, isField := lib.cellFields[r.field]; isField {
				// a declared cell that is a real field (a hook result's error): the row names the variable it writes,
				// the field's member key, as the repository's own accesses of the field do (cellbind's callback store)
				r.field = k.of
			}
			a.libAcc[i] = append(a.libAcc[i], x)
			continue
		}
		var xs []access
		write := func(f form, k model.PartitionKind, cell model.TypeIx) {
			y := x
			y.form, y.key, y.cell = f, a.typed(k, cell), cell
			xs = append(xs, y)
		}
		if r.flags&(model.LibPartElem|model.LibPartKey) != 0 {
			if !a.partStore(r, t, write) {
				r.flags |= model.LibDeep // the base's type states no such cells: nothing is written here
				continue
			}
			a.libAcc[i] = append(a.libAcc[i], xs...)
			continue
		}
		switch a.kind(t) {
		case model.TypeSlice, model.TypeArray:
			write(formPart, model.PartitionElem, a.elem(t))
		case model.TypeMap:
			f, part := a.mapValues()
			write(f, part, a.elem(t))
		case model.TypePointer:
			write(formDeref, model.PartitionDeref, a.pointee(t))
		case model.TypeInvalid, model.TypeBasic, model.TypeChan, model.TypeFunc, model.TypeInstance, model.TypeInterface, model.TypeNamed,
			model.TypeParam, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeUnresolved,
			model.TypeIntersection, model.TypeLiteral, model.TypeMemberType, model.TypeMeta, model.TypeVariant:
			r.flags |= model.LibDeep // the body does not state what lies below the base: nothing is written here
			continue
		}
		a.libAcc[i] = append(a.libAcc[i], xs...)
	}
}

// wholeStore reports whether row r puts a value of an operand into what an operand points at, in no cell
// that is named: C's strcpy. One from outside the program is other code's (keeps.go).
func wholeStore(r *libRow) bool {
	return r.end == model.EndMemory && r.pass != model.PassExternal && r.to != model.NoIndex && r.member == "" && r.flags&(model.LibFieldPath|model.LibFieldFrom|model.LibPartElem|model.LibPartKey) == 0
}

// partStore writes, for callback result row r into the elements (LibPartElem) or the keys (LibPartKey) of the object
// at a base of type t, those cells: a slice's or an array's elements, a map's values or keys; in a language whose
// element memory is keyed by no type (model.UnitUntypedElems) the elements of any object (a promise's fulfilled
// value is its element, catalog.PartElem), the row then LibDeep (what the cell holds is not typed). ok is false when
// t states no such cells (a primitive; keys of anything but a map).
func (a *fn) partStore(r *libRow, t model.TypeIx, write func(form, model.PartitionKind, model.TypeIx)) bool {
	k := a.kind(t)
	if r.flags&model.LibPartKey != 0 {
		if k != model.TypeMap {
			return false
		}
		write(formFlat, model.PartitionMapKey, a.b.Types.Key[t])
		return true
	}
	switch {
	case k == model.TypeSlice || k == model.TypeArray:
		write(formPart, model.PartitionElem, a.elem(t))
	case k == model.TypeMap:
		f, part := a.mapValues()
		write(f, part, a.elem(t))
	case a.sem&model.UnitUntypedElems != 0 && k != model.TypeBasic && k != model.TypeLiteral:
		write(formPart, model.PartitionElem, model.NoType)
		r.flags |= model.LibDeep
	default:
		return false
	}
	return true
}

// mapValues is the access form and variable kind of a map's values a library row reads or writes: its map-value
// cells, or in a language of model.UnitIndexedMaps its element cells below it (where its subscripts store them).
func (a *fn) mapValues() (form, model.PartitionKind) {
	if a.sem&model.UnitIndexedMaps != 0 {
		return formPart, model.PartitionElem
	}
	return formFlat, model.PartitionMapVal
}

// resultOp is the op whose value is result slot of call op i: the call itself when its value is not a tuple, else
// the OpExtract of that slot (a.extracts: the body's Extracts by call and slot, made once); ok false when no op
// takes the slot.
func (a *fn) resultOp(i int, slot uint32) (uint32, bool) {
	ops := &a.b.Ops
	if a.kind(ops.Type[i]) != model.TypeTuple {
		return uint32(i), slot == 0
	}
	if a.extracts == nil {
		a.extracts = map[[2]uint32]uint32{}
		for j, k := range ops.Kind {
			a.w.Add(1)
			if k == model.OpExtract && a.valid(ops.A[j]) {
				a.extracts[[2]uint32{uint32(ops.A[j]), uint32(ops.B[j])}] = uint32(j)
			}
		}
	}
	at, ok := a.extracts[[2]uint32{uint32(i), slot}]
	return at, ok
}

// depthLoads are the loads call op i makes below operand slot to reach a cell depth levels below it
// (catalog.Endpoint.Depth): depth−1 reads, the first of what the operand points at, each next one of what the one
// before gives, each made once per call, operand and level. under is 1 + the last load's index in the call's
// accesses (an access below it takes its value as its base), 0 for depth 1. reached is false when a level's type
// is no pointer: no load says what lies below it, so the cell is not reached.
func (a *fn) depthLoads(i int, slot uint32, depth uint8) (under uint32, reached bool) {
	if depth <= 1 {
		return 0, true
	}
	if a.depthAt == nil {
		a.depthAt = map[[3]uint32]uint32{}
	}
	t := a.seenThrough(a.operand(i, slot))
	for level := uint32(1); level < uint32(depth); level++ {
		a.w.Add(1)
		at := [3]uint32{uint32(i), slot, level}
		if u, ok := a.depthAt[at]; ok {
			under, t = u, a.libAcc[i][u-1].cell
			continue
		}
		if a.kind(t) != model.TypePointer {
			return 0, false
		}
		x := access{op: uint32(i), form: formDeref, key: a.typed(model.PartitionDeref, a.pointee(t)), base: a.operand(i, slot), at: uint32(i),
			slot: slot, cell: a.pointee(t), under: under}
		if under > 0 {
			x.base = model.NoOperand
		}
		a.libAcc[i] = append(a.libAcc[i], x)
		under = uint32(len(a.libAcc[i]))
		a.depthAt[at] = under
		t = x.cell
	}
	return under, true
}

// cellKey is the key of the variable of the declared cell whose row field key is field: a real field of a library
// type uses the field's own key (the variable the repository's accesses of the field use), an element-like cell an
// element key, any other a field-like one. declared false when no cell of that key is declared.
func (a *fn) cellKey(lib *Library, field model.KeyHash) (key, bool) {
	element, declared := lib.cells[field]
	if !declared {
		return key{}, false
	}
	k := key{kind: model.PartitionField, of: field}
	if f, isField := lib.cellFields[field]; isField {
		k.of = a.memberKey(f)
	} else if element {
		k.kind = model.PartitionElem
	}
	return k, true
}

// baseSet is the set of objects access x reaches its cell through: below a load of its op, that load's value; the
// storage of a place, what a fresh collection's op creates, otherwise its base value's origins.
func (a *fn) baseSet(x access) setID {
	switch {
	case x.under > 0: // the value of the op's load access it is below
		return a.org.xv[x.op][x.under-1]
	case x.form == formPlace:
		return a.placeSet(int(x.op))
	case x.base == model.NoOperand:
		return a.org.val[x.op]
	}
	return a.of(x.base)
}
