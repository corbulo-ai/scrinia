package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The wiring record's instances held (WiringRecord Inst*, wiringinst.go), joined at load:
//   - FamInstance: a wiring item → the call value of each of its instances (the call of the wrapper reaching the
//     item with a constant path);
//   - FamInstanceHandler: an instance's call value → the callables its handler argument is.
//
// An instance's call value holds instPath (its path) and instMethod (its method), read from the record.
const (
	FamInstance graphaccess.Family = 57 + iota
	FamInstanceHandler
)

func init() {
	Families = append(Families, FamInstance, FamInstanceHandler)
	familyNames[FamInstance] = "instance"
	familyNames[FamInstanceHandler] = "instance-handler"
	familyDecls[FamInstance] = famDecl{Fanout: PerSite, Pairs: []pair{{KindWiring, KindValue}}}
	familyDecls[FamInstanceHandler] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCallable}}}
	registerAttrs(
		&heldAttr{Name: "instCompl", Carriers: kinds(KindWiring), Vocab: enumVocab(model.CompletenessValues()), Unknown: wiringFailed,
			Valid: func(v uint32) bool { return model.Completeness(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if x, ok := gr.wiringItem(n); ok && gr.wiring.rec.InstCompl[x] != model.CompletenessInvalid {
					visit(uint32(gr.wiring.rec.InstCompl[x]))
				}
			}},
		&heldAttr{Name: "instPath", Carriers: kinds(KindValue), Unknown: wiringFailed, Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, k := range gr.wiring.inst[n] {
				visit(gr.wiring.rec.Strings.At(gr.wiring.rec.InstPath[k]))
			}
		}},
		&heldAttr{Name: "instMethod", Carriers: kinds(KindValue), Vocab: enumVocab(model.RequestMethodValues()), Unknown: wiringFailed,
			Valid: func(v uint32) bool { return model.RequestMethod(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				for _, k := range gr.wiring.inst[n] {
					visit(uint32(gr.wiring.rec.InstMethod[k]))
				}
			}},
	)
}

// wiringFailed is why an instance attribute of node n is not known where the generation's wiring run failed alone at
// publication (its record Absent): the run's reason, at every wiring item and every call value (an instance
// is a call's); ReasonInvalid otherwise.
func wiringFailed(gr *Graph, n uint32) model.Reason {
	if gr.wiring.absent == model.ReasonInvalid {
		return model.ReasonInvalid
	}
	switch gr.Kinds[n] {
	case KindWiring:
		return gr.wiring.absent
	case KindValue:
		if gr.Op[n] == model.OpCall {
			return gr.wiring.absent
		}
	}
	return model.ReasonInvalid
}

// instanceRows appends the record's instance rows, and indexes each instance by its call value (Graph.wiring.inst).
// A span or a node the record names past its columns fails the load.
func (gr *Graph) instanceRows(rows []row) ([]row, error) {
	w := gr.wiring.rec
	gr.wiring.inst = map[uint32][]uint32{}
	if len(w.Inst) != len(w.Fn) || len(w.InstCompl) != len(w.Fn) || len(w.InstReason) != len(w.Fn) ||
		len(w.InstOp) != len(w.InstFn) || len(w.InstPath) != len(w.InstFn) || len(w.InstMethod) != len(w.InstFn) ||
		len(w.InstHandlers) != len(w.InstFn) {
		return nil, fmt.Errorf("%w: the wiring record's instance columns differ", store.ErrCorrupt)
	}
	for x, n := range gr.wiring.node {
		sp := w.Inst[x]
		if sp.Off+sp.N > uint32(len(w.InstFn)) {
			return nil, fmt.Errorf("%w: the wiring record's item %d names instances past its columns", store.ErrCorrupt, x)
		}
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			c := w.InstFn[k]
			if int(c) >= len(gr.fns) {
				return nil, fmt.Errorf("%w: the wiring record's instance %d names call-layer node %d of %d", store.ErrCorrupt, k, c, len(gr.fns))
			}
			f := gr.fns[c]
			if f == nil || n == model.NoIndex {
				continue // not held: a per-scope load
			}
			if w.InstOp[k] >= uint32(len(f.b.Ops.Kind)) {
				return nil, fmt.Errorf("%w: the wiring record's instance %d names op %d of %s", store.ErrCorrupt, k, w.InstOp[k], gr.NodeID(c))
			}
			v := f.value(w.InstOp[k])
			gr.wiring.inst[v] = append(gr.wiring.inst[v], k)
			rows = append(rows, row{from: n, to: v, fam: FamInstance})
			hs := w.InstHandlers[k]
			if hs.Off+hs.N > uint32(len(w.InstHandlerTo)) {
				return nil, fmt.Errorf("%w: the wiring record's instance %d names handlers past its columns", store.ErrCorrupt, k)
			}
			for _, h := range w.InstHandlerTo[hs.Off : hs.Off+hs.N] {
				rows = append(rows, row{from: v, to: h, fam: FamInstanceHandler})
			}
		}
	}
	return rows, nil
}
