package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A write into a member of an object is read elsewhere by more than references to that object: a reader takes an object
// that holds it (return { db: { port } }), or a copy of its members (return { ...made() }). The follow of a written cell
// takes neither step: it says so where it ends, at the exit of the function or at the copy, and is not complete.

// carriedObjects are one function's objects whose members are read by such a route.
type carriedObjects struct {
	// held are the objects an object the function returns, or one it is given, holds: in a member or an element, at any
	// depth
	held map[uint32]bool
	// inElements are the held ones reached through an element of a collection
	inElements map[uint32]bool
	// stray are the ones given to a statement that is not modelled: it may store them anywhere
	stray map[uint32]bool
	// handed are, per object, the operands it is given as by a route other than a member write, a package variable's
	// write or a member copy: a call's, a closure's
	handed map[uint32][]handedTo
	// assigned are, per set of a local variable's storage, how many ops give it a value
	assigned map[model.SetID]int
	// copies are the member copies; from are those copying one of the function's own fresh objects, by the object, and
	// loose the others, whose source another reference may name too
	copies []memberCopy
	from   map[uint32][]int
	loose  []int
	// unknown: some copy's source is not known at all
	unknown bool
	// kept are the function's own allocations another reference may name: handed to a call, stored, or, where the function
	// makes a closure, any (all). A member copy hands on neither of its objects, nor does a return, which nothing follows
	kept map[uint32]bool
	all  bool
	// unnamed are the calls an element of whose result is read, or whose result is iterated, with no stored row: the type
	// it is read through is not known
	unnamed map[uint32]bool
	// replaced are the field writes a member copy after them certainly replaces ({ port: a, ...{ port: b } })
	replaced map[uint32]bool
}

// handedTo is an operand an object is given as (carriedObjects.handed).
type handedTo struct{ op, slot uint32 }

// memberCopy is one copy of an object's members into another (OpCopyMembers): the op, what it copies from and into, and
// the members left out.
type memberCopy struct {
	op       uint32
	src, dst madeObjects
	except   []cellbind.Var
}

// madeObjects are the objects a value may be, read off the ops that make it: no stored row names the objects of a member
// copy's operands.
type madeObjects struct {
	objs  []uint32
	calls []uint32 // the calls whose result it may be
	open  bool     // it may be another object too
	// foreign: it may be an object other code made or was handed (a package variable's, a parameter's): never one of the
	// function's own that no other code reaches
	foreign bool
}

// detailHeldMember is the detail of the break at the exit of a function that leaves the value in an object another holds.
const detailHeldMember = "the value is left in a member of an object another object holds: a caller's read through that object is not followed"

// detailHeldStray is the detail of the break at the exit of a function that gave the collection the value is in to a
// statement that is not modelled.
const detailHeldStray = "the collection the value is in is given to a statement that is not modelled: where it puts it is not followed"

// detailMembersCopied is the detail of the break at a member copy of the object the value is in.
const detailMembersCopied = "the members of the object holding the value are copied into another object: a read of the copy is not followed"

// detailUnnamedRead is the detail of the break at a call whose result is read through a value of no known type.
const detailUnnamedRead = "an element of the result is read through a value whose type is not known: what it reads is not stored"

// detailElementCandidate is the detail of the break at a read of one element of a collection that holds the value at some
// key or index.
const detailElementCandidate = "a collection's elements are followed together: the one read here may not be the one the value is stored at"

// heldOn are the cells objects os, of cell c carried id at memory node n of f, leave f by the objects that hold them
// (heldOut), with the break where some way they are held by is not followed.
func (r *run) heldOn(f *fnInfo, n, id uint32, c cellKey, os []uint32) []leaving {
	carried := r.gr.carriedOf(f)
	if elementsCell(c) {
		os = slices.DeleteFunc(slices.Clone(os), func(o uint32) bool { return r.inDeclared(f, o) && r.elemsStored(f, n) })
	}
	if elementsCell(c) && slices.ContainsFunc(os, func(o uint32) bool { return carried.stray[o] }) {
		r.forwardBreak(n, id, model.ReasonUnsupportedConstruct, detailHeldStray)
	}
	if !slices.ContainsFunc(os, func(o uint32) bool { return carried.held[o] }) {
		return nil
	}
	out, whole := r.heldOut(f, c, os)
	if !whole || slices.ContainsFunc(os, func(o uint32) bool { return carried.inElements[o] }) {
		r.forwardBreak(n, id, model.ReasonNotBuilt, detailHeldMember)
	}
	return out
}

// elemsStored reports whether the state at memory node n of f is a store's into the elements of a declaration, by a
// stored row (FamElemsWrite): what is stored there is then followed from the declaration's elements. A collection made
// first and put into the field after has no such row for what was put into it.
func (r *run) elemsStored(f *fnInfo, n uint32) bool {
	mk := f.keys[n-f.off[2]]
	return mk.kind == model.MemDef && len(r.gr.elemsTo(f.value(mk.ref))) > 0
}

// inDeclared reports whether object o of f is one a declared field holds, wherever f reads or stores it: a collection's
// elements are then followed by the stored rows of the declaration's elements (families elems-write and decl-read).
func (r *run) inDeclared(f *fnInfo, o uint32) bool {
	in, all := false, true
	for _, steps := range r.heldBy(f).below {
		for _, s := range steps {
			if s.to == o {
				in, all = true, all && r.gr.ofField(f.value(s.op))
			}
		}
	}
	return in && all
}

// ofField reports whether value v's op reads or writes a declared field.
func (gr *Graph) ofField(v uint32) (is bool) {
	for _, a := range []*Adj{&gr.Fwd, &gr.Rev} {
		a.Edges(v, graphaccess.FamLink, func(k uint32) {
			is = is || (a.Kind[k] == model.EdgeVFieldRead || a.Kind[k] == model.EdgeVFieldWrite) && gr.Kinds[a.To[k]] == KindDecl
		})
	}
	return is
}

// writtenAgain reports whether the state after memory node n of f, a write's, on its own variable is another write's in
// the same block, before op end (NoIndex: anywhere in it).
func (r *run) writtenAgain(f *fnInfo, n, end uint32) bool {
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return false
	}
	again := false
	r.gr.eachEdge(r.gr.adj(In), n, graphaccess.FamPrev, func(a *Adj, k uint32) {
		m := a.To[k]
		if r.gr.Owner[m] != r.gr.Owner[n] {
			return
		}
		next := f.keys[m-f.off[2]]
		again = again || next.kind == model.MemDef && next.part == mk.part && next.ref > mk.ref && next.ref < end && sameBlock(f.b, mk.ref, next.ref)
	})
	return again
}

// sameBlock reports whether ops i and j of b are in one block.
func sameBlock(b *model.Body, i, j uint32) bool {
	for _, sp := range b.Blocks.Ops {
		if i >= sp.Off && i < sp.Off+sp.N {
			return j >= sp.Off && j < sp.Off+sp.N
		}
	}
	return false
}

// membersCopied adds the breaks at the member copies of f that may copy written cell wc, carried id, from memory node n:
// a copy whose state before it n is on the other-code chain, or, on another variable, any copy after n that no write of
// the variable stands before.
func (r *run) membersCopied(f *fnInfo, n, id uint32, wc cellKey, left []uint32) {
	if len(left) == 0 || wc.spent {
		return
	}
	copies := r.copiesOf(wc.owner, left)
	if len(copies) == 0 {
		return
	}
	other := r.gr.otherCode(n)
	var after []uint32
	if other {
		after = r.opsAfter(f, n)
	}
	mk := f.keys[n-f.off[2]]
	for _, cp := range copies {
		switch {
		case other && !slices.Contains(after, cp.op):
			continue
		case !other && mk.kind == model.MemDef && (cp.op < mk.ref && !r.gr.onCycle(f, cp.op) || r.writtenAgain(f, n, cp.op)):
			continue
		}
		if cp.leavesOut(wc.v) {
			continue
		}
		r.addForwardBreak(n, id, forwardBreak{reason: model.ReasonNotBuilt, detail: detailMembersCopied, at: f.value(cp.op)})
	}
}

// carriedWrite reports whether memory node n is what a write leaves in an object whose members are read by a route the
// chain of the variable does not show: another object holds it, or its members are copied (NodePred.Carried).
func (gr *Graph) carriedWrite(n uint32) bool {
	f := gr.fns[gr.Owner[n]]
	if f == nil || f.absent {
		return false
	}
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return false
	}
	ws, ok := cellbind.WriteSet(f.b, f.x, mk.ref)
	if !ok || ws == model.SetID(model.NoIndex) || f.x.Sets.Reason[ws] != model.ReasonInvalid {
		return false
	}
	c := gr.carriedOf(f)
	os := cellbind.Members(f.x, ws)
	return slices.ContainsFunc(os, func(o uint32) bool { return c.held[o] }) ||
		slices.ContainsFunc(os, func(o uint32) bool { return len(c.from[o]) > 0 }) ||
		c.unknown
}

// carriedOf is f's carriedObjects, made on first use.
func (gr *Graph) carriedOf(f *fnInfo) *carriedObjects {
	f.carriedOnce.Do(func() {
		f.carried = carriedIn(gr, f)
		gr.lifeGrew(int64(len(f.carried.held)+len(f.carried.replaced)+len(f.carried.kept)+len(f.carried.inElements)+len(f.carried.stray)+2*len(f.carried.handed)+len(f.carried.assigned)+4*len(f.carried.copies)) * carriedEntryBytes)
	})
	return f.carried
}

func carriedIn(gr *Graph, f *fnInfo) *carriedObjects {
	x, b := f.x, f.b
	c := &carriedObjects{held: map[uint32]bool{}, replaced: map[uint32]bool{}, from: map[uint32][]int{}, kept: map[uint32]bool{}, unnamed: map[uint32]bool{}, inElements: map[uint32]bool{}, stray: map[uint32]bool{}, handed: map[uint32][]handedTo{}, assigned: map[model.SetID]int{}}
	var given map[uint32][]uint32 // a local → the values it is given, made on first need
	var made map[uint32]uint32    // an op → the object it makes, likewise
	members := func(s model.SetID, ok bool) []uint32 {
		if !ok || s == model.SetID(model.NoIndex) || x.Sets.Reason[s] != model.ReasonInvalid {
			return nil
		}
		return cellbind.Members(x, s)
	}
	prepare := func() {
		if given != nil {
			return
		}
		given, made = map[uint32][]uint32{}, map[uint32]uint32{}
		for m, mk := range x.Objects.Kind {
			if mk == model.ObjAlloc || mk == model.ObjResult {
				made[uint32(x.Objects.Op[m])] = uint32(m)
			}
		}
		for d, dk := range b.Ops.Kind {
			if dk == model.OpDefine || dk == model.OpAssign {
				given[uint32(b.Ops.A[d])] = append(given[uint32(b.Ops.A[d])], uint32(b.Ops.B[d]))
			}
		}
	}
	below := map[uint32][]uint32{}
	for m, k := range x.Objects.Kind {
		if k == model.ObjInterior || k == model.ObjRead {
			for _, p := range members(x.Objects.Parent[m], true) {
				below[p] = append(below[p], uint32(m))
			}
			if kk := x.Objects.KeyKind[m]; kk != model.PartitionField && kk != model.PartitionDeref {
				c.inElements[uint32(m)] = true
			}
		}
	}
	for i, k := range b.Ops.Kind {
		w := uint32(i)
		if k == model.OpElemRead || k == model.OpIterNext {
			if _, ok := cellbind.OriginSet(x, w, 0); !ok {
				prepare()
				for _, call := range madeAt(f, uint32(b.Ops.A[i]), given, made).calls {
					c.unnamed[call] = true
				}
			}
			continue
		}
		if k == model.OpOpaqueStmt {
			prepare()
			model.ValueOperands(b, i, func(v model.OpIx, _ uint32) {
				for _, o := range madeAt(f, uint32(v), given, made).objs {
					c.stray[o] = true
				}
			})
			continue
		}
		if k == model.OpCopyMembers {
			prepare()
			at := len(c.copies)
			cp := memberCopy{op: w, src: madeAt(f, uint32(b.Ops.B[i]), given, made), dst: madeAt(f, uint32(b.Ops.A[i]), given, made), except: gr.exceptVars(f, w)}
			c.copies = append(c.copies, cp)
			loose := cp.src.open || cp.src.foreign
			for _, o := range cp.src.objs {
				if k := x.Objects.Kind[o]; k == model.ObjAlloc || k == model.ObjResult {
					c.from[o] = append(c.from[o], at)
				} else {
					loose = true
				}
			}
			if loose {
				c.loose, c.unknown = append(c.loose, at), c.unknown || cp.src.open
			}
			continue
		}
		if !storesObject[k] {
			continue
		}
		var stored []uint32
		model.ValueOperands(b, i, func(_ model.OpIx, slot uint32) {
			if slot >= 2 {
				stored = append(stored, members(cellbind.OriginSet(x, w, slot))...)
			}
		})
		if len(stored) == 0 {
			continue
		}
		if k != model.OpFieldWrite {
			for _, o := range stored {
				c.inElements[o] = true
			}
		}
		for _, p := range members(cellbind.WriteSet(b, x, w)) {
			below[p] = append(below[p], stored...)
		}
	}
	var next []uint32
	from := func(o uint32) { next = append(next, below[o]...) }
	for _, s := range x.Returns.Set {
		for _, o := range members(s, true) {
			from(o)
		}
	}
	for o, k := range x.Objects.Kind {
		if k == model.ObjParam {
			from(uint32(o))
		}
	}
	for len(next) > 0 {
		o := next[len(next)-1]
		next = next[:len(next)-1]
		if !c.held[o] {
			c.held[o] = true
			from(o)
		}
	}
	for o := range c.inElements {
		next = append(next, below[o]...)
	}
	for len(next) > 0 {
		o := next[len(next)-1]
		next = next[:len(next)-1]
		if !c.inElements[o] {
			c.inElements[o] = true
			next = append(next, below[o]...)
		}
	}
	for i, op := range x.Origins.Op {
		k, slot := b.Ops.Kind[op], x.Origins.Operand[i]
		if assigns(k) && slot == 0 {
			c.assigned[x.Origins.Set[i]]++
			continue
		}
		if slot == model.OperandSelf || slot == 0 && basesOnly[k] || storesObject[k] || k == model.OpGlobalWrite || x.Origins.Set[i] == model.SetID(model.NoIndex) {
			continue
		}
		same := members(cellbind.OriginSet(x, uint32(op), model.OperandSelf)) // an op whose value is the object itself hands it to no one
		for _, o := range cellbind.Members(x, x.Origins.Set[i]) {
			if slices.Contains(same, o) {
				continue
			}
			c.handed[o] = append(c.handed[o], handedTo{uint32(op), slot})
		}
	}
	if len(c.copies) > 0 {
		c.all = slices.Contains(b.Ops.Kind, model.OpClosure)
		for i, op := range x.Origins.Op {
			if x.Origins.Operand[i] == model.OperandSelf || x.Origins.Operand[i] == 0 && basesOnly[b.Ops.Kind[op]] || x.Origins.Set[i] == model.SetID(model.NoIndex) {
				continue
			}
			for _, o := range cellbind.Members(x, x.Origins.Set[i]) {
				c.kept[o] = true
			}
		}
		gr.replacedByCopy(f, c)
	}
	return c
}

// basesOnly are the op kinds whose first operand is only the object they read or write a member of.
var basesOnly = map[model.OpKind]bool{model.OpFieldRead: true, model.OpFieldWrite: true, model.OpElemRead: true, model.OpElemWrite: true}

// named reports whether a value from elsewhere may be f's object o.
func (c *carriedObjects) named(x *model.AcrossFacts, o uint32) bool {
	return c.all || c.kept[o] || x.Objects.Kind[o] != model.ObjAlloc
}

// madeAt is what value op v of f may be: the object its op makes or names, through the local it is a use of (given: what
// each local is given; made: the object each op makes).
func madeAt(f *fnInfo, v uint32, given map[uint32][]uint32, made map[uint32]uint32) (out madeObjects) {
	x, o := f.x, &f.b.Ops
	seen := map[uint32]bool{}
	for next := []uint32{v}; len(next) > 0; {
		i := next[len(next)-1]
		next = next[:len(next)-1]
		if i >= uint32(len(o.Kind)) {
			out.open = true
			continue
		}
		if seen[i] {
			continue
		}
		seen[i] = true
		k := o.Kind[i]
		if k == model.OpUse {
			vs := given[uint32(o.A[i])]
			next, out.open = append(next, vs...), out.open || len(vs) == 0
			continue
		}
		if k == model.OpMerge {
			model.ValueOperands(f.b, int(i), func(m model.OpIx, _ uint32) { next = append(next, uint32(m)) })
			continue
		}
		if k == model.OpConvert || k == model.OpTypeAssert {
			next = append(next, uint32(o.A[i]))
			continue
		}
		if k == model.OpLiteral {
			continue // no object of the function
		}
		if k == model.OpCall {
			out.calls = append(out.calls, i)
		}
		named := false
		if s, ok := cellbind.OriginSet(x, i, model.OperandSelf); ok && s != model.SetID(model.NoIndex) && x.Sets.Reason[s] == model.ReasonInvalid {
			out.objs, named = append(out.objs, cellbind.Members(x, s)...), true
		} else if m, ok := made[i]; ok {
			out.objs, named = append(out.objs, m), true
		}
		out.open = out.open || !named && !madeElsewhere[o.Kind[i]]
		out.foreign = out.foreign || !named && (o.Kind[i] == model.OpGlobalRead || o.Kind[i] == model.OpParam)
	}
	return out
}

// madeElsewhere are the op kinds whose value, where no row names its object, is still no unknown object of the function: a
// call's (madeObjects.calls), a literal object nothing asks about, and a value from outside (foreign).
var madeElsewhere = map[model.OpKind]bool{model.OpCall: true, model.OpConstructObject: true, model.OpGlobalRead: true, model.OpParam: true}

// copiesOf are the member copies of callable owner that may copy from one of its objects os: a fresh object's by its
// identity, the others by what may be the same object.
func (r *run) copiesOf(owner uint32, os []uint32) []memberCopy {
	f := r.gr.fns[owner]
	c := r.gr.carriedOf(f)
	var at []int
	for _, o := range os {
		at = append(at, c.from[o]...)
		if len(c.loose) == 0 || !c.unknown && !c.named(f.x, o) {
			continue
		}
		// each object's own copies, made once per question: the follow asks at every node of a chain
		r.forwardTables()
		k := [2]uint32{owner, o}
		of, ok := r.fw.copies[k]
		if !ok {
			for _, i := range c.loose {
				cp := c.copies[i]
				// a copy into the object itself gives it no reader
				if itself := !cp.dst.open && !cp.dst.foreign && len(cp.dst.objs) == 1 && cp.dst.objs[0] == o; !itself &&
					(cp.src.open || c.named(f.x, o) && cp.src.mayBe(f.x, r.objFn(owner).ix, o)) {
					of = append(of, i)
				}
			}
			r.fw.copies[k] = of
			r.fw.made += sliceHeld(of)
		}
		at = append(at, of...)
	}
	slices.Sort(at)
	var out []memberCopy
	for _, i := range slices.Compact(at) {
		out = append(out, c.copies[i])
	}
	return out
}

// mayBe reports whether a value of the objects m may be object o, which another reference may name.
func (m madeObjects) mayBe(x *model.AcrossFacts, ix *cellbind.Index, o uint32) bool {
	return m.foreign || slices.ContainsFunc(m.objs, func(p uint32) bool {
		if p == o {
			return true
		}
		s, ok := cellbind.SingleSet(x, p)
		return ok && ix.MeetAny([]uint32{o}, s) != cellbind.MeetNone
	})
}

// copiedResult reports whether a member copy of f takes its members from the result of call op c, one the copy does not
// leave v out of.
func (gr *Graph) copiedResult(f *fnInfo, c uint32, v cellbind.Var) bool {
	return slices.ContainsFunc(gr.carriedOf(f).copies, func(cp memberCopy) bool {
		return slices.Contains(cp.src.calls, c) && !cp.leavesOut(v)
	})
}

// leavesOut reports whether the copy leaves out the member whose variable v is.
func (cp memberCopy) leavesOut(v cellbind.Var) bool {
	return slices.ContainsFunc(cp.except, func(e cellbind.Var) bool { return varMeets(e, v) })
}

// storesObject are the op kinds that store values into an object's members or elements, each value an operand from slot 2
// on.
var storesObject = map[model.OpKind]bool{model.OpFieldWrite: true, model.OpElemWrite: true, model.OpConstructCollection: true, model.OpAppend: true}

// exceptVars are the variables of the members the member copy at op c of f leaves out: those its function reads by that
// name beside the copy (const { port, ...rest } = o reads o.port).
func (gr *Graph) exceptVars(f *fnInfo, c uint32) []cellbind.Var {
	v, _ := f.b.AsCopyMembers(model.OpIx(c))
	if len(v.Except()) == 0 {
		return nil
	}
	var out []cellbind.Var
	forCellReads(f, func(cr cellRead) {
		if name, ok := gr.memberName(cr.read); ok && name != "" && gr.copyExcludes(f.value(c), name) {
			if cv := cellbind.VarOf(f.x, cr.part); cv.Kind == model.PartitionField {
				out = append(out, cv)
			}
		}
	})
	return out
}

// readsNoMember are the op kinds a literal's own ops are, beside its field writes: none reads a member of an object.
var readsNoMember = map[model.OpKind]bool{model.OpLiteral: true, model.OpConstructObject: true, model.OpUse: true,
	model.OpDefine: true, model.OpAssign: true, model.OpGlobalRead: true}

// replacedByCopy records the field writes of f that one of c's copies certainly replaces: the copy is after the write in
// its block, into the one object written, from one object written the same field before the copy and not leaving it out;
// and nothing between the write and the copy may read the object.
func (gr *Graph) replacedByCopy(f *fnInfo, c *carriedObjects) {
	x, b := f.x, f.b
	field := func(w uint32) (cellbind.Var, bool) {
		r, ok := cellbind.FirstPrev(x, w)
		for ; ok && r < len(x.Prev.Def) && uint32(x.Prev.Def[r]) == w; r++ {
			if v := cellbind.VarOf(x, x.Prev.Partition[r]); v.Kind == model.PartitionField {
				return v, true
			}
		}
		return cellbind.Var{}, false
	}
	only := func(s model.SetID, ok bool) (uint32, bool) {
		if !ok || s == model.SetID(model.NoIndex) || x.Sets.Reason[s] != model.ReasonInvalid {
			return 0, false
		}
		ms := cellbind.Members(x, s)
		if len(ms) != 1 || x.Objects.Kind[ms[0]] != model.ObjAlloc {
			return 0, false
		}
		return ms[0], true
	}
	for _, cp := range c.copies {
		to := cp.dst
		if to.open || to.foreign || cp.src.open || cp.src.foreign || len(to.objs) != 1 || len(cp.src.objs) != 1 || len(to.calls)+len(cp.src.calls) > 0 || to.objs[0] == cp.src.objs[0] {
			continue
		}
		dst, src := to.objs[0], cp.src.objs[0]
		var lo uint32
		for _, sp := range b.Blocks.Ops {
			if cp.op >= sp.Off && cp.op < sp.Off+sp.N {
				lo = sp.Off
			}
		}
		lo = max(lo, uint32(x.Objects.Op[dst])) // the object written is made by a literal right before
		var given []cellbind.Var                // the fields the copied object certainly has
		var writes []uint32                     // the writes of dst not yet read
		for i := lo; i < cp.op; i++ {
			switch k := b.Ops.Kind[i]; {
			case k == model.OpFieldWrite:
				o, ok := only(cellbind.WriteSet(b, x, i))
				if v, isField := field(i); ok && isField && o == src {
					given = append(given, v)
				} else if ok && isField && o == dst {
					writes = append(writes, i)
				}
			case !readsNoMember[k]:
				writes = nil // it may read what is written
			}
		}
		for _, w := range writes {
			v, _ := field(w)
			same := func(g cellbind.Var) bool { return varMeets(g, v) }
			if slices.ContainsFunc(given, same) && !slices.ContainsFunc(cp.except, same) {
				c.replaced[w] = true
			}
		}
	}
}

// elementCandidate adds the break at read node m, which takes written cell wc, carried id, from memory node n, where m
// reads one element of a collection, at a constant key or index or any other: the cell is of all the elements, wherever
// each is stored. An iteration reads them all and is no candidate.
func (r *run) elementCandidate(wc cellKey, n, id, m uint32) {
	if wc.v.Kind != model.PartitionMapVal && wc.v.Kind != model.PartitionElem {
		return
	}
	if f, i, ok := r.gr.opOf(m); !ok || f.b.Ops.Kind[i] != model.OpElemRead {
		return
	}
	r.forwardTables()
	r.addForwardBreak(n, id, forwardBreak{reason: model.ReasonNoPointsTo, detail: detailElementCandidate, at: m})
}
