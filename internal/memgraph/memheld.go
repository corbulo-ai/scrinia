package memgraph

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A written object another object holds ({ db: { port } }) is handed back to a caller by the object holding it. The
// caller has no name for the written object there: it has the call's result, and the objects it reads out of it, each
// with the member it is read by. So the written cell goes to the caller as a held cell (cellHeld): the result, and the
// members from it to the written object (cellKey.way). It stands at the call and moves by its own steps alone: one member
// further to each object the caller reads by it, a written cell again at the last; on to the caller's own callers where
// it returns the result, or holds it in what it returns, the members then the longer; and to the package variables the
// result is stored in. Which object a read is of is stored, so a member the caller has replaced is not read as this one.
//
// The members are all the ways there are, as one graph (holdWays). A way ends: one that would enter a member of a type
// already on it is a break (a list's node that holds a node), so a way has at most as many members as there are types,
// whatever the program builds.

// holdStep is one member of a held cell's way: the step, and the type it is a member of (the member itself where the
// type is not known: then no member is entered twice).
type holdStep struct {
	by     heldKey
	holder model.KeyHash
	put    bool // the function the way is of put the object there: none its caller stored or read there before is it
}

var holdStepBytes = len(holdText(holdStep{}))

// holdText is step s in a way.
func holdText(s holdStep) string {
	put := "-"
	if s.put {
		put = "+"
	}
	return wayStep("", s.by) + string(s.holder[:]) + put
}

// holdStepOf is the step text names (holdText).
func holdStepOf(text string) (s holdStep) {
	k := len(wayStep("", heldKey{}))
	s.by.kind = model.PartitionKind(text[0])
	copy(s.by.key[:], text[1:k])
	copy(s.holder[:], text[k:holdStepBytes-1])
	s.put = text[holdStepBytes-1] == '+'
	return s
}

// heldBelow is how an object of a function is held by the object root, which the function returns or was given.
type heldBelow struct {
	root uint32
	ways *holdWays
}

// holdings are, per object of a function, how it is held, and whether there are ways not among them: one through an
// element, or one that enters a type twice. Each object's are made on first need, from the objects above it alone.
type holdings struct {
	above map[uint32][]heldAbove
	roots map[uint32]bool
	of    map[uint32][]heldBelow
	short map[uint32]bool
}

// heldAbove is one step to an object, from the object holding it.
type heldAbove struct {
	from uint32
	step heldStep
}

// detailHeldHanded is the detail of the break where a caller hands on the object holding the value.
const detailHeldHanded = "the object holding the value is handed to a call: what is read of it there is not followed"

// detailHeldAssigned is the detail of the break where the holding object is copied into a variable assigned again.
const detailHeldAssigned = "the object holding the value is copied into a variable assigned more than once: what is read of it there is not followed"

// notHeld reports whether step s of f, standing at memory node n, leads to an object that is not what step by leads to
// there: one the function stores in the member after n only, or, where by's function put the object there, one it
// stored or read there before n.
func (r *run) notHeld(f *fnInfo, n uint32, s heldStep, by holdStep) bool {
	at := f.keys[n-f.off[2]]
	before := at.kind == model.MemDef && s.op < at.ref
	if r.gr.onCycle(f, s.op) && at.kind == model.MemDef {
		return false // before and after
	}
	if s.stored {
		return !before || by.put
	}
	return before && by.put && f.x.Objects.Kind[s.to] == model.ObjRead
}

// holdingsOf are how object o of f is held (holdings), made once per question per object.
func (r *run) holdingsOf(f *fnInfo, o uint32) (held []heldBelow, whole bool) {
	c := r.gr.callableOf(f)
	x := f.x
	h, ok := r.fw.holdings[c]
	if !ok {
		h = &holdings{above: map[uint32][]heldAbove{}, roots: map[uint32]bool{}, of: map[uint32][]heldBelow{}, short: map[uint32]bool{}}
		r.fw.holdings[c] = h
		below := r.heldBy(f).below
		for _, p := range slices.Sorted(maps.Keys(below)) { // the order decides which ways of a cycle are found (from)
			for _, s := range below[p] {
				h.above[s.to] = append(h.above[s.to], heldAbove{p, s})
			}
		}
		for m, k := range x.Objects.Kind {
			if k == model.ObjParam || len(r.returnedIn(f, uint32(m))) > 0 {
				h.roots[uint32(m)] = true
			}
		}
		r.fw.made += capacity.AllocBytes(capacity.SizeOf[holdings]()) + listsHeld(h.above) + mapBytes(h.roots)
	}
	if held, ok := h.of[o]; ok {
		return held, !h.short[o]
	}
	was := mapBytes(h.of) + mapBytes(h.short)
	if len(h.of) == 0 {
		was = 0 // the maps themselves are charged with their first object
	}
	t := r.fw.holds
	below := map[uint32][]heldStep{} // the steps that lead to o, by the object they start at
	seen := map[uint32]bool{o: true}
	for queue := []uint32{o}; len(queue) > 0; {
		q := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, a := range h.above[q] {
			below[a.from] = append(below[a.from], a.step)
			if !seen[a.from] {
				seen[a.from] = true
				queue = append(queue, a.from)
			}
		}
	}
	if len(below[o]) > 0 {
		h.short[o] = true // o leads back to itself
	}
	// done keeps an object's ways once found. Those of an object on a cycle may lack one that enters the cycle elsewhere
	// (every way of a cycle is a choice of exponentially many): the step left out has marked o short, whichever root's
	// ways it was left out of, so no answer built on kept ways reads as whole.
	done, on := map[uint32]*holdWays{o: t.written()}, map[uint32]bool{}
	var from func(p uint32) *holdWays
	from = func(p uint32) *holdWays {
		if w, ok := done[p]; ok {
			return w
		}
		on[p] = true
		steps := map[string]*holdWays{}
		for _, s := range below[p] {
			if s.by.kind != model.PartitionField && s.by.kind != model.PartitionDeref || on[s.to] {
				h.short[o] = true
				continue
			}
			step := holdStep{by: s.by, holder: s.by.key, put: s.stored}
			if x.Objects.TypeWhy[p] == model.ReasonInvalid && x.Objects.Type[p] != (model.KeyHash{}) {
				step.holder = x.Objects.Type[p]
			}
			w := from(s.to)
			if w == nil {
				continue
			}
			if w.types[step.holder] {
				h.short[o] = true
				continue
			}
			k := holdText(step)
			steps[k] = t.join(steps[k], w)
		}
		on[p] = false
		done[p] = t.of(false, steps)
		return done[p]
	}
	held = []heldBelow{}
	for _, root := range slices.Sorted(maps.Keys(below)) {
		if h.roots[root] && root != o {
			if w := from(root); w != nil {
				held = append(held, heldBelow{root, w})
			}
		}
	}
	h.of[o] = held
	r.fw.made += mapBytes(h.of) + mapBytes(h.short) - was + sliceHeld(held)
	return held, !h.short[o]
}

// returnedIn are the result slots of f whose returned value may be object o.
func (r *run) returnedIn(f *fnInfo, o uint32) map[uint32]bool {
	c := r.gr.callableOf(f)
	by, ok := r.fw.returned[c]
	if !ok {
		by = map[uint32]map[uint32]bool{}
		for k, s := range f.x.Returns.Set {
			if s == model.SetID(model.NoIndex) || f.x.Sets.Reason[s] != model.ReasonInvalid {
				continue
			}
			for _, m := range cellbind.Members(f.x, s) {
				if by[m] == nil {
					by[m] = map[uint32]bool{}
				}
				by[m][f.x.Returns.Slot[k]] = true
			}
		}
		r.fw.returned[c] = by
		r.fw.made += mapBytes(by)
		for _, slots := range by {
			r.fw.made += mapBytes(slots)
		}
	}
	return by[o]
}

// isHeldCell reports whether id carries a held cell.
func (gr *Graph) isHeldCell(id uint32) bool {
	c, ok := gr.cellAt(id)
	return ok && c.role == cellHeld
}

// setLess is the objects of a set but those gone (cellKey.gone).
type setLess struct {
	set  model.SetID
	gone string
	ok   bool
}

// oneObject names object o of f alone, as a cell does: a stored set and what of it is gone, the set the smallest that
// holds o; false where no known set holds it: no op of f's reaches it.
func (r *run) oneObject(f *fnInfo, o uint32) (model.SetID, string, bool) {
	if s, ok := cellbind.SingleSet(f.x, o); ok {
		return s, "", true
	}
	k := [2]uint32{r.gr.callableOf(f), o}
	b, ok := r.fw.single[k]
	if !ok {
		var rest []uint32
		for s := range f.x.Sets.Root {
			if f.x.Sets.Reason[s] != model.ReasonInvalid {
				continue
			}
			if ms := cellbind.Members(f.x, model.SetID(s)); slices.Contains(ms, o) && (!b.ok || len(ms) < len(rest)) {
				b.set, b.ok, rest = model.SetID(s), true, ms
			}
		}
		for _, m := range rest {
			if m != o {
				b.gone = goneAdd(b.gone, m)
			}
		}
		r.fw.single[k] = b
		r.fw.made += capacity.AllocBytes(int64(len(b.gone)))
	}
	return b.set, b.gone, b.ok
}

// heldAt is the held cell carried id is at memory node n, with the objects it stands on.
func (r *run) heldAt(id, n uint32) (cellKey, []uint32, bool) {
	c, ok := r.gr.cellAt(id)
	if !ok || c.role != cellHeld || r.gr.Kinds[n] != KindMemory || r.gr.Owner[n] != c.owner {
		return cellKey{}, nil, false
	}
	return c, slices.DeleteFunc(cellbind.Members(r.gr.fns[c.owner].x, c.set), func(o uint32) bool { return goneHas(c.gone, o) }), true
}

// leaving is a cell left at a function's exit: the cell its callers have, of objects objs, returned in slots.
type leaving struct {
	cell  cellKey
	objs  []uint32
	slots map[uint32]bool
}

// heldOut are the cells objects os of f, holding cell c, leave by the objects that hold them; whole is false where some
// way they are held by is not among them.
func (r *run) heldOut(f *fnInfo, c cellKey, os []uint32) (out []leaving, whole bool) {
	t := r.fw.holds
	rest := t.written()
	if c.role == cellHeld {
		rest = t.read(c.way)
	}
	whole = true
	for _, o := range os {
		held, all := r.heldAfter(f, c, o, rest)
		whole = whole && all
		for _, e := range held {
			cell := c
			cell.role, cell.gone, cell.hidden, cell.way = cellHeld, "", false, t.textOf(e.ways)
			out = append(out, leaving{cell, []uint32{e.root}, r.returnedIn(f, e.root)})
		}
	}
	return out, whole
}

// assigns reports whether an op of kind k gives a local variable a value.
func assigns(k model.OpKind) bool { return k == model.OpDefine || k == model.OpAssign }

// heldEnters adds the steps of the held cell carried id at memory node n into the callees of the calls after it that are
// handed the object: to each callee's entry, standing on its parameter's object. A call whose callees are not all
// known, or an op that is no call (a closure's capture), is a break.
func (r *run) heldEnters(n, id uint32, add func(to, site, cell uint32)) {
	c, os, ok := r.heldAt(id, n)
	if !ok {
		return
	}
	gr := r.gr
	f := gr.fns[c.owner]
	at := f.keys[n-f.off[2]]
	for _, o := range os {
		for _, h := range gr.carriedOf(f).handed[o] {
			if assigns(f.b.Ops.Kind[h.op]) {
				continue // a variable of the function (heldInto)
			}
			if at.kind == model.MemDef && (h.op == at.ref || h.op < at.ref && !gr.onCycle(f, h.op)) {
				continue // the call that gave the object, or one before it
			}
			site := f.value(h.op)
			_, gap := gapReason(f.x, h.op)
			entered := false
			if f.b.Ops.Kind[h.op] == model.OpCall && !gap && gr.Flags[site]&(FlagOpenDispatch|FlagIndirect) == 0 {
				gr.bindCallees(site, func(called callee) {
					g := called.f
					pm, ok := called.param(int(h.slot))
					if !ok {
						return
					}
					to, entry := g.mem[memKey{model.MemEntry, cellbind.EntryNode.Ref, cellbind.OtherCodeVar(g.x)}]
					if !entry {
						entered = r.heldReadBelow(g, pm, c, site, add)
						return
					}
					set, gone, ok := r.oneObject(g, pm)
					if !ok {
						return
					}
					cell := c
					cell.owner, cell.set, cell.gone, cell.hidden = gr.callableOf(g), set, gone, false
					add(g.off[2]+to, site, gr.cellOf(cell))
					entered = true
				})
			}
			if !entered {
				r.addForwardBreak(n, id, forwardBreak{reason: model.ReasonNotBuilt, detail: detailHeldHanded, at: site})
			}
		}
	}
}

// heldReadBelow adds the pushes of held cell c, bound to object pm of callee g that runs no other code, straight to the
// entry of each object g reads by c's members: there is no node of g's for the holding object to stand on. It reports
// false where g hands an object on the way back, copies it, or writes the member.
func (r *run) heldReadBelow(g *fnInfo, pm uint32, c cellKey, site uint32, add func(to, site, cell uint32)) bool {
	type at struct {
		obj  uint32
		ways *holdWays
	}
	below := r.heldBy(g).below
	cell := c
	cell.role, cell.way, cell.hidden = cellWritten, "", false
	start := at{pm, r.fw.holds.read(c.way)}
	seen := map[at]bool{start: true}
	for queue := []at{start}; len(queue) > 0; {
		a := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		if a.ways.end {
			r.entryCells(g, a.obj, cell, cellbind.Binding{Kind: cellbind.BindSame}, site, add)
		}
		if len(a.ways.steps) == 0 {
			continue
		}
		if len(r.returnedIn(g, a.obj)) > 0 || len(r.copiesOf(r.gr.callableOf(g), []uint32{a.obj})) > 0 {
			return false
		}
		for _, e := range a.ways.steps {
			for _, s := range below[a.obj] {
				if n := (at{s.to, e.to}); s.by == e.step.by && !s.stored && !seen[n] { // one g stores there is not the caller's
					seen[n] = true
					queue = append(queue, n)
				}
			}
		}
	}
	return true
}

// heldInto adds the steps of the held cell carried id at memory node n one member further: to every object its function
// reads by that member, or stored there before; and the step onto a variable the object is copied into. It breaks where
// the variable is assigned again, and where the function copies the object's members.
func (r *run) heldInto(n, id uint32, add func(to, site, cell uint32)) {
	c, os, ok := r.heldAt(id, n)
	if !ok {
		return
	}
	gr := r.gr
	f := gr.fns[c.owner]
	ways := r.fw.holds.read(c.way)
	h := r.heldBy(f)
	for _, o := range os {
		for _, s := range h.below[o] {
			for _, e := range ways.steps {
				if s.by != e.step.by || r.notHeld(f, n, s, e.step) {
					continue
				}
				set, gone, ok := r.oneObject(f, s.to)
				if !ok {
					r.forwardBreak(n, id, model.ReasonNotBuilt, detailHeldMember)
					continue
				}
				to := c
				to.set, to.gone, to.hidden = set, gone, false
				if rest := r.fw.holds.below(e.to); rest != nil {
					to.way = r.fw.holds.textOf(rest)
					add(n, 0, gr.cellOf(to))
				}
				if !e.to.end {
					continue
				}
				to.role, to.way = cellWritten, ""
				if f.keys[n-f.off[2]].kind == model.MemEntry { // at a callee's entry each variable of the member starts apart
					r.entryCells(f, s.to, to, cellbind.Binding{Kind: cellbind.BindSame}, 0, add)
					continue
				}
				add(n, 0, gr.cellOf(to))
			}
		}
	}
	for _, o := range os {
		for _, h := range gr.carriedOf(f).handed[o] {
			if !assigns(f.b.Ops.Kind[h.op]) || h.slot != 1 {
				continue
			}
			set, ok := cellbind.OriginSet(f.x, h.op, 0)
			if !ok || gr.carriedOf(f).assigned[set] != 1 {
				r.forwardBreak(n, id, model.ReasonNotBuilt, detailHeldAssigned)
				continue
			}
			to := c
			to.set, to.gone, to.hidden = set, "", false
			add(n, 0, gr.cellOf(to))
		}
	}
	for _, cp := range r.copiesOf(c.owner, os) {
		r.addForwardBreak(n, id, forwardBreak{reason: model.ReasonNotBuilt, detail: detailMembersCopied, at: f.value(cp.op)})
	}
}

// heldStored adds the steps of the held cell carried id at memory node n to the package variables its function stores the
// object in: to each way of the variable's readers that goes on by the cell's members.
func (r *run) heldStored(n, id uint32, add func(to, site, cell uint32)) {
	c, os, ok := r.heldAt(id, n)
	if !ok {
		return
	}
	if c.lib == 0 && besideMember(c.v) {
		return // the member's own variable goes there (heldReads)
	}
	gr := r.gr
	f := gr.fns[c.owner]
	h := r.heldBy(f)
	if h.lost {
		r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldLost)
	}
	for _, o := range os {
		for _, d := range h.under[o] {
			if vw := r.waysOf(d); vw.addressed {
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldAddress)
			} else if vw.unread {
				r.forwardBreak(n, id, model.ReasonNotBuilt, detailGlobalReads)
			}
		}
		for _, s := range r.stopsOf(f)[o] {
			if !s.stored {
				continue
			}
			type at struct {
				ways *holdWays
				to   *heldWay
			}
			start := at{r.fw.holds.read(c.way), s.way}
			seen := map[at]bool{start: true}
			copied := s.way.copied
			for queue := []at{start}; len(queue) > 0; {
				a := queue[len(queue)-1]
				queue = queue[:len(queue)-1]
				if a.ways.end && len(a.to.places) > 0 {
					add(s.decl, 0, gr.cellOf(cellKey{owner: s.decl, v: c.v, role: cellVariable, lib: c.lib, libFn: c.libFn, path: c.path, way: a.to.name}))
				}
				for _, e := range a.ways.steps {
					w := a.to.next[e.step.by]
					if n := (at{e.to, w}); w != nil && !seen[n] {
						copied = copied || w.copied
						seen[n] = true
						queue = append(queue, n)
					}
				}
			}
			if copied {
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHeldElsewhere)
			}
		}
	}
}
