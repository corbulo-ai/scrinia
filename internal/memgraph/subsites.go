package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The end names whose node names a call site in a sub-query's answer (SubAnswer.Sites): a value reaching a call's
// callee operand, and one a library call invokes; and the wiring item that made a router a value comes from
// (router-values: the item itself, a KindWiring node among the Sites). An allocation end names its creation
// (SubAnswer.Created: the types of what it makes).
const (
	endCalled      = "called"
	endInvoked     = "invoked"
	endRouterMaker = "router"
	endAllocation  = "allocation"
	endFunction    = "function" // a function value made in the program: the one end a closed callee set has
)

// endSites appends to named the calls end name at node n names: for a value reaching a call as its callee, that
// call; for one a library call invokes, the library call (value nodes among the named; callables are call-layer
// nodes); for an allocation, the creation itself.
func (gr *Graph) endSites(n uint32, name string, named []uint32) []uint32 {
	switch name {
	case endAllocation:
		if gr.creation(n) {
			named = append(named, n)
		}
	case endCalled:
		gr.Fwd.Edges(n, graphaccess.FamOperand, func(e uint32) {
			if model.OperandRole(gr.Fwd.Aux[e]) == model.RoleCallee {
				named = append(named, gr.Fwd.To[e])
			}
		})
	case endRouterMaker:
		if gr.Kinds[n] == KindWiring {
			named = append(named, n)
		}
	case endInvoked:
		gr.Rev.Edges(n, graphaccess.FamLibrary, func(e uint32) {
			if end := model.LibraryEnd(gr.Rev.Aux[e] >> 24); end == model.EndCallback || end == model.EndMethod {
				named = append(named, gr.Rev.To[e])
			}
		})
	}
	return named
}

// broke marks fact id as a break of reason why and kind kind.
func (lg *subLog) broke(id uint32, why model.Reason, kind string) {
	f := &lg.facts[id]
	f.brk = true
	f.why = leastReason(f.why, why)
	f.kind = f.kind.least(brkKind{kind, why})
}

// brkKind is one break's kind and reason, kept together: the least of an answer's breaks by kind, then reason
// (an answer names one, whatever order its breaks were found in).
type brkKind struct {
	kind string
	why  model.Reason
}

// least is the lesser of k and o, a zero kind counting as none.
func (k brkKind) least(o brkKind) brkKind {
	switch {
	case o.kind == "":
		return k
	case k.kind == "" || o.kind < k.kind || o.kind == k.kind && o.why < k.why:
		return o
	}
	return k
}

// leastReason is the lesser of two reasons, ReasonInvalid counting as none (an answer names one reason, whatever
// order its breaks were found in).
func leastReason(a, b model.Reason) model.Reason {
	switch {
	case a == model.ReasonInvalid:
		return b
	case b == model.ReasonInvalid || a < b:
		return a
	}
	return b
}
