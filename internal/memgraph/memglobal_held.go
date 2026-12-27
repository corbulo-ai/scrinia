package memgraph

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The reads elsewhere of an object a package variable holds. A cell written into an object, by a write of this
// function, a library call (json.Unmarshal(b, c)) or a callee, is read by every function that reaches the object
// through the variable: the object was reached from the variable here (direct in json.Unmarshal(b, direct)), or this
// function puts it there (config = c). The variable's declaration node is the one stop between them: the written
// cell's memory node leads to it, and it leads to the entry nodes of each function reading the variable, so writers
// and readers add up. Both are the family FamCellWrites read in, and are made by the question. The read of a copy is not
// followed: where a reader copies the object, or one on the way to it, whole, the writer has a break beside the step.
//
// At the stop the carried cell (cellVariable) names the variable, what was written (the member and the member path
// below it, or the library row) and the way to the object: the members and pointer loads leading to it from the
// variable, each by the key every function names it by. It names no writer. Ways that lead every reader to the same
// objects are one way (waysOf). No other step leaves the stop, whatever else leads from the declaration (atVariable):
// a value leaves by its own member alone. A variable outlives the call that wrote it, so a reader is entered for any
// of its callers.
//
// A store of the writing function is a step of the way too (stopsOf). The step to the stop is taken where other code
// may run next: at a normal exit, or before a call once the object is in the variable (leavesHere). A library call's
// write is taken where a rule states it; a summary of the library function's body says what may be kept below which
// operand, and is a break. What cannot be followed is a break at the writer.

// heldKey is the member or pointer load a step takes, the same in every function (ObjectTable.KeyKind, Key).
type heldKey struct {
	kind model.PartitionKind
	key  model.KeyHash
}

// heldStep is one step from an object to another of its function, and whether a store of the function makes it.
type heldStep struct {
	by     heldKey
	to     uint32
	stored bool
	op     uint32 // the op storing it, or naming the object
}

// heldObjects are the objects of one function by the steps leading to them from package variables.
type heldObjects struct {
	below map[uint32][]heldStep // object → the objects one step below it
	roots map[uint32][]uint32   // variable declaration → the function's objects that are its storage
	puts  map[uint32][]uint32   // variable declaration → the objects the function stores in it
	under map[uint32][]uint32   // object → the variables steps lead to it from, ascending
	// loaded are the objects a pointer read from a variable leads to, which another reference may lead to too
	loaded map[uint32]bool
	// stored are the objects a store of the function leads to: in a variable, or in a member of an object
	stored map[uint32]bool
	lost   bool // the function stores in a variable an object no stored row names
	// copied: object → the steps to what the function copies whole from it: a member held in place, or the object
	// itself (the zero step). What is read of the copy is no read of the object
	copied map[uint32][]heldKey
}

// heldPlace is one object of a reading function.
type heldPlace struct{ fn, obj uint32 }

// heldWay is where some ways from a variable lead in the functions reading it: the objects each ends on.
type heldWay struct {
	name   string // the first of the ways, by length and then by its keys (wayStep)
	places []heldPlace
	next   map[heldKey]*heldWay
	copied bool // a function reading the variable copies the object whole, or one on the way to it
}

// variableWays are a package variable's ways and what is known of the variable for every writer.
type variableWays struct {
	start     *heldWay // the variable itself
	byName    map[string]*heldWay
	beyond    *heldWay // any way no reader goes, past an object one of them copies
	unread    bool     // a function reading the variable has no facts
	addressed bool     // the variable's address is taken other than to reach a field
}

// heldStop is one stop of a function's object: the variable, the way to the object, and whether a store of the function
// is a step of it.
type heldStop struct {
	decl   uint32
	way    *heldWay
	stored bool
}

// detailGlobalReads is the detail of the Open decision's break.
const detailGlobalReads = "a package variable's cell is read elsewhere by a route the field's read rows do not name (its address taken, a whole copy, a pointer load, or a function with no facts)"

// detailHeldLost is the detail of the break where the object put in a package variable is not known.
const detailHeldLost = "the function stores an object no stored row names in a package variable: it may be the written one"

// detailHeldAddress is the detail of the break where a package variable holding the written object has its address taken.
const detailHeldAddress = "a package variable whose address is taken holds the written object: a read through the address is not followed"

// detailHeldKept is the detail of the break where only a summary of a library function's body says the object was written.
const detailHeldKept = "a library function may keep the value in an object a package variable holds: whether it does is not known"

// detailHeldElsewhere is the detail of the break where a callee or a library call wrote into an object a package
// variable holds.
const detailHeldElsewhere = "a callee or a library call wrote the value into an object a package variable holds: the variable's readers elsewhere are not followed"

// detailHeldPointer is the detail of the break where the written object is one a package variable points at.
const detailHeldPointer = "the written object is one a package variable points at: a read through another reference to it is not followed"

// atVariable reports whether the fact carrying id at node n is at a package variable's stop.
func (r *run) atVariable(id, n uint32) bool {
	c, ok := r.gr.cellAt(id)
	return ok && c.role == cellVariable && c.owner == n
}

// variableReads adds the steps from package variable d's stop, for the cell id carries, to the entry nodes of the
// functions reading the variable.
func (r *run) variableReads(d, id uint32, add func(to, site, cell uint32)) {
	wc, _ := r.gr.cellAt(id)
	w := r.waysOf(d).byName[wc.way]
	if w == nil {
		r.fail(fmt.Errorf("memgraph: a cell at package variable %s names no way of its readers", r.gr.NodeID(d)))
		return
	}
	wc.held = true
	for _, p := range w.places {
		r.entryCells(r.gr.fns[p.fn], p.obj, wc, cellbind.Binding{Kind: cellbind.BindSame}, 0, add)
	}
}

// heldReads adds the steps from memory node n, for the written cell id carries, to the package variables one of its
// objects is reached through.
func (r *run) heldReads(n, id uint32, add func(to, site, cell uint32)) {
	gr := r.gr
	wc, left, ok := r.written(id, n)
	if !ok || len(left) == 0 || elementsCell(wc) && !wc.away || wc.lib == 0 && besideMember(wc.v) {
		return
	}
	named := wc.lib != 0 || wc.v.Kind == model.PartitionField
	f := gr.fns[wc.owner]
	h := r.heldBy(f)
	if h.lost && r.leavesHere(f, n, left) {
		r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldLost)
	}
	// come in from outside this function, whoever wrote the cell leads to the variable's readers: this one leads on to
	// them only where it stores the object, else every reader would hand it to every other
	entered := wc.held || f.keys[n-f.off[2]].kind == model.MemEntry
	for _, o := range left {
		decls := h.under[o]
		if len(decls) == 0 || entered && !h.stored[o] || !r.leavesHere(f, n, []uint32{o}) {
			continue
		}
		for _, d := range decls {
			if r.waysOf(d).addressed {
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldAddress)
			}
			if r.waysOf(d).unread {
				r.forwardBreak(n, id, model.ReasonNotBuilt, detailGlobalReads)
			}
		}
		if h.loaded[o] && !entered && named {
			r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldPointer)
		}
		for _, s := range r.stopsOf(f)[o] {
			switch {
			case entered && !s.stored:
			case !named && !s.stored && wc.lib == 0 && !wc.away:
				// this function's own write of the variable whole, or of an element: the declaration's rows name its reads
			case r.mayKeep(n, id, wc):
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldKept)
			case !named:
				// an element, or what a pointer points at: a collection's elements are followed by the rows of the
				// variable's elements, which name no write of a callee's
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldElsewhere)
			default:
				if s.way.copied {
					detail := detailHeldElsewhere
					if wc.lib == 0 && !wc.away {
						detail = detailGlobalReads // this function's own write
					}
					r.forwardBreak(n, id, model.ReasonNoPointsTo, detail)
				}
				if len(s.way.places) > 0 {
					add(s.decl, 0, gr.cellOf(cellKey{owner: s.decl, v: wc.v, role: cellVariable, lib: wc.lib, libFn: wc.libFn, path: wc.path, way: s.way.name}))
				}
			}
		}
	}
}

// readsKnown reports whether every read elsewhere of a member f wrote in objects os is one the stops of package
// variables lead to: each object is one a variable holds, reached by no other way, and no reader copies it.
func (r *run) readsKnown(f *fnInfo, os []uint32) bool {
	h := r.heldBy(f)
	if h.lost {
		return false
	}
	for _, o := range os {
		if len(h.under[o]) == 0 || h.loaded[o] {
			return false
		}
		for _, d := range h.under[o] {
			if vw := r.waysOf(d); vw.addressed || vw.unread {
				return false
			}
		}
		if slices.ContainsFunc(r.stopsOf(f)[o], func(s heldStop) bool { return s.way.copied }) {
			return false
		}
	}
	return true
}

// besideMember reports whether v is a variable the write of a member is also on, beside the member's own.
func besideMember(v cellbind.Var) bool {
	return v.Kind == model.PartitionFieldStore || v.Kind == model.PartitionPartWrite || v.Kind == model.PartitionDeref && v.Flavor == model.FlavorPart
}

// elementsCell reports whether written cell wc is of a collection's elements: what a variable's collections hold is
// followed by the stored rows of the variable's elements (families elems-write and decl-read), not by its objects.
func elementsCell(wc cellKey) bool {
	k := wc.v.Kind
	return wc.lib == 0 && (k == model.PartitionElem || k == model.PartitionMapVal || k == model.PartitionMapKey || k == model.PartitionChanElem)
}

// leavesHere reports whether code of another function may read one of objs, which a package variable of f holds, in the
// state memory node n is: at a normal exit of f, or at a call once the object is there.
func (r *run) leavesHere(f *fnInfo, n uint32, objs []uint32) bool {
	mk := f.keys[n-f.off[2]]
	if exit, _ := r.exitSlots(f, mk.part, cellbind.Node{Kind: mk.kind, Ref: mk.ref}, objs); exit {
		return true
	}
	for _, c := range r.opsAfter(f, n) {
		if k := f.b.Ops.Kind[c]; k != model.OpCall && k != model.OpOpaqueCall {
			continue
		}
		if slices.ContainsFunc(objs, func(o uint32) bool { return r.gr.globalRooted(f, o) || r.keptBefore(f, o, c) }) {
			return true
		}
	}
	return false
}

// variableReaders are the callables reading package variable d, ascending.
func (gr *Graph) variableReaders(d uint32) []uint32 {
	var out []uint32
	gr.Fwd.Edges(d, graphaccess.FamLink, func(k uint32) {
		if gr.Fwd.Kind[k] == model.EdgeVGlobalRead && gr.Kinds[gr.Fwd.To[k]] == KindValue {
			out = append(out, gr.Owner[gr.Fwd.To[k]])
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

// heldBy are f's objects by the steps from package variables, made once per question per function.
func (r *run) heldBy(f *fnInfo) *heldObjects {
	c := r.gr.callableOf(f)
	h, ok := r.fw.objects[c]
	if !ok {
		h = r.gr.heldObjectsOf(f)
		r.fw.objects[c] = h
		r.fw.made += h.bytes()
	}
	return h
}

// bytes is what h holds.
func (h *heldObjects) bytes() int64 {
	return capacity.AllocBytes(capacity.SizeOf[heldObjects]()) + listsHeld(h.below) + listsHeld(h.roots) + listsHeld(h.puts) + listsHeld(h.under) +
		mapBytes(h.loaded) + mapBytes(h.stored) + listsHeld(h.copied)
}

// bytes is what vw holds: each of its ways once, with its places and its name.
func (vw *variableWays) bytes() int64 {
	way := capacity.AllocBytes(capacity.SizeOf[heldWay]())
	n := capacity.AllocBytes(capacity.SizeOf[variableWays]()) + mapBytes(vw.byName) + 2*way // start and beyond, where no name has them
	for name, w := range vw.byName {
		n += way + sliceHeld(w.places) + mapBytes(w.next) + capacity.AllocBytes(int64(len(name)))
	}
	return n
}

// heldObjectsOf reads f's object rows and its stores of objects.
func (gr *Graph) heldObjectsOf(f *fnInfo) *heldObjects {
	x := f.x
	h := &heldObjects{below: map[uint32][]heldStep{}, roots: map[uint32][]uint32{}, puts: map[uint32][]uint32{}, under: map[uint32][]uint32{}, loaded: map[uint32]bool{}, stored: map[uint32]bool{}, copied: map[uint32][]heldKey{}}
	members := func(s model.SetID, ok bool) []uint32 {
		if !ok || s == model.SetID(model.NoIndex) || x.Sets.Reason[s] != model.ReasonInvalid {
			return nil
		}
		return cellbind.Members(x, s)
	}
	for i, k := range x.Objects.Kind {
		m := uint32(i)
		if k == model.ObjGlobal {
			if d, ok := gr.globalDecl(f, m); ok {
				h.roots[d] = append(h.roots[d], m)
			}
		}
		if k == model.ObjInterior || k == model.ObjRead {
			by := heldKey{x.Objects.KeyKind[m], x.Objects.Key[m]}
			for _, p := range members(x.Objects.Parent[m], true) {
				h.below[p] = append(h.below[p], heldStep{by: by, to: m, op: uint32(x.Objects.Op[m])})
			}
		}
	}
	for i, k := range f.b.Ops.Kind {
		w := uint32(i)
		if k == model.OpGlobalWrite {
			gr.Fwd.Edges(f.value(w), graphaccess.FamLink, func(e uint32) {
				if ek := gr.Fwd.Kind[e]; ek != model.EdgeVGlobalWrite && ek != model.EdgeVGlobalInit {
					return
				}
				s, ok := cellbind.OriginSet(x, w, 1)
				h.lost = h.lost || ok && x.Sets.Reason[s] != model.ReasonInvalid
				h.puts[gr.Fwd.To[e]] = append(h.puts[gr.Fwd.To[e]], members(s, ok)...)
			})
		}
		if k != model.OpFieldWrite {
			continue
		}
		pr, ok := cellbind.FirstPrev(x, w)
		if !ok {
			continue
		}
		v := cellbind.VarOf(x, x.Prev.Partition[pr])
		stored := members(cellbind.OriginSet(x, w, 2))
		for _, p := range members(cellbind.WriteSet(f.b, x, w)) {
			for _, m := range stored {
				h.below[p] = append(h.below[p], heldStep{by: heldKey{v.Kind, v.Key}, to: m, op: w, stored: true})
			}
		}
	}
	forCellReads(f, func(cr cellRead) {
		v := cellbind.VarOf(x, cr.part)
		if v.Flavor != model.FlavorWhole || gr.fieldBaseOnly(cr.read) {
			return
		}
		by := heldKey{} // the object itself
		if v.Kind != model.PartitionDeref {
			by = heldKey{v.Kind, v.Key}
		}
		for _, o := range members(cr.set, true) {
			h.copied[o] = append(h.copied[o], by)
		}
	})
	for d := range h.roots {
		h.reach(d, h.roots[d])
	}
	var loads []uint32
	for o := range h.under { // no store is reached from yet: these are the objects the variables led to already
		if x.Objects.Kind[o] == model.ObjRead {
			loads = append(loads, o)
		}
	}
	h.each(loads, func(o uint32) { h.loaded[o] = true })
	for d := range h.puts {
		h.reach(d, h.puts[d])
	}
	var stores []uint32
	for _, os := range h.puts {
		stores = append(stores, os...)
	}
	for _, below := range h.below {
		for _, s := range below {
			if s.stored {
				stores = append(stores, s.to)
			}
		}
	}
	h.each(stores, func(o uint32) { h.stored[o] = true })
	for o, ds := range h.under {
		slices.Sort(ds)
		h.under[o] = slices.Compact(ds)
	}
	return h
}

// reach records variable d on every object steps lead to from objects from.
func (h *heldObjects) reach(d uint32, from []uint32) {
	h.each(from, func(o uint32) { h.under[o] = append(h.under[o], d) })
}

// each visits every object steps lead to from objects from, themselves included, once.
func (h *heldObjects) each(from []uint32, visit func(o uint32)) {
	seen := map[uint32]bool{}
	for q := slices.Clone(from); len(q) > 0; {
		o := q[len(q)-1]
		q = q[:len(q)-1]
		if seen[o] {
			continue
		}
		seen[o] = true
		visit(o)
		for _, s := range h.below[o] {
			q = append(q, s.to)
		}
	}
}

// wayStep is way name w one step further.
func wayStep(w string, by heldKey) string {
	return w + string(append([]byte{byte(by.kind)}, by.key[:]...))
}

// compareKeys orders steps by kind, then key.
func compareKeys(a, b heldKey) int {
	return cmp.Or(cmp.Compare(a.kind, b.kind), bytes.Compare(a.key[:], b.key[:]))
}

// waysOf are package variable d's ways, made once per question per variable: from the variable's storage in every
// function reading it, each step leads to the objects it leads to in each of them. Two ways ending on the same objects
// are one, so objects that lead back to one another end. What a function stores itself is no step of its reads: it is
// its own chain's, after its entry.
//
// What bounds the ways is that each is another set of the readers' objects, with or without a copy on it: they are
// finite, and where every object is reached by one chain of members there are no more ways than chains. No polynomial
// bound holds for every program: where members lead back among the same objects, each subset of those objects may be a
// way. So the loop ends with the question's context, and what it built by then is not kept.
func (r *run) waysOf(d uint32) *variableWays {
	if vw, ok := r.fw.ways[d]; ok {
		return vw
	}
	gr := r.gr
	if gr.Flags[d]&FlagGlobal == 0 {
		vw := r.stateWaysOf(d)
		r.fw.ways[d] = vw
		r.fw.made += vw.bytes()
		return vw
	}
	vw := &variableWays{byName: map[string]*heldWay{}}
	r.fw.ways[d] = vw
	gr.globalWrites(d, func(wv uint32, whole bool) {
		vw.addressed = vw.addressed || !whole && !gr.fieldBaseOnly(wv)
	})
	byPlaces := map[string]*heldWay{}
	var queue []*heldWay
	wayTo := func(name string, places []heldPlace, copied bool) *heldWay {
		for _, p := range places {
			copied = copied || slices.Contains(r.heldBy(gr.fns[p.fn]).copied[p.obj], heldKey{})
		}
		slices.SortFunc(places, func(a, b heldPlace) int { return cmp.Or(cmp.Compare(a.fn, b.fn), cmp.Compare(a.obj, b.obj)) })
		places = slices.Compact(places)
		text := make([]byte, 0, 8*len(places)+1)
		if copied {
			text = append(text, 1)
		}
		for _, p := range places {
			text = binary.BigEndian.AppendUint32(binary.BigEndian.AppendUint32(text, p.fn), p.obj)
		}
		w, ok := byPlaces[string(text)]
		if !ok {
			w = &heldWay{name: name, places: places, next: map[heldKey]*heldWay{}, copied: copied}
			byPlaces[string(text)], vw.byName[name] = w, w
			queue = append(queue, w)
		}
		return w
	}
	var roots []heldPlace
	for _, c := range gr.variableReaders(d) {
		g := gr.fns[c]
		if g == nil || g.absent {
			vw.unread = true
			continue
		}
		for _, o := range r.heldBy(g).roots[d] {
			roots = append(roots, heldPlace{c, o})
		}
	}
	vw.start = wayTo("", roots, false)
	vw.beyond = &heldWay{copied: true}
	for len(queue) > 0 {
		if r.ended() {
			delete(r.fw.ways, d)
			return vw
		}
		w := queue[0]
		queue = queue[1:]
		to, copied := map[heldKey][]heldPlace{}, map[heldKey]bool{}
		for _, p := range w.places {
			for _, by := range r.heldBy(gr.fns[p.fn]).copied[p.obj] {
				if by != (heldKey{}) {
					copied[by] = true
				}
			}
			for _, s := range r.heldBy(gr.fns[p.fn]).below[p.obj] {
				if !s.stored {
					to[s.by] = append(to[s.by], heldPlace{p.fn, s.to})
				}
			}
		}
		for by := range copied {
			to[by] = append(to[by], nil...) // a way of its own also where only copies lead there
		}
		for _, by := range slices.SortedFunc(maps.Keys(to), compareKeys) {
			w.next[by] = wayTo(wayStep(w.name, by), to[by], w.copied || copied[by])
		}
	}
	r.fw.made += vw.bytes()
	return vw
}

// ended reports whether the question's context has ended; the run then fails with the context's error.
func (r *run) ended() bool {
	if r.ctx == nil {
		return false
	}
	err := r.ctx.Err()
	if err != nil {
		r.fail(err)
	}
	return err != nil
}

// stopsOf are, per object of f a package variable leads to, its stops: the variables and the ways of their readers f's
// own steps from the variable are, a store of f included. Made once per question per function.
func (r *run) stopsOf(f *fnInfo) map[uint32][]heldStop {
	c := r.gr.callableOf(f)
	if out, ok := r.fw.stops[c]; ok {
		return out
	}
	h := r.heldBy(f)
	type at struct {
		obj uint32
		heldStop
	}
	out := map[uint32][]heldStop{}
	seen := map[at]bool{}
	var queue []at
	push := func(a at) {
		if !seen[a] {
			seen[a] = true
			out[a.obj] = append(out[a.obj], a.heldStop)
			queue = append(queue, a)
		}
	}
	for _, d := range slices.Sorted(maps.Keys(h.roots)) {
		for _, o := range h.roots[d] {
			push(at{o, heldStop{decl: d, way: r.waysOf(d).start}})
		}
	}
	for _, d := range slices.Sorted(maps.Keys(h.puts)) {
		start := r.waysOf(d).start
		next := start.next
		for _, o := range h.puts[d] {
			if r.inPlace(f, o, start) {
				push(at{o, heldStop{decl: d, way: start, stored: true}}) // the variable's own storage holds the members
			}
		}
		for _, by := range slices.SortedFunc(maps.Keys(next), compareKeys) {
			if by.kind != model.PartitionDeref {
				continue
			}
			for _, o := range h.puts[d] {
				push(at{o, heldStop{decl: d, way: next[by], stored: true}})
			}
		}
	}
	for len(queue) > 0 {
		if r.ended() {
			return out
		}
		a := queue[0]
		queue = queue[1:]
		for _, s := range h.below[a.obj] {
			w := a.way.next[s.by]
			if w == nil && a.way.copied {
				w = r.waysOf(a.decl).beyond
			}
			if w != nil {
				push(at{s.to, heldStop{decl: a.decl, way: w, stored: a.stored || s.stored}})
			}
		}
	}
	if r.ended() {
		return out // its variables' ways may be cut
	}
	r.fw.stops[c] = out
	r.fw.made += listsHeld(out)
	return out
}

// inPlace reports whether object o of f, stored in the package variable at way start, is what the variable's storage
// itself is, a copy of an aggregate, and not what it points at: they are of one type.
func (r *run) inPlace(f *fnInfo, o uint32, start *heldWay) bool {
	return slices.ContainsFunc(start.places, func(p heldPlace) bool {
		y := r.gr.fns[p.fn].x
		return f.x.Objects.TypeWhy[o] == model.ReasonInvalid && y.Objects.TypeWhy[p.obj] == model.ReasonInvalid && f.x.Objects.Type[o] == y.Objects.Type[p.obj]
	})
}

// eachGlobalReads takes fact f's made FamCellWrites edges read in: from a memory node whose cell is of an object a
// package variable holds to the variable, and from the variable to the entry nodes of the functions reading it there.
func (r *run) eachGlobalReads(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	if fam == FamCellWrites && dir == In && (r.gr.Kinds[f.node] == KindMemory || r.atVariable(f.read, f.node)) {
		for _, k := range r.forwardSteps(f, fam) {
			take(&r.fw.adj, k)
		}
	}
}

// fieldBaseOnly reports whether value rv is used only as the base of field accesses (a package variable read to
// reach one of its fields, never copied whole).
func (gr *Graph) fieldBaseOnly(rv uint32) bool {
	only := true
	gr.Fwd.Edges(rv, graphaccess.FamDefUse, func(uint32) { only = false })
	gr.Fwd.Edges(rv, graphaccess.FamOperand, func(k uint32) {
		if model.OperandRole(gr.Fwd.Aux[k]) != model.RoleBase {
			only = false
			return
		}
		u := gr.Fwd.To[k]
		g := gr.fns[gr.Owner[u]]
		if g == nil || g.absent || gr.Kinds[u] != KindValue {
			only = false
			return
		}
		if k := g.b.Ops.Kind[gr.Local(u)]; k != model.OpFieldRead && k != model.OpFieldWrite {
			only = false
		}
	})
	return only
}
