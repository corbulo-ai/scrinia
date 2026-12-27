package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Origins: per value that may hold a pointer or has cells below it,
// the interned set of objects it can be, computed by one worklist over the function's ops; nothing is read of
// another function. A pointer-like read of a cell takes what the writes reaching it wrote (exactly the write's value
// when the read is Exact), the function's writes of the key when a container of the cell was written whole, and the
// object read from state when the cell's object may hold what this function did not write.

// origins is one function's origin state.
type origins struct {
	ss       *sets
	os       *objects
	val      []setID           // per derived value (the body's ops, then derive's merges): its origins
	xv       [][]setID         // per op, per access: a read's value, a write's written value
	cDef     []setID           // per memory definition of a cell variable: what the cell holds after it
	cMerge   []setID           // per memory merge of a cell variable: what the cell holds there
	tDef     []setID           // per memory definition: cDef less every place's own write (throughContent)
	tMerge   []setID           // per memory merge: cMerge less every place's own write
	all      map[key]setID     // per key: every value this function writes under it, but by a place's own write
	useDef   map[uint32]uint32 // per Use op of a local that is no cell: derive's reaching definition
	declOp   []uint32          // per local: the first op declaring it
	globals  map[model.SymIx]uint32
	funcs    map[funcKey]uint32    // per function named in a form (a function, a method expression): the first op naming it
	forced   []bool                // per op: its base set had several members, so its read or interior object is its own
	lost     []bool                // per op: its read was once found not Exact, so its value is its nodes' contents for good
	named    []bool                // per op: it named a shared object in this solve
	replaced bool                  // an op that named a shared object was forced in this solve
	structs  map[model.TypeIx]bool // the types whose underlying type the body does not state that it selects fields of
	epoch    uint64                // raised whenever an object's given or exposed flag is raised
	has      map[flagMemo]bool     // per trie node and flag mask: some object below it has a flag of the mask (anyFlag)
	watch    map[flagMemo][]trieID // per false answer, the branches above whose false answer rests on it
	masks    map[model.ObjectFlags]struct{}
	maskList []model.ObjectFlags // the masks asked, in the order first asked
	marked   map[flagMemo]bool
	back     map[uint32]bool     // the objects that hand on what is in them (givenBack)
	backDone map[setID]bool      // the sets givenBack recorded
	upDone   map[upKey]bool      // the interior objects whose parents a hand-over has exposed
	inner    map[trieID][]uint32 // per trie node, the interior objects below it (interiors)
}

// upKey keys an interior object's upward exposure: the object, its base set then, and whether it was throughout.
type upKey struct {
	obj     uint32
	base    setID
	through bool
}

// flagMemo keys a trie node's flag memo.
type flagMemo struct {
	n trieID
	f model.ObjectFlags
}

// solve computes every value's origins, every cell's contents and every object's flags: passes over the live ops
// in reverse postorder, each block's merges before its ops, until no origin, content or flag changes (objects.go
// says why this ends).
// Every evaluation charges the work counter.
func (a *fn) solve() {
	b, d, m := a.b, a.d, a.m
	nops := len(b.Ops.Kind)
	o := &origins{ss: newSets(a.w), os: newObjects(a.w), val: make([]setID, nops+len(d.Merges.Block)),
		xv: make([][]setID, nops), cDef: make([]setID, len(m.defs)), cMerge: make([]setID, len(m.pl.Block)),
		tDef: make([]setID, len(m.defs)), tMerge: make([]setID, len(m.pl.Block)), all: map[key]setID{}, useDef: map[uint32]uint32{}, declOp: make([]uint32, len(b.Locals.Type)),
		globals: map[model.SymIx]uint32{}, funcs: map[funcKey]uint32{}, forced: make([]bool, nops), lost: make([]bool, nops), named: make([]bool, nops), structs: map[model.TypeIx]bool{},
		has: map[flagMemo]bool{}, watch: map[flagMemo][]trieID{}, masks: map[model.ObjectFlags]struct{}{}, marked: map[flagMemo]bool{}, upDone: map[upKey]bool{}, back: map[uint32]bool{}, backDone: map[setID]bool{}, inner: map[trieID][]uint32{}}
	a.org = o
	a.state = map[trieID]bool{}
	for i, xs := range m.acc {
		a.w.Add(1)
		o.xv[i] = make([]setID, len(xs))
	}
	for n, to := range d.DefUse.To {
		a.w.Add(1)
		o.useDef[uint32(to)] = d.DefUse.From[n]
	}
	a.declarations()
	a.structTypes()
	var order []int
	for blk, n := range a.flow.RPONum {
		a.w.Add(1)
		if n >= 0 {
			order = append(order, blk)
		}
	}
	sort.Slice(order, func(i, j int) bool { return a.flow.RPONum[order[i]] < a.flow.RPONum[order[j]] })
	if a.recovered >= 0 {
		order = append(order, a.recovered) // after every block: its merges' inputs are definitions anywhere
	}
	valMerges, memMerges := make([][]int, len(b.Blocks.Ops)), make([][]int, len(b.Blocks.Ops))
	for r, blk := range d.Merges.Block {
		a.w.Add(1)
		valMerges[blk] = append(valMerges[blk], r)
	}
	for r, blk := range m.pl.Block {
		a.w.Add(1)
		memMerges[blk] = append(memMerges[blk], r)
	}
	for {
		a.w.Add(1)
		if !a.passes(order, valMerges, memMerges) {
			return
		}
		a.restart()
	}
}

// passes runs passes until nothing changes, or until a pass in which an op's shared object was replaced by its own
// (forced), which it reports: the caller starts over. It stops at once: no op names the shared object any more, but
// it may be in a cycle of cell contents that crosses two one-pass delays (a loop's back edge and the per-key write
// union), where each pass moves it on and nothing settles.
func (a *fn) passes(order []int, valMerges, memMerges [][]int) bool {
	b, o := a.b, a.org
	nops := len(b.Ops.Kind)
	o.replaced = false
	for {
		a.w.Add(1)
		changed := false
		epoch := o.epoch
		for _, blk := range order {
			a.w.Add(1)
			for _, r := range valMerges[blk] {
				a.w.Add(1)
				changed = a.setVal(uint32(nops+r), a.valueMerge(r)) || changed
			}
			for _, r := range memMerges[blk] {
				a.w.Add(1)
				changed = a.mergeContent(r) || changed
			}
			sp := b.Blocks.Ops[blk]
			for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
				a.w.Add(1)
				if a.live[i] {
					changed = a.transfer(i) || changed
				}
			}
		}
		changed = a.endPass() || changed
		if o.replaced {
			return true
		}
		if !changed && epoch == o.epoch {
			return false
		}
	}
}

// restart empties every origin and content for a solve from the start; what only moves one way is kept: the forced
// and lost ops, the objects and their flags.
func (a *fn) restart() {
	o := a.org
	for v := range o.val {
		a.w.Add(1)
		o.val[v] = emptySet
	}
	for _, xs := range o.xv {
		a.w.Add(1)
		clear(xs)
	}
	clear(o.cDef)
	clear(o.cMerge)
	clear(o.tDef)
	clear(o.tMerge)
	clear(o.named)
	o.all = map[key]setID{}
	a.w.Add(2 * (len(o.cDef) + len(o.cMerge)))
}

// declarations records per local the first op declaring it (a parameter, a capture, a definition; else the first
// op naming it), per package variable and function the first op naming it.
func (a *fn) declarations() {
	o, ops := a.org, &a.b.Ops
	for l := range o.declOp {
		a.w.Add(1)
		o.declOp[l] = model.NoIndex
	}
	for _, pass := range []bool{true, false} {
		a.w.Add(1)
		for i, k := range ops.Kind {
			a.w.Add(1)
			declares := declaresLocal(k)
			names := declares || namesLocal(k)
			if l := int(ops.A[i]); (pass && declares || !pass && names) && l < len(o.declOp) && o.declOp[l] == model.NoIndex {
				o.declOp[l] = uint32(i)
			}
		}
	}
	callee := map[uint32]bool{} // the ops that are a call's callee value
	for i, k := range ops.Kind {
		a.w.Add(1)
		if k == model.OpCall || k == model.OpIterNext {
			callee[uint32(ops.A[i])] = true
		}
	}
	// A function object is named by the first op naming it whose value is used as a value: the op making the value,
	// whose creation row (link's, written for exactly those ops) names the callable an indirect call through it
	// calls. A function no op uses as a value is named by the first op naming it that is no call's callee, else by
	// the first naming it. A reference whose value nothing uses comes before the used one where a language states a
	// declaration as a statement (a Python def, then a decorator naming the function).
	used := a.b.UsedAsValue()
	a.w.Add(len(ops.Kind))
	for i, k := range ops.Kind {
		a.w.Add(1)
		if s := model.SymIx(ops.A[i]); k == model.OpGlobalRead || k == model.OpGlobalWrite || k == model.OpAddrGlobal {
			if _, ok := o.globals[s]; !ok {
				o.globals[s] = uint32(i)
			}
		}
	}
	prefer := []func(i uint32) bool{func(i uint32) bool { return used[i] }, func(i uint32) bool { return !callee[i] },
		func(uint32) bool { return true }}
	for _, takes := range prefer {
		a.w.Add(1)
		for i, k := range ops.Kind {
			a.w.Add(1)
			if k != model.OpFuncRef || !funcObject(model.FuncRefForm(ops.Sub[i])) || !takes(uint32(i)) {
				continue
			}
			fk := funcKey{sym: model.SymIx(ops.A[i]), form: model.FuncRefForm(ops.Sub[i])}
			if _, ok := o.funcs[fk]; !ok {
				o.funcs[fk] = uint32(i)
			}
		}
	}
}

// funcKey is what a function object is interned by: the symbol and the form naming it (a method expression and a
// plain function reference of one symbol are two objects).
type funcKey struct {
	sym  model.SymIx
	form model.FuncRefForm
}

// funcObject is whether a reference of form f is a function object interned by funcKey: a method value is an object
// of its own per op (ObjBound), and a method as a call's callee is no value.
func funcObject(f model.FuncRefForm) bool {
	return f == model.FuncRefFunction || f == model.FuncRefMethodExpr
}

func (a *fn) setVal(v uint32, s setID) bool {
	if a.org.val[v] == s {
		return false
	}
	a.org.val[v] = s
	return true
}

// of is operand x's origins; empty for no value.
func (a *fn) of(x model.Operand) setID {
	if !a.valid(x) {
		return emptySet
	}
	return a.org.val[x]
}

func (a *fn) one(obj uint32) setID { return a.org.ss.of(obj) }

// content is what the cell variable v holds at the memory node placed value n names.
func (a *fn) content(v int, n uint32) setID {
	m := a.m
	switch {
	case n == model.NoIndex:
		return emptySet
	case n >= m.base:
		return a.org.cMerge[n-m.base]
	}
	if j, ok := m.defAt[[2]int{int(n), v}]; ok {
		return a.org.cDef[j]
	}
	return emptySet
}

// throughContent is content less every place's own write (a local's storage or a package variable written by its
// name, formPlace): what writes through a value (a store through a pointer, a field or element write) left in the
// cell variable v at the memory node placed value n names. A place's own write writes its storage object, which is
// no part of another object, so it reaches a read only on that read's own variable: never a read of a cell below
// another object through a variable that object shares with others.
func (a *fn) throughContent(v int, n uint32) setID {
	m := a.m
	switch {
	case n == model.NoIndex:
		return emptySet
	case n >= m.base:
		return a.org.tMerge[n-m.base]
	}
	if j, ok := m.defAt[[2]int{int(n), v}]; ok {
		return a.org.tDef[j]
	}
	return emptySet
}

// holds reports whether variable v's nodes hold contents: a cell variable other than a marker (markers), or a
// variable of whole cells (a value whose type the body does not state may be a pointer held whole).
func (a *fn) holds(v int) bool {
	p := a.pt.rows[v]
	return p.flavor == model.FlavorWhole || p.flavor == model.FlavorCell && !markers[p.kind]
}

// markers are the variables whose nodes say only that some write may have reached a cell, never what it wrote.
var markers = map[model.PartitionKind]bool{model.PartitionOtherCode: true, model.PartitionPartWrite: true, model.PartitionWholeWrite: true}

func (a *fn) mergeContent(r int) bool {
	v := a.m.pl.Var[r]
	if !a.holds(v) {
		return false
	}
	s, t := emptySet, emptySet
	for _, n := range a.m.pl.In[r] {
		a.w.Add(1)
		s = a.org.ss.union(s, a.content(v, n))
		t = a.org.ss.union(t, a.throughContent(v, n))
	}
	if a.org.cMerge[r] == s && a.org.tMerge[r] == t {
		return false
	}
	a.org.cMerge[r], a.org.tMerge[r] = s, t
	return true
}

func (a *fn) valueMerge(r int) setID {
	in := a.d.Merges.In[r]
	s := emptySet
	for n := in.Off; n < in.Off+in.N; n++ {
		a.w.Add(1)
		if v := a.d.In.Value[n]; v != model.NoIndex {
			s = a.org.ss.union(s, a.org.val[v])
		}
	}
	return s
}

// endPass finishes a pass: every interior object inherits its parents' given, exposed and copied flags, the per-key write
// unions are recomputed, and shared objects take their names from this pass. It reports whether a union changed.
func (a *fn) endPass() bool {
	o := a.org
	for r := range o.os.rows {
		a.w.Add(1)
		if x := o.os.rows[r]; x.kind == model.ObjInterior {
			for _, f := range []model.ObjectFlags{model.ObjGiven, model.ObjExposed, model.ObjCopied} {
				a.w.Add(1)
				if a.hasFlag(x.base, f) {
					a.raiseFlag(uint32(r), f)
				}
			}
		}
	}
	all := map[key]setID{}
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			if x.write && a.live[i] && x.form != formPlace { // a place's own write: its storage, no part of a container (throughContent)
				all[x.key] = o.ss.union(all[x.key], o.xv[i][xi])
			}
		}
	}
	changed := len(all) != len(o.all)
	for k, s := range all {
		a.w.Add(1)
		if o.all[k] != s {
			changed = true
		}
	}
	o.all = all
	o.os.nextPass()
	return changed
}

// storedSlots are the operand slots of op i whose value it stores into a cell: a field or element write's value (a
// map write's key too), a store's, a package-variable write's, a send's, a definition or assignment of a local
// that is a cell, each value an append appends (a spread's slice is its read's base row), and each element of a
// variadic call's packed slice.
func (a *fn) storedSlots(i int) []uint32 {
	ops := &a.b.Ops
	switch k := ops.Kind[i]; {
	case k == model.OpElemWrite && model.ElemStore(ops.Sub[i]) == model.StoreMap: // a map holds its keys too
		return []uint32{1, 2}
	case k == model.OpFieldWrite || k == model.OpElemWrite:
		return []uint32{2}
	case k == model.OpStore || k == model.OpGlobalWrite || k == model.OpChanSend:
		return []uint32{1}
	case (k == model.OpDefine || k == model.OpAssign) && a.storage[model.LocalIx(ops.A[i])]: // a local that is a cell
		return []uint32{1}
	case k == model.OpAppend && ops.Flags[i]&model.OpSpread == 0, packedSlice(ops, i):
		out := make([]uint32, len(a.extra(i)))
		for n := range out {
			a.w.Add(1)
			out[n] = 3 + uint32(n)
		}
		return out
	}
	return nil
}
