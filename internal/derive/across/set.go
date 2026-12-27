package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// setID is an origin set's row in a sets interner.
type setID = model.SetID

// emptySet is the empty, closed origin set: row 0 of every sets interner.
const emptySet setID = 0

// sets interns origin sets: a closed set is a hash-consed trie over its members' Objects rows, so the same members
// are always one root and one setID; an Open set has a reason and no members, and absorbs every union (Open ∪ S =
// Open, the first reason in reason order). There is no size limit. A union recurses only over the structure its
// sides do not share, memoised per pair of nodes; every node it visits charges one unit.
type sets struct {
	w      *work
	t      *tries
	root   []trieID // per set: its trie; 0 for the empty and every Open set
	reason []model.Reason
	byRoot map[trieID]setID
	byOpen map[model.Reason]setID
}

func newSets(w *work) *sets {
	s := &sets{w: w, t: newTries(), byRoot: map[trieID]setID{}, byOpen: map[model.Reason]setID{}}
	s.ofRoot(0)
	return s
}

func (s *sets) ofRoot(r trieID) setID {
	if id, ok := s.byRoot[r]; ok {
		return id
	}
	id := setID(len(s.root))
	s.root, s.reason = append(s.root, r), append(s.reason, model.ReasonInvalid)
	s.byRoot[r] = id
	return id
}

// of is the closed set of the given objects (in any order, repeats allowed).
func (s *sets) of(objs ...uint32) setID {
	r := trieID(0)
	for _, o := range objs {
		s.w.Add(1)
		r = s.t.merge(r, s.t.leaf(uint64(o)), s.w)
	}
	return s.ofRoot(r)
}

// open is the Open set with reason r.
func (s *sets) open(r model.Reason) setID {
	if id, ok := s.byOpen[r]; ok {
		return id
	}
	id := setID(len(s.root))
	s.root, s.reason = append(s.root, 0), append(s.reason, r)
	s.byOpen[r] = id
	return id
}

// isOpen reports whether set id may miss objects, and why.
func (s *sets) isOpen(id setID) (model.Reason, bool) {
	r := s.reason[id]
	return r, r != model.ReasonInvalid
}

// at is set id's members in ascending order.
func (s *sets) at(id setID) []uint32 {
	var out []uint32
	s.t.each(s.root[id], s.w, func(k uint64) { out = append(out, uint32(k)) })
	return out
}

// len is how many members set id has.
func (s *sets) len(id setID) int { return s.t.len(s.root[id]) }

// union is a ∪ b: Open when either is (the smaller reason), otherwise the merged members.
func (s *sets) union(a, b setID) setID {
	ra, oa := s.isOpen(a)
	rb, ob := s.isOpen(b)
	switch {
	case a == b:
		return a
	case oa && ob:
		return s.open(min(ra, rb))
	case oa:
		return a
	case ob:
		return b
	}
	return s.ofRoot(s.t.merge(s.root[a], s.root[b], s.w))
}

// store writes the origin sets x.Origins, x.Returns, the interior objects' parents, the library rows' bases, held
// sets and invoked values and the sets of extra (renumbered in place) into x.Sets: a member's stored row is objs[its
// interned row].
func (s *sets) store(x *model.AcrossFacts, objs []uint32, extra []setID) {
	s.storeInto(&x.Sets, [][]setID{x.Origins.Set, x.Returns.Set, x.Objects.Parent, x.Library.Base, x.Library.Held, x.Library.Invoked, extra},
		func(k uint64) uint32 { return objs[k] })
}

// storeInto writes the sets the lists name into t, renumbering each set (in the order the lists first name it; an
// entry NoIndex names none) and each member: a member's stored key is row(its interned key). Each interned trie
// node is rebuilt once over the stored keys (a trie's shape depends on its keys), and the rebuilt nodes are written
// once each, children before parents (a reader expands a set in order from its root), so the stored sets share
// structure as the interned ones do.
func (s *sets) storeInto(t *model.SetTable, lists [][]setID, row func(k uint64) uint32) {
	nt := newTries()
	rebuilt := map[trieID]trieID{}
	var rebuild func(n trieID) trieID
	rebuild = func(n trieID) trieID {
		if r, ok := rebuilt[n]; ok {
			return r
		}
		s.w.Add(1)
		v := s.t.nodes[n]
		r := trieID(0)
		switch v.kind {
		case trieLeaf:
			r = nt.leaf(uint64(row(v.key)))
		case trieBranch:
			r = nt.merge(rebuild(v.l), rebuild(v.r), s.w)
		case trieEmpty:
		}
		rebuilt[n] = r
		return r
	}
	nodeRow := map[trieID]uint32{}
	var node func(n trieID) uint32
	node = func(n trieID) uint32 {
		if r, ok := nodeRow[n]; ok {
			return r
		}
		s.w.Add(1)
		v := nt.nodes[n]
		l, r := model.NoIndex, model.NoIndex
		if v.kind == trieBranch {
			l, r = node(v.l), node(v.r)
		}
		row := uint32(len(t.Key))
		t.Key, t.Bit, t.Left, t.Right = append(t.Key, uint32(v.key)), append(t.Bit, uint32(v.bit)), append(t.Left, l), append(t.Right, r)
		nodeRow[n] = row
		return row
	}
	setRow := map[setID]model.SetID{}
	for _, sets := range lists {
		s.w.Add(1)
		for n, id := range sets {
			s.w.Add(1)
			if id == setID(model.NoIndex) {
				continue // names no set (an object that is no interior or state read has no parents)
			}
			if r, ok := setRow[id]; ok {
				sets[n] = r
				continue
			}
			root := model.NoIndex
			if tr := rebuild(s.root[id]); tr != 0 {
				root = node(tr)
			}
			r := model.SetID(len(t.Root))
			t.Root, t.Reason = append(t.Root, root), append(t.Reason, s.reason[id])
			setRow[id] = r
			sets[n] = r
		}
	}
}
