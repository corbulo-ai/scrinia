package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// layered is a function's facts whose objects form a DAG: layer 0 holds one object of kind root, and every object of
// a later layer is an interior object whose parent set holds both objects of the layer above (two per layer), so the
// number of parent paths from the last layer doubles per layer. cycle adds a set whose members include the object
// itself; open marks the last layer's parent set Open.
func layered(layers int, root model.ObjectKind, cycle, open bool) *model.AcrossFacts {
	x := &model.AcrossFacts{}
	o, s := &x.Objects, &x.Sets
	addObj := func(k model.ObjectKind, parent model.SetID) uint32 {
		o.Kind = append(o.Kind, k)
		o.Op = append(o.Op, model.OpIx(model.NoIndex))
		o.Parent = append(o.Parent, parent)
		return uint32(len(o.Kind) - 1)
	}
	addSet := func(a, b uint32, reason model.Reason) model.SetID {
		leaf := func(m uint32) uint32 {
			s.Key, s.Bit, s.Left, s.Right = append(s.Key, m), append(s.Bit, 0), append(s.Left, model.NoIndex), append(s.Right, model.NoIndex)
			return uint32(len(s.Key) - 1)
		}
		l, r := leaf(a), leaf(b)
		s.Key, s.Bit, s.Left, s.Right = append(s.Key, 0), append(s.Bit, 1), append(s.Left, l), append(s.Right, r)
		s.Root, s.Reason = append(s.Root, uint32(len(s.Key)-1)), append(s.Reason, reason)
		return model.SetID(len(s.Root) - 1)
	}
	top := addObj(root, model.SetID(model.NoIndex))
	prev := [2]uint32{top, top}
	for l := 1; l < layers; l++ {
		reason := model.ReasonInvalid
		if open && l == layers-1 {
			reason = model.ReasonOutsideCode
		}
		p := addSet(prev[0], prev[1], reason)
		prev = [2]uint32{addObj(model.ObjInterior, p), addObj(model.ObjRead, p)}
	}
	if cycle {
		// an interior object whose parent set holds itself and the last layer
		self := uint32(len(o.Kind))
		p := addSet(self, prev[0], model.ReasonInvalid)
		addObj(model.ObjInterior, p)
	}
	return x
}

// rootedByWalk is the definition globalRooted had: a walk down every parent path, bounded by the object count.
func rootedByWalk(b *model.Body, x *model.AcrossFacts, m uint32, depth int) bool {
	k := x.Objects.Kind[m]
	if k == model.ObjGlobal || instance(b, x, m) {
		return true
	}
	p := x.Objects.Parent[m]
	if k != model.ObjInterior && k != model.ObjRead || p == model.SetID(model.NoIndex) || depth > len(x.Objects.Kind) ||
		x.Sets.Reason[p] != model.ReasonInvalid {
		return false
	}
	for _, pm := range cellbind.Members(x, p) {
		if rootedByWalk(b, x, pm, depth+1) {
			return true
		}
	}
	return false
}

func TestRootedObjects_sameAsTheWalk(t *testing.T) {
	t.Parallel()
	b := &model.Body{}
	for _, tt := range []struct {
		name        string
		root        model.ObjectKind
		cycle, open bool
	}{
		{"rooted at a package variable", model.ObjGlobal, false, false},
		{"rooted nowhere", model.ObjAlloc, false, false},
		{"a cycle under a rooted chain", model.ObjGlobal, true, false},
		{"a cycle under an unrooted chain", model.ObjAlloc, true, false},
		{"an open parent set cuts the chain", model.ObjGlobal, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			x := layered(9, tt.root, tt.cycle, tt.open)
			got := rootedObjects(b, x)
			for m := range x.Objects.Kind {
				require.Equal(t, rootedByWalk(b, x, uint32(m), 0), got[m], "object %d", m)
			}
		})
	}
}

// TestRootedObjects_linearOnADAG: 60 layers have 2^59 parent paths from the last layer; the walk does not end in
// any test timeout, the fixed point visits each object and set member once.
func TestRootedObjects_linearOnADAG(t *testing.T) {
	t.Parallel()
	x := layered(60, model.ObjAlloc, true, false)
	got := rootedObjects(&model.Body{}, x)
	for m, r := range got {
		require.False(t, r, "object %d", m)
	}
	x = layered(60, model.ObjGlobal, false, false)
	for m, r := range rootedObjects(&model.Body{}, x) {
		require.True(t, r, "object %d", m)
	}
}
