package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The function values a question's indirect call runs and the values that make a callable (indirect_edges.go): each
// value with its form, which decides how it binds a call's arguments.

// calleeValue is one function value an indirect call calls, with each callable it is.
type calleeValue struct {
	made uint32
	form model.FuncRefForm // FuncRefFunction for a closure
	tfs  []*fnInfo
	open []bool // per callable: a candidate of a set that is not closed (creationTargets)
}

// calleeValues are the callables of the function values made, ascending by value node.
func (gr *Graph) calleeValues(made map[uint32]bool) []calleeValue {
	out := make([]calleeValue, 0, len(made))
	for _, mv := range sortedSet(made) {
		cv := calleeValue{made: mv, form: model.FuncRefFunction}
		if gr.Op[mv] == model.OpFuncRef {
			f := gr.fns[gr.Owner[mv]]
			cv.form = model.FuncRefForm(f.b.Ops.Sub[gr.Local(mv)])
		}
		gr.creationTargets(mv, func(t uint32, open bool) {
			cv.tfs, cv.open = append(cv.tfs, gr.fns[t]), append(cv.open, open)
		})
		out = append(out, cv)
	}
	return out
}

// argShift is how many of a call's arguments come before the callee's parameters when the call runs callable tf
// through a value of form: a method expression's first argument is tf's receiver.
func argShift(form model.FuncRefForm, tf *fnInfo) uint32 {
	if form == model.FuncRefMethodExpr && tf.recv != model.NoIndex {
		return 1
	}
	return 0
}

// creations are the values that make callable c as a function value (its creation rows), ascending: the starts of
// the value-calls query from c.
func (gr *Graph) creations(c uint32) []uint32 {
	var out []uint32
	gr.Rev.Edges(c, graphaccess.FamLink, func(e uint32) {
		if v := gr.Rev.To[e]; callKinds[gr.Rev.Kind[e]] && callFlags(gr.Rev.Kind[e], gr.Rev.Aux[e])&model.AuxCreation != 0 && gr.Kinds[v] == KindValue {
			out = append(out, v)
		}
	})
	sortNodes(out)
	return slices.Compact(out)
}
