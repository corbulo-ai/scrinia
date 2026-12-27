package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A value in an object a library call is given. A value given directly ends at the call by its own row: the operand is
// read there and nothing goes on. In an object ({input: secret}) it is in a cell, which no row of the call's rule need
// name, so the call itself is a row (EndRule.LibraryInput): the value is handed over there, which is all that is known;
// the row does not say that the value ends there or is not used. Where the rule hands the object on (into a promise, a
// list, what it computes from it) and no step follows it there, the call is a gap and no such row.
//
// The follow meets such a call in the state before it (calleesEntered) where other code may reach the object. A call
// whose rule keeps nothing leaves the object private to its function (AcrossPartitions.Owner), and no stored state of a
// private cell names a call: there the call is found from the write (givenPrivate).

// detailGivenOn is the detail of the break at a library call that hands on the object holding the value.
const detailGivenOn = "a library call hands on the object holding the value: what is read of it there is not followed"

// detailGivenPart is the detail of the break at a library call given a slice from or to a bound of the object that holds
// the value.
const detailGivenPart = "a library call is given a part of the object holding the value: whether the value is in that part is not known"

// viaGivenIn is the step from the value's cell to the library call its object is given to.
const viaGivenIn = "given in an object"

// given is the fact a call's end or break is of: its node and the cell it carries.
type given struct{ node, read uint32 }

// holdingSlot is operand slot of call op, whose objects are or, inside, hold at some depth the object asked about.
type holdingSlot struct {
	op, slot uint32
	inside   bool
}

// libraryInput is the question's end at a library call given an object holding the value (nil: it states none, and the
// follow says nothing of such a call).
func (d *Desc) libraryInput() *EndRule {
	for i := range d.Ends {
		if d.Ends[i].LibraryInput {
			return &d.Ends[i]
		}
	}
	return nil
}

// givenToLibrary records what becomes of variable v of objects left at call op c of f, where it runs library code alone
// under a complete rule: the end at the call, or the break, both of fact at. slots are the operands holding the objects;
// followed are the operands a function the call invokes is entered with.
func (r *run) givenToLibrary(f *fnInfo, c uint32, v cellbind.Var, left []uint32, slots []holdingSlot, followed map[uint32]bool, at given) {
	if len(slots) == 0 || r.d.libraryInput() == nil || !r.gr.libraryOnly(f, c) {
		return
	}
	site := f.value(c)
	if crossKey[v.Kind] || v.Flavor == model.FlavorPart {
		return // the write is on its own key's variable too, which the call's stored reads name: that one decides
	}
	if v.Kind == model.PartitionInvalid {
		// what a library call wrote into its own object: a later method of that object which says nothing of it (a
		// router's next registration) is no place it goes
		slots = slices.DeleteFunc(slices.Clone(slots), func(s holdingSlot) bool { return !s.inside && s.slot == cellbind.SlotB })
	}
	if v.Kind == model.PartitionDeref && !slices.ContainsFunc(left, func(o uint32) bool { return f.x.Objects.Kind[o] != model.ObjStorage }) {
		// a local's storage holds the value itself: the call is given its address, which the reach follows as a use of the
		// local (family local-def)
		slots = slices.DeleteFunc(slices.Clone(slots), func(s holdingSlot) bool { return !s.inside })
	}
	inState := r.gr.Kinds[at.node] == KindMemory // not found from the write (givenPrivate)
	for _, s := range slots {
		switch {
		case followed[s.slot]:
		case r.handsOn(f, s, v, left, inState):
			r.addForwardBreak(at.node, at.read, forwardBreak{reason: model.ReasonNotBuilt, detail: detailGivenOn, at: site})
		case !s.inside && readsOn(f.x, c, s.slot, v):
		case inState && anyRow(f.x, c, func(k int) bool { return carriedOn(f.x, s, k) }):
		case r.gr.givenPart(f, s):
			r.addForwardBreak(at.node, at.read, forwardBreak{reason: model.ReasonNoPointsTo, detail: detailGivenPart, at: site})
		default:
			if was := r.fw.given[at]; !slices.Contains(was, site) {
				r.fw.given[at] = append(was, site)
				r.fw.made += sliceHeld(r.fw.given[at]) - sliceHeld(was)
			}
		}
	}
}

// givenPart reports whether operand s of a library call may be a slice from or to a bound of what it is taken from
// (key[n:]): the slice is of the same object, but not all of the object's elements are in it.
func (gr *Graph) givenPart(f *fnInfo, s holdingSlot) bool {
	v, ok := f.b.CallOperand(model.OpIx(s.op), s.slot)
	if !ok || int(v) >= len(f.b.Ops.Kind) {
		return false
	}
	from := []uint32{uint32(v)}
	for i := 0; i < len(from); i++ {
		o, op := &f.b.Ops, from[i]
		add := func(x uint32) {
			if int(x) < len(o.Kind) && !slices.Contains(from, x) {
				from = append(from, x)
			}
		}
		k := o.Kind[op]
		if k == model.OpSlice && (o.B[op] != model.NoOperand || o.C[op] != model.NoOperand) {
			return true
		}
		if k == model.OpSlice || k == model.OpConvert {
			add(uint32(o.A[op]))
		}
		if k != model.OpUse && k != model.OpMerge {
			continue // the operand's slices are found up to here: another op makes this one
		}
		for _, fam := range []graphaccess.Family{graphaccess.FamDefUse, graphaccess.FamMerge} {
			gr.Rev.Edges(f.value(op), fam, func(e uint32) {
				if g, x, ok := gr.opOf(gr.Rev.To[e]); ok && g == f {
					add(x)
				}
			})
		}
	}
	return false
}

// crossKey are the kinds of variable a write defines beside its own key's, for reads by another key; as is every variable
// of parts (FlavorPart), for whole reads of the aggregate around the cell.
var crossKey = map[model.PartitionKind]bool{model.PartitionPointerStore: true, model.PartitionFieldStore: true,
	model.PartitionPartWrite: true, model.PartitionWholeWrite: true}

// givenEnds names the ends of fact f at the library calls given an object holding the value (givenToLibrary). The step to
// the call is the question's (Made), in family library: the call takes the object at that operand.
func (r *run) givenEnds(f fact) {
	if r.fw == nil {
		return
	}
	for _, site := range r.fw.given[given{f.node, f.read}] {
		if r.mask != nil && !r.mask.edges[maskEdge{from: f.node, to: site, fam: graphaccess.FamLibrary}] {
			continue // a question on an earlier answer goes only where that answer went
		}
		r.givenEnd(f, site)
	}
}

// givenEnd names the end of fact f at library call value site, with the step that leads there.
func (r *run) givenEnd(f fact, site uint32) {
	if !r.tabulating() {
		e := ResEdge{From: f.node, To: site, Via: viaGivenIn, Fam: graphaccess.FamLibrary, Made: true}
		if r.fg != nil {
			r.fg.edge(e)
		}
		r.took(e)
		if l := r.routes; l != nil {
			l.at = l.add(r, f.entry, site)
			defer func() { l.at, l.edge = l.cur, query.NoRoute }()
		}
	}
	r.name(site)
	r.end(site, r.d.libraryInput())
}

// givenPrivate finds, for fact f at a value a write stores into a cell of an object private to its function, the library
// calls given the object while the cell holds the value (sees).
func (r *run) givenPrivate(f fact) {
	gr := r.gr
	if gr.Kinds[f.node] != KindValue || r.d.libraryInput() == nil {
		return
	}
	r.forwardTables()
	at := given{f.node, f.read}
	if r.fw.private[at] {
		return // another lane or entry of the same fact found them
	}
	r.fw.private[at] = true
	gr.Fwd.Edges(f.node, FamMemValue, func(k uint32) {
		m := gr.Fwd.To[k]
		if gr.Kinds[m] != KindMemory || !gr.Fn(gr.Owner[m]) || gr.fns[gr.Owner[m]].absent {
			return
		}
		g := gr.fns[gr.Owner[m]]
		x, mk := g.x, g.keys[m-g.off[2]]
		o := x.Partitions.Owner[mk.part]
		if mk.kind != model.MemDef || o == model.NoIndex {
			return
		}
		handed := r.handedAt(g)[o]
		if len(handed) == 0 {
			return
		}
		for _, s := range handed {
			if s.inside && !r.keptBefore(g, o, s.op) || !sees(g, s.op, mk.ref, mk.part) {
				continue
			}
			r.givenToLibrary(g, s.op, cellbind.VarOf(x, mk.part), []uint32{o}, []holdingSlot{s}, nil, at)
		}
	})
}

// sees reports whether variable part of f may hold at op c what op w wrote into it: a way leads from w to c that no other
// write replacing the variable is on.
func sees(f *fnInfo, c, w, part uint32) bool {
	p := &f.x.Prev
	var over []uint32 // the ops replacing the variable
	for i, d := range p.Def {
		if p.Partition[i] == part && p.Strong[i] == 1 && uint32(d) != w {
			over = append(over, uint32(d))
		}
	}
	// last is what stands last in block blk before op end: w (1), a replacing write (-1), or neither
	last := func(blk int, end uint32) int {
		at, what := uint32(0), 0
		for _, op := range append([]uint32{w}, over...) {
			if in, ok := blockOf(f.b, op); ok && in == blk && op < end && (what == 0 || op > at) {
				at, what = op, -1
				if op == w {
					what = 1
				}
			}
		}
		return what
	}
	blk, ok := blockOf(f.b, c)
	if !ok {
		return true
	}
	if what := last(blk, c); what != 0 {
		return what > 0
	}
	pred := predecessors(f.b)
	seen := map[int]bool{}
	for queue := []int{blk}; len(queue) > 0; {
		v := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if v != 0 && len(pred[v]) == 0 {
			return true // a block a recovered panic resumes in may follow any
		}
		for _, q := range pred[v] {
			if seen[q] {
				continue
			}
			seen[q] = true
			switch last(q, model.NoIndex) {
			case 1:
				return true
			case 0:
				queue = append(queue, q)
			}
		}
	}
	return false
}

// ownUse reports whether library row k only says what the callee does with its operand for itself: it reads a declared
// cell of it, or calls it.
func ownUse(l *model.AcrossLibrary, k int) bool {
	switch l.End[k] {
	case model.EndRead, model.EndCallback, model.EndMethod, model.EndCallbackResult:
		return true
	case model.LibraryEndInvalid, model.EndResult, model.EndMemory, model.EndCallbackParam, model.EndIndex:
	}
	return false
}

// readsOn reports whether library call op c passes on what it reads of variable v below operand slot: the stored read
// leads on from there.
func readsOn(x *model.AcrossFacts, c, slot uint32, v cellbind.Var) bool {
	l := &x.Library
	if !anyRow(x, c, func(k int) bool { return l.From[k] == slot && !ownUse(l, k) }) {
		return false
	}
	lo, hi := cellbind.SortedRun(len(x.Reads.Op), func(i int) uint32 { return uint32(x.Reads.Op[i]) }, c)
	for rd := lo; rd < hi; rd++ {
		sp := x.Reads.Hops[rd]
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			if varMeets(cellbind.VarOf(x, x.Hops.Partition[h]), v) {
				return true
			}
		}
	}
	return false
}

// anyRow reports whether is holds for some rule row of library call op c.
func anyRow(x *model.AcrossFacts, c uint32, is func(k int) bool) bool {
	lo, hi := cellbind.LibRows(x, c)
	for k := lo; k < hi; k++ {
		if is(k) {
			return true
		}
	}
	return false
}

// carriedOn reports whether library row k puts operand s itself into an operand's object the call copies what lies below s
// into: that copy is a step of the follow in the state before the call, or its own break (libraryCarried). A rule states
// one copy by several rows (a C++ string's constructor: the source, and what lies below it).
func carriedOn(x *model.AcrossFacts, s holdingSlot, k int) bool {
	l := &x.Library
	if s.inside || l.End[k] != model.EndMemory || l.From[k] != s.slot {
		return false
	}
	return anyRow(x, s.op, func(q int) bool {
		if l.From[q] != s.slot || l.To[q] != l.To[k] || !copiedBelow(l, q) {
			return false
		}
		_, declared := libCellParts(x, s.op, l.From[q], l.To[q])
		return !declared
	})
}

// handsOn reports whether the rule of the library call hands on the object in operand s, which holds variable v of
// objects left, to where no step follows: the object itself put elsewhere, or a value made of what lies deeper in it
// than the call's stored read reaches. inState: the call was met in the state before it, where the rows carriedOn
// names are followed.
func (r *run) handsOn(f *fnInfo, s holdingSlot, v cellbind.Var, left []uint32, inState bool) bool {
	x := f.x
	l := &x.Library
	lo, hi := cellbind.LibRows(x, s.op)
	for k := lo; k < hi; k++ {
		some := l.Pass[k] == model.PassAnyInput && l.From[k] == model.NoIndex
		if l.From[k] != s.slot && !some || ownUse(l, k) {
			continue
		}
		if inState && carriedOn(x, s, k) {
			continue
		}
		itself := l.Pass[k] == model.PassValue || l.Pass[k] == model.PassFromPosition
		whole := l.How[k] == model.HowCopy && itself
		// a declared cell of the source is taken: of the operand itself, and in a memory row that does not say so, the
		// field path is the target's (a pool's store, a promise's rejection)
		cell := l.Flags[k]&model.LibFieldPath != 0 && !itself && (l.End[k] != model.EndMemory || l.Flags[k]&model.LibFieldFrom != 0)
		deep := l.Flags[k]&model.LibDeep != 0 && (s.inside || !cell)
		if !whole && !deep && !some || !s.inside && readsOn(x, s.op, s.slot, v) {
			continue
		}
		if whole && l.End[k] == model.EndResult && l.Flags[k]&(model.LibBelowResult|model.LibPartElem|model.LibPartKey) == 0 && l.To[k] == 0 {
			if set, ok := cellbind.OriginSet(x, s.op, model.OperandSelf); ok && x.Sets.Reason[set] == model.ReasonInvalid &&
				slices.ContainsFunc(cellbind.Members(x, set), func(m uint32) bool { return slices.Contains(left, m) }) {
				continue // the call's result is the object given
			}
		}
		return true
	}
	return false
}

// holding are the operands of call op c of f that hold, at some depth, one of objects left: the function stored it there
// before the call.
func (r *run) holding(f *fnInfo, c uint32, left []uint32) (slots []holdingSlot) {
	if r.d.libraryInput() == nil {
		return nil
	}
	for _, m := range left {
		for _, s := range r.handedAt(f)[m] {
			if s.op == c && s.inside && !slices.Contains(slots, s) && r.keptBefore(f, m, c) {
				slots = append(slots, s)
			}
		}
	}
	return slots
}

// handedAt is, per object of f, the operands of its calls that are the object or hold it at some depth, by what f stores
// into fields and among elements. An Open set may name any object, so it says of none that it is held. Made once per
// question per function.
func (r *run) handedAt(f *fnInfo) map[uint32][]holdingSlot {
	r.forwardTables()
	owner := r.gr.callableOf(f)
	if h, ok := r.fw.handed[owner]; ok {
		return h
	}
	x := f.x
	in := map[uint32][]uint32{} // per object, the objects stored into it
	var calls []uint32
	for i, k := range f.b.Ops.Kind {
		if k == model.OpCall {
			calls = append(calls, uint32(i))
		}
		if k != model.OpFieldWrite && k != model.OpElemWrite {
			continue
		}
		base, ok := cellbind.OriginSet(x, uint32(i), 0)
		if !ok || x.Sets.Reason[base] != model.ReasonInvalid {
			continue
		}
		lo, hi := cellbind.OriginRows(x, uint32(i))
		for n := lo; n < hi; n++ {
			if s := x.Origins.Operand[n]; s != 0 && s != model.OperandSelf && x.Sets.Reason[x.Origins.Set[n]] == model.ReasonInvalid {
				for _, o := range cellbind.Members(x, base) {
					in[o] = append(in[o], cellbind.Members(x, x.Origins.Set[n])...)
				}
			}
		}
	}
	h := map[uint32][]holdingSlot{}
	for _, c := range calls {
		lo, hi := cellbind.OriginRows(x, c)
		for n := lo; n < hi; n++ {
			s := x.Origins.Operand[n]
			if s < cellbind.SlotB || s == 2 || s == model.OperandSelf || x.Sets.Reason[x.Origins.Set[n]] != model.ReasonInvalid {
				continue
			}
			given := cellbind.Members(x, x.Origins.Set[n])
			seen := map[uint32]bool{}
			for queue := slices.Clone(given); len(queue) > 0; {
				o := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				if seen[o] {
					continue
				}
				seen[o] = true
				h[o] = append(h[o], holdingSlot{op: c, slot: s, inside: !slices.Contains(given, o)})
				queue = append(queue, in[o]...)
			}
		}
	}
	r.fw.handed[owner] = h
	r.fw.made += listsHeld(h)
	return h
}
