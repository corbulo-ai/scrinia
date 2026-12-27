package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCalleeValue is an indirect call (FlagIndirect) → each function value (a FuncRef or a closure) the value-flow
// record says its callee value can be (calleesAt): the values it may call, a closed set's members when the record
// closes the site, Open otherwise (the call keeps its open_dispatch break). Per question and never stored, as the indirect FamArg and FamRet edges are
// (indirect_edges.go); the callees question steps it, then the value's creation row to its callable.
const FamCalleeValue graphaccess.Family = 100

func init() {
	Families = append(Families, FamCalleeValue)
	familyNames[FamCalleeValue] = "callee-value"
	familyDecls[FamCalleeValue] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindValue}}, Compl: true}
}

// calleeValuesOf: an indirect call n → each value its callee value can be (calleesAt).
func (r *run) calleeValuesOf(n uint32, e entryKey, add func(to, site, aux uint32, closed bool)) (pending bool) {
	gr := r.gr
	if gr.Kinds[n] != KindValue || gr.Flags[n]&FlagIndirect == 0 || gr.Op[n] != model.OpCall {
		return false
	}
	made, closed, byEntry := r.calleesAt(n, e)
	for _, mv := range sortedSet(made) {
		add(mv, n, 0, closed)
	}
	return byEntry
}
