package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// rootedObjects is, per object of x, whether it is reached from a package variable: the least fixed point of
// "a package variable or an instance; or an interior or read object with a resolved parent set holding a rooted
// member", by one walk from the roots over the reversed parent-set edges (linear in the objects and set members;
// a walk from each object down its parents re-visits shared parents once per path, exponential in a DAG).
func rootedObjects(b *model.Body, x *model.AcrossFacts) []bool {
	n := len(x.Objects.Kind)
	rooted := make([]bool, n)
	children := make([][]uint32, n) // per object, the objects whose parent set holds it
	var queue []uint32
	for i := range n {
		m := uint32(i)
		k := x.Objects.Kind[m]
		if k == model.ObjGlobal || instance(b, x, m) {
			rooted[m] = true
			queue = append(queue, m)
			continue
		}
		p := x.Objects.Parent[m]
		if k != model.ObjInterior && k != model.ObjRead || p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
			continue
		}
		for _, pm := range cellbind.Members(x, p) {
			children[pm] = append(children[pm], m)
		}
	}
	for len(queue) > 0 {
		m := queue[0]
		queue = queue[1:]
		for _, c := range children[m] {
			if !rooted[c] {
				rooted[c] = true
				queue = append(queue, c)
			}
		}
	}
	return rooted
}
