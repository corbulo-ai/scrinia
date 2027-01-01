package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// inputSources are where a value enters the program from outside it (model.InputSource), as the catalogue states and
// the index stores it: the result a library call reads from outside (an AcrossLibrary PassExternal EndResult row:
// os.Getenv's Env), held on the call's value and, for a multi-result call, on the Extract of that result; the
// parameter of a repository function a library call invokes with a value from outside (a PassExternal
// EndCallbackParam row: net/http HandleFunc passes its handler's second parameter the Request); and a read of a
// library member or package variable a member rule states comes from outside (the aggregate portion's input read
// rows: os.Args, Args), and on the elements of the variable it reads (inputElements). A node no stored row states a
// source for holds none. Held once at load
// (holdInputSources), read only after.
func init() {
	registerAttrs(&heldAttr{Name: "inputSources", Carriers: kinds(KindValue, KindElems), Vocab: enumVocab(model.InputSourceValues()),
		Valid: func(v uint32) bool { return model.InputSource(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			for _, s := range gr.inputOf[n] {
				visit(uint32(s))
			}
		}})
	// writtenSources are where the values a library call writes into memory below its operands come from, when they
	// come from outside the program (an AcrossLibrary PassExternal EndMemory row: env.Parse fills the struct its
	// argument points to from the environment), held on the call's value. They state what the call writes, never
	// what the call's own result is (its result is its error: inputSources holds none of them).
	registerAttrs(&heldAttr{Name: "writtenSources", Carriers: kinds(KindValue), Vocab: enumVocab(model.InputSourceValues()),
		Valid: func(v uint32) bool { return model.InputSource(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			for _, s := range gr.writtenOf[n] {
				visit(uint32(s))
			}
		}})
}

// addInput holds source s on value v, once.
func (gr *Graph) addInput(v uint32, s model.InputSource) {
	if !slices.Contains(gr.inputOf[v], s) {
		gr.inputOf[v] = append(gr.inputOf[v], s)
	}
}

// inputElements holds source s on the elements of the package variable read v reads (its declaration's stored
// VGlobalRead row): what a rule states of a variable's value it states of the elements the value holds (os.Args[1]
// is an element of os.Args), which a read of an element reaches as that declaration's elements node.
func (gr *Graph) inputElements(v uint32, s model.InputSource) {
	gr.Rev.Edges(v, graphaccess.FamLink, func(k uint32) {
		d := gr.Rev.To[k]
		if gr.Rev.Kind[k] != model.EdgeVGlobalRead || gr.Kinds[d] != KindDecl {
			return
		}
		dk := gr.decl[d-gr.declBase]
		dk.Plane = KindElems
		if e, ok := gr.Decls[dk]; ok {
			gr.addInput(e, s)
		}
	})
}

// paramInputs holds the sources of the parameters f's wiring items name as receiving a request value (a parameter
// decorator's ItemRequestParam: NestJS's @Body() names its parameter the request's body): the parameter of each
// callable of the item's Callable key at its SubParam. A generation stored before the Source column has none.
func (gr *Graph) paramInputs(f *fnInfo) {
	w := &f.x.Wiring
	if len(w.Source) != len(w.Op) {
		return
	}
	for r := range w.Op {
		if w.Kind[r] != model.ItemRequestParam || w.Source[r] == model.InputInvalid || w.Callable[r] == (model.KeyHash{}) {
			continue
		}
		for _, c := range gr.byKey[w.Callable[r]] {
			if !gr.Fn(c) || gr.fns[c].absent {
				continue
			}
			if p, _, ok := gr.fns[c].paramFor(w.SubParam[r]); ok {
				gr.addInput(gr.fns[c].value(p), w.Source[r])
				if s := w.Path[r]; s != model.NoStr {
					gr.boundKeys[gr.fns[c].value(p)] = f.x.Strings.At(s)
				}
			}
		}
	}
}

// holdInputSources holds inputSources from every function's stored library rows (after the stored rows' CSR: the
// invoked callables are read from its creation rows, as invokeRows reads them).
func (gr *Graph) holdInputSources() {
	gr.inputOf, gr.writtenOf = map[uint32][]model.InputSource{}, map[uint32][]model.InputSource{}
	gr.boundKeys = map[uint32]string{}
	for u, p := range gr.aggs {
		if p == nil {
			continue // an absent portion: its unit holds none, counted at its load (holdAggregates)
		}
		ir := &p.Inputs
		for r := range ir.Callable {
			// a read in a function with no held body (its derive is absent) has no value node to hold it, as a label
			if v, ok := gr.opNode(uint32(u), ir.Callable[r], ir.Op[r]); ok {
				gr.addInput(v, ir.Source[r])
				gr.inputElements(v, ir.Source[r])
			}
		}
	}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		gr.paramInputs(f)
		l, o := &f.x.Library, &f.b.Ops
		results := map[[2]uint32][]model.InputSource{} // (call op, result slot) → its sources
		for n := range l.Call {
			if l.Pass[n] != model.PassExternal {
				continue
			}
			c, src := uint32(l.Call[n]), l.Source[n]
			switch l.End[n] {
			case model.EndResult:
				gr.addInput(f.value(c), src)
				r := [2]uint32{c, l.To[n]}
				results[r] = append(results[r], src)
			case model.EndCallbackParam:
				gr.invokedRowCallables(f, n, func(g *fnInfo) {
					if p, _, ok := g.paramFor(l.Slot[n]); ok {
						gr.addInput(g.value(p), src)
					}
				})
			case model.EndMemory:
				if !slices.Contains(gr.writtenOf[f.value(c)], src) {
					gr.writtenOf[f.value(c)] = append(gr.writtenOf[f.value(c)], src)
				}
			case model.LibraryEndInvalid, model.EndCallbackResult, model.EndMethod, model.EndCallback, model.EndIndex, model.EndRead:
			}
		}
		if len(results) == 0 {
			continue
		}
		for i, k := range o.Kind {
			if k != model.OpExtract {
				continue
			}
			for _, src := range results[[2]uint32{uint32(o.A[i]), uint32(o.B[i])}] {
				gr.addInput(f.value(uint32(i)), src)
			}
		}
	}
}
