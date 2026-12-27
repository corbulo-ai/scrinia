package across

import (
	"bytes"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The two predicates of a read's memory rows (as the
// plan's D4 replaces it).

// definite reports whether write d is a definite definition of the cell read r reads: both reach their cell through
// one origin set, of one object standing for one run-time object, by a key that is not element-like, and both are
// cells or both are aggregates (a part and a whole are different cells). Never through a value of unknown type.
func (a *fn) definite(r, d access) bool { return !a.ofUnknown(r, d) && a.oneCell(r, d) }

// oneCell is definite but for the types of the values both go through.
func (a *fn) oneCell(r, d access) bool {
	rb, db := a.baseSet(r), a.baseSet(d)
	if d.maybe {
		return false
	}
	if rb != db || a.org.ss.len(rb) != 1 || elementLike(r.key) || a.aggregate(r.cell) != a.aggregate(d.cell) {
		return false
	}
	return a.org.os.rows[a.org.ss.at(rb)[0]].flags&model.ObjSingle != 0
}

// exact is the write (its op and access) whose value read r reads when the read is Exact: its own row is a definite
// write d, and for every other variable it uses (containers, cross-key, part and whole writes, other code) nothing
// defines it between d and the read: the node reaching the read is d itself when d defines the variable, else the
// node reaching d; for a variable d does not use, a node before d (precedes). d dominates the read (it is the read's own
// row and no merge), so such a node reaching the read means no definition of the variable lies between d and the
// read.
func (a *fn) exact(r access) (dOp, dAcc int, ok bool) {
	return a.exactAt(r, a.m.ops[r.op].off, nil, a.ofUnknown)
}

// exactRead is whether read access x of a library call is Exact, beside the call's other reads: the variables it uses
// are its own (touch) and the write of a part, by which a store through a pointer of a type the body does not state
// for x's cell is seen.
func (a *fn) exactRead(x access) bool {
	own, ok := a.pt.byP[a.own(x)]
	if !ok {
		return false
	}
	its := map[int]bool{}
	uses, _ := a.touch(x)
	for _, p := range append(uses, partWriteVar) {
		a.w.Add(1)
		if v, ok := a.pt.byP[p]; ok {
			its[v] = true
		}
	}
	ou := a.m.ops[x.op]
	for u := ou.off; u < ou.off+ou.nRead; u++ {
		a.w.Add(1)
		if a.m.uses[u] == own {
			_, _, ok := a.exactAt(x, u, its, a.givenOfUnknown)
			return ok
		}
	}
	return false
}

// exactAt is exact for read r whose own variable is use ownUse of its op; its, when not nil, are the variables r uses among
// those of the op; unknown is whether what it finds of a write is Open for want of a type.
func (a *fn) exactAt(r access, ownUse uint32, its map[int]bool, unknown func(r, d access) bool) (dOp, dAcc int, ok bool) {
	m := a.m
	ou := m.ops[r.op]
	own := m.reach[ownUse]
	if own == model.NoIndex || own >= m.base {
		return 0, 0, false
	}
	def, found := m.def(int(own), m.uses[ownUse])
	if !found || def.acc < 0 {
		return 0, 0, false
	}
	if d := m.acc[def.op][def.acc]; !d.write || unknown(r, d) || !a.oneCell(r, d) {
		return 0, 0, false
	}
	for u := ou.off; u < ou.off+ou.nRead; u++ {
		a.w.Add(1)
		if u == ownUse || its != nil && !its[m.uses[u]] {
			continue
		}
		at := model.NoIndex
		switch v := m.uses[u]; {
		case m.defines(def.op, v):
			at = uint32(def.op)
		case a.pt.rows[v] == otherCodeVar && !m.acc[def.op][def.acc].exposed:
			// the write's other-code use only places it among other code (A2): other code does not reach its cell there
		default:
			du, uses := m.useAt(def.op, v, a.w)
			if !uses {
				// d does not read v: the node reaching the read is passed when it strictly dominates d (the entry
				// does), so no write of v lies between d and the read
				if !a.precedes(m.reach[u], def.op) {
					return 0, 0, false
				}
				continue
			}
			at = m.reach[du]
		}
		if m.reach[u] != at {
			return 0, 0, false
		}
	}
	return def.op, def.acc, true
}

// precedes reports whether placed value n strictly dominates op d: the entry does; a definition does when it is an
// earlier op of d's block or its block dominates d's; a merge does when its block (it stands at the block's start)
// dominates d's or is d's. d dominates the read, so a node reaching the read that is before d is no write between
// them.
func (a *fn) precedes(n uint32, d int) bool {
	m := a.m
	bd := a.opBlock[d]
	switch {
	case n == model.NoIndex:
		return true
	case n < m.base:
		bn := a.opBlock[n]
		if bn == bd {
			return int(n) < d
		}
		return a.dominates(bn, bd)
	default:
		return a.dominates(m.pl.Block[n-m.base], bd)
	}
}

// dominates reports whether block x dominates block y (x is y or on y's immediate-dominator chain).
func (a *fn) dominates(x, y int) bool {
	for {
		a.w.Add(1)
		if y == x {
			return true
		}
		p := a.flow.Idom[y]
		if p == y || p < 0 {
			return false
		}
		y = p
	}
}

// readOf is op i's read access; false for an op that reads no cell.
func (a *fn) readOf(i int) (access, bool) {
	for _, x := range a.m.acc[i] {
		a.w.Add(1)
		if !x.write {
			return x, true
		}
	}
	return access{}, false
}

// definiteAt reports whether read r's row of variable v, whose node is placed value n, is definite: n is a write of
// v that is a definite definition of r's cell.
func (a *fn) definiteAt(r access, v int, n uint32) bool {
	m := a.m
	if n == model.NoIndex || n >= m.base {
		return false
	}
	def, ok := m.def(int(n), v)
	if !ok || def.acc < 0 {
		return false
	}
	d := m.acc[def.op][def.acc]
	return d.write && a.definite(r, d)
}

// completeness is how much of the truth read r's rows are: Open with its base set's reason when that set is Open,
// and with MissingType when its base value's type is unknown (but for a library call that only reads the object made
// where it is given it: onlyRead); Exact when r is (exact); otherwise a closed set of candidates.
func (a *fn) completeness(r access) (model.Completeness, model.Reason) {
	if why, open := a.org.ss.isOpen(a.baseSet(r)); open {
		return model.CompletenessOpen, why
	}
	if a.unknownBase(r) && !a.onlyRead(r) {
		return model.CompletenessOpen, model.ReasonMissingType
	}
	if _, _, ok := a.exact(r); ok {
		return model.CompletenessExact, model.ReasonInvalid
	}
	return model.CompletenessClosedSet, model.ReasonInvalid
}

// closed records the def→use rows of derive per function that are not Exact and whose use is a read with a Reads
// row that is not Open: one row per (use, reason), in use order, with the read's run of Hops.
func (a *fn) closed(x *model.AcrossFacts) {
	reads := map[model.OpIx]int{}
	for r, op := range x.Reads.Op {
		a.w.Add(1)
		reads[op] = r
	}
	type row struct {
		use model.OpIx
		was model.DefUseReason
	}
	seen := map[row]bool{}
	var rows []row
	du := &a.d.DefUse
	for n, to := range du.To {
		a.w.Add(1)
		r, ok := reads[to]
		k := row{use: to, was: du.Reason[n]}
		if k.was == model.DefUseExact || !ok || x.Reads.Compl[r] == model.CompletenessOpen || seen[k] {
			continue
		}
		seen[k] = true
		rows = append(rows, k)
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].use < rows[j].use || rows[i].use == rows[j].use && rows[i].was < rows[j].was
	})
	for _, k := range rows {
		a.w.Add(1)
		c := &x.Closed
		c.Use, c.Was, c.Hops = append(c.Use, k.use), append(c.Was, k.was), append(c.Hops, x.Reads.Hops[reads[k.use]])
	}
}

// narrow records the live calls a row of names a dispatch node whose receiver's origins are closed, not empty and
// only objects this function creates or local storage: the distinct type keys of what they are, in byte order.
func (a *fn) narrow(x *model.AcrossFacts, calls Calls) {
	ops := &a.b.Ops
	for i, k := range ops.Kind {
		a.w.Add(1)
		if k != model.OpCall || !a.live[i] || !calls.Dispatch[model.OpIx(i)] {
			continue
		}
		s := a.of(ops.B[i])
		if _, open := a.org.ss.isOpen(s); open || a.org.ss.len(s) == 0 {
			continue
		}
		seen := map[model.KeyHash]bool{}
		var keys []model.KeyHash
		all := true
		for _, obj := range a.org.ss.at(s) {
			a.w.Add(1)
			t, ok := a.createdType(a.org.os.rows[obj])
			if !ok {
				all = false
				break
			}
			if k := a.tk.Key(t); !seen[k] {
				seen[k] = true
				keys = append(keys, k)
			}
		}
		if !all {
			continue
		}
		sort.Slice(keys, func(i, j int) bool { return bytes.Compare(keys[i][:], keys[j][:]) < 0 })
		n := &x.Narrow
		n.Op = append(n.Op, model.OpIx(i))
		n.Types = append(n.Types, model.Span{Off: uint32(len(n.Type)), N: uint32(len(keys))})
		n.Type = append(n.Type, keys...)
	}
}

// createdType is the type of what object o is when this function creates it or it is a local's storage: an
// allocation's value (what a pointer to it points at; the aggregate an interface boxes), the storage's local's type.
func (a *fn) createdType(o object) (model.TypeIx, bool) {
	ops := &a.b.Ops
	switch o.kind {
	case model.ObjAlloc:
		t := ops.Type[o.op]
		if ops.Kind[o.op] == model.OpConvert {
			t = a.typeOf(ops.A[o.op])
		}
		return or(a.pointee(t), t), true
	case model.ObjStorage:
		return a.b.Locals.Type[ops.A[o.op]], true
	case model.ObjInvalid, model.ObjClosure, model.ObjFunction, model.ObjGlobal, model.ObjParam, model.ObjCapture,
		model.ObjResult, model.ObjRead, model.ObjInterior, model.ObjBound, model.ObjUnbound:
	}
	return model.NoType, false
}
