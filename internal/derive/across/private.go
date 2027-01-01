package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Private objects (plan O7): an object created here that is never exposed,
// never one of several members of an access's base and never the operand of a reinterpretation gets variables of its
// own, so writes through other objects are not on its chain and other code never reaches it. Privacy is decided from
// the solve in which every access uses the other-code variable (its sets are supersets, so privacy still holds after);
// an access whose base set is exactly one private object, or an interior object whose parents are, touches only its
// own key, levels and root with that object as owner: no cross-key, part- or whole-write, or other-code variable.

// privateObjects are the private objects of the last solve, by kind and op (the same in every solve), indexed.
func (a *fn) privateObjects() map[objKey]uint32 {
	o := a.org
	shared := map[uint32]bool{} // created here but on a path other code or another object may share
	seen := map[trieID]bool{}
	var mark func(n trieID)
	mark = func(n trieID) { // an interior object's parents too: the access may be of a cell of any of them
		if n == 0 || seen[n] {
			return
		}
		seen[n] = true
		a.w.Add(1)
		x := o.ss.t.nodes[n]
		if x.kind == trieLeaf {
			shared[uint32(x.key)] = true
			if ob := o.os.rows[x.key]; ob.kind == model.ObjInterior {
				mark(o.ss.root[ob.base])
			}
			return
		}
		mark(x.l)
		mark(x.r)
	}
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for _, x := range xs {
			a.w.Add(1)
			if b := a.baseSet(x); a.live[i] && o.ss.len(b) > 1 {
				mark(o.ss.root[b])
			}
		}
		if ops := &a.b.Ops; a.live[i] && ops.Kind[i] == model.OpConvert && model.ConvertKind(ops.Sub[i]) == model.ConvertReinterpret {
			mark(o.ss.root[a.of(ops.A[i])])
		}
	}
	out := map[objKey]uint32{}
	for r, ob := range o.os.rows {
		a.w.Add(1)
		if exposable(ob.kind) && ob.flags&model.ObjExposed == 0 && !shared[uint32(r)] {
			out[objKey{kind: ob.kind, op: ob.op}] = uint32(len(out))
		}
	}
	return out
}

// fieldOf is the key of the field or element of a private object that load or store x goes to through its address: x's
// base set b is that one interior object. false when it is none.
func (a *fn) fieldOf(x access, b setID) (key, bool) {
	if x.form != formDeref || x.under != 0 || a.org.ss.len(b) != 1 {
		return key{}, false
	}
	ob := a.org.os.rows[a.org.ss.at(b)[0]]
	return ob.key, ob.kind == model.ObjInterior
}

// ownerOf is 1 + the private object set s is exactly (directly, or as an interior object whose parents are); 0 for
// none. Memoised per set: a chain of interior objects is climbed once.
func (a *fn) ownerOf(s setID, e *exposure) uint32 {
	if r, ok := e.owned[s]; ok {
		return r
	}
	o := a.org
	a.w.Add(1)
	var r uint32
	e.owned[s] = 0 // a chain of single interior objects that comes back to s (cycles.go) has no private owner
	if _, open := o.ss.isOpen(s); !open && o.ss.len(s) == 1 {
		ob := o.os.rows[o.ss.at(s)[0]]
		if ob.kind == model.ObjInterior {
			r = a.ownerOf(ob.base, e)
		} else if p, ok := e.priv[objKey{kind: ob.kind, op: ob.op}]; ok {
			r = p + 1
		}
	}
	e.owned[s] = r
	return r
}

// ownerAccess is access xi of op i's owner: 0 before privacy is decided.
func (a *fn) ownerAccess(i, xi int) uint32 {
	if a.exp == nil {
		return 0
	}
	return a.exp.owner[i][xi]
}

// touchPrivate is what an access of a private object uses and defines: its own key and, through a field or element
// below it, each level and its root, all owned by the object.
func (a *fn) touchPrivate(x access) (uses, defs []partition) {
	v := func(k key, f model.PartitionFlavor) partition { return partition{key: k, flavor: f, owner: x.owner} }
	derefA := a.typed(model.PartitionDeref, x.cell)
	switch {
	case x.form != formFlat && a.aggregate(x.cell):
		uses = []partition{v(x.key, model.FlavorWhole), v(x.key, model.FlavorPart), v(derefA, model.FlavorWhole), v(derefA, model.FlavorPart)}
		defs = []partition{v(x.key, model.FlavorWhole), v(derefA, model.FlavorWhole)}
		if a.unknown(x.cell) { // see touch
			uses, defs = append(uses, v(x.key, model.FlavorCell)), append(defs, v(x.key, model.FlavorCell))
		}
	default:
		uses = []partition{v(x.key, model.FlavorCell)}
		defs = []partition{v(x.key, model.FlavorCell)}
	}
	if lv, roots, inside := a.containers(x); inside {
		for _, l := range lv {
			a.w.Add(1)
			d := a.typed(model.PartitionDeref, l.agg)
			uses = append(uses, v(l.key, model.FlavorWhole), v(d, model.FlavorWhole))
			defs = append(defs, v(l.key, model.FlavorPart), v(d, model.FlavorPart))
		}
		for _, root := range roots {
			a.w.Add(1)
			r := a.typed(model.PartitionDeref, root)
			uses, defs = append(uses, v(r, model.FlavorWhole)), append(defs, v(r, model.FlavorPart))
		}
	}
	if !x.write {
		return uses, nil
	}
	return uses, defs
}

// markPrivate raises ObjPrivate on the recorded solve's private objects and on the interior objects below one, and
// keeps every private object in the stored table (a private variable names its owner's row).
func (a *fn) markPrivate(keep []bool) {
	o := a.org
	for k := range a.exp.priv {
		a.w.Add(1)
		r, ok := o.os.byOp[k]
		if !ok {
			continue // recordOrigins fails on it
		}
		o.os.rows[r].flags |= model.ObjPrivate
		keep[r] = true
	}
	for r, ob := range o.os.rows {
		a.w.Add(1)
		if ob.kind == model.ObjInterior && a.ownerOf(o.ss.of(uint32(r)), a.exp) != 0 {
			o.os.rows[r].flags |= model.ObjPrivate
		}
	}
}

// newInit is what a new object's cells hold when it is made: written when its literal sets every field (the op's
// OpAllSet flag), else the zero value.
func newInit(f model.OpFlags) model.ObjectInit {
	if f&model.OpAllSet != 0 {
		return model.InitWritten
	}
	return model.InitZero
}
