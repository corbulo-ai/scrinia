package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A closure with bases (Java's lambda or method reference, converted to its functional interface) is an instance of a
// type of its own whose one member is the closure itself (link nominalRelations): link stores it as a candidate of the
// interface's dispatch nodes with no implementer type key (DispatchCandidates.Recv zero). Such a candidate runs at a
// dispatch call only when the receiver is that closure's own value: an object, or another closure, arriving there is
// never it. Binding it for every arrival, as a candidate of no stated type is bound, ran every lambda of an interface
// wherever one value of it was called.

// closureSelves finds, per closure creation (an ObjClosure's value node), the callables it makes that some dispatch
// node lists as an untyped candidate: its selves (selfOf), and the set of such callables (selves).
func (vf *valueFlow) closureSelves() {
	gr := vf.gr
	cands := map[uint32]bool{}
	for k := range gr.candUntyped {
		cands[k[1]] = true
	}
	if len(cands) == 0 {
		return
	}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		for o, k := range f.x.Objects.Kind {
			if k != model.ObjClosure {
				continue
			}
			n := f.value(uint32(f.x.Objects.Op[o]))
			gr.creationTargets(n, func(t uint32, _ bool) {
				if cands[t] && !slices.Contains(vf.selfOf[n], t) {
					vf.selfOf[n] = append(vf.selfOf[n], t)
					vf.selves[t] = true
					vf.bytes += 8
				}
			})
		}
	}
}

// bindSelves binds dispatch site si (shape sh) to the callables creation c makes that node nd lists as its own
// type's member.
func (vf *valueFlow) bindSelves(si int32, sh *callShape, nd *vfNode, c uint32) {
	for _, t := range vf.selfOf[c] {
		if slices.Contains(nd.selves, t) {
			vf.bindOnce(si, sh, t)
		}
	}
}
