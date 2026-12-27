package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The given family and how a set stands before an op: E_given's definitions
// and the exposure state of origin rows, returned values and OtherCode rows.

// family is the given family over the trie nodes: an object is of it (obj), and a trie node holds one of it (node),
// so a set holds one exactly when its root does.
type family struct {
	obj  []bool
	node []bool
}

// holds reports whether set s holds an object of the family.
func (f *family) holds(a *fn, s setID) bool {
	if _, open := a.org.ss.isOpen(s); open {
		return false
	}
	return f.node[a.org.ss.root[s]]
}

// givenFamily marks the objects whose handing on hands on what a caller or a callee gave: an object given by a
// caller or a callee (a parameter, the receiver, a capture, a call's result), a state-read or interior object
// below one, and an object one of them was stored into. A worklist over the interned trie nodes: a marked object
// marks the nodes above its leaf, a marked node marks the state-read and interior objects whose parents' root it
// is and every object below the base of a write whose value's root it is. Each node is marked up once and walked
// down once, so the work is the nodes, never a product of sets.
func (a *fn) givenFamily() *family {
	o := a.org
	t := o.ss.t
	f := &family{obj: make([]bool, len(o.os.rows)), node: make([]bool, len(t.nodes))}
	up := make([][]trieID, len(t.nodes)) // per node the branches holding it
	leafOf := map[uint64]trieID{}
	for n, x := range t.nodes {
		a.w.Add(1)
		switch x.kind {
		case trieLeaf:
			leafOf[x.key] = trieID(n)
		case trieBranch:
			up[x.l], up[x.r] = append(up[x.l], trieID(n)), append(up[x.r], trieID(n))
		case trieEmpty:
		}
	}
	below := map[trieID][]uint32{} // a parents' root → the state-read and interior objects below it
	for r, ob := range o.os.rows {
		a.w.Add(1)
		if ob.kind == model.ObjRead || ob.kind == model.ObjInterior {
			if _, open := o.ss.isOpen(ob.base); !open {
				below[o.ss.root[ob.base]] = append(below[o.ss.root[ob.base]], uint32(r))
			}
		}
	}
	into := map[trieID][]trieID{} // a written value's root → the roots of the bases it is written through
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			v, b := o.xv[i][xi], a.baseSet(x)
			_, vo := o.ss.isOpen(v)
			_, bo := o.ss.isOpen(b)
			if a.live[i] && x.write && !vo && !bo {
				into[o.ss.root[v]] = append(into[o.ss.root[v]], o.ss.root[b])
			}
		}
	}
	down := make([]bool, len(t.nodes)) // walked down: every object below is marked
	var objs []uint32
	var nodes []trieID
	mark := func(r uint32) {
		if !f.obj[r] {
			f.obj[r] = true
			objs = append(objs, r)
		}
	}
	var markDown func(n trieID)
	markDown = func(n trieID) {
		if n == 0 || down[n] {
			return
		}
		down[n] = true
		a.w.Add(1)
		switch x := t.nodes[n]; x.kind {
		case trieLeaf:
			mark(uint32(x.key))
		case trieBranch:
			markDown(x.l)
			markDown(x.r)
		case trieEmpty:
		}
	}
	for r, ob := range o.os.rows {
		a.w.Add(1)
		if ob.kind == model.ObjParam || ob.kind == model.ObjCapture || ob.kind == model.ObjResult {
			mark(uint32(r))
		}
	}
	for len(objs) > 0 || len(nodes) > 0 {
		a.w.Add(1)
		if len(objs) > 0 {
			r := objs[len(objs)-1]
			objs = objs[:len(objs)-1]
			if l, ok := leafOf[uint64(r)]; ok && !f.node[l] {
				f.node[l] = true
				nodes = append(nodes, l)
			}
			continue
		}
		n := nodes[len(nodes)-1]
		nodes = nodes[:len(nodes)-1]
		for _, p := range up[n] {
			a.w.Add(1)
			if !f.node[p] {
				f.node[p] = true
				nodes = append(nodes, p)
			}
		}
		for _, r := range below[n] {
			a.w.Add(1)
			mark(r)
		}
		for _, b := range into[n] {
			a.w.Add(1)
			markDown(b)
		}
	}
	return f
}

// familyWrites visits the live ops storing a value of the given family into an object that is ever given, exposed
// or copied: they hand it on to whoever reads that object (or a copy of it).
func (a *fn) familyWrites(fam *family, visit func(i int)) {
	o := a.org
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			if a.live[i] && x.write && fam.holds(a, o.xv[i][xi]) && a.hasFlag(a.baseSet(x), model.ObjGiven|model.ObjExposed|model.ObjCopied) {
				visit(i)
				break
			}
		}
	}
}

// before is how the objects of set s stood before site (an op, or a return exit's end): ExposureHere when the set is
// Open, or some member was exposed by this function before (an object created here a definition of its E variable
// reaches, or exposed throughout), read from state (one of the given family counts as given when stateIsGiven) or a
// package variable; else ExposureGiven when some member is given by a caller or a callee (or below one) and E_given
// is not defined before site; else ExposureNone.
func (a *fn) before(site uint32, s setID, stateIsGiven bool) model.ExposureState {
	if a.fam == nil {
		a.fam = a.givenFamily()
		a.multi = map[[2]uint32]stand{}
		a.tops = map[setID]setID{}
	}
	switch a.standing(site, s, stateIsGiven, false) {
	case standHere:
		return model.ExposureHere
	case standGiven:
		if n, ok := a.exp.reach[[2]uint32{site, uint32(a.exp.given)}]; !ok || n != model.NoIndex {
			return model.ExposureHere
		}
		return model.ExposureGiven
	case standNone:
	}
	return model.ExposureNone
}

// beforeValue is before for the objects of value v, s: where s holds none, None needs a value that is made here to name none
// (namesNone); of any other nothing is known, so it is Here.
func (a *fn) beforeValue(site uint32, s setID, v model.Operand) model.ExposureState {
	if s == emptySet && !a.namesNone(v) {
		return model.ExposureHere
	}
	return a.before(site, s, false)
}

// namesNone reports whether value v is made here to name no object that has cells: nil, a plain literal, a zero value, a method
// named as a call's callee, or one of those converted.
func (a *fn) namesNone(v model.Operand) bool {
	ops := &a.b.Ops
	for range ops.Kind { // a chain of uses and conversions is at most one per op
		a.w.Add(1)
		if !a.valid(v) || int(v) >= len(ops.Kind) {
			return false
		}
		kind := ops.Kind[v]
		if kind == model.OpLiteral || kind == model.OpZero {
			return true
		}
		if kind == model.OpFuncRef {
			return model.FuncRefForm(ops.Sub[v]) == model.FuncRefMethod
		}
		if kind == model.OpConvert {
			v = ops.A[v]
			continue
		}
		d, ok := a.org.useDef[uint32(v)]
		if kind != model.OpUse || !ok {
			return false
		}
		v = model.Operand(d)
	}
	return false
}

// rowValue is the value an origin row of op i at slot names: its operand there, or its own.
func (a *fn) rowValue(i, slot uint32) model.Operand {
	if slot == model.OperandSelf {
		return model.Operand(i)
	}
	return a.operand(int(i), slot)
}

// standing is how the members of set s stand at site, before E_given is consulted: the greatest over the members of
// here, given and none. A single object created here is decided by its E variable at site; in a set of several
// members, or below one (anySite), it is here once it is ever exposed, so such a set stands the same at every site
// and is decided over its trie (standNode).
func (a *fn) standing(site uint32, s setID, stateIsGiven, anySite bool) stand {
	o := a.org
	if _, open := o.ss.isOpen(s); open {
		return standHere
	}
	switch n := o.ss.len(s); {
	case n == 0:
		return standNone
	case n == 1 && !anySite:
		return a.objectStanding(site, o.ss.at(s)[0], stateIsGiven, false)
	}
	return a.standNode(o.ss.root[s], stateIsGiven)
}

// standNode is how the objects below trie node n stand at every site, memoised per node: each node is decided once.
func (a *fn) standNode(n trieID, stateIsGiven bool) stand {
	k := [2]uint32{uint32(n), 0}
	if stateIsGiven {
		k[1] = 1
	}
	if st, ok := a.multi[k]; ok {
		return st
	}
	a.w.Add(1)
	st, final := decideOnce(&a.standPath, standVisit{id: uint32(n), given: stateIsGiven}, standNone, func() stand {
		st := standNone
		switch x := a.org.ss.t.nodes[n]; x.kind {
		case trieLeaf:
			st = a.objectStanding(model.NoIndex, uint32(x.key), stateIsGiven, true)
		case trieBranch:
			if st = a.standNode(x.l, stateIsGiven); st != standHere {
				st = max(st, a.standNode(x.r, stateIsGiven))
			}
		case trieEmpty:
		}
		return st
	})
	if final {
		a.multi[k] = st
	}
	return st
}

// standVisit names one standing being decided (cycles.go): a trie node's (standNode), or an interior object's at a
// site (objectStanding). A standing is the greatest over the objects reached; none is its identity.
type standVisit struct {
	interior   bool
	id, site   uint32
	given, any bool
}

// objectStanding is how object r stands at site; anySite: as at every site (it is one of several members, or below one).
func (a *fn) objectStanding(site, r uint32, stateIsGiven, anySite bool) stand {
	ob := a.org.os.rows[r]
	switch ob.kind {
	case model.ObjParam, model.ObjCapture, model.ObjResult:
		return standGiven
	case model.ObjRead:
		if stateIsGiven && a.fam.obj[r] {
			return standGiven
		}
		return standHere
	case model.ObjInterior:
		st, _ := decideOnce(&a.standPath, standVisit{interior: true, id: r, site: site, given: stateIsGiven, any: anySite}, standNone, func() stand {
			t := a.top(ob.base)
			if o := a.org; o.ss.len(t) == 1 && o.os.rows[o.ss.at(t)[0]].kind == model.ObjInterior {
				return standHere // a chain of interior objects that comes back to itself: whose cell it is, is not known
			}
			return a.standing(site, t, stateIsGiven, anySite)
		})
		return st
	case model.ObjAlloc, model.ObjStorage, model.ObjClosure, model.ObjBound:
		v, has := a.exp.vars[objKey{kind: ob.kind, op: ob.op}]
		switch {
		case ob.flags&objThroughout != 0, has && anySite:
			return standHere
		case has:
			if n, ok := a.exp.reach[[2]uint32{site, uint32(v)}]; !ok || n != model.NoIndex {
				return standHere
			}
		case ob.flags&model.ObjExposed != 0:
			return standHere // an op hands it on, and the solve the variables were placed from does not say which
		}
		return standNone // created here, and no op that hands it on reaches the site
	case model.ObjGlobal, model.ObjFunction, model.ObjUnbound, model.ObjInvalid:
		// a declared function is one object everybody who can name it has; a method read with no receiver is one too
	}
	return standHere
}

// stand orders how a set stands: none < given < here.
type stand uint8

const (
	standNone stand = iota
	standGiven
	standHere
)

// top is the set a chain of single interior objects from set s ends at: s itself unless it is one interior object,
// whose parents' top it is then; memoised per set (each chain is climbed once).
func (a *fn) top(s setID) setID {
	if t, ok := a.tops[s]; ok {
		return t
	}
	o := a.org
	a.w.Add(1)
	t := s
	a.tops[s] = s // a chain of single interior objects that comes back to s has no top above it
	if _, open := o.ss.isOpen(s); !open && o.ss.len(s) == 1 {
		if ob := o.os.rows[o.ss.at(s)[0]]; ob.kind == model.ObjInterior {
			t = a.top(ob.base)
		}
	}
	a.tops[s] = t
	return t
}
