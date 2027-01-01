package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The value-flow run's contents of containers: a container — a channel's make, a slice's,
// array's or map's literal or make, an append's new array — is a creation, and what is stored into it is one place
// per creation and part (its elements or values; a map's keys), never per index or key. Stores (an element or map
// write, an append's elements, a variadic call's packed elements, a copy, a send) fill the places of the containers
// their base can be; reads (an element or map read, a range's element or key, a receive: derive across's ObjRead
// objects keyed by an element, map or channel partition) take from them. A base the run does not know (Open) makes a
// read Open and what a store stores escape. A container that escapes holds what code outside the repository puts in
// it (its places are Open) and hands that code what it holds (they escape). An element whose address is taken is
// written through a pointer the run does not follow: its container's places are Open.

// vfContents are the parts of a container a store or read reaches.
const (
	vfElems uint32 = iota // elements, a map's values, a channel's sent values
	vfKeys                // a map's keys
)

// vfContentsOp is what a contents site does with the containers its base holds.
type vfContentsOp uint8

const (
	vfNoContents vfContentsOp = iota
	vfRead                    // peer ⊇ each container's part
	vfWrite                   // each container's part ⊇ peer
	vfAddressed               // each container's part is Open: written through an element's address
	vfJoin                    // each container is one place with the new array of the append whose operand it is
	vfAdopt                   // peer ⊇ each promise's elements, and every other value itself (valueflow_promise.go)
	vfObjRead                 // peer ⊇ field part's place of each object (valueflow_objfields.go)
	vfObjWrite                // field part's place of each object ⊇ peer
	vfObjSpill                // each object's places fill its fields' wild vars
)

// container reports whether op i of f makes a container whose parts the run places: a channel's make, or a
// collection whose elements (or a map's keys) may hold a creation (carries).
func (vf *valueFlow) container(f *fnInfo, i uint32) bool {
	o := &f.b.Ops
	if k := o.Kind[i]; k == model.OpChanMake {
		return true
	} else if k != model.OpConstructCollection && k != model.OpAppend {
		return false
	}
	var keys *model.TypeKeys
	ty := &f.b.Types
	t := o.Type[i]
	if int(t) >= len(ty.Kind) {
		return true
	}
	if k := ty.Kind[t]; k == model.TypeSlice || k == model.TypeArray || k == model.TypeMap {
		return vf.carries(f.b, &keys, t)
	}
	return true
}

// carries reports whether a value of type t may be or hold, read as an element, a creation the run follows: a function
// value, a channel, an object of a type some dispatch candidate is stored for (or converted to one), or a container of
// such. A basic value never is; nor is an aggregate held in place (a struct value: its element is read as an interior
// object, never an ObjRead the run places) or a pointer to an object of a type no candidate runs on (it is vfOther). A
// type the facts do not state is.
//
// A collection's own type (slice, array, map) answers for its elements. An anonymous type is a finite tree: a
// recursive type goes through a named one, which answers from its own flags.
func (vf *valueFlow) carries(b *model.Body, keys **model.TypeKeys, t model.TypeIx) bool {
	return vf.carriesElem(b, keys, t, true)
}

// carriesElem is carries for a value of type t (top: t is the collection, answering for its elements).
func (vf *valueFlow) carriesElem(b *model.Body, keys **model.TypeKeys, t model.TypeIx, top bool) bool {
	ty := &b.Types
	if int(t) >= len(ty.Kind) {
		return true
	}
	switch ty.Kind[t] {
	case model.TypeBasic, model.TypeLiteral:
		return false
	case model.TypePointer, model.TypeNamed, model.TypeInstance:
		if k, ok := viewKey(b, keys, t); ok && (vf.dtypes[k] || vf.viewable[k]) {
			return true
		}
		if ty.Kind[t] == model.TypePointer {
			e := ty.Elem[t]
			if int(e) < len(ty.Kind) && (ty.Kind[e] == model.TypeNamed || ty.Kind[e] == model.TypeInstance || ty.Kind[e] == model.TypeStruct) &&
				ty.Flags[e]&model.TypeNoNil != 0 {
				return false // a pointer to a struct no candidate runs on
			}
			return vf.carriesElem(b, keys, e, false)
		}
		return ty.Flags[t]&model.TypeNoNil == 0 // a named struct or array value is held in place
	case model.TypeStruct:
		return false
	case model.TypeChan:
		return true // a channel is a creation (its make)
	case model.TypeSlice, model.TypeArray:
		if !top && ty.Kind[t] == model.TypeArray {
			return false // an array value held in place: its elements are read as interior objects
		}
		return vf.carriesElem(b, keys, ty.Elem[t], false)
	case model.TypeMap:
		return vf.carriesElem(b, keys, ty.Elem[t], false) || vf.carriesElem(b, keys, ty.Key[t], false)
	case model.TypeInvalid, model.TypeFunc, model.TypeInterface, model.TypeTuple, model.TypeParam, model.TypeUnresolved,
		model.TypeUnion, model.TypeIntersection, model.TypeMeta, model.TypeMemberType, model.TypeVariant:
	}
	return true
}

// contents is container c's part's var (its place's: containers joined by an append are one), made once; a place
// whose container escaped holds what outside code puts there.
func (vf *valueFlow) contents(c, part uint32) int32 {
	c = vf.place(c)
	k := [2]uint32{c, part}
	if x, ok := vf.parts[k]; ok {
		return x
	}
	x := vf.anon()
	vf.parts[k] = x
	vf.bytes += 16
	if vf.leaked[c] {
		vf.partEscapes(x)
	}
	return x
}

// place is the container whose place container c is: an append's new array and the arrays its operand can be are one
// place (the new array holds the old elements, and an append with room writes into the old array), so the arrays
// appended to one variable from n functions are one place, never n places each copying the others.
func (vf *valueFlow) place(c uint32) uint32 {
	r := c
	for {
		p, ok := vf.joined[r]
		if !ok {
			break
		}
		r = p
	}
	for c != r { // path compression
		p := vf.joined[c]
		vf.joined[c] = r
		c = p
	}
	return r
}

// join makes containers a and b one place: b's parts flow into a's, and a's to what read b's.
func (vf *valueFlow) join(a, b uint32) {
	ra, rb := vf.place(a), vf.place(b)
	if ra == rb {
		return
	}
	vf.joined[rb] = ra
	vf.bytes += 16
	if vf.leaked[rb] && !vf.leaked[ra] {
		vf.leaked[ra] = true
		for part := range uint32(2) {
			if x, ok := vf.parts[[2]uint32{ra, part}]; ok {
				vf.partEscapes(x)
			}
		}
	}
	for part := range uint32(2) {
		xb, okb := vf.parts[[2]uint32{rb, part}]
		if !okb {
			continue
		}
		xa, oka := vf.parts[[2]uint32{ra, part}]
		if !oka {
			vf.parts[[2]uint32{ra, part}] = xb
			continue
		}
		vf.flow(xb, xa)
		for _, s := range slices.Clone(vf.vars[xb].succ) {
			vf.flow(xa, s)
		}
	}
}

// leak records that container c reached code outside the repository: its place's parts are Open and escape.
func (vf *valueFlow) leak(c uint32) {
	r := vf.place(c)
	if vf.leaked[r] {
		return
	}
	vf.leaked[r] = true
	vf.bytes += 16
	for part := range uint32(2) {
		if x, ok := vf.parts[[2]uint32{r, part}]; ok {
			vf.partEscapes(x)
		}
	}
}

// partEscapes: a part of a container code outside the repository holds is what that code puts there, and what it
// holds reaches that code.
func (vf *valueFlow) partEscapes(x int32) {
	vf.flow(x, vf.escTo(model.ReasonOutsideCode))
	vf.setOpen(x, model.ReasonOutsideCode)
}

// watchContents adds a contents site at op i of f: what it does (with peer) to part of each container base can be.
func (vf *valueFlow) watchContents(f *fnInfo, i uint32, do vfContentsOp, part uint32, peer int32, base vfExpr) {
	on := vf.varOfExpr(base)
	vf.sites = append(vf.sites, vfSite{f: f, i: i, v: f.value(i), on: on, contents: do, part: part, peer: peer})
	si := int32(len(vf.sites) - 1)
	vf.vars[on].watch = append(vf.vars[on].watch, si)
	vf.bytes += vfSiteBytes + 4
	// the var may hold members whose delta is carried already (a site made while solving): they are offered now
	vf.growSite(si, slices.Clone(vf.vars[on].set))
	if r := vf.vars[on].why; r != model.ReasonInvalid {
		vf.contentsOpen(si, r)
	}
}

// vfSiteBytes is one site's own bytes, beside its maps.
const vfSiteBytes = 160

// growContents carries contents site si over its base's new creations d.
func (vf *valueFlow) growContents(si int32, d []uint32) {
	s := &vf.sites[si]
	if s.contents >= vfObjRead {
		for _, c := range d {
			vf.growObj(s, c)
		}
		return
	}
	for _, c := range d {
		if c == vfNil && s.contents != vfAdopt {
			continue // a nil container (a field's zero value) holds nothing: no read gives, no write lands
		}
		known := vf.containers[c]
		switch s.contents {
		case vfAdopt:
			vf.adopt(s, c)
		case vfRead:
			if known {
				vf.flow(vf.contents(c, s.part), s.peer)
			} else {
				vf.setOpen(s.peer, model.ReasonNotBuilt) // a container the run does not place
			}
		case vfWrite:
			if known {
				vf.flow(s.peer, vf.contents(c, s.part))
			} else {
				vf.flow(s.peer, vf.escTo(model.ReasonNoPointsTo)) // a container the run does not place
			}
		case vfAddressed:
			if known {
				vf.setOpen(vf.contents(c, vfElems), model.ReasonNotBuilt)
			}
		case vfJoin:
			g := vf.joins[s.peer]
			if known {
				vf.join(g.first, c)
			} else {
				vf.joinOpen(g, model.ReasonNotBuilt) // an array the run does not place
			}
		case vfNoContents, vfObjRead, vfObjWrite, vfObjSpill:
		}
	}
}

// contentsOpen is contents site si's base being Open (why): a read is Open, what a store stores reaches a container
// not known.
func (vf *valueFlow) contentsOpen(si int32, why model.Reason) {
	s := &vf.sites[si]
	if s.open != model.ReasonInvalid && !reasonBefore(why, s.open) {
		return
	}
	s.open = why
	switch s.contents {
	case vfRead, vfAdopt:
		vf.setOpen(s.peer, why)
	case vfWrite:
		vf.flow(s.peer, vf.escTo(model.ReasonNoPointsTo)) // a container not known: who reads it is not followed
	case vfJoin:
		vf.joinOpen(vf.joins[s.peer], why)
	case vfObjRead, vfObjWrite, vfObjSpill:
		vf.objOpen(s)
	case vfAddressed, vfNoContents:
	}
}

// elemRead is the var of ObjRead object o of f when it reads a container's part (an element, a map's value or key, a
// channel's received value) from its parent's containers; -1 for any other read.
func (vf *valueFlow) elemRead(f *fnInfo, o uint32) int32 {
	x := f.x
	part := vfElems
	if kk := x.Objects.KeyKind[o]; kk == model.PartitionMapKey {
		part = vfKeys
	} else if kk != model.PartitionElem && kk != model.PartitionMapVal && kk != model.PartitionChanElem {
		return -1
	}
	if x.Objects.Parent[o] == model.SetID(model.NoIndex) {
		return -1
	}
	k := [2]uint32{f.value(0), o}
	if r, ok := vf.reads[k]; ok {
		if r < 0 {
			// a read whose base is read from itself (a loop): its var is made here, before its base is known
			r = vf.anon()
			vf.reads[k] = r
		}
		return r
	}
	vf.reads[k] = -1
	on := vf.varOfExpr(vf.setExpr(f, x.Objects.Parent[o]))
	// one read var per base var and part: the reads of one place's containers (a package variable's slice read in n
	// functions) share it, so its members are carried once, not once per read
	r := vf.reads[k]
	if shared, ok := vf.readOf[[2]uint32{uint32(on), part}]; ok {
		if r >= 0 {
			vf.flow(shared, r)
			return r
		}
		vf.reads[k] = shared
		return shared
	}
	if r < 0 {
		r = vf.anon()
	}
	vf.reads[k] = r
	vf.readOf[[2]uint32{uint32(on), part}] = r
	vf.bytes += 32
	vf.watchContents(f, uint32(x.Objects.Op[o]), vfRead, part, r, vfExpr{vars: []int32{on}})
	return r
}

// self is what op i of f makes or yields as an object: its stored OperandSelf origin set, else its own creation.
func (vf *valueFlow) self(f *fnInfo, i uint32) vfExpr {
	if s, ok := vf.originSet(f, i, model.OperandSelf); ok {
		if f.x.Sets.Root[s] != model.NoIndex || f.x.Sets.Reason[s] != model.ReasonInvalid {
			return vf.setExpr(f, s)
		}
	}
	if vf.container(f, i) {
		n := f.value(i)
		vf.containerAt(n)
		return vfExpr{crea: []uint32{n}}
	}
	return vfExpr{crea: []uint32{vfOther}}
}

// containerAt records that creation n is a container; one no dispatch candidate's type states runs no repository
// method, but may be of a type code outside the repository runs one of (as vfOther).
func (vf *valueFlow) containerAt(n uint32) {
	if !vf.containers[n] {
		vf.containers[n] = true
		vf.bytes += 16
		if len(vf.types[n]) == 0 {
			vf.untyped[n] = true
		}
	}
}

// stores adds the contents sites of store op i of f (kind k): an element or map write, a send, an append, a
// variadic call's packed slice, a copy, an element's address.
func (vf *valueFlow) stores(f *fnInfo, i uint32, k model.OpKind) {
	o := &f.b.Ops
	if k == model.OpElemWrite {
		base := vf.operand(f, i, 0)
		vf.watchContents(f, i, vfWrite, vfElems, vf.varOfExpr(vf.operand(f, i, 2)), base)
		if model.ElemStore(o.Sub[i]) == model.StoreMap {
			vf.watchContents(f, i, vfWrite, vfKeys, vf.varOfExpr(vf.operand(f, i, 1)), base)
		}
		return
	}
	if k == model.OpChanSend {
		vf.watchContents(f, i, vfWrite, vfElems, vf.varOfExpr(vf.operand(f, i, 1)), vf.operand(f, i, 0))
		return
	}
	if k == model.OpCopyElems {
		in := vf.anon()
		vf.watchContents(f, i, vfRead, vfElems, in, vf.operand(f, i, 1))
		vf.watchContents(f, i, vfWrite, vfElems, in, vf.operand(f, i, 0))
		return
	}
	if k == model.OpAddrElem {
		vf.watchContents(f, i, vfAddressed, vfElems, -1, vf.operand(f, i, 0))
		return
	}
	if k == model.OpAppend || k == model.OpConstructCollection {
		vf.newElems(f, i, k)
	}
}

// newElems adds append or variadic packing op i of f (kind k): the new elements (a spread operand's, read from its
// containers) go into its new array; an append's new array is one place with its operand's arrays (appendTo).
func (vf *valueFlow) newElems(f *fnInfo, i uint32, k model.OpKind) {
	o := &f.b.Ops
	last := uint32(0)
	model.ValueOperands(f.b, int(i), func(_ model.OpIx, slot uint32) { last = max(last, slot) })
	if k == model.OpConstructCollection && last < 3 {
		return // no elements of its own: its element writes are ElemWrite ops
	}
	if !vf.container(f, i) {
		return // its elements hold no creation the run follows
	}
	n := f.value(i)
	vf.containerAt(n)
	in := vf.anon()
	model.ValueOperands(f.b, int(i), func(_ model.OpIx, slot uint32) {
		switch {
		case slot < 3:
		case k == model.OpAppend && slot == last && o.Flags[i]&model.OpSpread != 0:
			vf.watchContents(f, i, vfRead, vfElems, in, vf.operand(f, i, slot))
		default:
			vf.into(vf.operand(f, i, slot), in)
		}
	})
	vf.flow(in, vf.contents(n, vfElems))
	if k == model.OpAppend {
		vf.appendTo(f, i, n, in)
	}
}

// vfJoinGroup is the appends whose operand is one var: their new arrays and the arrays the var can be are one place.
type vfJoinGroup struct {
	first uint32  // the first append's new array
	ins   []int32 // what each append adds
	open  model.Reason
}

// appendTo makes append op i of f (its new array n, what it adds in) one place with the arrays its operand can be:
// the appends of one operand var are one group, which watches the var once.
func (vf *valueFlow) appendTo(f *fnInfo, i, n uint32, in int32) {
	on := vf.varOfExpr(vf.operand(f, i, 0))
	if gi, ok := vf.joinOf[on]; ok {
		g := vf.joins[gi]
		vf.join(g.first, n)
		g.ins = append(g.ins, in)
		vf.bytes += 4
		if g.open != model.ReasonInvalid {
			vf.flow(in, vf.escTo(model.ReasonNoPointsTo))
		}
		return
	}
	gi := int32(len(vf.joins))
	vf.joins = append(vf.joins, &vfJoinGroup{first: n, ins: []int32{in}})
	vf.joinOf[on] = gi
	vf.bytes += 64
	vf.watchContents(f, i, vfJoin, vfElems, gi, vfExpr{vars: []int32{on}})
}

// joinOpen is group g's operand holding an array the run does not know (why): the appends may write into it and its
// elements are the new arrays' too.
func (vf *valueFlow) joinOpen(g *vfJoinGroup, why model.Reason) {
	if g.open != model.ReasonInvalid && !reasonBefore(why, g.open) {
		return
	}
	g.open = why
	vf.setOpen(vf.contents(g.first, vfElems), why)
	for _, in := range g.ins {
		vf.flow(in, vf.escTo(model.ReasonNoPointsTo)) // appended to an array not known: who reads it is not followed
	}
}
