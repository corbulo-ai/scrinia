package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCreatedCallee is a dispatch call through a node whose candidate set is open (FlagOpenDispatch) → each callable
// the value-flow record says it runs, when the record closes the site (every creation of
// the receiver is made in the program, and the candidates their types run are the callables it runs). A contract made
// with new X(...) runs X's methods, whichever code outside the program could also implement the interface: no outside
// object reaches this receiver. Made per question and never stored, as the indirect calls' FamCalleeValue is
// (indirect_edges.go); a closed set's members. A receiver the record leaves open (a parameter of an entry, a value
// read from state, a cast address) makes none: the call keeps its open_dispatch break.
const FamCreatedCallee graphaccess.Family = 102

func init() {
	Families = append(Families, FamCreatedCallee)
	familyNames[FamCreatedCallee] = "created-callee"
	familyDecls[FamCreatedCallee] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCallable}}, Compl: true}
}

// createdCallees: an open dispatch call n → each callable the value-flow record says it runs, when it closes the site.
func (r *run) createdCallees(n uint32, add func(to, site, aux uint32, closed bool)) {
	gr := r.gr
	if gr.Kinds[n] != KindValue || gr.Flags[n]&FlagOpenDispatch == 0 || gr.Op[n] != model.OpCall {
		return
	}
	if a, _ := r.flowAnswer(n, rootEntry); a.Closed {
		for _, t := range sortedSet(a.Named) {
			add(t, n, 0, true)
		}
	}
}

// creation reports whether value node n is an op that creates an object (its schema's origin is a creation).
func (gr *Graph) creation(n uint32) bool {
	if gr.Kinds[n] != KindValue || !gr.Fn(gr.Owner[n]) || gr.Local(n) >= uint32(len(gr.fns[gr.Owner[n]].b.Ops.Kind)) {
		return false // a merge is no op
	}
	sc, ok := model.OpSchemaOf(gr.Op[n])
	return ok && sc.Origin == model.OriginCreation
}

// createdTypes are the stored types (Objects.Type) of the objects creation value n makes (its FamMade rows); ok is
// false when it makes none or one whose type the function's facts do not state.
func (gr *Graph) createdTypes(n uint32) (types []model.KeyHash, ok bool) {
	ok = true
	some := false
	gr.Fwd.Edges(n, FamMade, func(e uint32) {
		o := gr.Fwd.To[e]
		f := gr.fns[gr.Owner[o]]
		m := gr.Local(o)
		some = true
		if f == nil || f.absent || int(m) >= len(f.x.Objects.Type) || f.x.Objects.TypeWhy[m] != model.ReasonInvalid {
			ok = false
			return
		}
		types = append(types, f.x.Objects.Type[m])
	})
	return types, ok && some
}
