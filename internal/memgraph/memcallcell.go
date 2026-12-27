package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a fact on a function's other-code chain asks of a call: the cells its read, or the cell it carries, reads there.
// A read of a struct whole reads one cell, all of it; when the value followed is at a member of it (the fact's member
// path, memmember.go), the call matters only where it writes that member. The path is resolved against the objects the
// function names inside the read's (Objects.Parent and Key: an address of i.Status is the object under i by Status), so
// the question of the call is the one a read of the member itself asks: `row.Scan(&i.ID, &i.Status); return i`, read as
// r.Status by a caller, asks of the Scan what a read of i.Status after it does.

// callCell is one cell a fact asks a call about.
type callCell struct {
	cellbind.Cell
	read uint32 // the cell read whose follow asks (cellKey.read)
	path string // where the followed value is in the cell's objects, the cell's own member first; "" not known: any of it
	// apart: no object of the function is the member the path goes on to below the cell, so an operand whose objects
	// lie inside the cell is another member's
	apart bool
	// whole: the read reads its objects whole and the followed value may be any of it: a write of any part of them held
	// in place is one of it
	whole bool
}

// cellsAtCall are the cells the fact carrying id asks a call of f (o: its predicate facts) about: a read's own reads,
// each of its cells; a cell of f, that cell, at the member its path names.
func (r *run) cellsAtCall(f *fnInfo, o *objFn, id uint32) []callCell {
	gr := r.gr
	owner := gr.callableOf(f)
	c, isCell := gr.cellAt(id)
	if !isCell {
		var out []callCell
		acc, _ := gr.accessOf(id)
		own := r.backPath(gr.enteredPath(id, "")) // the member the read names: its value is no other member's
		for _, rc := range o.reads[id] {
			v := cellbind.VarOf(f.x, rc.part)
			out = append(out, callCell{Cell: cellbind.Cell{Var: v, Set: rc.set}, read: id, path: own,
				whole: acc == accessWhole && slices.Contains(o.own[id], v)})
		}
		return out
	}
	if c.owner != owner || c.hidden || c.role != cellOwn && c.role != cellCaller && c.role != cellEntered {
		return nil
	}
	out := []callCell{gr.memberCell(f, c)}
	if c.role == cellOwn {
		// the variables besides the read's own that may hold the cell: writes through a pointer of its type, or of a
		// place not known
		for _, rc := range o.reads[c.read] {
			if rc.set == c.set && belowContext(f.x, rc.part) {
				out = append(out, callCell{Cell: cellbind.Cell{Var: cellbind.VarOf(f.x, rc.part), Set: rc.set}, read: c.read, path: c.path})
			}
		}
	}
	return out
}

// memberCell is cell c of f at the member its path names: down the path as far as f names an object there, from the
// objects of the cell's set (a path of two members goes on under the objects of the first).
func (gr *Graph) memberCell(f *fnInfo, c cellKey) callCell {
	out := callCell{Cell: cellbind.Cell{Var: c.v, Set: c.set}, read: c.read, path: c.path}
	x := f.x
	within := cellbind.Members(x, c.set)
	for path := c.path; path != ""; {
		head, owner, rest, ok := pathHeadOwned(path)
		if !ok {
			return out
		}
		var at []uint32
		under := model.SetID(model.NoIndex)
		for m, k := range x.Objects.Kind {
			p := x.Objects.Parent[m]
			if k != model.ObjInterior || p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
				continue
			}
			op := f.value(uint32(x.Objects.Op[m]))
			if _, name := gr.pathAccessOf(op); name != head || gr.memberOwner(op) != owner || !cellbind.MeetsAny(x, p, within) {
				continue
			}
			if len(at) > 0 && p != under {
				return out // named under several sets: the member is not narrowed further
			}
			at, under = append(at, uint32(m)), p
		}
		if len(at) == 0 {
			out.apart = true
			return out
		}
		if v := (cellbind.Var{Kind: x.Objects.KeyKind[at[0]], Key: x.Objects.Key[at[0]], Flavor: model.FlavorCell}); v.Kind != out.Var.Kind || v.Key != out.Var.Key {
			out.Var, out.Set = v, under
		}
		out.path, within, path = path, at, rest
	}
	return out
}

// inPlace reports whether an object of set a is held in place inside an object of set s, by its stored parents.
func inPlace(x *model.AcrossFacts, a, s model.SetID) bool {
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[s] != model.ReasonInvalid {
		return false
	}
	of := cellbind.Members(x, s)
	seen := map[uint32]bool{}
	todo := cellbind.Members(x, a)
	for len(todo) > 0 {
		m := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		p := x.Objects.Parent[m]
		if seen[m] || x.Objects.Kind[m] != model.ObjInterior || p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
			continue
		}
		seen[m] = true
		up := cellbind.Members(x, p)
		for _, o := range up {
			if slices.Contains(of, o) {
				return true
			}
		}
		todo = append(todo, up...)
	}
	return false
}
