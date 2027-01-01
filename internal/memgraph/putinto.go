package memgraph

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a collection is made of. The value of a list, a map or a set is told by what is put into it: a question about where the whole of it
// comes from (the arguments of a program, the headers of a request) goes on into the elements. A list literal whose elements are operands
// of the op that makes it states them so already; every other way is a FamPutInto edge, made at the load from the function's own ops: an
// element written, elements copied from another collection, and what a library's rule puts into the elements or the keys of an object it is
// called on or gives (list.add(x), List.of(x), headers.set(k, v)).
//
// An object of a library (a request, a buffer, an error) is told in the same way, by what its constructor and its methods take, as it has no
// members of the program's own. The edges are of the collection, not of one moment: what is put in after the use counts too. An object with named members is no
// collection: what a member holds is asked of the member.

// FamPutInto is a value → the op making a collection it is put into. An edge marked auxPutUnknown goes from the collection to itself: a call
// that may put something in is made between its creation and another use, and nothing states what it does.
const FamPutInto graphaccess.Family = 156

const auxPutUnknown = uint32(1)

func init() {
	Families = append(Families, FamPutInto)
	familyNames[FamPutInto] = "put-into"
	familyDecls[FamPutInto] = famDecl{Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}}, AuxBits: map[string]uint32{"Unknown": auxPutUnknown}, UnitLocal: true}
}

// putIntoRows appends callable f's FamPutInto rows.
func (gr *Graph) putIntoRows(out []row, f *fnInfo, clock *famClock) []row {
	clock.mark(FamPutInto)
	b, x := f.b, f.x
	o := &b.Ops
	seen := map[row]bool{}
	add := func(from, made, aux uint32) {
		r := row{from: f.value(from), to: f.value(made), fam: FamPutInto, aux: aux}
		if from != made && !seen[r] || aux != 0 && !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	l := &x.Library
	// library are the ops that make an object of a library: a library's constructor is called on it. It is a collection where the library
	// puts something into its elements; and an object whose members no op of the program writes is told by what its constructor takes
	library := map[uint32]uint32{}
	for n, k := range o.Kind {
		if k == model.OpConstructObject {
			if ctor, ok := gr.outsideConstructor(f, uint32(n)); ok {
				library[uint32(n)] = ctor
			}
		}
	}
	objects := func(i, slot uint32) []uint32 { // the objects made here that operand slot of op i may be
		set, ok := cellbind.OriginSet(x, i, slot)
		if !ok {
			return nil
		}
		var of []uint32
		for _, m := range cellbind.Members(x, set) {
			if k := x.Objects.Kind[m]; (k == model.ObjAlloc || k == model.ObjResult || k == model.ObjStorage) && uint32(x.Objects.Op[m]) < uint32(len(o.Kind)) {
				of = append(of, m)
			}
		}
		return of
	}
	holds := map[uint32][]uint32{} // what is put into each object
	put := func(i, slot, from uint32) {
		v, ok := b.CallOperand(model.OpIx(i), from)
		if !ok {
			return
		}
		for _, m := range objects(i, slot) {
			holds[m] = append(holds[m], uint32(v))
		}
	}
	filled := map[uint32]bool{} // the ops making a collection: by what they are, or by a rule that puts something in
	for n, k := range o.Kind {
		i := uint32(n)
		if k == model.OpConstructCollection {
			filled[i] = true
		}
		if k == model.OpCopyElems {
			put(i, 0, 1)
		}
		if k == model.OpElemWrite {
			put(i, 0, 2)
			if t := o.Type[o.A[i]]; t != model.NoType && int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeMap {
				put(i, 0, 1)
			}
		}
	}
	part := func(r int) bool { return l.Flags[r]&(model.LibPartElem|model.LibPartKey) != 0 }
	for r, c := range l.Call {
		if l.From[r] == model.NoIndex || l.Pass[r] == model.PassAbsent {
			continue
		}
		if l.End[r] == model.EndMemory {
			put(uint32(c), l.To[r], l.From[r])
			if part(r) {
				for _, m := range objects(uint32(c), l.To[r]) {
					filled[uint32(x.Objects.Op[m])] = true
				}
			}
		}
		if v, ok := b.CallOperand(c, l.From[r]); ok && l.End[r] == model.EndResult && l.To[r] == 0 && part(r) {
			add(uint32(v), uint32(c), 0)
			filled[uint32(c)] = true
		}
	}
	for _, m := range slices.Sorted(maps.Keys(holds)) { // in order: a load makes the same graph every time
		vs, c := holds[m], uint32(x.Objects.Op[m])
		if _, lib := library[c]; !lib && !filled[c] || x.Objects.Kind[m] == model.ObjStorage {
			continue // an object with members of its own: what one holds is asked of the member
		}
		for _, v := range vs {
			add(v, c, 0)
		}
	}
	for r, c := range l.Call { // a list a call gives that holds what its operand does (a buffer's bytes)
		if l.End[r] == model.EndResult && l.To[r] == 0 && l.Pass[r] == model.PassBelow && l.Flags[r]&model.LibBelowResult != 0 && l.From[r] != model.NoIndex {
			for _, m := range objects(uint32(c), l.From[r]) {
				for _, v := range holds[m] {
					add(v, uint32(c), 0)
				}
				if gr.filledBefore(f, m, uint32(c)) {
					add(uint32(c), uint32(c), auxPutUnknown)
				}
			}
		}
	}
	for _, c := range slices.Sorted(maps.Keys(library)) {
		if ctor := library[c]; len(shapeOf(b, ctor, false).args) > 0 {
			if lo, hi := cellbind.LibRows(x, ctor); lo == hi && hasGap(x, ctor) {
				add(c, c, auxPutUnknown) // nothing says what the library makes of the arguments
			}
		}
	}
	for _, c := range slices.Sorted(maps.Keys(gr.unknownFill(f, filled))) {
		add(c, c, auxPutUnknown)
	}
	return out
}

// outsideConstructor is the call, on the object op c of f makes, of a constructor that no function of the repository is.
func (gr *Graph) outsideConstructor(f *fnInfo, c uint32) (uint32, bool) {
	o := &f.b.Ops
	for i := c + 1; i < uint32(len(o.Kind)); i++ {
		if o.Kind[i] == model.OpCall && uint32(o.B[i]) == c {
			repo := false
			gr.bindCallees(f.value(i), func(callee) { repo = true })
			return i, !repo
		}
	}
	return 0, false
}

// unknownFill are those of the ops made, each making a collection, whose collection a call may fill that nothing describes: a call of outside
// code with no rule, or of a function of the repository that writes into what it is given or hands it on, before another use of it. The
// last use is what is asked about: that it changes the collection after it took it makes no difference, unless a loop comes back to another.
func (gr *Graph) unknownFill(f *fnInfo, made map[uint32]bool) map[uint32]bool {
	x, o := f.x, &f.b.Ops
	type use struct{ op, slot uint32 }
	uses, calls := map[uint32][]uint32{}, map[uint32][]use{}
	or := &x.Origins
	for r, op := range or.Op {
		i, slot := uint32(op), or.Operand[r]
		if slot == model.OperandSelf || i >= uint32(len(o.Kind)) {
			continue
		}
		for _, m := range cellbind.Members(x, or.Set[r]) {
			c := uint32(x.Objects.Op[m])
			if k := x.Objects.Kind[m]; k != model.ObjAlloc && k != model.ObjResult || !made[c] || c == i {
				continue
			}
			uses[c] = append(uses[c], i)
			if k := o.Kind[i]; (k == model.OpCall || k == model.OpOpaqueCall) && slot > 0 {
				calls[c] = append(calls[c], use{i, slot})
			}
		}
	}
	out := map[uint32]bool{}
	if len(calls) == 0 {
		return out
	}
	lp := loopsOf(f)
	for c, us := range calls {
		for _, u := range us {
			if slices.ContainsFunc(uses[c], func(v uint32) bool { return v > u.op || v != u.op && lp.again(c, u.op, v) }) && gr.mayFill(f, u.op, u.slot) {
				out[c] = true
				break
			}
		}
	}
	return out
}

// filledBefore reports whether a call before op c of f may put something into object m, and nothing states it.
func (gr *Graph) filledBefore(f *fnInfo, m, c uint32) bool {
	or := &f.x.Origins
	for r, op := range or.Op {
		i := uint32(op)
		if i >= c {
			break // the rows are in op order
		}
		if k := f.b.Ops.Kind[i]; k != model.OpCall && k != model.OpOpaqueCall || or.Operand[r] == 0 || or.Operand[r] == model.OperandSelf {
			continue
		}
		if slices.Contains(cellbind.Members(f.x, or.Set[r]), m) && gr.mayFill(f, i, or.Operand[r]) {
			return true
		}
	}
	return false
}

// loops says of each op of a function which loops it is in, by the block each begins at.
type loops struct {
	block []uint32
	heads map[uint32][]uint32
}

func loopsOf(f *fnInfo) loops {
	l := loops{block: make([]uint32, len(f.b.Ops.Kind)), heads: map[uint32][]uint32{}}
	for blk, sp := range f.b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			l.block[i] = uint32(blk)
		}
	}
	for r, blk := range f.d.InLoops.Block {
		l.heads[uint32(blk)] = append(l.heads[uint32(blk)], uint32(f.d.InLoops.Head[r]))
	}
	return l
}

// again reports whether a loop that op made is not in leads from op i back to op v.
func (l loops) again(made, i, v uint32) bool {
	return slices.ContainsFunc(l.heads[l.block[i]], func(h uint32) bool {
		return slices.Contains(l.heads[l.block[v]], h) && !slices.Contains(l.heads[l.block[made]], h)
	})
}

// mayFill reports whether call i of f may put something into the collection in operand slot, and no row states it.
func (gr *Graph) mayFill(f *fnInfo, i, slot uint32) bool {
	repo, fills := false, false
	gr.bindCallees(f.value(i), func(c callee) {
		repo = true
		fills = fills || c.viaSet || writesInto(c.f, c, slot)
	})
	if repo {
		return fills
	}
	lo, hi := cellbind.LibRows(f.x, i)
	return lo == hi || hasGap(f.x, i)
}

// writesInto reports whether callee c, with body g, may write into the object its parameter at the call's operand slot is given: an op of it
// writes an element or a member, or a call takes it.
func writesInto(g *fnInfo, c callee, slot uint32) bool {
	if g.absent || g.x == nil {
		return true
	}
	p, ok := c.param(int(slot))
	if !ok {
		// its parameter names no object: nothing in it refers to what it is given, unless it takes the arguments in another way
		return c.back != noSlot || !bindsPlainly(g.b, slot)
	}
	or := &g.x.Origins
	for r, op := range or.Op {
		k := g.b.Ops.Kind[op]
		into := or.Operand[r] == 0 && (k == model.OpElemWrite || k == model.OpCopyElems || k == model.OpFieldWrite || k == model.OpAppend)
		if k == model.OpCall || k == model.OpOpaqueCall {
			lo, hi := cellbind.LibRows(g.x, uint32(op))
			into = lo == hi || hasGap(g.x, uint32(op)) || libWritesInto(g, uint32(op), or.Operand[r])
		}
		if into && cellbind.AnyMember(g.x, or.Set[r], func(m uint32) bool { return m == p }) {
			return true
		}
	}
	return false
}

// bindsPlainly reports whether the argument in a call's operand slot is the one of a parameter of b by its position, or of none.
func bindsPlainly(b *model.Body, slot uint32) bool {
	for i, k := range b.Ops.Kind {
		if k == model.OpParam {
			if kind := model.ParamKind(b.Ops.Sub[i]); kind != model.ParamReceiver && kind != model.ParamPositional && kind != model.ParamOptional {
				return false
			}
		}
	}
	return slot != 1
}

// libWritesInto reports whether a rule of library call i of g writes into the object in operand slot.
func libWritesInto(g *fnInfo, i, slot uint32) bool {
	l := &g.x.Library
	lo, hi := cellbind.LibRows(g.x, i)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndMemory && l.To[n] == slot {
			return true
		}
	}
	return false
}
