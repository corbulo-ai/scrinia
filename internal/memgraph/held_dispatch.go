package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// How a call's callee is resolved, per call (the unit edges state it per unit pair): the call's own link
// rows, read as stored.
const (
	dispatchExact         = "exact"          // one row, exact, to one declaration (a static call)
	dispatchCandidates    = "candidate_set"  // through a dispatch node (an interface or virtual method), or rows to several declarations, or one open row
	dispatchFunctionValue = "function_value" // a call of a function value: its callee is the value's flow (an indirect call)
	dispatchUnresolved    = "unresolved"     // no stored callee (an opaque call, a callee no declaration names)
)

// dispatchOf is call value n's dispatch kind and, for a call through dispatch nodes, the types they dispatch over
// (the interface or class each node's method is declared on, by key). ok is false for a value that is no call.
func (gr *Graph) dispatchOf(n uint32) (kind string, via []string, ok bool) {
	if gr.Kinds[n] != KindValue || gr.Op[n] != model.OpCall && gr.Op[n] != model.OpOpaqueCall {
		return "", nil, false
	}
	if gr.Flags[n]&FlagIndirect != 0 {
		return dispatchFunctionValue, nil, true
	}
	byValue := false // a value made in the call's own function is what it calls (indirect.go)
	gr.Rev.Edges(n, FamCreationCall, func(uint32) { byValue = true })
	rows, exact, iface := 0, true, false
	seen := map[string]bool{}
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		k := gr.Fwd.Kind[e]
		if !callKinds[k] || k == model.EdgeKCallback || callFlags(k, gr.Fwd.Aux[e])&model.AuxCreation != 0 || !gr.callTarget(gr.Fwd.To[e]) {
			return
		}
		rows++
		exact = exact && k == model.EdgeKStatic && gr.Fwd.Compl[e] == model.CompletenessExact && gr.Fwd.Aux[e]&model.AuxAlternative == 0
		if k == model.EdgeKInterface {
			iface = true
			if t, ok := gr.recvType(gr.Fwd.To[e]); ok && !seen[t] {
				seen[t] = true
				via = append(via, t)
			}
		}
	})
	switch {
	case rows == 0 && byValue:
		return dispatchFunctionValue, nil, true
	case rows == 0:
		return dispatchUnresolved, nil, true
	case rows == 1 && exact && !iface:
		return dispatchExact, nil, true
	}
	return dispatchCandidates, via, true
}

// The held attributes dispatch (a call's dispatch kind) and dispatchType (the types a call through dispatch nodes
// dispatches over, by key), on call values.
func init() {
	registerAttrs(
		&heldAttr{Name: "dispatch", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if k, _, ok := gr.dispatchOf(n); ok {
				visit(k)
			}
		}},
		&heldAttr{Name: "dispatchType", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if _, via, ok := gr.dispatchOf(n); ok {
				for _, t := range via {
					visit(t)
				}
			}
		}},
	)
}
