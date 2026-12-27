package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// MemNode describes memory node n: its kind and reference, its variable's kind, and the kind of the variable's owner
// object (model.ObjInvalid for the shared variable).
func (gr *Graph) MemNode(n uint32) (model.MemNodeKind, uint32, model.PartitionKind, model.ObjectKind) {
	f := gr.fns[gr.Owner[n]]
	mk := f.keys[n-f.off[2]]
	ow, ok := model.ObjInvalid, f.x.Partitions.Owner[mk.part]
	if ok != model.NoIndex {
		ow = f.x.Objects.Kind[ok]
	}
	return mk.kind, mk.ref, f.x.Partitions.Kind[mk.part], ow
}

// nodeBytes are the bytes one node takes in the per-node columns, each its element's size: Kinds (Kind), Owner
// (uint32), Op (model.OpKind), Flags (Flag, a uint64), Why (model.Reason) and Exit (model.ExitKind).
var nodeBytes = int(size[Kind]() + size[uint32]() + size[model.OpKind]() +
	size[Flag]() + size[model.Reason]() + size[model.ExitKind]())

// heldBytes are the bytes of the held adjacency (both directions: per node its offset, per edge its columns) and of
// the per-node columns.
func (gr *Graph) heldBytes() (adj, nodes int) {
	n := len(gr.Kinds)
	return 2 * (int(size[uint32]())*(n+1) + edgeBytes*len(gr.Fwd.To)), n * nodeBytes
}

// Fn reports whether call-layer node c is a repository callable with a body.
func (gr *Graph) Fn(c uint32) bool { return int(c) < len(gr.fns) && gr.fns[c] != nil }

// Value is the node of value op (or merge) i of callable c.
func (gr *Graph) Value(c, i uint32) (uint32, bool) {
	if !gr.Fn(c) || i >= gr.fns[c].n[0] {
		return 0, false
	}
	return gr.fns[c].value(i), true
}

// Local is node n's index inside its callable's range of its kind (model.NoIndex for a node no callable owns).
func (gr *Graph) Local(n uint32) uint32 {
	if gr.Owner[n] == model.NoIndex {
		return model.NoIndex
	}
	f := gr.fns[gr.Owner[n]]
	for k, kind := range localKinds {
		if kind == gr.Kinds[n] {
			return n - f.off[k]
		}
	}
	return model.NoIndex
}

// otherCode reports whether node n is a memory node of an other-code partition.
func (gr *Graph) otherCode(n uint32) bool { return int(n) < len(gr.oc) && gr.oc[n] }
