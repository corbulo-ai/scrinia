package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The hand-overs of one given object. E_given stands for every object a caller
// or a callee gave together, because two of them may be one run-time object. A reader that knows better (a callee's
// rows say its result is an object it made and kept from other code) needs the object's own hand-overs: an object
// given here (a parameter, a capture, a call's result) has a variable of its own, defined by each op handing on a
// set whose only given object it is (itself, or an interior object below it) and by each write storing such a
// value. A given object handed on or stored among several is handed on throughout. Hops.Given says of a read whether
// E_given alone exposes its base (GivenOthers): no op before the read handed on or stored the base's own object.

// ownRoot says which given objects (a parameter, a capture, a call's result) the objects below a trie node are or
// are inside: none, one (obj) or several; other: some object below it is reached by other code without a hand-over
// (read from state, a package variable, an Open parent).
type ownRoot struct {
	n     uint8 // 0, 1, or 2 for several
	obj   uint32
	other bool
}

// ownMemo holds ownRootNode's answers for one solve's sets: trie nodes and object rows are numbered per solve, so
// the memo of the solve exposure was computed from is never read for the recorded one.
type ownMemo map[trieID]ownRoot

// ownRootOf is set s's ownRoot.
func (a *fn) ownRootOf(s setID, memo ownMemo) ownRoot {
	if _, open := a.org.ss.isOpen(s); open {
		return ownRoot{other: true}
	}
	return a.ownRootNode(a.org.ss.root[s], memo)
}

// ownRootNode is the ownRoot of the objects below trie node n, memoised per node: an interior object's is its
// parents' (which may hold it: cycles.go), a branch's the union of its sides'.
func (a *fn) ownRootNode(n trieID, memo ownMemo) ownRoot {
	o := a.org
	if n == 0 {
		return ownRoot{}
	}
	if r, ok := memo[n]; ok {
		return r
	}
	a.w.Add(1)
	out, final := decideOnce(&a.ownPath, n, ownRoot{}, func() ownRoot {
		var out ownRoot
		switch x := o.ss.t.nodes[n]; x.kind {
		case trieLeaf:
			switch r := o.os.rows[x.key]; {
			case r.kind == model.ObjParam || r.kind == model.ObjCapture || r.kind == model.ObjResult:
				out = ownRoot{n: 1, obj: uint32(x.key)}
			case r.kind == model.ObjInterior:
				out = a.ownRootOf(r.base, memo)
			case exposable(r.kind) || r.kind == model.ObjFunction || r.kind == model.ObjUnbound:
			default:
				out.other = true
			}
		case trieBranch:
			l, r := a.ownRootNode(x.l, memo), a.ownRootNode(x.r, memo)
			out = ownRoot{n: l.n, obj: l.obj, other: l.other || r.other}
			switch {
			case l.n == 0:
				out.n, out.obj = r.n, r.obj
			case r.n == 2 || r.n == 1 && (l.n == 2 || l.obj != r.obj):
				out.n = 2
			}
		case trieEmpty:
		}
		return out
	})
	if final {
		memo[n] = out
	}
	return out
}

// handedThrough marks every given object the objects below trie node n are or are inside as handed on
// throughout; each node is walked once.
func (a *fn) handedThrough(n trieID, e *exposure) {
	o := a.org
	if n == 0 || e.down[n] {
		return
	}
	e.down[n] = true
	a.w.Add(1)
	switch x := o.ss.t.nodes[n]; x.kind {
	case trieLeaf:
		switch r := o.os.rows[x.key]; r.kind {
		case model.ObjParam, model.ObjCapture, model.ObjResult:
			e.through[objKey{kind: r.kind, op: r.op}] = true
		case model.ObjInterior:
			if _, open := o.ss.isOpen(r.base); !open {
				a.handedThrough(o.ss.root[r.base], e)
			}
		case model.ObjInvalid, model.ObjAlloc, model.ObjStorage, model.ObjClosure, model.ObjFunction, model.ObjGlobal, model.ObjRead, model.ObjBound, model.ObjUnbound:
		}
	case trieBranch:
		a.handedThrough(x.l, e)
		a.handedThrough(x.r, e)
	case trieEmpty:
	}
}

// handsOwn records that op i hands on set s for the given objects it holds: the one given object's own variable
// is defined at i; several are handed on throughout.
func (a *fn) handsOwn(i int, s setID, e *exposure, defs map[int][]int) {
	r := a.ownRootOf(s, e.own)
	if r.n != 1 {
		if _, open := a.org.ss.isOpen(s); r.n > 1 && !open {
			a.handedThrough(a.org.ss.root[s], e)
		}
		return
	}
	ob := a.org.os.rows[r.obj]
	k := objKey{kind: ob.kind, op: ob.op}
	v, ok := e.vars[k]
	if !ok {
		v = len(e.vars)
		e.vars[k] = v
	}
	defs[i] = append(defs[i], v)
}

// storesOwn records every live write storing a value as a hand-over of the given objects the value holds: whoever
// reads the written object reaches them.
func (a *fn) storesOwn(e *exposure, defs map[int][]int) {
	o := a.org
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			if a.live[i] && x.write {
				a.handsOwn(i, o.xv[i][xi], e, defs)
			}
		}
	}
}

// ownVar is the own variable of the one given object set s's members are or are inside (by memo, the solve's);
// -1 when there is none or no op hands it on.
func (a *fn) ownVar(s setID, e *exposure, memo ownMemo) int {
	r := a.ownRootOf(s, memo)
	if r.n != 1 || r.other {
		return -1
	}
	ob := a.org.os.rows[r.obj]
	if v, ok := e.vars[objKey{kind: ob.kind, op: ob.op}]; ok {
		return v
	}
	return -1
}

// givenAt is the Given value of a read's OtherCode row at op i with base set s: GivenOnly when the base is exposed
// only because it was given and no op handed a given object on before; GivenOthers when ops did, but none handed on
// or stored the base's own object (one given object, not handed on throughout, no definition of its own variable
// reaching the read); 0 otherwise.
func (a *fn) givenAt(i uint32, s setID) uint8 {
	switch a.before(i, s, true) {
	case model.ExposureGiven:
		return model.GivenOnly
	case model.ExposureHere:
		if a.standing(i, s, true, false) != standGiven {
			return 0
		}
		if a.ownRoots == nil {
			a.ownRoots = ownMemo{} // the recorded solve's
		}
		r := a.ownRootOf(s, a.ownRoots)
		if r.n != 1 || r.other {
			return 0
		}
		ob := a.org.os.rows[r.obj]
		if a.exp.through[objKey{kind: ob.kind, op: ob.op}] {
			return 0
		}
		v := a.ownVar(s, a.exp, a.ownRoots)
		if v < 0 {
			return model.GivenOthers
		}
		if n, ok := a.exp.reach[[2]uint32{i, uint32(v)}]; ok && n == model.NoIndex {
			return model.GivenOthers
		}
	case model.ExposureInvalid, model.ExposureNone:
	}
	return 0
}

// interiors are the interior objects below trie node n, memoised per node (a node's members never change).
func (a *fn) interiors(n trieID) []uint32 {
	o := a.org
	if n == 0 {
		return nil
	}
	if r, ok := o.inner[n]; ok {
		return r
	}
	a.w.Add(1)
	var out []uint32
	switch x := o.ss.t.nodes[n]; x.kind {
	case trieLeaf:
		if o.os.rows[x.key].kind == model.ObjInterior {
			out = []uint32{uint32(x.key)}
		}
	case trieBranch:
		l, r := a.interiors(x.l), a.interiors(x.r)
		switch {
		case len(l) == 0:
			out = r
		case len(r) == 0:
			out = l
		default:
			out = append(append([]uint32(nil), l...), r...)
		}
	case trieEmpty:
	}
	o.inner[n] = out
	return out
}

// copyRow is an origin row's Copy value: 1 when the row is of a value operand (not the op's base, callee or own
// value, nor a closure's captured local) that is a copy of an aggregate read in place (copied).
func (a *fn) copyRow(op, slot uint32) uint8 {
	if slot == 0 || slot == model.OperandSelf || a.b.Ops.Kind[op] == model.OpClosure {
		return 0
	}
	if a.copied(a.operand(int(op), slot)) {
		return 1
	}
	return 0
}
