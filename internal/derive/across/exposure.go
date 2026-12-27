package across

import (
	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Exposure, flow-sensitive: an object is exposed from the first op that gives
// it to other code. An object this function creates (an allocation, a local's storage, a closure) that an op gives
// to other code as exactly that object (the operand's origins are it alone) has a variable E(o) defined at those
// ops, placed with derive's placement; it is exposed at an op that a definition of E(o) reaches. An object exposed
// through a set of several members, stored into an object that is ever given or exposed, or that is no object this
// function creates, is exposed throughout. A read (and a write) uses the other-code variable only where its base is
// exposed (touch).
//
// Exposure is computed from a solve in which every access uses the other-code variable: its origins are a superset
// of the final ones, so an operand it finds to be exactly {o} is at most {o}, and a base it finds exposed may be;
// the memory is then planned again with the accesses' exposure and solved from the start.

// objThroughout marks an object exposed at every op (not stored: the rows say where other code may write).
const objThroughout model.ObjectFlags = 1 << 7

// objEnded marks an object whose storage a call ends (model.OpStorageEnd: a scope-end drop): the call is handed what
// its cells hold, so a value written into it is exposed as one written into an exposed object (not stored).
const objEnded model.ObjectFlags = 1 << 6

// exposure is where the objects of one solve are exposed: per object created here that an op gives to other code
// its E variable (by kind and op, the same in every solve), the one variable E_given of the objects given by a
// caller or a callee, the placement's value reaching each use of one, and per op, per access, whether its base is
// exposed there.
type exposure struct {
	vars    map[objKey]int        // object → its E variable
	given   int                   // E_given's variable
	reach   map[[2]uint32]uint32  // (site, variable) → the placed value reaching the site; NoIndex: no op defines it before
	at      [][]bool              // per op, per access (memory.acc): its base is exposed at the op
	priv    map[objKey]uint32     // the private objects (private.go), indexed
	owner   [][]uint32            // per op, per access: 1 + the private object its base is exactly; 0 for none
	field   []map[int]key         // per op, per access of a private object through a field's address: that field's key (access.field)
	of      map[setID]setExposure // exposureOf's decisions
	owned   map[setID]uint32      // ownerOf's answers
	own     ownMemo               // ownRootNode's answers for the solve exposure is computed from (handed.go)
	down    map[trieID]bool       // the trie nodes handedThrough walked
	through map[objKey]bool       // the given objects handed on or stored among several: handed on throughout
}

// A use's site is an op, or a return exit's end: exitSite.
func (a *fn) exitSite(blk int) uint32 { return uint32(len(a.b.Ops.Kind) + blk) }

// exposable reports whether objects of kind k are exposed where an op gives them to other code (they are created
// here: an allocation, a local's storage, a closure, a method value); any other object is exposed from the entry.
func exposable(k model.ObjectKind) bool {
	return k == model.ObjAlloc || k == model.ObjStorage || k == model.ObjClosure || k == model.ObjBound
}

// exposeSet raises what giving the values of set s to other code implies: a single object this function creates is
// exposed from this op (an E definition, exposureVars), a single interior object as its parents are, any other
// member throughout; and exposure goes up: the parents of every interior member are exposed by the same hand-over
// (other code holding the address of an interior cell reaches its parents' cells), each interior's parents once per
// base set (upDone).
func (a *fn) exposeSet(s setID) {
	o := a.org
	_, open := o.ss.isOpen(s)
	switch {
	case !open && o.ss.len(s) == 1 && (exposable(o.os.rows[o.ss.at(s)[0]].kind) || o.os.rows[o.ss.at(s)[0]].kind == model.ObjInterior):
		a.mark(s, model.ObjExposed)
	default:
		a.mark(s, model.ObjExposed|objThroughout)
	}
	a.upward(s, false)
}

// exposeCopy raises what giving a copy of an aggregate held in set s's objects implies: the objects are copied
// (ObjCopied: what their cells point to is handed over, so a pointer stored into them is exposed), never exposed
// themselves, nor their parents: other code holds no address of the original cells, so it can write none of them.
func (a *fn) exposeCopy(s setID) {
	if _, open := a.org.ss.isOpen(s); open {
		return
	}
	a.mark(s, model.ObjCopied)
}

// copied reports whether operand x is a copy of an aggregate value read in place (a struct or an array read whole):
// the operand's origins are the cell's object, but what is handed on is the value, not an address.
func (a *fn) copied(x model.Operand) bool {
	if uint32(x) >= uint32(len(a.b.Ops.Kind)) {
		return false
	}
	r, ok := a.readOf(int(x))
	return ok && a.inPlace(r.cell)
}

// givenCopy reports whether what op i gives to other code by operand x is a copy (copied). The base of a member access is
// not one: its accessor or index method runs on the object itself.
func (a *fn) givenCopy(i int, x model.Operand) bool {
	return a.copied(x) && (x != a.b.Ops.A[i] || useOf(a.b.Ops.Kind[i], 0) != useMember)
}

// exposeThroughout marks set s exposed throughout, and the parents of its interior members (exposure goes up).
func (a *fn) exposeThroughout(s setID) {
	a.mark(s, model.ObjExposed|objThroughout)
	a.upward(s, true)
}

// upward exposes the parents of each interior member of set s (throughout, or as exposeSet does), once per interior
// object and base set (an interior object's base only changes when it is interned again).
func (a *fn) upward(s setID, through bool) {
	o := a.org
	if _, open := o.ss.isOpen(s); open {
		return
	}
	for _, m := range a.interiors(o.ss.root[s]) {
		a.w.Add(1)
		r := o.os.rows[m]
		k := upKey{obj: m, base: r.base, through: through}
		if o.upDone[k] {
			continue // its parents are raised for this base set
		}
		o.upDone[k] = true
		if through {
			a.exposeThroughout(r.base)
		} else {
			a.exposeSet(r.base)
		}
	}
}

// upRoots are the objects created here whose E variable a hand-over of set s defines (exposure goes up): s's member
// when it is one such object, and through each interior member the roots of its parents (which may hold it:
// cycles.go); memoised per set. One exposed throughout has it too: the solve after this one may find that it is not
// (its sets hold less), and then asks where it is handed on.
func (a *fn) upRoots(s setID, memo map[setID][]uint32) []uint32 {
	o := a.org
	if r, ok := memo[s]; ok {
		return r
	}
	if _, open := o.ss.isOpen(s); open {
		memo[s] = nil
		return nil
	}
	out, final := decideOnce(&a.upPath, s, nil, func() []uint32 {
		ms := o.ss.at(s)
		var out []uint32
		if len(ms) == 1 && exposable(o.os.rows[ms[0]].kind) {
			out = append(out, ms[0])
		}
		for _, m := range ms {
			a.w.Add(1)
			if r := o.os.rows[m]; r.kind == model.ObjInterior {
				for _, p := range a.upRoots(r.base, memo) {
					a.w.Add(1)
					if !a.containsObj(out, p) {
						out = append(out, p)
					}
				}
			}
		}
		return out
	})
	if final {
		memo[s] = out
	}
	return out
}

func (a *fn) containsObj(xs []uint32, x uint32) bool {
	for _, y := range xs {
		a.w.Add(1)
		if y == x {
			return true
		}
	}
	return false
}

// exposingSets visits, per live op that gives values to other code, the origins of each value it gives: the
// operands other code receives (exposes; copied: a copy of an aggregate read in place) and the storage of each local
// a closure captures.
func (a *fn) exposingSets(visit func(i int, s setID, copied bool)) {
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		if !a.live[i] {
			continue
		}
		for _, x := range a.exposes(i) {
			a.w.Add(1)
			visit(i, a.of(x), a.givenCopy(i, x))
		}
		if a.b.Ops.Kind[i] == model.OpClosure {
			for n, l := range a.extra(i) {
				a.w.Add(1)
				visit(i, a.capturedSet(i, n, model.LocalIx(l)), false)
			}
		}
	}
}

// exposureOf is how set s's exposure is decided: fixed, or by E variable v (exposed where a definition of it
// reaches). A single object is exposed throughout, by its E variable, never (an object created here that no op
// gives to other code) or, for an interior object, as its parents are; several members are exposed when one is
// given or ever exposed; an Open set is exposed.
func (a *fn) exposureOf(s setID, e *exposure) (fixed bool, v int) {
	if r, ok := e.of[s]; ok {
		return r.fixed, r.v
	}
	// a chain of single interior objects that comes back to s (cycles.go) is exposed throughout: no object of it
	// is created here
	e.of[s] = setExposure{fixed: true, v: -1}
	fixed, v = a.exposureChain(s, e)
	e.of[s] = setExposure{fixed: fixed, v: v}
	return fixed, v
}

// setExposure is a set's exposure decision, memoised: a chain of interior objects is climbed once per set.
type setExposure struct {
	fixed bool
	v     int
}

// exposureChain decides set s's exposure, climbing interior objects to their parents (whose decision it reuses).
func (a *fn) exposureChain(s setID, e *exposure) (fixed bool, v int) {
	o := a.org
	a.w.Add(1)
	if _, open := o.ss.isOpen(s); open {
		return true, -1
	}
	switch o.ss.len(s) {
	case 0:
		return false, -1
	case 1:
	default:
		return a.hasFlag(s, model.ObjGiven|model.ObjExposed), -1
	}
	r := o.os.rows[o.ss.at(s)[0]]
	switch {
	case r.flags&objThroughout != 0:
		return true, -1
	case exposable(r.kind):
		if v, ok := e.vars[objKey{kind: r.kind, op: r.op}]; ok {
			return false, v
		}
		return r.flags&model.ObjExposed != 0, -1
	case r.kind == model.ObjInterior:
		return a.exposureOf(r.base, e)
	}
	return true, -1
}

// exposureVars places the exposure variables of the last solve. Per object this function creates, the live ops
// giving it to other code as exactly that object define its variable E(o). E_given is defined by every live op that
// hands on a set holding an object of the given family (givenFamily): an op giving values to other code
// (exposingSets) and a write storing one into an object that is ever given or exposed. Every op uses the variable
// its accesses' bases and its origin rows' sets are decided by (exposureOf), and E_given; every return exit's end
// uses its returned sets' variables and E_given.
func (a *fn) exposureVars() *exposure {
	o := a.org
	e := &exposure{vars: map[objKey]int{}, reach: map[[2]uint32]uint32{}, of: map[setID]setExposure{}}
	fam := a.givenFamily()
	defs := map[int][]int{} // op → the E variables it defines; E_given's index is set below
	var givenDefs []int
	roots := map[setID][]uint32{}
	e.own, e.down, e.through = ownMemo{}, map[trieID]bool{}, map[objKey]bool{}
	a.exposingSets(func(i int, s setID, copied bool) {
		if fam.holds(a, s) {
			givenDefs = append(givenDefs, i)
		}
		a.handsOwn(i, s, e, defs)
		if copied {
			return // a copy hands on no address: no object is exposed by it (exposeCopy)
		}
		for _, m := range a.upRoots(s, roots) { // the object handed on, or the parents of an interior one
			a.w.Add(1)
			r := o.os.rows[m]
			k := objKey{kind: r.kind, op: r.op}
			v, ok := e.vars[k]
			if !ok {
				v = len(e.vars)
				e.vars[k] = v
			}
			defs[i] = append(defs[i], v)
		}
	})
	a.familyWrites(fam, func(i int) { givenDefs = append(givenDefs, i) })
	a.storesOwn(e, defs)
	e.given = len(e.vars)
	for _, i := range givenDefs {
		a.w.Add(1)
		defs[i] = append(defs[i], e.given)
	}
	rowsAt := map[uint32][]setID{} // per op the sets of the origin rows it names
	for i := range a.b.Ops.Kind {
		a.w.Add(1)
		if a.live[i] {
			a.opRows(i, func(op, _ uint32, s setID) { rowsAt[op] = append(rowsAt[op], s) })
		}
	}
	returned := map[int][]setID{}
	a.returnRows(func(blk int, _ uint32, _ model.Operand, s setID) { returned[blk] = append(returned[blk], s) })
	src := memSource{nvars: len(e.vars) + 1, blocks: make([][]derive.Access, len(a.b.Blocks.Ops))}
	var sites [][2]uint32 // per use its (site, variable)
	for blk, sp := range a.b.Blocks.Ops {
		a.w.Add(1)
		uses := func(site uint32, sets []setID) {
			used := map[int]bool{e.given: true}
			src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: e.given, Site: derive.Site{Op: site, Pos: uint32(len(sites))}})
			sites = append(sites, [2]uint32{site, uint32(e.given)})
			for _, s := range sets {
				a.w.Add(1)
				_, v := a.exposureOf(s, e)
				for _, v := range [2]int{v, a.ownVar(s, e, e.own)} {
					if v >= 0 && !used[v] {
						used[v] = true
						src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: v, Site: derive.Site{Op: site, Pos: uint32(len(sites))}})
						sites = append(sites, [2]uint32{site, uint32(v)})
					}
				}
			}
		}
		for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
			a.w.Add(1)
			if !a.live[i] {
				continue
			}
			sets := rowsAt[uint32(i)]
			for _, x := range a.m.acc[i] {
				a.w.Add(1)
				sets = append(sets, a.baseSet(x))
			}
			uses(uint32(i), sets)
			for _, v := range defs[i] {
				a.w.Add(1)
				src.blocks[blk] = append(src.blocks[blk], derive.Access{Var: v, Def: true, Value: uint32(i)})
			}
		}
		if rs, ok := returned[blk]; ok {
			uses(a.exitSite(blk), rs)
		}
	}
	pl := derive.PlaceMerges(a.flow, src, uint32(len(a.b.Ops.Kind)), a.w)
	for _, r := range pl.Uses {
		a.w.Add(1)
		e.reach[sites[r.Site.Pos]] = r.Value
	}
	return e
}

// exposedAt reports whether set s is exposed at op i: exposed throughout, or an object created here
// that a definition of its E variable reaches.
func (a *fn) exposedAt(i uint32, s setID, e *exposure) bool {
	fixed, v := a.exposureOf(s, e)
	if v < 0 {
		return fixed
	}
	n, ok := e.reach[[2]uint32{i, uint32(v)}]
	return !ok || n != model.NoIndex
}

// exposure decides, from the last solve, per live op, per access, whether its base is exposed at the op and which
// private object it is (private.go). It reports whether some access's base is not exposed: the memory is then
// planned again with them (a private object's access is never exposed).
func (a *fn) exposure() bool {
	e := a.exposureVars()
	e.priv, e.owned = a.privateObjects(), map[setID]uint32{}
	e.at, e.owner, e.field = make([][]bool, len(a.m.acc)), make([][]uint32, len(a.m.acc)), make([]map[int]key, len(a.m.acc))
	some := false
	for i, xs := range a.m.acc {
		a.w.Add(1)
		e.at[i], e.owner[i] = make([]bool, len(xs)), make([]uint32, len(xs))
		for xi, x := range xs {
			a.w.Add(1)
			b := a.baseSet(x)
			e.at[i][xi] = !a.live[i] || a.exposedAt(uint32(i), b, e)
			if a.live[i] {
				e.owner[i][xi] = a.ownerOf(b, e)
			}
			if e.owner[i][xi] != 0 {
				if k, ok := a.fieldOf(x, b); ok {
					if e.field[i] == nil {
						e.field[i] = map[int]key{}
					}
					e.field[i][xi] = k
				}
			}
			some = some || !e.at[i][xi]
		}
	}
	a.exp = e
	return some
}

// exposedAccess reports whether access xi of op i is exposed: every access is before exposure is computed.
func (a *fn) exposedAccess(i, xi int) bool {
	return a.exp == nil || a.exp.at[i][xi]
}
