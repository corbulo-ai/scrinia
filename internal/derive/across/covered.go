package across

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Whole writes and creations: a write of a whole
// aggregate replaces every part of the cell it writes, and a creation makes every part of the object it creates; both
// define the part variables the function's accesses name below the type, so a part read after them is reached by them
// and never by what the part held before (the function's entry state).

// partOf is one part variable below a container: the own variable of an access of a cell directly inside an
// aggregate of the container's type (a field, an element), and the type of that cell.
type partOf struct {
	p    partition
	cell model.TypeIx
}

// partVars are the part variables the function's accesses name, by their container: per container type (its deref
// key) and owner, the own variable of every field or element access directly below a value of that type, and of every
// aggregate level on an access's path directly below the next one (in first-access order, each once). A whole write
// of the type defines them (covered): it replaces every part of the cell it writes, so a part read after it is
// reached by the write and never by what the part held before.
func (a *fn) partVars(acc [][]access) map[partition][]partOf {
	out := map[partition][]partOf{}
	seen := map[[2]partition]bool{}
	add := func(container model.TypeIx, owner uint32, p partOf) {
		c := partition{key: a.typed(model.PartitionDeref, container), owner: owner}
		if !seen[[2]partition{c, p.p}] {
			seen[[2]partition{c, p.p}] = true
			out[c] = append(out[c], p)
		}
	}
	for _, xs := range acc {
		a.w.Add(1)
		for _, x := range xs {
			a.w.Add(1)
			lv, roots, inside := a.containers(x)
			if !inside {
				continue
			}
			below := partOf{p: a.own(x), cell: x.cell}
			for _, l := range lv {
				a.w.Add(1)
				add(l.agg, x.owner, below)
				below = partOf{p: partition{key: l.key, flavor: model.FlavorWhole, owner: x.owner}, cell: l.agg}
			}
			for _, root := range roots {
				a.w.Add(1)
				add(root, x.owner, below)
			}
		}
	}
	return out
}

// covered are the part variables whole write x defines besides its own (partVars): for a write of an aggregate cell,
// the parts below a value of its type, and below each aggregate part, transitively (value nesting is finite: a type
// is entered once). A store through a pointer (*b = v) of a shared object writes every part of the object, so it
// also defines the type-keyed variables a part write through a pointer defines (touch, formPart): each entered
// type's pointee-part variable and each part cell's field-store variable. Without them a forward follow of an
// earlier part write (b.n = 5 defines n's field-store and box's pointee-part variables) never meets the store on
// those chains and leaves the function past it.
func (a *fn) covered(x access, parts map[partition][]partOf) []partition {
	if !x.write || x.form == formFlat || !a.aggregate(x.cell) {
		return nil
	}
	typedToo := x.owner == 0 && x.form == formDeref && a.b.Ops.Kind[x.op] == model.OpStore
	var out []partition
	entered := map[model.KeyHash]bool{}
	todo := []model.TypeIx{x.cell}
	for len(todo) > 0 {
		a.w.Add(1)
		t := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		k := a.typed(model.PartitionDeref, t)
		if entered[k.of] {
			continue
		}
		entered[k.of] = true
		if typedToo {
			out = append(out, partition{key: k, flavor: model.FlavorPart})
		}
		for _, p := range parts[partition{key: k, owner: x.owner}] {
			a.w.Add(1)
			out = append(out, p.p)
			switch {
			case a.aggregate(p.cell):
				todo = append(todo, p.cell)
			case typedToo:
				out = append(out, partition{key: a.typed(model.PartitionFieldStore, p.cell), flavor: model.FlavorCell})
			}
		}
	}
	return out
}

// creation reports whether access x is the creation write of the object its op makes (accesses: OpConstructObject).
func creation(b *model.Body, x access) bool {
	return x.write && x.base == model.NoOperand && b.Ops.Kind[x.op] == model.OpConstructObject
}

// recordLibraryReads writes, per library row (in rows' order, as recordLibrary wrote them), the variable its read
// access at the call uses (model.AcrossLibrary.Read): the own variable of the call's read access below the row's
// source operand by each key the row gave (libraryReads, cellAccesses, memberLoads), when they are one variable;
// NoIndex otherwise.
func (a *fn) recordLibraryReads(rows []libRow, t *model.AcrossLibrary) {
	for n, r := range rows {
		a.w.Add(1)
		read := model.NoIndex
		if r.from != model.NoIndex && (r.pass == model.PassBelow || r.pass == model.PassElement || r.pass == model.PassKey || model.ElemOfElem(r.pass) ||
			r.member != "") {
			vars := map[int]bool{}
			for _, k := range r.reads {
				a.w.Add(1)
				for _, x := range a.m.acc[r.call] {
					a.w.Add(1)
					if v, ok := a.pt.byP[a.own(x)]; ok && !x.write && x.slot == r.from && x.key == k {
						vars[v] = true
						if r.end == model.EndRead && a.exactRead(x) {
							t.Flags[n] |= model.LibSettled
						}
					}
				}
			}
			for v := range vars {
				a.w.Add(1)
				if len(vars) == 1 {
					read = uint32(v)
				}
			}
		}
		if r.pass == model.PassIndex && r.memberPart() && r.flags&model.LibDeep == 0 {
			// the index object at a member of the result: the member's variable, which the call writes it into
			for _, x := range a.m.acc[r.call] {
				a.w.Add(1)
				if v, ok := a.pt.byP[a.own(x)]; ok && x.write && x.slot == model.OperandSelf && x.under == 0 && x.key == a.memberVar(r.member) {
					read = uint32(v)
				}
			}
		}
		t.Read = append(t.Read, read)
	}
}

// rowBase is library row r's Base (model.AcrossLibrary.Base): the base set of the call's access of the declared
// cell the row names more than one level below its operand, NoIndex for any other row.
func (a *fn) rowBase(r libRow) model.SetID {
	member := r.memberPart()
	if (model.ElemOfElem(r.pass) || member && r.end != model.EndMemory && r.pass != model.PassIndex) && r.from != model.NoIndex && len(r.reads) > 0 {
		// a part of the operand's elements or member: the objects the call's first load gives (twoLoads)
		for _, x := range a.m.acc[r.call] {
			a.w.Add(1)
			if !x.write && x.under > 0 && x.slot == r.from && x.key == r.reads[0] {
				return a.baseSet(x)
			}
		}
		return model.SetID(model.NoIndex) // no load was made (the row is LibDeep)
	}
	if member && r.end == model.EndMemory && a.sem&model.UnitNamedMembers != 0 {
		// a part of the target's member: the objects the call's load of the member gives (callbackStores)
		xs := a.m.acc[r.call]
		for _, x := range xs {
			a.w.Add(1)
			if x.under > 0 && x.slot == r.to && int(x.under) <= len(xs) && xs[x.under-1].key == a.memberVar(r.member) {
				return a.baseSet(x)
			}
		}
		return model.SetID(model.NoIndex)
	}
	slot := r.from
	if r.end == model.EndMemory {
		slot = r.to
	}
	if r.depth <= 1 || r.flags&model.LibFieldPath == 0 || slot == model.NoIndex {
		return model.SetID(model.NoIndex)
	}
	under := a.underOf(int(r.call), slot, r.depth)
	if under == 0 { // no load reaches the cell (a level's type is no pointer): what it is under is not known
		return a.org.ss.open(model.ReasonMissingType)
	}
	for _, x := range a.m.acc[r.call] {
		a.w.Add(1)
		if x.under == under && x.form == formPart && x.slot == slot {
			return a.baseSet(x)
		}
	}
	return a.org.ss.open(model.ReasonMissingType)
}

// rowHeld is library row r's Held (model.AcrossLibrary.Held): for a callback parameter row whose source is read below
// its operand, the value of the call's last load of that source — the deepest of the row's read accesses
// (libraryReads, cellAccesses: the second of two loads, a declared cell's load under the loads above it, else the one
// load below the operand), of the row's part kind where the operand's type gives two (a map's values and keys);
// NoIndex for any other row and where no such load was made.
func (a *fn) rowHeld(r libRow) model.SetID {
	none := model.SetID(model.NoIndex)
	if r.end != model.EndCallbackParam || r.from == model.NoIndex || r.flags&model.LibAccumulated != 0 || len(r.reads) == 0 {
		return none
	}
	var kinds []model.PartitionKind // a single load of the operand's own parts: the kind the row passes
	if !model.ElemOfElem(r.pass) && r.flags&model.LibFieldPath == 0 {
		switch r.pass {
		case model.PassElement:
			kinds = []model.PartitionKind{model.PartitionElem, model.PartitionMapVal}
		case model.PassKey:
			kinds = []model.PartitionKind{model.PartitionMapKey}
		case model.PassBelow:
			kinds = []model.PartitionKind{model.PartitionDeref}
		case model.PassInvalid, model.PassValue, model.PassMade, model.PassExternal, model.PassAnyInput, model.PassFromPosition,
			model.PassAbsent, model.PassIndex, model.PassElemElement, model.PassElemKey, model.PassSiteState, model.PassSiteSetter,
			model.PassSiteGetter, model.PassSiteHook, model.PassSiteAction:
			return none // no load below the operand of the kind the row passes
		}
	}
	best := -1
	xs := a.m.acc[r.call]
	for xi, x := range xs {
		a.w.Add(1)
		if x.write || x.slot != r.from || !slices.Contains(r.reads, x.key) || kinds != nil && (x.under != 0 || !slices.Contains(kinds, x.key.kind)) {
			continue
		}
		if best < 0 || x.under > xs[best].under {
			best = xi
		}
	}
	if best < 0 {
		return none
	}
	return a.org.xv[r.call][best]
}

// createsShared reports whether creation op i has a creation write that defines its object's parts (planOp: an
// object that is not private): the object its value is, whose origin row (OperandSelf) names the write's object.
func (a *fn) createsShared(i int) bool {
	for _, x := range a.m.acc[i] {
		a.w.Add(1)
		if creation(a.b, x) && x.owner == 0 {
			return true
		}
	}
	return false
}
