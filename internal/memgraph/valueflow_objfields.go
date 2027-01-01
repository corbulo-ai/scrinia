package memgraph

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Fields per object (owner 2026-12-15, "fields are per object"): a field's place is keyed
// by the object holding it, the creation of that object and the field. One place per declaration told each call
// through a field every value any object's field ever held: a large project's OpTxDeps.GetCallOpts, set by 71 literals
// and called 205 times, gave each call about 76 callees (writers × readers).
//
//   - An object is told apart by its allocation when its fields can be: an allocation (a struct literal, new, a zero
//     value) whose cells are written by its own ops or zero (ObjectInit Written or Zero) of a type some field op
//     keyed per object reads or writes through (objTypes). One of a type no dispatch candidate is stored for runs no
//     repository method: it is a holder, as vfOther is everywhere but its fields (no node of the record).
//   - A struct value's storage (a local or parameter held by value: derive across's ObjStorage), of a type told apart
//     for its fields, is the objects copied into it (its definitions, its parameter, its cell): a copy is the object it
//     copies, so a write to the copy is a write to the object (sound: Go copies the fields, the run shares them); its
//     address is those objects too. Any other storage (an array's, a struct's of no field keyed per object) stays not
//     placed (Open), as before.
//   - A write `o.f = v` puts v into the place (c, f) of each object c o can be; a read `o.f` takes the union of those
//     places. A base the run does not know — Open, holding an object not told apart (vfOther, an aggregate held in
//     place, a value of no allocation), or nothing at the fixed point — reads the declaration's place (which every
//     write of the field fills, as before: the fallback stays what it was) and writes into the field's wild var, which
//     fills every object's place. The wild var is Open for the reasons the declaration's place is (writers outside
//     code, writers not built; an anonymous struct type's exposure) and holds the writes the run cannot key (a writer
//     that is no field write).
//   - A struct value stored through a pointer (`*p = v`) gives the object it lands in its fields: the stored objects
//     spill, their places fill the wild vars of their fields; one the run does not know spills its type's fields'
//     declaration places. A member copy (Rust's struct update) fills each copied member's places of the objects it
//     copies into from those of the objects it copies from, the excepted members left out.
// Only a field holding a function value or a channel is keyed per object: the calls through a field, and the channel
// ops on one, are what one place per declaration multiplied (writers × readers). A field holding an object (an
// interface's, a pointer's) or a container keeps its declaration's place, as before: keying those too carried every
// allocation of their types through every copy (ca4's charged peak 1.38 times main's, Polygon's 1.51 times, against
// 1.09 and 1.17 with functions and channels alone).

// vfAnonBit marks a field id naming an anonymous struct field's place var (valueflow_anonfields.go); any other field
// id is a declared field's KindDecl node.
const vfAnonBit = uint32(1) << 31

// vfObjFields is the run's per-object field places.
type vfObjFields struct {
	types   map[model.KeyHash]bool            // types whose objects are told apart for their fields
	anon    map[model.KeyHash]bool            // those of them that are anonymous struct types
	fields  map[model.KeyHash]map[uint32]bool // per such type its fields keyed per object (by field id)
	perObj  map[uint32]bool                   // field ids keyed per object
	names   map[uint32]string                 // field id → the field's name (a member copy's excepted members are named)
	ident   map[uint32]model.KeyHash          // allocations that are one object each, by the type they are of
	holder  map[uint32]bool                   // idents of no dispatch candidate's type: no node of the record
	places  map[[2]uint32]int32               // (object, field id) → its place
	byObj   map[uint32][]uint32               // object → the field ids of its places
	wild    map[uint32]int32                  // field id → what objects not known store into it, and its declaration's openness
	spilled map[uint32]bool                   // objects stored into others (their places fill the wild vars)
	reads   map[[2]uint32]int32               // (callable's first value node, read op) → the read's var
	storage map[[2]uint32]int32               // (callable's first value node, local) → the storage var; -1: not placed
	sites   []int32                           // the read and write sites, for the empty-base pass
	fell    map[int32]bool                    // sites whose base was empty at a fixed point (read the fallback)
	anonWhy map[int32]model.Reason            // anonymous field place var → why its type is exposed (anonOpen)
	foreign int64                             // reads and writes on an object of a type that does not declare the field
	perDecl map[int32]bool                    // read vars that take their field's per-declaration place
	// per (language, property name), the declared fields of that name some call of that language reads its callee
	// from (calledDecls): what the property of that name of an object literal given to a call, in that language, stores
	// lands in their per-declaration places too
	called map[calledKey][]uint32
	// the object literals given to calls of the function asked of last (givenLiterals)
	givenOf *fnInfo
	given   map[uint32]bool
}

func newVFObjFields() vfObjFields {
	return vfObjFields{types: map[model.KeyHash]bool{}, anon: map[model.KeyHash]bool{}, fields: map[model.KeyHash]map[uint32]bool{}, perObj: map[uint32]bool{}, names: map[uint32]string{},
		ident: map[uint32]model.KeyHash{}, holder: map[uint32]bool{}, places: map[[2]uint32]int32{}, byObj: map[uint32][]uint32{},
		wild: map[uint32]int32{}, spilled: map[uint32]bool{}, reads: map[[2]uint32]int32{}, storage: map[[2]uint32]int32{},
		fell: map[int32]bool{}, anonWhy: map[int32]model.Reason{}, perDecl: map[int32]bool{}, called: map[calledKey][]uint32{}}
}

// objTypes finds, before any constraint, the fields keyed per object and the types whose objects are told apart:
// every field read or write whose value is a function value or a channel, on a base of a named or anonymous struct type (or a
// pointer to one). Decided over the whole generation first, so no field is keyed one way for some ops and another
// way for others whatever order the callables come in.
func (vf *valueFlow) objTypes() {
	of := &vf.objf
	// a field holding a struct value of a type told apart (an object held in place: Outer.In of Inner) is keyed per
	// object too, so a read through it (o.In.F) reads the places of the objects stored there; decided after the
	// fields that carry, to a fixed point (a struct nests a finite number of struct values)
	type heldField struct {
		id   uint32
		t, v model.KeyHash
	}
	var structs []heldField
	fieldName := map[uint32]string{} // field id → its name, from the ops naming it
	keep := func(id uint32, t model.KeyHash) bool {
		changed := false
		if _, named := of.names[id]; !named {
			of.names[id] = fieldName[id]
			vf.bytes += 24
		}
		if !of.perObj[id] {
			of.perObj[id] = true
			vf.bytes += 16
			changed = true
		}
		fs := of.fields[t]
		if fs == nil {
			fs = map[uint32]bool{}
			of.fields[t] = fs
			of.types[t] = true
			vf.bytes += 96
		}
		if !fs[id] {
			fs[id] = true
			vf.bytes += 16
			changed = true
		}
		return changed
	}
	for _, f := range vf.gr.fns {
		if f == nil || f.absent {
			continue
		}
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k != model.OpFieldRead && k != model.OpFieldWrite {
				continue
			}
			u := uint32(i)
			id, ok := vf.fieldID(f, u)
			if !ok {
				continue
			}
			if _, named := fieldName[id]; !named {
				if sym := model.SymIx(o.B[i]); int(sym) < len(f.b.Syms.Name) && f.b.Syms.Name[sym] != model.NoStr {
					fieldName[id] = f.b.Strings.At(f.b.Syms.Name[sym])
				}
			}
			vt := o.Type[i]
			if k == model.OpFieldWrite {
				v, held := f.b.CallOperand(model.OpIx(u), 2)
				if !held {
					continue
				}
				vt = o.Type[v]
			}
			base, held := f.b.CallOperand(model.OpIx(u), 0)
			if !held {
				continue
			}
			t, ok := vf.objTypeKey(f, o.Type[base], true)
			if !ok {
				continue
			}
			if !funcOrChan(f.b, vt) {
				// a field of any other value keeps its declaration's place (but a struct held in place)
				if v, ok := vf.objTypeKey(f, vt, false); ok {
					structs = append(structs, heldField{id: id, t: t, v: v})
					vf.bytes += 72
				}
				continue
			}
			keep(id, t)
		}
	}
	for changed := true; changed; {
		changed = false
		for _, h := range structs {
			if of.types[h.v] && keep(h.id, h.t) {
				changed = true
			}
		}
	}
	vf.calledDecls()
	vf.followedProps()
}

// calledKey is a language and a property name (calledDecls, followedProps): a property is its language's, never another's
// of the same name.
type calledKey struct {
	lang model.LanguageID
	name string
}

// literalWrite reports whether field write op i of f writes into an object literal of no stated type its function
// constructs (derive across's allocation at the construction with its type not stated, its cells written by its own
// ops: identOK): an object whose shape the language does not check against the type it is handed as.
func (vf *valueFlow) literalWrite(f *fnInfo, i uint32) bool {
	base, held := f.b.CallOperand(model.OpIx(i), 0)
	if !held || f.b.Ops.Kind[base] != model.OpConstructObject || f.x == nil {
		return false
	}
	x := f.x
	for o, k := range x.Objects.Kind {
		if k == model.ObjAlloc && uint32(x.Objects.Op[o]) == uint32(base) {
			return x.Objects.TypeWhy[o] != model.ReasonInvalid && identOK(f, uint32(o))
		}
	}
	return false
}

// calledDecls finds, per property name, the declared fields of that name some call reads its callee from (props.onHide()
// on a Props interface's member), whose per-declaration place a read through an object not told apart takes (declRead;
// an object literal is never told apart): a function an object literal of no
// stated type holds under that name (a property of no declaration: {onHide: hide}) may be what such a read gives,
// when the literal is given to a call whose parameter's type is not known here (literalGiven). Only
// the names calls read are kept: a property no call runs through is never asked who runs it.
func (vf *valueFlow) calledDecls() {
	of := &vf.objf
	seen := map[calledKey]map[uint32]bool{}
	for _, f := range vf.gr.fns {
		if f == nil || f.absent {
			continue
		}
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k != model.OpCall {
				continue
			}
			r, held := f.b.CallOperand(model.OpIx(i), 0)
			if !held || o.Kind[r] != model.OpFieldRead {
				continue
			}
			id, ok := vf.fieldID(f, uint32(r))
			if !ok || id&vfAnonBit != 0 {
				continue
			}
			name, named := vf.gr.memberName(f.value(uint32(r)))
			lang, known := vf.gr.languageOf(f.value(uint32(r)))
			if !named || !known {
				continue
			}
			k := calledKey{lang, name}
			if seen[k] == nil {
				seen[k] = map[uint32]bool{}
			}
			if !seen[k][id] {
				seen[k][id] = true
				of.called[k] = append(of.called[k], id)
				vf.bytes += 24
			}
		}
	}
}

// literalGiven reports whether field write op i of f is of an object literal given to a call as an argument, itself or inside
// another literal, whose property no type is known for: the call's code may read it as a member of any type (Redux's
// bindActionCreators({ close }) gives a component its actions.close). One written as a member of the type the literal is given
// to (Typed: the front end states which) is that type's alone, as is the literal's own name of it, written just before; and a
// literal that is returned or kept is followed, or is not (valueflow_props.go), but never matched by a name.
func (vf *valueFlow) literalGiven(f *fnInfo, i uint32) bool {
	o := &f.b.Ops
	if o.Prov[i].Basis == model.BasisTyped {
		return false
	}
	if j := i + 1; int(j) < len(o.Kind) && o.Kind[j] == model.OpFieldWrite && o.A[j] == o.A[i] && o.C[j] == o.C[i] && o.Prov[j].Basis == model.BasisTyped {
		return false
	}
	base, held := f.b.CallOperand(model.OpIx(i), 0)
	return held && vf.givenLiterals(f)[uint32(base)] && vf.literalWrite(f, i)
}

// givenLiterals are the object literals of f that a call of it gets as an argument, or that are members of one, found once per
// function (the last asked of).
func (vf *valueFlow) givenLiterals(f *fnInfo) map[uint32]bool {
	of := &vf.objf
	if of.givenOf == f {
		return of.given
	}
	o := &f.b.Ops
	given := map[uint32]bool{}
	for i := len(o.Kind) - 1; i >= 0; i-- { // a member is written before the literal is given
		switch k := o.Kind[i]; {
		case k == model.OpCall || k == model.OpOpaqueCall:
			sp := o.Extra[i]
			for _, v := range f.b.Operands[sp.Off : sp.Off+sp.N] {
				if int(v) < len(o.Kind) && o.Kind[v] == model.OpConstructObject {
					given[uint32(v)] = true
				}
			}
		case k == model.OpFieldWrite && given[uint32(o.A[i])]:
			if v := o.C[i]; int(v) < len(o.Kind) && o.Kind[v] == model.OpConstructObject {
				given[uint32(v)] = true
			}
		}
	}
	of.givenOf, of.given = f, given
	return given
}

// interiorVar is the var of interior object o of f when a field read reaches it (an aggregate held in place in a
// field keyed per object): the objects stored in that field; -1 for any other.
func (vf *valueFlow) interiorVar(f *fnInfo, o uint32) int32 {
	op := uint32(f.x.Objects.Op[o])
	if f.b.Ops.Kind[op] != model.OpFieldRead {
		return -1
	}
	if id, ok := vf.fieldID(f, op); !ok || !vf.objf.perObj[id] {
		return -1
	}
	return vf.fieldRead(f, op)
}

// objTypeKey is the key of the struct type a value of type t is (deref: or points at), named or anonymous, and
// whether it is one.
func (vf *valueFlow) objTypeKey(f *fnInfo, t model.TypeIx, deref bool) (model.KeyHash, bool) {
	ty := &f.b.Types
	if deref && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if int(t) >= len(ty.Kind) {
		return model.KeyHash{}, false
	}
	switch ty.Kind[t] {
	case model.TypeNamed, model.TypeInstance:
		return vf.anonKeys(f).Key(t), true
	case model.TypeStruct:
		k := vf.anonKeys(f).Key(t)
		if !vf.objf.anon[k] {
			vf.objf.anon[k] = true
			vf.bytes += 48
		}
		return k, true
	case model.TypeInvalid, model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan,
		model.TypeFunc, model.TypeInterface, model.TypeTuple, model.TypeParam, model.TypeUnresolved, model.TypeUnion,
		model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
	return model.KeyHash{}, false
}

// fieldID is the field field op i of f (a read or a write) names: its declaration, or an anonymous struct field's
// place (vfAnonBit); false when it names neither (a property of no declaration).
func (vf *valueFlow) fieldID(f *fnInfo, i uint32) (uint32, bool) {
	gr := vf.gr
	n := f.value(i)
	if f.b.Ops.Kind[i] == model.OpFieldRead {
		if d, ok := gr.readField(n); ok {
			return d, true
		}
	} else {
		d, found := uint32(0), false
		gr.Fwd.Edges(n, graphaccess.FamLink, func(k uint32) {
			if gr.Fwd.Kind[k] == model.EdgeVFieldWrite && gr.Kinds[gr.Fwd.To[k]] == KindDecl {
				d, found = gr.Fwd.To[k], true
			}
		})
		if found {
			return d, true
		}
	}
	if x := vf.anonPlace(f, i); x >= 0 {
		return vfAnonBit | uint32(x), true
	}
	if len(vf.props.places) > 0 {
		if p, ok := vf.bareProperty(f, i); ok {
			x, followed := vf.props.places[p]
			return vfAnonBit | uint32(x), followed // a property of no declaration (valueflow_props.go)
		}
	}
	return 0, false
}

// fieldVar is field id's declaration place: the declaration's var, or the anonymous field's place.
func (vf *valueFlow) fieldVar(id uint32) int32 {
	if id&vfAnonBit != 0 {
		return int32(id &^ vfAnonBit)
	}
	return vf.v(id)
}

// identOK reports whether object o of f, an allocation, is one object the run tells apart for its fields: made here
// by a construction or a zero value whose cells are written by its own ops or zero.
func identOK(f *fnInfo, o uint32) bool {
	x := f.x
	if in := x.Objects.Init[o]; in != model.InitWritten && in != model.InitZero {
		return false
	}
	k := f.b.Ops.Kind[x.Objects.Op[o]]
	return k == model.OpConstructObject || k == model.OpZero
}

// holderAt records that allocation n is a holder: told apart for its fields only, an object no repository method runs
// on (as vfOther).
func (vf *valueFlow) holderAt(n uint32, t model.KeyHash) {
	of := &vf.objf
	if !of.holder[n] {
		of.ident[n], of.holder[n] = t, true
		vf.untyped[n] = true
		vf.bytes += 48
	}
}

// identAt records that allocation n (of a type a dispatch candidate is stored for) is one object for its fields too.
func (vf *valueFlow) identAt(n uint32, t model.KeyHash) {
	if _, ok := vf.objf.ident[n]; !ok {
		vf.objf.ident[n] = t
		vf.bytes += 16
	}
}

// storageVar is the var of the struct value storage op of f names (a local's or parameter's, derive across's
// ObjStorage) when its type's fields are keyed per object: the objects its definitions, parameter, by-value capture or
// cell put there; -1 when the run does not place it (another type, an address taken other than by AddrLocal, or the
// op names no local).
func (vf *valueFlow) storageVar(f *fnInfo, op uint32) int32 {
	o := &f.b.Ops
	if k := o.Kind[op]; k != model.OpDefine && k != model.OpAssign && k != model.OpParam && k != model.OpCaptureIn {
		return -1
	}
	l := model.LocalIx(o.A[op])
	key := [2]uint32{f.value(0), uint32(l)}
	if x, ok := vf.objf.storage[key]; ok {
		return x
	}
	vf.bytes += 16
	ix := vf.cellIndex(f)
	// only a struct whose fields are keyed per object is placed (any other storage, an array's or a struct's of
	// no such field, stays not placed: placing it serves no field place and carries its objects through every copy).
	// An address of it (implicit: a field write on it, a method with a pointer receiver called on it; or stated: &o)
	// is the storage's own objects: a write through it is keyed by them, a struct stored through it spills, and a
	// struct's type never changes
	if int(l) >= len(f.b.Locals.Flags) || !vf.structStorage(f, l) || f.b.Locals.Flags[l]&model.LocalAddressTaken != 0 && !ix.addr[l] {
		vf.objf.storage[key] = -1
		return -1
	}
	if c := vf.cellRead(f, l); c >= 0 {
		vf.objf.storage[key] = c // a cell: what any sharer writes
		return c
	}
	x := vf.anon()
	vf.objf.storage[key] = x // before its definitions: one may copy the storage itself
	for _, i := range ix.defs[l] {
		if k := o.Kind[i]; k == model.OpDefine || k == model.OpAssign {
			vf.into(vf.operand(f, i, 1), x)
		} else {
			vf.into(vf.valueExprMemo(f, i), x) // its parameter or by-value capture
		}
	}
	return x
}

// structStorage reports whether local l of f holds a struct of a type whose objects are told apart for their fields.
func (vf *valueFlow) structStorage(f *fnInfo, l model.LocalIx) bool {
	t, ok := vf.objTypeKey(f, f.b.Locals.Type[l], false)
	return ok && vf.objf.types[t]
}

// fieldRead is the var of field read op of f: the union of the places of the objects its base can be (a field keyed
// per object), else the field's declaration place; -1 when it names no field.
func (vf *valueFlow) fieldRead(f *fnInfo, op uint32) int32 {
	of := &vf.objf
	k := [2]uint32{f.value(0), op}
	if r, ok := of.reads[k]; ok {
		return r
	}
	id, ok := vf.fieldID(f, op)
	if !ok {
		return -1
	}
	if !of.perObj[id] {
		r := vf.fieldVar(id)
		of.reads[k] = r
		of.perDecl[r] = true
		vf.bytes += 32
		return r
	}
	r := vf.anon()
	of.reads[k] = r // before its base: a base read from itself (a loop) finds it
	vf.bytes += 16
	vf.objSite(f, op, vfObjRead, id, r, vf.operand(f, op, 0))
	return r
}

// objWriteSite adds field write op i of f, storing what e can be, when its field is keyed per object.
func (vf *valueFlow) objWriteSite(f *fnInfo, i uint32, e vfExpr) {
	vf.literalSite(f, i, e)
	id, ok := vf.fieldID(f, i)
	if !ok || !vf.objf.perObj[id] {
		return
	}
	vf.objSite(f, i, vfObjWrite, id, vf.varOfExpr(e), vf.operand(f, i, 0))
}

// spillSite adds op i of f storing a struct value (its operand slot) into an object other than its own, through a
// pointer.
func (vf *valueFlow) spillSite(f *fnInfo, i, slot uint32) {
	v, held := f.b.CallOperand(model.OpIx(i), slot)
	if !held {
		return
	}
	t, ok := vf.objTypeKey(f, f.b.Ops.Type[v], false)
	if !ok || !vf.objf.types[t] {
		return // no field of the type is keyed per object
	}
	on := vf.varOfExpr(vf.operand(f, i, slot))
	vf.sites = append(vf.sites, vfSite{f: f, i: i, v: f.value(i), on: on, contents: vfObjSpill, ftype: t, peer: -1})
	si := int32(len(vf.sites) - 1)
	vf.vars[on].watch = append(vf.vars[on].watch, si)
	vf.bytes += vfSiteBytes + 4
	vf.growSite(si, slices.Clone(vf.vars[on].set))
	if r := vf.vars[on].why; r != model.ReasonInvalid {
		vf.contentsOpen(si, r)
	}
}

// copyMembers adds member copy op i of f (object A gets the members of object B but the excepted ones, its Extra):
// per member keyed per object it copies (a field of A's type no excepted symbol names), what B's objects hold there
// fills A's objects' places, through one var per member (a read site on B, a write site on A). A member not keyed per
// object is its declaration's place, which the op fills as every writer of it does (declSources).
func (vf *valueFlow) copyMembers(f *fnInfo, i uint32) {
	b := f.b
	dst, held := b.CallOperand(model.OpIx(i), 0)
	if !held {
		return
	}
	t, ok := vf.objTypeKey(f, b.Ops.Type[dst], true)
	if !ok || !vf.objf.types[t] {
		return
	}
	except := map[string]bool{}
	sp := b.Ops.Extra[i]
	for k := sp.Off; k < sp.Off+sp.N && int(k) < len(b.Operands); k++ {
		if sym := model.SymIx(b.Operands[k]); int(sym) < len(b.Syms.Name) && b.Syms.Name[sym] != model.NoStr {
			except[b.Strings.At(b.Syms.Name[sym])] = true
		}
	}
	src, dstE := vf.operand(f, i, 1), vf.operand(f, i, 0)
	for _, id := range slices.Sorted(maps.Keys(vf.objf.fields[t])) {
		if except[vf.objf.names[id]] {
			continue
		}
		in := vf.anon()
		vf.objSite(f, i, vfObjRead, id, in, src)
		vf.objSite(f, i, vfObjWrite, id, in, dstE)
	}
}

// objSite adds a read or write site of field id at op i of f: peer is the read's var or the stored value's.
func (vf *valueFlow) objSite(f *fnInfo, i uint32, do vfContentsOp, id uint32, peer int32, base vfExpr) {
	vf.watchContents(f, i, do, id, peer, base)
	vf.objf.sites = append(vf.objf.sites, int32(len(vf.sites)-1))
	vf.bytes += 4
}

// growObj carries read, write or spill site s over creation c of its base.
func (vf *valueFlow) growObj(s *vfSite, c uint32) {
	of := &vf.objf
	if c == vfNil {
		return // nil holds no field: the op does not run past it
	}
	t, ident := of.ident[c]
	if vf.props.ids[s.part] && s.contents != vfObjSpill {
		vf.growProp(s, c, t == literalKey)
		return
	}
	ident = ident && t != literalKey // a literal is told apart for its properties of no declaration alone
	switch s.contents {
	case vfObjRead:
		switch {
		case !ident:
			vf.declRead(s) // an object not told apart
		case !of.fields[t][s.part]:
			// an object of a type that does not declare the field (a set the run widened, a value converted between
			// struct types): not the field's object, read as one not known
			of.foreign++
			vf.declRead(s)
		default:
			vf.flow(vf.objPlace(c, s.part), s.peer)
		}
	case vfObjWrite:
		switch {
		case !ident:
			vf.flow(s.peer, vf.objWild(s.part))
		case !of.fields[t][s.part]:
			// not the field's object: the write fills the field's per-declaration place, as every write does
			// (declSources), and no object's place, as one place per declaration never put it in another field's
			of.foreign++
		default:
			vf.flow(s.peer, vf.objPlace(c, s.part))
		}
	case vfObjSpill:
		if ident {
			vf.spill(c)
		}
	case vfNoContents, vfRead, vfWrite, vfAddressed, vfJoin, vfAdopt:
	}
}

// objOpen is site s's base being Open: a read reads the declaration's place, a write fills every object's place, a
// spill of a value not known fills them with its type's fields' declaration places.
func (vf *valueFlow) objOpen(s *vfSite) {
	if vf.props.ids[s.part] && s.contents != vfObjSpill {
		vf.propOpen(s)
		return
	}
	switch s.contents {
	case vfObjRead:
		vf.declRead(s)
	case vfObjWrite:
		vf.flow(s.peer, vf.objWild(s.part))
	case vfObjSpill:
		for _, id := range slices.Sorted(maps.Keys(vf.objf.fields[s.ftype])) {
			vf.flow(vf.fieldVar(id), vf.objWild(id))
		}
	case vfNoContents, vfRead, vfWrite, vfAddressed, vfJoin, vfAdopt:
	}
}

// declRead makes read site s take its field's per-declaration place: its base holds an object the run does not know.
func (vf *valueFlow) declRead(s *vfSite) {
	vf.flow(vf.fieldVar(s.part), s.peer)
	if !vf.objf.perDecl[s.peer] {
		vf.objf.perDecl[s.peer] = true
		vf.bytes += 16
	}
}

// calleePerDecl reports whether call op i of f calls a value read from a field's per-declaration place.
func (vf *valueFlow) calleePerDecl(f *fnInfo, i uint32) bool {
	v, held := f.b.CallOperand(model.OpIx(i), 0)
	if !held || int(v) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[v] != model.OpFieldRead {
		return false
	}
	r, ok := vf.objf.reads[[2]uint32{f.value(0), uint32(v)}]
	return ok && vf.objf.perDecl[r]
}

// chanPerDecl reports whether channel op i of f (a send, receive, range or close) reads its channel from a field's
// per-declaration place (as calleePerDecl for a call's callee value): which object's channel it is is not told apart.
func (vf *valueFlow) chanPerDecl(f *fnInfo, i uint32) bool {
	v, ok := model.ChanOperand(&f.b.Ops, int(i))
	if !ok || int(v) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[v] != model.OpFieldRead {
		return false
	}
	r, ok := vf.objf.reads[[2]uint32{f.value(0), v}]
	return ok && vf.objf.perDecl[r]
}

// objPlace is object c's place of field id, made once: it holds the field's zero value (nil), what the field's wild var
// holds, and fills it once c is spilled.
func (vf *valueFlow) objPlace(c, id uint32) int32 {
	of := &vf.objf
	k := [2]uint32{c, id}
	if x, ok := of.places[k]; ok {
		return x
	}
	x := vf.anon()
	of.places[k] = x
	of.byObj[c] = append(of.byObj[c], id)
	vf.bytes += 24
	if vf.props.ids[id] {
		vf.setOpen(x, model.ReasonNoPointsTo) // written by a name made at run time too
		return x
	}
	vf.flow(vf.objWild(id), x)
	vf.add(x, vfNil) // the object is a construction or a zero value (identOK): its field starts as the zero value
	if of.spilled[c] {
		vf.flow(x, vf.objWild(id))
	}
	return x
}

// spill records that object c is stored into objects not its own: each of its places fills its field's wild var.
func (vf *valueFlow) spill(c uint32) {
	of := &vf.objf
	if of.spilled[c] {
		return
	}
	of.spilled[c] = true
	vf.bytes += 16
	for _, id := range of.byObj[c] {
		vf.flow(of.places[[2]uint32{c, id}], vf.objWild(id))
	}
}

// objWild is field id's wild var, made once: what writes on objects the run does not know store, Open for the reasons
// the declaration's place is (its writers outside code or not built; an anonymous struct type exposed), holding what
// its writers that are no field write store.
func (vf *valueFlow) objWild(id uint32) int32 {
	of := &vf.objf
	if x, ok := of.wild[id]; ok {
		return x
	}
	x := vf.anon()
	of.wild[id] = x
	vf.bytes += 16
	if id&vfAnonBit != 0 {
		if why, ok := of.anonWhy[int32(id&^vfAnonBit)]; ok {
			vf.setOpen(x, why)
		}
		return x
	}
	gr := vf.gr
	if r := declWriters(gr, id); r != model.ReasonInvalid {
		vf.setOpen(x, r)
	}
	gr.Rev.Edges(id, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] != model.EdgeVFieldWrite {
			return
		}
		wf, wi, ok := gr.opOf(gr.Rev.To[k])
		if !ok || wf.absent || wf.x == nil {
			vf.setOpen(x, model.ReasonNotBuilt)
			return
		}
		if k := wf.b.Ops.Kind[wi]; k != model.OpFieldWrite && k != model.OpCopyMembers {
			vf.into(vf.written(wf, wi), x) // a writer the run cannot key by object
		}
	})
	return x
}

// anonWildOpen records that anonymous field place x is open for why (its type exposed, its address taken): every
// object's place of it is.
func (vf *valueFlow) anonWildOpen(x int32, why model.Reason) {
	of := &vf.objf
	if was, ok := of.anonWhy[x]; ok && !reasonBefore(why, was) {
		return
	}
	of.anonWhy[x] = why
	vf.bytes += 16
	if w, ok := of.wild[vfAnonBit|uint32(x)]; ok {
		vf.setOpen(w, why)
	}
}

// emptyObjBases makes every read or write site whose base is closed and holds no object at a fixed point read the
// declaration's place (a read; nil alone included) or fill every object's place (a write), and reports whether it
// changed one: the run does not place what reaches it, as openEmpty for a site.
func (vf *valueFlow) emptyObjBases() bool {
	of := &vf.objf
	changed := false
	for _, si := range of.sites {
		s := &vf.sites[si]
		if of.fell[si] || s.open != model.ReasonInvalid {
			continue
		}
		v := &vf.vars[s.on]
		if v.why != model.ReasonInvalid {
			continue
		}
		if vf.props.ids[s.part] && s.contents != vfObjSpill {
			if len(v.set) == 0 {
				vf.propOpen(s)
				of.fell[si] = true
				vf.bytes += 16
				changed = true
			}
			continue
		}
		switch s.contents {
		case vfObjRead:
			if slices.ContainsFunc(v.set, func(c uint32) bool { return c != vfNil }) {
				continue
			}
			vf.declRead(s)
		case vfObjWrite:
			if len(v.set) > 0 {
				continue
			}
			vf.flow(s.peer, vf.objWild(s.part))
		default:
			continue
		}
		of.fell[si] = true
		vf.bytes += 16
		changed = true
	}
	return changed
}

// funcOrChan reports whether a value of type t is a function value or a channel (a named type's underlying one).
func funcOrChan(b *model.Body, t model.TypeIx) bool {
	ty := &b.Types
	if int(t) >= len(ty.Kind) {
		return false
	}
	if k := ty.Kind[t]; (k == model.TypeNamed || k == model.TypeInstance) && int(ty.Elem[t]) < len(ty.Kind) {
		t = ty.Elem[t] // a named function type: its signature
	}
	k := ty.Kind[t]
	return k == model.TypeFunc || k == model.TypeChan
}
