package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A list router (derive across's listItems: a list display of held routes, Django's urlpatterns) lists the routes its
// elements register. Code that writes its contents otherwise — the variable holding it written again (reassigned, or
// `+=` a run-time value), or a read of it handed to a call (`.append(…)`, `.extend(…)`, any function) — may add routes
// no item lists: each such write is a place where the routes answer is not complete (routesStated), wherever it
// stands in the program. The joins are of stored rows: the package variables a list router is stored to (their
// write's link rows), their other writers and the calls their reads are operands of.

// listWriteNodes are the value nodes that write a list router's contents other than its elements: the other writes
// of a package variable a list router is stored to, and the calls (no wiring call) a read of it is an operand of.
func (gr *Graph) listWriteNodes() map[uint32]bool {
	gr.wiring.listWritesOnce.Do(func() {
		stores := map[uint32]bool{} // the writes storing a list router into its variable
		decls := map[uint32]bool{}  // those variables' declarations
		for _, f := range gr.fns {
			if f == nil || f.x == nil || f.absent {
				continue
			}
			w, o := &f.x.Wiring, &f.b.Ops
			for r := range w.Op {
				op := uint32(w.Op[r])
				if w.Kind[r] != model.ItemRouter || int(op) >= len(o.Kind) || o.Kind[op] != model.OpConstructCollection {
					continue
				}
				for i, k := range o.Kind {
					if k != model.OpGlobalWrite || uint32(o.B[i]) != op {
						continue
					}
					n := f.value(uint32(i))
					stores[n] = true
					gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
						if globalWrite(gr.Fwd.Kind[e]) {
							decls[gr.Fwd.To[e]] = true
						}
					})
				}
			}
		}
		out := map[uint32]bool{}
		for d := range decls {
			gr.Rev.Edges(d, graphaccess.FamLink, func(e uint32) {
				if x := gr.Rev.To[e]; globalWrite(gr.Rev.Kind[e]) && !stores[x] {
					out[x] = true
				}
			})
			gr.Fwd.Edges(d, graphaccess.FamLink, func(e uint32) {
				if gr.Fwd.Kind[e] != model.EdgeVGlobalRead {
					return
				}
				gr.Fwd.Edges(gr.Fwd.To[e], graphaccess.FamOperand, func(u uint32) {
					if x := gr.Fwd.To[u]; (gr.Op[x] == model.OpCall || gr.Op[x] == model.OpOpaqueCall) && !gr.wiringCall(x) {
						out[x] = true
					}
				})
			})
		}
		gr.wiring.listWrites = out
	})
	return gr.wiring.listWrites
}

// globalWrite reports whether link edge kind k writes a package variable (its initialiser, or a write).
func globalWrite(k model.EdgeKind) bool {
	return k == model.EdgeVGlobalWrite || k == model.EdgeVGlobalInit
}

// wiringCall reports whether call value n is a wiring call: its function holds a wiring item at it (a mount reads the
// router it is handed as a router, never as a write of its contents).
func (gr *Graph) wiringCall(n uint32) bool {
	f, i, ok := gr.opOf(n)
	if !ok || f.x == nil {
		return false
	}
	for _, op := range f.x.Wiring.Op {
		if uint32(op) == i {
			return true
		}
	}
	return false
}
