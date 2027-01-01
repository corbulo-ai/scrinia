package memgraph

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A class that is read as a value may be constructed where the value goes: const P = dev ? A : B; new P(), or <Boundary>, which React
// constructs. The class of such a new is not known there, so the constructor's callers are not all known: it is not one that nobody calls.
// Reading or calling a member of the class (A.create(), whose receiver it is), a test for it (x instanceof A) and new A() itself take no value of it.

// constructedUnseen are the constructors of the classes that some operation takes the value of, found on first use.
func (gr *Graph) constructedUnseen() map[uint32]bool {
	gr.takenOnce.Do(func() {
		taken := map[string]bool{} // by the class's key
		for _, f := range gr.fns {
			if f == nil || f.absent {
				continue
			}
			var classes map[uint32]string // the reads of a class
			for i, k := range f.b.Ops.Kind {
				if k != model.OpGlobalRead {
					continue
				}
				if s := f.b.Ops.A[i]; int(s) >= len(f.b.Syms.Kind) || f.b.Syms.Kind[s] != model.SymType {
					continue
				}
				gr.Rev.Edges(f.value(uint32(i)), graphaccess.FamLink, func(e uint32) {
					if d := gr.Rev.To[e]; gr.Rev.Kind[e] == model.EdgeVGlobalRead && gr.Kinds[d] == KindDecl {
						if classes == nil {
							classes = map[uint32]string{}
						}
						classes[uint32(i)] = gr.keys[d]
					}
				})
			}
			if classes == nil {
				continue
			}
			for i, k := range f.b.Ops.Kind {
				model.ValueOperands(f.b, i, func(v model.OpIx, slot uint32) {
					key, ok := classes[uint32(v)]
					member := slot == 0 && (k == model.OpFieldRead || k == model.OpFuncRef || k == model.OpFieldWrite) || slot == 1 && k == model.OpCall
					if ok && !member && k != model.OpTypeAssert {
						taken[key] = true
					}
				})
			}
		}
		gr.taken = map[uint32]bool{}
		for c := range gr.fns {
			if class, ok := strings.CutSuffix(gr.keys[uint32(c)], ".constructor"); ok && taken[class] {
				gr.taken[uint32(c)] = true
			}
		}
	})
	return gr.taken
}
