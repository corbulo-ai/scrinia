package cellbind

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Replaces reports whether write op w replaces, on variable p, the cell of a read whose base set is read: its Prev row
// for p is Strong (one object standing for one run-time object, a key that is not element-like) and its base set is
// the read's own (spec 8 §3.1). A Strong write through another object of a shared variable replaces that object's
// cell, not the read's.
func Replaces(b *model.Body, x *model.AcrossFacts, w, p uint32, read model.SetID) bool {
	pr, ok := PrevRow(x, w, p)
	if !ok || x.Prev.Strong[pr] == 0 {
		return false
	}
	set, ok := WriteSet(b, x, w)
	return ok && set == read
}

// OtherCodeBefore is the other-code node (variable oc) before write op w, its position among other code.
func OtherCodeBefore(x *model.AcrossFacts, w, oc uint32) Node {
	if pr, ok := PrevRow(x, w, oc); ok {
		return Node{Kind: x.Prev.Kind[pr], Ref: x.Prev.Ref[pr]}
	}
	return EntryNode
}

// CodeAfter are the other-code nodes that run last, on each path, between the memory nodes defs and a point whose
// other-code node is before: the nodes before stands for through merges, less each def's position among other code (a
// write's: the node before it, or the write itself; a merge's: the node at its block). stands: such a position is
// among them, so on some path to the point no other code runs after a def. Where each of defs is the one definition of
// its variable reaching the point, every path to the point, and to a merge between them, passes it: after is then all
// that ran later, and with none of it a def is the last word on every path. A write a call set lists was made since
// the other-code node before the call on some path only (model.AcrossCalls): on another one a call may have written
// the cell after it.
func CodeAfter(x *model.AcrossFacts, oc uint32, before Node, defs ...Node) (after []Node, stands bool) {
	ends := make([]Node, 0, 2*len(defs))
	for _, d := range defs {
		switch d.Kind {
		case model.MemDef:
			ends = append(ends, d, OtherCodeBefore(x, d.Ref, oc))
		case model.MemMerge:
			ends = append(ends, Node{Kind: x.MemMerges.Other[d.Ref], Ref: x.MemMerges.OtherRef[d.Ref]})
		case model.MemEntry:
			ends = append(ends, EntryNode)
		}
	}
	seen := []Node{before}
	for i := 0; i < len(seen); i++ {
		n := seen[i]
		if slices.Contains(ends, n) {
			stands = true
			continue
		}
		if n.Kind != model.MemMerge {
			after = append(after, n)
			continue
		}
		sp := x.MemMerges.In[n.Ref]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			if in := (Node{Kind: x.MemIn.Kind[k], Ref: x.MemIn.Ref[k]}); !slices.Contains(seen, in) {
				seen = append(seen, in)
			}
		}
	}
	return after, stands
}

// OtherCodeAt are the other-code nodes at memory node n's step back to node to of its variable: before the write n
// is; for a merge, at the end of each block to comes in from (the node at the merge's block where to is no input of it).
func OtherCodeAt(x *model.AcrossFacts, oc uint32, n, to Node) []Node {
	if n.Kind == model.MemDef {
		return []Node{OtherCodeBefore(x, n.Ref, oc)}
	}
	if n.Kind != model.MemMerge {
		return []Node{EntryNode}
	}
	m := &x.MemMerges
	at := Node{Kind: m.Other[n.Ref], Ref: m.OtherRef[n.Ref]}
	if at.Kind != model.MemMerge || m.Block[at.Ref] != m.Block[n.Ref] {
		return []Node{at}
	}
	var out []Node
	in, ocIn := m.In[n.Ref], m.In[at.Ref]
	for k := in.Off; k < in.Off+in.N; k++ {
		if (Node{Kind: x.MemIn.Kind[k], Ref: x.MemIn.Ref[k]}) != to {
			continue
		}
		for j := ocIn.Off; j < ocIn.Off+ocIn.N; j++ {
			if x.MemIn.From[j] == x.MemIn.From[k] {
				out = append(out, Node{Kind: x.MemIn.Kind[j], Ref: x.MemIn.Ref[j]})
			}
		}
	}
	if len(out) == 0 {
		return []Node{at}
	}
	return out
}

// Foreign reports whether object m was not created here: given by a caller or a callee, read from state, a package
// variable, or (a closure, a function, a method value, an interior object) flagged given; an allocation or a local's
// storage is made here whatever its cells hold. An object kind this reader does not know is foreign: it may be any object, so a write
// through it stays a source (lane rule 1: never a silent default that drops a write).
func Foreign(x *model.AcrossFacts, m uint32) bool {
	switch x.Objects.Kind[m] {
	case model.ObjParam, model.ObjCapture, model.ObjResult, model.ObjRead, model.ObjGlobal:
		return true
	case model.ObjAlloc, model.ObjStorage:
		// made here: given cells are no foreign identity (an aggregate copied in from what a caller gave, a
		// by-value parameter's storage); other code names it only once its address is handed on (ObjExposed)
		return false
	case model.ObjClosure, model.ObjFunction, model.ObjInterior, model.ObjBound, model.ObjUnbound:
		return x.Objects.Flags[m]&model.ObjGiven != 0
	case model.ObjInvalid:
	}
	return true
}
