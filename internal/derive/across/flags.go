package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// raise raises the flags op i's evaluation implies: every operand other code receives is exposed (calls.go
// exposes), so is every local a closure captures, from this op when it is exactly one object created here
// (exposeSet), and a copy of an aggregate handed over copies its objects (exposeCopy); a value written into an object
// that is ever given, exposed or copied is exposed throughout (an aggregate copied onto itself, a parameter's
// storage, is not), and so is one written into an object whose storage a call ends (endStorage: a scope-end drop is
// handed what the storage holds), except an aggregate written in place, which is a copy: its objects are copied; an
// aggregate written whole from a given object or from a value that is no place makes its object given.
func (a *fn) raise(i int, xs []access) {
	o := a.org
	for _, x := range a.exposes(i) {
		a.w.Add(1)
		if a.givenCopy(i, x) {
			a.exposeCopy(a.of(x))
			continue
		}
		a.exposeSet(a.of(x))
	}
	if a.b.Ops.Kind[i] == model.OpClosure {
		for n, l := range a.extra(i) {
			a.w.Add(1)
			a.exposeSet(a.capturedSet(i, n, model.LocalIx(l)))
		}
	}
	if a.b.Ops.Kind[i] == model.OpConvert && model.ConvertKind(a.b.Ops.Sub[i]) == model.ConvertReinterpret {
		// a reinterpretation's value has open origins (converted): whatever it reaches is no longer tracked, so the
		// objects its operand names are exposed throughout (an address cast to an integer and stored, then written
		// through by a callee, was a cell no call could write)
		a.exposeThroughout(a.of(a.b.Ops.A[i]))
	}
	if a.b.Ops.Kind[i] == model.OpConvert && model.ConvertKind(a.b.Ops.Sub[i]) == model.ConvertToInterface &&
		a.inPlace(a.typeOf(a.b.Ops.A[i])) && a.hasFlag(a.of(model.Operand(i)), model.ObjExposed|model.ObjCopied) {
		a.exposeCopy(a.of(a.b.Ops.A[i])) // the box holds a copy of the aggregate: whoever has the box has what its cells point to
	}
	if a.b.Ops.Kind[i] == model.OpCall && a.b.Ops.Flags[i]&model.OpStorageEnd != 0 {
		for _, x := range a.extra(i) {
			a.w.Add(1)
			a.endStorage(a.of(x))
		}
	}
	if kept := a.keeps[i]; kept != nil {
		for s := range kept.writes {
			a.w.Add(1)
			a.givenBack(a.of(a.operand(i, s)))
		}
	}
	for xi, x := range xs {
		a.w.Add(1)
		if !x.write {
			continue
		}
		target, v := a.baseSet(x), o.xv[i][xi]
		a.givenBack(target) // what is written through a library's result may be the operand it holds (heldGiven)
		if a.inPlace(x.cell) {
			target = a.cellObject(x, target)
			if v == emptySet || a.hasFlag(v, model.ObjGiven) {
				a.mark(target, model.ObjGiven)
			}
		}
		if v != target && a.hasFlag(target, model.ObjGiven|model.ObjExposed|model.ObjCopied|objEnded) {
			if a.inPlace(x.cell) {
				a.exposeCopy(v) // an aggregate stored in place is a copy: what its cells point to is handed on
			} else {
				a.exposeThroughout(v)
			}
		}
	}
}

// endStorage marks the objects of set s ended (objEnded), and the parents of its interior members (a field's
// storage ends with its object's).
func (a *fn) endStorage(s setID) {
	o := a.org
	a.mark(s, objEnded)
	if _, open := o.ss.isOpen(s); open {
		return
	}
	for _, m := range a.interiors(o.ss.root[s]) {
		a.w.Add(1)
		a.endStorage(o.os.rows[m].base)
	}
}

// hasFlag reports whether some member of set s has one of flags f.
func (a *fn) hasFlag(s setID, f model.ObjectFlags) bool { return a.anyFlag(a.org.ss.root[s], f) }

// anyFlag reports whether some object below trie node n has one of flags f, memoised per node and mask. Flags only
// grow, so a true answer stays; a false one is kept until one of its objects gains a flag of the mask: each node
// with a false answer is watched by the false branches above it, and raiseFlag turns the answers above the object's
// leaf true (flagRaised). A raise so costs the answers it changes, never every false answer of the function.
func (a *fn) anyFlag(n trieID, f model.ObjectFlags) bool {
	o := a.org
	if n == 0 {
		return false
	}
	k := flagMemo{n: n, f: f}
	if h, ok := o.has[k]; ok {
		return h
	}
	a.w.Add(1)
	x := o.ss.t.nodes[n]
	var h bool
	if x.kind == trieLeaf {
		h = o.os.rows[x.key].flags&f != 0
		if _, known := o.masks[f]; !known {
			o.masks[f] = struct{}{}
			o.maskList = append(o.maskList, f)
		}
	} else if h = a.anyFlag(x.l, f) || a.anyFlag(x.r, f); !h {
		l, r := flagMemo{n: x.l, f: f}, flagMemo{n: x.r, f: f}
		o.watch[l], o.watch[r] = append(o.watch[l], n), append(o.watch[r], n)
	}
	o.has[k] = h
	return h
}

// flagRaised turns true the false answers that object obj's gained flags change: its leaf's, per mask asked that
// holds a gained flag, and the watching branches' above it.
func (a *fn) flagRaised(obj uint32, gained model.ObjectFlags) {
	o := a.org
	leaf, ok := o.ss.t.byNode[trieNode{kind: trieLeaf, key: uint64(obj)}]
	if !ok {
		return
	}
	for _, f := range o.maskList {
		a.w.Add(1)
		if f&gained != 0 {
			a.flip(flagMemo{n: leaf, f: f})
		}
	}
}

// flip turns a false answer true, and the answers of the branches watching it.
func (a *fn) flip(k flagMemo) {
	o := a.org
	if h, ok := o.has[k]; !ok || h {
		return
	}
	o.has[k] = true
	up := o.watch[k]
	delete(o.watch, k)
	for _, p := range up {
		a.w.Add(1)
		a.flip(flagMemo{n: p, f: k.f})
	}
}

// mark raises flag f on every member of set s; a trie node whose members all have it is visited once.
func (a *fn) mark(s setID, f model.ObjectFlags) { a.markNode(a.org.ss.root[s], f) }

func (a *fn) markNode(n trieID, f model.ObjectFlags) {
	o := a.org
	k := flagMemo{n: n, f: f}
	if n == 0 || o.marked[k] {
		return
	}
	a.w.Add(1)
	x := o.ss.t.nodes[n]
	if x.kind == trieLeaf {
		a.raiseFlag(uint32(x.key), f)
	} else {
		a.markNode(x.l, f)
		a.markNode(x.r, f)
	}
	o.marked[k] = true
}

func (a *fn) raiseFlag(obj uint32, f model.ObjectFlags) {
	o := a.org
	if r := &o.os.rows[obj]; r.flags&f != f {
		gained := f &^ r.flags
		r.flags |= f
		o.epoch++
		a.flagRaised(obj, gained)
		if gained&(model.ObjExposed|model.ObjCopied) != 0 && r.kind == model.ObjRead {
			a.givenBack(r.base) // what was read out of its base is given away
		}
	}
}

// namesState reports whether trie node n holds an object read from state or an interior object, memoised per node
// (an object's kind never changes): a set many reads share is walked once, not once per read.
func (a *fn) namesState(n trieID) bool {
	if n == 0 {
		return false
	}
	if has, ok := a.state[n]; ok {
		return has
	}
	a.w.Add(1)
	var has bool
	switch x := a.org.ss.t.nodes[n]; x.kind {
	case trieLeaf:
		k := a.org.os.rows[x.key].kind
		has = k == model.ObjRead || k == model.ObjInterior
	case trieBranch:
		has = a.namesState(x.l) || a.namesState(x.r)
	case trieEmpty:
	}
	a.state[n] = has
	return has
}
