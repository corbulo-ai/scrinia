package cellbind

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// How a call's operand holds a cell (spec 3 row 21 §5 step 2: the operand's set meets the cell's set S, holds an
// interior of a member of S, or a member of S is an interior of it), and what a callee entered through it writes
// of the cell, from the stored parents and keys of interior and state-read objects (Objects.Parent, KeyKind, Key).

// Cell is a cell as a binding asks it: its variable's identity, the objects it is a cell of, and whether it is the
// whole of those objects (Whole: every cell below them) or the cell a pointer to the object names (Pointee).
type Cell struct {
	Var     Var
	Set     model.SetID
	Whole   bool
	Pointee bool
}

// Operand slots of a call (Origins.Operand numbering): the receiver, and the arguments from SlotExtra.
const (
	SlotB     = 1
	SlotExtra = 3
)

// BoundParam is the Objects row of the parameter operand slot binds in callee (b, y) (the receiver for operand B,
// the parameter at the argument's position otherwise): what that parameter points to.
func BoundParam(b *model.Body, y *model.AcrossFacts, slot int) (uint32, bool) {
	o := &b.Ops
	param := model.NoIndex
	for i, k := range o.Kind {
		if k != model.OpParam {
			continue
		}
		recv := model.ParamKind(o.Sub[i]) == model.ParamReceiver
		if slot == SlotB && recv || slot >= SlotExtra && !recv && uint32(o.B[i]) == uint32(slot-SlotExtra) {
			param = uint32(i)
		}
	}
	if param == model.NoIndex {
		return 0, false
	}
	return ParamObject(y, param)
}

// ParamObject is the Objects row of the parameter of OpParam op param in callee facts y: what that parameter points to.
func ParamObject(y *model.AcrossFacts, param uint32) (uint32, bool) {
	for m, k := range y.Objects.Kind {
		if k == model.ObjParam && uint32(y.Objects.Op[m]) == param {
			return uint32(m), true
		}
	}
	return 0, false
}

// DerefVar is the variable of callee (b, y)'s whole cells its writes through parameter object pm name (what the
// parameter points at); the zero Var when no write of it names one.
func DerefVar(b *model.Body, y *model.AcrossFacts, pm uint32) Var {
	for n, w := range y.Prev.Def {
		if n > 0 && y.Prev.Def[n-1] == w {
			continue // the write's own variable is its first row
		}
		p := y.Prev.Partition[n]
		if y.Partitions.Kind[p] != model.PartitionDeref {
			continue
		}
		if ws, ok := WriteSet(b, y, uint32(w)); ok {
			for _, m := range Members(y, ws) {
				if m == pm {
					return VarOf(y, p)
				}
			}
		}
	}
	return Var{}
}

// PartWrites are the callee's writes of a part of a cell: through an object below a root by a walk starting with
// first (nil: any walk below it; whole: the roots themselves too), or, for an exact binding (first nil, not whole), a
// write through a root of a variable other than its whole cells; and through an object whose ancestry is Open
// (Ancestors) and names no root: it may be below one by any path. Each is emitted once, with its own variable. The
// walks are those of the written object's trajectory (Ancestry.FirstSteps): every key path, none enumerated.
func PartWrites(b *model.Body, y *model.AcrossFacts, roots []uint32, first *KeyStep, whole bool, emit func(w, p uint32)) {
	for n, w := range y.Prev.Def {
		if n > 0 && y.Prev.Def[n-1] == w {
			continue
		}
		p := y.Prev.Partition[n]
		ws, ok := WriteSet(b, y, uint32(w))
		if !ok || y.Sets.Reason[ws] != model.ReasonInvalid {
			continue
		}
		deref := y.Partitions.Kind[p] == model.PartitionDeref
		part := false
		for _, m := range Members(y, ws) {
			up := Ancestors(y, m)
			for _, r := range roots {
				if !up.Has(r) {
					part = part || up.Open
					continue
				}
				steps := up.FirstSteps(y, r)
				switch {
				case whole:
					part = true
				case first != nil:
					for _, f := range steps {
						// a one-step walk on a pointee variable is the cell itself (a pointee walk)
						part = part || f.Step == *first && (!f.Single || !deref)
					}
				default:
					part = part || len(steps) > 0 || !deref
				}
			}
		}
		if part {
			emit(uint32(w), p)
		}
	}
}

// AboveWrites are the callee's writes for a cell whose object is inside parameter object pm by the walks of above
// (Descent.Descend): at each object a walk passes, the writes of a whole aggregate on the way down (a write of the
// next step's key through that object), each emitted once; and the objects the walks reach, for which the cell is the
// cell's key (returned).
func AboveWrites(b *model.Body, y *model.AcrossFacts, pm uint32, above *Descent, emit func(w, p uint32)) []uint32 {
	emitted := map[[2]uint32]bool{}
	step := func(v uint32, k KeyStep) {
		for n, w := range y.Prev.Def {
			if n > 0 && y.Prev.Def[n-1] == w {
				continue
			}
			p := y.Prev.Partition[n]
			if (KeyStep{Kind: y.Partitions.Kind[p], Key: y.Partitions.Key[p]}) != k || emitted[[2]uint32{uint32(w), p}] {
				continue
			}
			if ws, ok := WriteSet(b, y, uint32(w)); ok && MeetsAny(y, ws, []uint32{v}) {
				emitted[[2]uint32{uint32(w), p}] = true
				emit(uint32(w), p)
			}
		}
	}
	inside := func(v uint32, k KeyStep) []uint32 {
		var next []uint32
		for m := range y.Objects.Kind {
			if y.Objects.Parent[m] != model.SetID(model.NoIndex) && (KeyStep{Kind: y.Objects.KeyKind[m], Key: y.Objects.Key[m]}) == k &&
				MeetsAny(y, y.Objects.Parent[m], []uint32{v}) {
				next = append(next, uint32(m))
			}
		}
		return next
	}
	return above.Descend(pm, inside, step)
}

// InteriorsBelow are the interior objects of callee facts y the walks of above reach from object pm
// (Descent.Descend, each step InteriorsOf).
func InteriorsBelow(y *model.AcrossFacts, pm uint32, above *Descent) []uint32 {
	return above.Descend(pm, func(v uint32, k KeyStep) []uint32 { return InteriorsOf(y, v, k) }, nil)
}

// Relate is how operand set a holds cell c: one binding per distinct way the stored relations show, none when the
// operand reaches only other cells. open reports what the stored rows leave undecided: a set with no stored members
// on either side, or a pair of members, not one object, at least one of whose ancestry is Open (Ancestors: it may be
// inside the other by a path no row states). The caller decides whether the operand may name the cell's object there
// (the reader's per-question test), which binds as BindSame, never definite, beside the bindings out holds.
func (ix *Index) Relate(a model.SetID, c Cell) (out []Binding, open bool) {
	x := ix.x
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[c.Set] != model.ReasonInvalid {
		return nil, true
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.count(1)
	ix.build()
	if !ix.meet(a, c.Set) {
		// every binding pairs an operand object with a cell object it is, is inside or holds: the one is in the
		// other's closure, so the closures meet; unless a parent on either side is Open, which may be the other's
		// (no pair when a side has no members)
		paired := x.Sets.Root[a] != model.NoIndex && x.Sets.Root[c.Set] != model.NoIndex
		return nil, paired && (ix.holdsOf(a)|ix.holdsOf(c.Set))&holdsOpenParent != 0
	}
	cell := KeyStep{Kind: c.Var.Kind, Key: c.Var.Key}
	add := func(b Binding) {
		if c.Whole && b.Kind != BindBelow {
			b = Binding{Kind: BindBelow}
		}
		for _, o := range out {
			if o.Kind == b.Kind && SameDescent(o.Above, b.Above) {
				return
			}
		}
		out = append(out, b)
	}
	// every around relation is one BindAbove binding, at the first one's place: its descent holds every pair
	above, around := -1, [][2]uint32(nil)
	rels := ix.relationsOf(a, c.Set)
	ix.count(int64(len(rels.rs)))
	for _, rl := range rels.rs {
		switch rl.kind {
		case relOne:
			if c.Pointee {
				add(Binding{Kind: BindExact})
			} else {
				add(Binding{Kind: BindSame})
			}
		case relInside:
			switch {
			case c.Whole || c.Pointee:
				add(Binding{Kind: BindBelow})
			case rl.first.Step == cell && rl.first.Single:
				add(Binding{Kind: BindExact})
			case rl.first.Step == cell:
				add(Binding{Kind: BindBelow})
			}
		case relAround:
			if c.Whole {
				add(Binding{Kind: BindBelow})
				continue
			}
			if above < 0 {
				above = len(out)
				out = append(out, Binding{Kind: BindAbove})
			}
			around = append(around, rl.pair)
		case relSibling:
			add(Binding{Kind: BindSame})
		}
	}
	if above >= 0 && !c.Pointee {
		// the cell is all of an object inside the operand's when it is a pointee: no key names it below (nil)
		out[above].Above = newDescent(x, around, ix.ancestorsOf)
	}
	return out, rels.open
}

// RelateOpen is why Relate(a, c) reports open: a's or c's set's reason when one is Open, otherwise the reason of the
// first Open parent set the closure of their members reaches (an object inside what is unknown, by its stored parents
// and the index's same pairs, as Relate reads them). It is asked where Relate is open; ReasonInvalid when no Open set
// is found (which an open Relate never gives).
func (ix *Index) RelateOpen(a model.SetID, c Cell) model.Reason {
	x := ix.x
	for _, s := range [2]model.SetID{a, c.Set} {
		if r := x.Sets.Reason[s]; r != model.ReasonInvalid {
			return r
		}
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.work++
	todo := append(append([]uint32(nil), ix.membersOf(a)...), ix.membersOf(c.Set)...)
	seen := map[uint32]bool{}
	for len(todo) > 0 {
		m := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[m] {
			continue
		}
		seen[m] = true
		ix.work++
		if p := x.Objects.Parent[m]; p != model.SetID(model.NoIndex) {
			if r := x.Sets.Reason[p]; r != model.ReasonInvalid {
				return r
			}
			todo = append(todo, ix.membersOf(p)...)
		}
		todo = append(todo, ix.same[m]...)
	}
	return model.ReasonInvalid
}

// relationKind is how a member of an operand set stands to a member of a cell's set (Relate).
type relationKind uint8

const (
	relOne     relationKind = iota // the same object
	relInside                      // the operand's object is inside the cell's, by walks starting with a first step
	relAround                      // the cell's object is inside the operand's, by the walks of their pair
	relSibling                     // siblings: one object as a binding reads it
)

// relation is one distinct way members of two sets stand to each other: its kind; inside, the first step of a walk
// from the cell's object down to the operand's (Ancestry.FirstSteps); around, the pair of objects (operand, cell).
type relation struct {
	kind  relationKind
	first FirstStep
	pair  [2]uint32
}

// relations are the distinct relations of the members of two sets, and whether a pair of them, not one object, has
// an Open ancestry on either side (its relation is undecided beyond those listed).
type relations struct {
	rs   []relation
	open bool
}

// relationsOf are the distinct relations of the members of operand set a to those of cell set s, in the order Relate
// first meets them (each operand member, then each cell member; an inside pair's first steps sorted). Relate binds
// per relation and the cell's variable and flags alone, so a relation met again binds nothing new: the pairs are read
// once per pair of sets, never once per cell of the same objects (a callee's loop over n fields of one struct relates
// the n field objects to the same n objects for each field's variable: n² pairs per call, n calls, before they were
// listed once). An inside pair gives a relation per first step of its walks, an around pair its pair: every key path
// is kept, as the trajectories' edges, never enumerated.
func (ix *Index) relationsOf(a, s model.SetID) relations {
	key := [2]model.SetID{a, s}
	if rs, ok := ix.relations[key]; ok {
		return rs
	}
	var rs []relation
	open := false
	note := func(r relation) {
		if r.kind == relAround || !slices.Contains(rs, r) {
			rs = append(rs, r)
		}
	}
	cellMembers := ix.membersOf(s)
	for _, am := range ix.membersOf(a) {
		up := ix.ancestorsOf(am)
		ix.count(int64(len(cellMembers)))
		for _, sm := range cellMembers {
			if am == sm || ix.isSame(am, sm) {
				note(relation{kind: relOne})
				continue
			}
			down := ix.ancestorsOf(sm)
			open = open || up.Open || down.Open
			if up.Has(sm) {
				steps := up.FirstSteps(ix.x, sm)
				ix.count(int64(len(steps)))
				for _, f := range steps {
					note(relation{kind: relInside, first: f})
				}
				continue
			}
			if down.Has(am) {
				note(relation{kind: relAround, pair: [2]uint32{am, sm}})
				continue
			}
			if ix.siblings(am, sm) {
				note(relation{kind: relSibling})
			}
		}
	}
	ix.relations[key] = relations{rs: rs, open: open}
	ix.grew(len(ix.relations), capacity.SlotOf[[2]model.SetID, relations]())
	ix.grow(capacity.AllocBytes(int64(cap(rs)) * capacity.SizeOf[relation]()))
	return ix.relations[key]
}

// membersOf is Members(x, s), listed once per set.
func (ix *Index) membersOf(s model.SetID) []uint32 {
	if ms, ok := ix.members[s]; ok {
		return ms
	}
	ms := Members(ix.x, s)
	ix.count(int64(len(ms)))
	ix.members[s] = ms
	ix.grew(len(ix.members), capacity.SlotOf[model.SetID, []uint32]())
	ix.grow(capacity.AllocBytes(4 * int64(cap(ms))))
	return ms
}

// ancestorsOf is Ancestors(x, o), found once per object; the map is shared and never written.
func (ix *Index) ancestorsOf(o uint32) Ancestry {
	if up, ok := ix.ancestors[o]; ok {
		return up
	}
	up := Ancestors(ix.x, o)
	ix.count(up.steps)
	ix.ancestors[o] = up
	ix.grew(len(ix.ancestors), capacity.SlotOf[uint32, Ancestry]())
	ix.grow(capacity.HeapBytes(up.Down, nil))
	return up
}
