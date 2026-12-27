package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCellWrites is the memory follow's step from a function's entry to the writes, in any function, that may have set
// a cell of an object rooted at a package variable (the memory-cells design, case 6): from an entry memory node, for
// a fact carrying a field read's cell whose objects are reached from package variables, to the value each such
// write stores. It is made by the question when it reaches the node (never stored, never made at load).
//
// Which object a cell is of is decided by its anchors (globalAnchors):
//   - a package variable is one object, named by its declaration node; its initial value is a write of it (link
//     VGlobalInit), as is every whole write (VGlobalWrite from a write op, never from an address taken);
//   - an object reached from it through fields only (an interior object, no pointer load) is exactly that object:
//     the variable's anchor and the key path;
//   - past a pointer load (a read object whose parent is a package variable holding a pointer) the object is what
//     the loaded pointer's stored origins say: the objects each write of the variable stores (each one the object
//     its writer's function makes, its creation's value the cell's initial state). The origins are open when the
//     variable's address is taken, a writer's function has no facts, or a stored object is not one its writer makes
//     (a parameter's, a result's, one read from state).
//
// A field write (link VFieldWrite into the read's field declaration, never a part call's) is in the answer when its
// base's anchors meet the read's, or when either side's origins are open: a same-field write stays a candidate only
// where the origins are open, never by default. A write to another object is passed over. The decision is Open
// (its reason the decision's) unless the variable's and the field's writer sets are closed (FlagWritersClosed) and
// no anchor is past a pointer load (an object a pointer reaches may be written by a route no field row names).
const FamCellWrites graphaccess.Family = 86

func init() {
	Families = append(Families, FamCellWrites)
	familyNames[FamCellWrites] = "cell-writes"
	familyDecls[FamCellWrites] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindMemory, KindValue}, {KindMemory, KindDecl}, {KindDecl, KindMemory}},
		AuxBits: map[string]uint32{"External": AuxLibExternal}}
}

// anchor names one object across functions: a package variable's (decl its declaration node) or an object a
// function makes (fn its callable, obj its Objects row), with the key path below it (keys, text of kind and key).
type anchor struct {
	decl, fn, obj uint32
	inst          bool // the storage instance receivers run on (instance)
	keys          string
}

// anchors are the objects a set's members are, and whether they are open (some member's object is not known).
type anchors struct {
	of     []anchor
	open   bool
	loaded bool // some anchor is past a pointer load
}

// add adds b's anchors to a. A list of anchors is never written in place: the first one added is shared, not copied.
func (a *anchors) add(b anchors) {
	if len(a.of) == 0 {
		a.of = b.of[:len(b.of):len(b.of)]
	} else {
		a.of = append(a.of, b.of...)
	}
	a.open, a.loaded = a.open || b.open, a.loaded || b.loaded
}

// meets reports whether the two sides may name one object: either is open, or they share an anchor.
func (a anchors) meets(b anchors) bool {
	if a.open || b.open {
		return true
	}
	for _, x := range a.of {
		for _, y := range b.of {
			if x == y {
				return true
			}
		}
	}
	return false
}

// globalRooted reports whether object m of f is reached from a package variable: the variable's storage (or a
// type's one storage instance), or an interior or read object one of whose parent set's members is. It is a fact of
// the function, computed once for all its objects (rootedObjects) and kept on f for the graph's life (charged:
// life_charge.go).
func (gr *Graph) globalRooted(f *fnInfo, m uint32) bool {
	f.rootedOnce.Do(func() {
		f.rooted = rootedObjects(f.b, f.x)
		gr.lifeGrew(sliceHeadBytes + int64(cap(f.rooted)))
	})
	return f.rooted[m]
}

// instance reports whether object m of x is what a receiver refers to that the front end states is its type's one
// storage instance (model.OpInstance: a Solidity contract's this, a reference to the instance). Every callable of the type, of the types deriving
// from it, and their constructors run on it, so it is one object across all of them, on the same footing as a
// package variable: what names a cell of it is the declaration of the field (a state variable), and instances of
// two types are one object (a base contract's members run on the derived contract's instance). An instance another
// contract's code runs on through a delegated call is the caller's (the call is Open: derive across, OpDelegated).
func instance(b *model.Body, x *model.AcrossFacts, m uint32) bool {
	op := uint32(x.Objects.Op[m])
	return x.Objects.Kind[m] == model.ObjParam && op < uint32(len(b.Ops.Kind)) && b.Ops.Kind[op] == model.OpParam &&
		b.Ops.Flags[op]&model.OpInstance != 0
}

// globalDecl is the declaration node of package variable object m of f (the link row of the op naming it).
func (gr *Graph) globalDecl(f *fnInfo, m uint32) (uint32, bool) {
	op := uint32(f.x.Objects.Op[m])
	if op >= uint32(len(f.b.Ops.Kind)) {
		return 0, false
	}
	v := f.value(op)
	decl, found := uint32(0), false
	look := func(a *Adj) {
		a.Edges(v, graphaccess.FamLink, func(k uint32) {
			if d := a.To[k]; gr.Kinds[d] == KindDecl && gr.Flags[d]&FlagGlobal != 0 {
				decl, found = d, true
			}
		})
	}
	look(&gr.Fwd)
	look(&gr.Rev)
	return decl, found
}

// loadedAnchors are the anchors of what read object m of f, a pointer load from the objects pa, gives: the objects
// the writes of the loaded cell store (their writers' stored origins). The cell is a package variable's whole storage
// (its writes, link VGlobalWrite/VGlobalInit) or a field of anchored objects (the field declaration's writes, link
// VFieldWrite, whose base anchors meet pa). Anything else, an address taken, a writer without facts or an object a
// writer does not make is open.
func (gr *Graph) loadedAnchors(f *fnInfo, m uint32, pa anchors, seen *anchorWalk) anchors {
	x := f.x
	if pa.open {
		return anchors{open: true}
	}
	out := anchors{loaded: true}
	ok := true
	k := x.Objects.KeyKind[m]
	if k != model.PartitionDeref && k != model.PartitionField {
		return anchors{open: true}
	}
	if k == model.PartitionDeref {
		for _, a := range pa.of {
			if a.decl == model.NoIndex || a.keys != "" || seen.inDecl(a.decl) {
				return anchors{open: true}
			}
			held := gr.variableHolds(a.decl)
			ok = ok && !held.open
			out.add(held)
		}
	} else {
		field, found := gr.readField(f.value(uint32(x.Objects.Op[m])))
		if !found || seen.inDecl(field) {
			return anchors{open: true}
		}
		seen.enterDecl(field)
		gr.Rev.Edges(field, graphaccess.FamLink, func(e uint32) {
			if gr.Rev.Kind[e] != model.EdgeVFieldWrite {
				return
			}
			wv := gr.Rev.To[e]
			if gr.Rev.Aux[e]&(model.AuxAddress|model.AuxPart) != 0 {
				ok = false // the field's address is taken, or a part of it written in place: not a store of its value
				return
			}
			wa, bound := gr.writeAnchors(wv, seen)
			switch {
			case !bound || wa.open:
				ok = false
			case wa.meets(pa):
				ok = gr.storedAnchors(wv, 2, &out) && ok
			}
		})
		seen.leaveDecl(field)
	}
	if !ok {
		return anchors{open: true}
	}
	return out
}

// variableHolds are the anchors of what the whole writes of package variable declaration d store in it (open where one
// is not known): a fact of the variable, made once for every read of it and kept for the graph's life (life_charge.go).
func (gr *Graph) variableHolds(d uint32) anchors {
	if a, ok := gr.varHolds.Load(d); ok {
		return a.(anchors)
	}
	var out anchors
	gr.globalWrites(d, func(wv uint32, whole bool) {
		if !whole || !gr.storedAnchors(wv, 1, &out) {
			out.open = true
		}
	})
	if out.open {
		out.of = nil // no complete list
	}
	if a, had := gr.varHolds.LoadOrStore(d, out); had {
		return a.(anchors)
	}
	gr.lifeGrew(varHoldsEntryBytes + int64(cap(out.of))*anchorBytes)
	return out
}

// storedAnchors adds to out the anchors of the objects write value wv stores (operand slot of its op), and reports
// whether every one is known.
func (gr *Graph) storedAnchors(wv, slot uint32, out *anchors) bool {
	h := gr.fns[gr.Owner[wv]]
	if h == nil || h.absent {
		return false
	}
	set, found := cellbind.OriginSet(h.x, gr.Local(wv), slot)
	if !found || h.x.Sets.Reason[set] != model.ReasonInvalid {
		return false
	}
	ok := true
	for _, sm := range cellbind.Members(h.x, set) {
		if k := h.x.Objects.Kind[sm]; k == model.ObjAlloc || k == model.ObjStorage || k == model.ObjClosure || freshResult(h, sm) {
			out.of = append(out.of, anchor{decl: model.NoIndex, fn: gr.Owner[wv], obj: sm})
		} else {
			ok = false // an object the writer did not make: what it is, its stored origins do not say
		}
	}
	return ok
}

// freshResult reports whether object m of h is the result of a library call (no gap) whose rule says the result is a
// fresh object the call makes (an EndResult row flagged LibFresh): h makes it, as it makes an allocation.
func freshResult(h *fnInfo, m uint32) bool {
	x := h.x
	if x.Objects.Kind[m] != model.ObjResult {
		return false
	}
	c := cellbind.ResultCall(h.b, x.Objects.Op[m])
	if c >= uint32(len(h.b.Ops.Kind)) || h.b.Ops.Kind[c] != model.OpCall || hasGap(x, c) {
		return false
	}
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndResult && l.To[n] == 0 && l.Flags[n]&model.LibFresh != 0 {
			return true
		}
	}
	return false
}

// writeAnchors are the anchors of write value wv's base (false: its function has no facts).
func (gr *Graph) writeAnchors(wv uint32, seen *anchorWalk) (anchors, bool) {
	h := gr.fns[gr.Owner[wv]]
	if h == nil || h.absent {
		return anchors{}, false
	}
	var out anchors
	ws, ok := cellbind.WriteSet(h.b, h.x, gr.Local(wv))
	if !ok || h.x.Sets.Reason[ws] != model.ReasonInvalid {
		return anchors{open: true}, true
	}
	for _, wm := range cellbind.Members(h.x, ws) {
		out.add(gr.globalAnchors(h, wm, seen))
	}
	return out, true
}

// globalWrites visits the write values of package variable declaration d: each with whether it is a whole write
// (a write op's or the initialiser's row; an address taken is no write the stored rows state).
func (gr *Graph) globalWrites(d uint32, visit func(wv uint32, whole bool)) {
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) {
		if ek := gr.Rev.Kind[k]; ek == model.EdgeVGlobalWrite || ek == model.EdgeVGlobalInit {
			visit(gr.Rev.To[k], gr.Rev.Aux[k]&model.AuxAddress == 0)
		}
	})
}

// rootedFieldWrites visits the field writes, in any function, of the storage of package variable declaration d at
// any depth: a field write whose base is a read or an address of d (link VGlobalRead, an address's VGlobalWrite), or
// an interior of one (a field read or field address on such a base), and whose base anchors are d's or open (a
// pointer field's pointee is another object).
func (gr *Graph) rootedFieldWrites(d uint32, walk *anchorWalk, visit func(wv uint32)) {
	var bases []uint32
	gr.Fwd.Edges(d, graphaccess.FamLink, func(k uint32) {
		if gr.Fwd.Kind[k] == model.EdgeVGlobalRead {
			bases = append(bases, gr.Fwd.To[k])
		}
	})
	gr.globalWrites(d, func(wv uint32, whole bool) {
		if !whole {
			bases = append(bases, wv)
		}
	})
	seen := map[uint32]bool{}
	for len(bases) > 0 {
		v := bases[len(bases)-1]
		bases = bases[:len(bases)-1]
		if seen[v] || gr.Kinds[v] != KindValue {
			continue
		}
		seen[v] = true
		gr.Fwd.Edges(v, graphaccess.FamOperand, func(k uint32) {
			u := gr.Fwd.To[k]
			g := gr.fns[gr.Owner[u]]
			if model.OperandRole(gr.Fwd.Aux[k]) != model.RoleBase || g == nil || g.absent || gr.Kinds[u] != KindValue {
				return
			}
			if op := g.b.Ops.Kind[gr.Local(u)]; op == model.OpFieldRead || op == model.OpAddrField {
				bases = append(bases, u)
			} else if op == model.OpFieldWrite {
				wa, ok := gr.writeAnchors(u, walk)
				if ok && (wa.open || slices.ContainsFunc(wa.of, func(a anchor) bool { return a.decl == d })) {
					visit(u)
				}
			}
		})
	}
}

// globalAddress is the address of a package variable (an OpAddrGlobal value of f) that value node v of f is: v
// itself, or a conversion that keeps the value (into an interface, to another type of its representation: the
// pointer handed to a library parameter of type any, json.Unmarshal(b, &cfg)) of one, at any depth.
func (gr *Graph) globalAddress(f *fnInfo, v uint32) (uint32, bool) {
	for range len(f.b.Ops.Kind) {
		_, i, ok := gr.opOf(v)
		if !ok {
			return 0, false
		}
		o := &f.b.Ops
		switch {
		case o.Kind[i] == model.OpAddrGlobal:
			return v, true
		case o.Kind[i] == model.OpConvert && keptConversions[model.ConvertKind(o.Sub[i])] && uint32(o.A[i]) < uint32(len(o.Kind)):
			v = f.value(uint32(o.A[i]))
		default:
			return 0, false
		}
	}
	return 0, false
}

// keptConversions are the conversions whose value is their operand's (the pointer, the dynamic value).
var keptConversions = map[model.ConvertKind]bool{model.ConvertValue: true, model.ConvertToInterface: true, model.ConvertTypeOnly: true}

// globalMember adds to d, for the field read cell c of f whose base member m is rooted at a package variable, the
// FamCellWrites edges to what the writes that may have set the cell store, and the decision's reason (see
// FamCellWrites). It reports false when the read is no field read (its declaration-wide row decides it).
func (r *run) globalMember(f *fnInfo, c cellKey, m uint32, d *callerEntry) bool {
	gr := r.gr
	field, ok := gr.readField(c.read)
	elems := !ok && c.v.Kind == model.PartitionElem // a read of the elements (a library load of them: useContext's)
	if !ok && !elems {
		return false
	}
	walk := newAnchorWalk()
	walk.ctx = r.ctx
	defer func() { r.anchorSteps += walk.steps }()
	read := gr.globalAnchors(f, m, walk)
	if read.open {
		d.open(model.ReasonNoPointsTo)
		read.of = gr.anchorsReached(f, m, walk) // every anchor the open objects reach may be the cell's
	}
	if read.loaded && !elems {
		d.open(model.ReasonNoPointsTo) // an object a pointer reaches: no stored row says every route that writes it
	}
	if elems {
		// the elements have no declaration whose writers link states: they are the creation's alone when every
		// variable the object is (or is loaded from: loadParents) has all its writers stated and every read of it hands
		// the object only where nothing writes its elements (elemsUnwritten)
		src := read
		if read.loaded {
			src = gr.loadParents(f, m, walk)
		}
		if src.open || src.loaded || !gr.variablesHeld(src) || !gr.elemsUnwritten(src) {
			d.open(model.ReasonNotBuilt)
		}
	} else if why := declWriters(gr, field); why != model.ReasonOutsideCode || !gr.variablesHeld(read) || gr.fieldAddressed(field) {
		// a field code outside may write (OutsideCode) is written in a package variable's object only through a
		// reference to it: none leaves the program when every anchor is a variable whose own writers are all stated
		// (variablesHeld) and no address of the field is taken
		d.open(why)
	}
	seen := map[uint32]bool{}
	add := func(v uint32) {
		if seen[v] {
			return
		}
		seen[v] = true
		a := &r.ce.out
		d.writes = append(d.writes, uint32(len(a.To)))
		a.To, a.Fam, a.Kind = append(a.To, v), append(a.Fam, FamCellWrites), append(a.Kind, model.EdgeKStatic)
		a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
		a.Slot, a.Aux = append(a.Slot, v), append(a.Aux, 0)
	}
	// the initial and whole writes of each variable the cell is of, and the creation of each object made elsewhere
	for _, a := range read.of {
		switch {
		case a.decl != model.NoIndex:
			d.open(gr.variableWriters(a.decl))
			if c.v.Flavor == model.FlavorWhole {
				// the variable read whole (a copy of it): its field writes set parts of what the copy holds, in
				// whichever function they run before it
				gr.rootedFieldWrites(a.decl, walk, func(wv uint32) { gr.writtenValues(wv, add) })
			}
			gr.globalWrites(a.decl, func(wv uint32, whole bool) {
				switch {
				case whole && elems:
					gr.writtenValues(wv, func(v uint32) {
						if !gr.createdWrites(v, c.v, add) {
							d.open(model.ReasonNotBuilt) // a value whose object its writer does not make: its cells' writers are not stated
						}
					})
				case whole:
					gr.writtenValues(wv, add)
				case gr.hasIn(wv, FamLibFlow):
					// the variable's address handed to a library call whose rule writes through it (json.Unmarshal(b,
					// &cfg), flag.StringVar(&addr, …)): the call writes the variable's cells, any field of it among
					// them; what it writes comes back to the address (derived.go's lib-flow rows), followed from there
					add(wv)
				}
			})
		case gr.Fn(a.fn) && !gr.fns[a.fn].absent:
			// the creation (the object as made) and its maker's writes of the cell: an object literal's property
			// is no field row of the declaration (a structural type's)
			h := gr.fns[a.fn]
			if op := uint32(h.x.Objects.Op[a.obj]); op < uint32(len(h.b.Ops.Kind)) && !elems { // (the object is no element of itself)
				add(h.value(op))
			}
			gr.makerWrites(h, a.obj, c.v, add)
		}
	}
	if elems {
		if walk.err != nil {
			r.fail(walk.err)
		}
		return true
	}
	gr.Rev.Edges(field, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] != model.EdgeVFieldWrite || gr.Rev.Aux[k]&model.AuxPartCall != 0 {
			return
		}
		wv := gr.Rev.To[k]
		write, ok := gr.writeAnchors(wv, walk)
		if !ok {
			d.open(model.ReasonNotBuilt) // a writer without facts: what it writes is not stated
			return
		}
		if read.meets(write) {
			gr.writtenValues(wv, add)
		}
	})
	if walk.err != nil {
		r.fail(walk.err) // the question ended inside the walk: what the walk answered is no answer
	}
	return true
}

// globalPointee adds to d, for the cell c of f that a package variable points at (var n = flag.Int(…); *n), m the
// object the load of the variable gives, the FamCellWrites edges to what the stored rows say was put there: for each
// object a whole write of the variable stores, what its maker's writes store into it and what the rule of the library
// call that made it puts below its result (libraryResultWrites); and what a write through a load of the variable, in
// any function, stores. They are candidates beside the reason the caller states: another copy of the pointer may write
// the cell too.
func (r *run) globalPointee(f *fnInfo, c cellKey, m uint32, d *callerEntry) {
	gr, x := r.gr, f.x
	p := x.Objects.Parent[m]
	if c.v.Kind != model.PartitionDeref || x.Objects.KeyKind[m] != model.PartitionDeref || p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
		return
	}
	seen := map[[2]uint32]bool{}
	add := func(v, aux uint32) {
		if seen[[2]uint32{v, aux}] {
			return
		}
		seen[[2]uint32{v, aux}] = true
		a := &r.ce.out
		d.writes = append(d.writes, uint32(len(a.To)))
		a.To, a.Fam, a.Kind = append(a.To, v), append(a.Fam, FamCellWrites), append(a.Kind, model.EdgeKStatic)
		a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
		a.Slot, a.Aux = append(a.Slot, v), append(a.Aux, aux)
	}
	value := func(v uint32) { add(v, 0) }
	for _, pm := range cellbind.Members(x, p) {
		if x.Objects.Kind[pm] != model.ObjGlobal {
			continue
		}
		decl, ok := gr.globalDecl(f, pm)
		if !ok {
			continue
		}
		gr.globalWrites(decl, func(wv uint32, whole bool) {
			h := gr.fns[gr.Owner[wv]]
			if !whole || h == nil || h.absent {
				return
			}
			set, ok := cellbind.OriginSet(h.x, gr.Local(wv), 1)
			if !ok || h.x.Sets.Reason[set] != model.ReasonInvalid {
				return
			}
			for _, sm := range cellbind.Members(h.x, set) {
				gr.makerWrites(h, sm, c.v, value)
				libraryResultWrites(h, sm, add)
			}
		})
		gr.Fwd.Edges(decl, graphaccess.FamLink, func(k uint32) {
			if gr.Fwd.Kind[k] != model.EdgeVGlobalRead || gr.Kinds[gr.Fwd.To[k]] != KindValue {
				return
			}
			gr.Fwd.Edges(gr.Fwd.To[k], graphaccess.FamOperand, func(e uint32) {
				if model.OperandRole(gr.Fwd.Aux[e]) != model.RoleBase {
					return
				}
				if g, i, ok := gr.opOf(gr.Fwd.To[e]); ok && !g.absent && g.b.Ops.Kind[i] == model.OpStore {
					gr.writtenValues(gr.Fwd.To[e], value)
				}
			})
		})
	}
}

// readField is the field declaration node read value n reads (its link VFieldRead row).
func (gr *Graph) readField(n uint32) (uint32, bool) {
	field, found := uint32(0), false
	gr.Rev.Edges(n, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] == model.EdgeVFieldRead && gr.Kinds[gr.Rev.To[k]] == KindDecl {
			field, found = gr.Rev.To[k], true
		}
	})
	return field, found
}

// declWriters is why declaration d's writer set does not decide what it holds: OutsideCode when it is open, NotBuilt
// when it is not closed; ReasonInvalid when it is closed.
func declWriters(gr *Graph, d uint32) model.Reason {
	switch {
	case gr.Flags[d]&FlagWritersOpen != 0:
		return model.ReasonOutsideCode
	case gr.Flags[d]&FlagWritersClosed == 0:
		return model.ReasonNotBuilt
	}
	return model.ReasonInvalid
}

// variableWriters is why package variable declaration d's writer set does not decide what it holds (declWriters),
// but ReasonInvalid when its set is open only because its address is taken (NoPointsTo: link's accessor set) and
// every address of it is handed only to library calls that state all they do with it and write through it
// (addressHandled): their writes are the variable's writes globalMember follows, and no other code holds an address.
func (gr *Graph) variableWriters(d uint32) model.Reason {
	why := declWriters(gr, d)
	if why == model.ReasonInvalid || gr.accessSets[d][0] != uint32(model.ReasonNoPointsTo) {
		return why
	}
	handled := true
	gr.globalWrites(d, func(wv uint32, whole bool) {
		handled = handled && (whole || gr.addressHandled(wv))
	})
	if !handled {
		return why
	}
	return model.ReasonInvalid
}

// variablesHeld reports whether every object of anchors a is a package variable (no open anchor, none past a pointer
// load, none an object a function makes) whose writers are all stated (variableWriters).
func (gr *Graph) variablesHeld(a anchors) bool {
	if a.open || a.loaded || len(a.of) == 0 {
		return false
	}
	for _, x := range a.of {
		if x.decl == model.NoIndex || gr.variableWriters(x.decl) != model.ReasonInvalid {
			return false
		}
	}
	return true
}

// fieldAddressed reports whether field declaration d's address is taken anywhere (a link VFieldRead row marked
// AuxAddress: the field may be written through it).
func (gr *Graph) fieldAddressed(d uint32) bool {
	taken := false
	gr.Fwd.Edges(d, graphaccess.FamLink, func(k uint32) {
		taken = taken || gr.Fwd.Kind[k] == model.EdgeVFieldRead && gr.Fwd.Aux[k]&model.AuxAddress != 0
	})
	return taken
}

// addressHandled reports whether address value v of a package variable (an OpAddrGlobal) is handed, by itself or
// through conversions that keep it (keptConversions), only to library calls whose rules state all they do (no across
// gap) and write through it (a lib-flow row back to v: derived.go): what they write is the variable's writes, and no
// code keeps the address.
func (gr *Graph) addressHandled(v uint32) bool {
	if !gr.hasIn(v, FamLibFlow) {
		return false
	}
	f, _, ok := gr.opOf(v)
	if !ok || f.absent {
		return false
	}
	handled := true
	var uses func(x uint32, depth int)
	uses = func(x uint32, depth int) {
		gr.Fwd.Edges(x, graphaccess.FamOperand, func(e uint32) {
			t := gr.Fwd.To[e]
			_, i, ok := gr.opOf(t)
			switch {
			case !ok || depth > len(f.b.Ops.Kind):
				handled = false
			case f.b.Ops.Kind[i] == model.OpConvert && keptConversions[model.ConvertKind(f.b.Ops.Sub[i])]:
				uses(t, depth+1)
			case f.b.Ops.Kind[i] == model.OpCall && gr.Fwd.Slot[e] >= 3 && !hasGap(f.x, i) && libraryCall(f.x, i):
			default:
				handled = false
			}
		})
		gr.Fwd.Edges(x, graphaccess.FamDefUse, func(uint32) { handled = false }) // held in a local: followed nowhere here
	}
	uses(v, 0)
	return handled
}

// libraryCall reports whether call op c of x has library rule rows (AcrossLibrary).
func libraryCall(x *model.AcrossFacts, c uint32) bool {
	lo, hi := cellbind.LibRows(x, c)
	return lo < hi
}

// makerWrites visits the values the writes of h store into the cell of variable identity v of object obj, which h
// makes: each memory node of h's writes of that variable whose base set holds obj.
func (gr *Graph) makerWrites(h *fnInfo, obj uint32, v cellbind.Var, visit func(v uint32)) {
	for i, mk := range h.keys {
		if mk.kind != model.MemDef || cellbind.VarOf(h.x, mk.part) != v {
			continue
		}
		ws, ok := cellbind.WriteSet(h.b, h.x, mk.ref)
		if !ok || h.x.Sets.Reason[ws] != model.ReasonInvalid || !slices.Contains(cellbind.Members(h.x, ws), obj) {
			continue
		}
		gr.Rev.Edges(h.off[2]+uint32(i), FamMemValue, func(j uint32) { visit(gr.Rev.To[j]) })
	}
}

// createdWrites visits, for value v a package variable's whole write stores, the values its function's writes store
// into the cells of variable identity cv of the objects v's op makes (makerWrites: a library call's part store into its
// result's elements, an allocation's element writes); false when v's op makes no object (its object is not stated).
func (gr *Graph) createdWrites(v uint32, cv cellbind.Var, visit func(v uint32)) bool {
	h, op, ok := gr.opOf(v)
	if !ok || h.absent {
		return false
	}
	made := false
	for m, k := range h.x.Objects.Kind {
		if uint32(h.x.Objects.Op[m]) != op || k != model.ObjResult && k != model.ObjAlloc {
			continue
		}
		made = true
		gr.makerWrites(h, uint32(m), cv, visit)
	}
	return made
}

// loadParents are the anchors of the objects read object m of f is loaded from (its parent set's members): the
// variables whose stored references give it; open when m is no read object.
func (gr *Graph) loadParents(f *fnInfo, m uint32, walk *anchorWalk) anchors {
	x := f.x
	if x.Objects.Kind[m] != model.ObjRead {
		return anchors{open: true}
	}
	p := x.Objects.Parent[m]
	if p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
		return anchors{open: true}
	}
	var out anchors
	for _, pm := range cellbind.Members(x, p) {
		out.add(gr.globalAnchors(f, pm, walk))
	}
	return out
}

// elemsUnwritten reports whether no code may write the elements of the objects of package variable anchors a other
// than where they are made: every read of each variable hands its value only to a field read (a member of the object,
// another object) or to a library call with no gap whose rows write nothing below that operand and hand the object
// itself on nowhere (onlyReadFrom).
func (gr *Graph) elemsUnwritten(a anchors) bool {
	for _, x := range a.of {
		ok := true
		gr.Fwd.Edges(x.decl, graphaccess.FamLink, func(k uint32) {
			if gr.Fwd.Kind[k] == model.EdgeVGlobalRead {
				ok = ok && gr.onlyReadFrom(gr.Fwd.To[k])
			}
		})
		if !ok {
			return false
		}
	}
	return true
}

// onlyReadFrom reports whether every use of value v is a field read's base or an operand of a library call with no
// gap whose rows write nothing below it (no EndMemory row through it, no callback result written through it) and copy
// it nowhere (no PassValue copy of it: into a result, to an invoked function).
func (gr *Graph) onlyReadFrom(v uint32) bool {
	f, _, ok := gr.opOf(v)
	if !ok || f.absent {
		return false
	}
	only := true
	gr.Fwd.Edges(v, graphaccess.FamOperand, func(e uint32) {
		_, i, ok := gr.opOf(gr.Fwd.To[e])
		switch {
		case !ok:
			only = false
		case f.b.Ops.Kind[i] == model.OpFieldRead && gr.Fwd.Slot[e] == 0:
		case f.b.Ops.Kind[i] == model.OpCall && gr.Fwd.Slot[e] >= 1 && gr.Fwd.Slot[e] != 2 && !hasGap(f.x, i) && libraryCall(f.x, i):
			l := &f.x.Library
			lo, hi := cellbind.LibRows(f.x, i)
			s := gr.Fwd.Slot[e]
			for n := lo; n < hi; n++ {
				writes := l.To[n] == s && (l.End[n] == model.EndMemory || l.Flags[n]&model.LibToMemory != 0)
				handed := l.From[n] == s && l.Pass[n] == model.PassValue && l.How[n] == model.HowCopy // the object itself, on
				only = only && !writes && !handed
			}
		default:
			only = false
		}
	})
	gr.Fwd.Edges(v, graphaccess.FamDefUse, func(uint32) { only = false }) // held in a local: followed nowhere here
	return only
}

// writtenValues visits the values write value wv stores: the FamMemValue rows into its memory nodes.
func (gr *Graph) writtenValues(wv uint32, visit func(v uint32)) {
	gr.Fwd.Edges(wv, FamMemDef, func(k uint32) {
		gr.Rev.Edges(gr.Fwd.To[k], FamMemValue, func(j uint32) { visit(gr.Rev.To[j]) })
	})
}
