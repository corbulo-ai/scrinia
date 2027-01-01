package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Families of the program's wiring, joins of the stored wiring rows (Across.Wiring) made at load, numbered in this
// file's fixed range 50–59 (famCount bounds them) and registered in the init below:
//   - FamHandler: a wiring item → the callable its handler is (its Callable key, a declaration of the repository;
//     Aux the item's kind);
//   - FamRouterOperand: a wiring item → the value of its router operand (RouterOperand of its call);
//   - FamMakes: a wiring item that makes a router → where that router appears: the call's result slot SubSlot (the
//     call's value or its Extract) and the parameter SubParam of the function in Handler.
//   - FamHandlerOperand: a wiring item → the value of its handler operand (the call operand whose origin set is the
//     item's Handler set, by the Origins rows of the call).
//   - FamOrderEntry: a wiring item first in its function's registration order (PrevEntry) → each Pass item at a call
//     that runs the function (the call's call rows, through dispatch nodes): the callers' order goes
//     on before the call.
const (
	FamHandler graphaccess.Family = 50 + iota
	FamRouterOperand
	FamMakes
	FamHandlerOperand
	FamOrderEntry
)

func init() {
	Families = append(Families, FamHandler, FamRouterOperand, FamMakes, FamHandlerOperand, FamOrderEntry)
	familyNames[FamHandler] = "handler"
	familyNames[FamRouterOperand] = "router-operand"
	familyNames[FamMakes] = "makes"
	familyNames[FamHandlerOperand] = "handler-operand"
	familyNames[FamOrderEntry] = "order-entry"
}

// fnWiringRows appends callable f's wiring rows.
func (gr *Graph) fnWiringRows(out []row, f *fnInfo, clock *famClock) []row {
	clock.mark(FamHandler)
	w := &f.x.Wiring
	b := f.b
	nops := uint32(len(b.Ops.Kind))
	value := func(op, s uint32) (uint32, bool) {
		v, ok := b.CallOperand(model.OpIx(op), s)
		if !ok || uint32(v) >= nops {
			return 0, false
		}
		return f.value(uint32(v)), true
	}
	var zero model.KeyHash
	for r := range w.Op {
		item, op := f.off[5]+uint32(r), uint32(w.Op[r])
		if op >= nops {
			continue
		}
		var handlers []uint32
		if w.Callable[r] != zero {
			handlers = gr.byKey[w.Callable[r]]
			for _, c := range handlers {
				out = append(out, row{from: item, to: c, fam: FamHandler, aux: uint32(w.Kind[r])})
			}
		}
		if w.RouterOperand[r] != 0 {
			if v, ok := value(op, w.RouterOperand[r]); ok {
				out = append(out, row{from: item, to: v, fam: FamRouterOperand, slot: w.RouterOperand[r]})
			}
		}
		if h := w.Handler[r]; h != model.SetID(model.NoIndex) {
			o := &f.x.Origins
			hop := uint32(w.HandlerOp[r]) // the call holding the handler operand: op, or the call applying a decorator
			for k := range o.Op {         // hop is a call op of the body (handlerOpsValid, at the load)
				if uint32(o.Op[k]) == hop && o.Set[k] == h {
					if v, ok := value(hop, o.Operand[k]); ok {
						out = append(out, row{from: item, to: v, fam: FamHandlerOperand, slot: o.Operand[k]})
					}
				}
			}
		}
		if g := handlerGlobal(w, uint32(r)); g != zero {
			// the handler is a module's global (catalog Wiring.Member): the row names the global's declaration, whose
			// writers give its value; a module with no such global has none (the run states the item Open)
			if d, ok := gr.Decls[DeclKey{Unit: gr.cl.Nodes.Unit[gr.Owner[item]], Key: g, Plane: KindDecl}]; ok {
				out = append(out, row{from: item, to: d, fam: FamHandlerOperand})
			}
		}
		if w.Kind[r] == model.ItemPass {
			gr.callTargetsOf(f.value(op), func(t uint32) {
				tf := gr.fns[t]
				if tf == nil || tf.absent {
					return
				}
				tw := &tf.x.Wiring
				for i := range tw.Op {
					if tw.PrevKind[i] == model.WiringPrevEntry {
						out = append(out, row{from: tf.off[5] + uint32(i), to: item, fam: FamOrderEntry})
					}
				}
			})
		}
		sub := w.SubKind[r]
		if sub == model.WiringSubResult || sub == model.WiringSubBoth {
			if w.SubSlot[r] == 0 {
				out = append(out, row{from: item, to: f.value(objectMade(b, op)), fam: FamMakes})
			}
			for i, k := range b.Ops.Kind {
				if k == model.OpExtract && uint32(b.Ops.A[i]) == op && uint32(b.Ops.B[i]) == w.SubSlot[r] {
					out = append(out, row{from: item, to: f.value(uint32(i)), fam: FamMakes})
				}
			}
		}
		if sub == model.WiringSubCallbackParam || sub == model.WiringSubBoth {
			if len(handlers) == 0 && w.Callable[r] == zero {
				if v, ok := b.CallOperand(model.OpIx(w.HandlerOp[r]), w.HandlerSlot[r]); ok && uint32(v) < nops {
					handlers = gr.functionKept(b, model.OpIx(v))
				}
			}
			for _, c := range handlers {
				if hf := gr.fns[c]; hf != nil {
					if p, ok := hf.params[w.SubParam[r]]; ok {
						out = append(out, row{from: item, to: hf.value(p), fam: FamMakes, slot: w.SubParam[r]})
					}
				}
			}
		}
	}
	return out
}

// objectMade is the op whose value is what call op makes: the call, or, where the class is held (Starlette(…)), the object its constructor
// is run on, which returns nothing.
func objectMade(b *model.Body, op uint32) uint32 {
	if b.Ops.Kind[op] != model.OpCall {
		return op
	}
	if o := b.Ops.B[op]; o != model.NoOperand && uint32(o) < op && b.Ops.Kind[o] == model.OpConstructObject {
		if s := calledSym(b, model.OpIx(op)); symRecv(b, s) == "" || nameOfSym(b, s) == "__init__" {
			return uint32(o)
		}
	}
	return op
}

// functionKept is the function that value v of b, a read of a module's global, is: the one the program's only write of the global
// keeps there (export const routes = async (server) => …).
func (gr *Graph) functionKept(b *model.Body, v model.OpIx) []uint32 {
	for b.Ops.Kind[v] == model.OpConvert && b.Ops.A[v] < model.Operand(v) {
		v = model.OpIx(b.Ops.A[v])
	}
	if b.Ops.Kind[v] != model.OpGlobalRead {
		return nil
	}
	gr.functionsOnce.Do(func() {
		gr.functionsKept = map[model.KeyHash][]uint32{}
		writes := map[model.KeyHash]int{}
		for _, f := range gr.fns {
			if f == nil || f.absent {
				continue
			}
			for i, k := range f.b.Ops.Kind {
				if k != model.OpGlobalWrite {
					continue
				}
				key := symbolKey(f.b, model.SymIx(f.b.Ops.A[i]))
				writes[key]++
				delete(gr.functionsKept, key)
				x := f.b.Ops.B[i]
				if writes[key] > 1 || int(x) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[x] != model.OpClosure && f.b.Ops.Kind[x] != model.OpFuncRef {
					continue
				}
				if fs := gr.functionMade(f.b, x); len(fs) == 1 {
					gr.functionsKept[key] = fs
				}
			}
		}
	})
	return gr.functionsKept[symbolKey(b, model.SymIx(b.Ops.A[v]))]
}

// functionMade is the function that op x of b, a function reference or a closure, makes. A closure's symbol has as its ordinal its
// place among the closures of its function; the function's own key counts those of its name from 1, so one name of several is none.
func (gr *Graph) functionMade(b *model.Body, x model.Operand) []uint32 {
	s := model.SymIx(b.Ops.A[x])
	if b.Ops.Kind[x] == model.OpFuncRef {
		return gr.byKey[symbolKey(b, s)]
	}
	k := model.StableKey{Package: symText(b, b.Syms.Pkg[s]), Receiver: symText(b, b.Syms.Recv[s]), Name: symText(b, b.Syms.Name[s]), Ordinal: 1}
	again := k
	again.Ordinal = 2
	if len(gr.byKey[again.Hash()]) > 0 {
		return nil
	}
	return gr.byKey[k.Hash()]
}

// handlerGlobal is row r's HandlerGlobal: zero for a generation stored before the column (model 190), whose items
// name no module's global.
func handlerGlobal(w *model.AcrossWiring, r uint32) model.KeyHash {
	if int(r) >= len(w.HandlerGlobal) {
		return model.KeyHash{}
	}
	return w.HandlerGlobal[r]
}

// routeHandlerMarks holds every callable an HTTP route item's stored handler row names (Graph.routeHandlers).
func (gr *Graph) routeHandlerMarks() {
	gr.routeHandlers = map[uint32]bool{}
	for n, k := range gr.Kinds {
		if k != KindWiring {
			continue
		}
		w, i, ok := gr.wiringOf(uint32(n))
		if !ok || w.Entry[i] != model.EntryHTTPRoute {
			continue
		}
		gr.Fwd.Edges(uint32(n), FamHandler, func(e uint32) {
			if c := gr.Fwd.To[e]; gr.Kinds[c] == KindCallable {
				gr.routeHandlers[c] = true
			}
		})
		gr.Fwd.Edges(uint32(n), FamInstance, func(e uint32) { // a wrapper's registration: its instances' handlers
			gr.Fwd.Edges(gr.Fwd.To[e], FamInstanceHandler, func(h uint32) { gr.routeHandlers[gr.Fwd.To[h]] = true })
		})
	}
}
