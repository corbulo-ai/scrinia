package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The reach run's answers to who calls a callable's value through a function value (model.ReachRecord Creations),
// stored so that a question resolving an indirect call's callers reads them (storedCalls) and never asks the
// value-calls sub-query again: per creation the indirect calls that run it, and whether every call running it is
// stated (reach_flow.go, from the value-flow record).

// valueCallsClosed are the ends of the value-calls question (who calls a function value) that leave its answer
// known: the value is called at a known call, tested by a condition, raised, discarded, or returned where no call
// receives it. Library code invoking it (invoked) and a declaration outside the repository (global_outside) are
// calls the program does not state. (closedEnds are a narrowed callee's: what values a call's callee can be, a
// backward question with other ends.)
var valueCallsClosed = map[string]bool{"called": true, "condition": true, "panic": true, "discarded": true, "no_caller": true}

// callersOf are the indirect calls (FlagIndirect) the values of callable c reach as their callee, and whether every
// trajectory closed: the union of its creations' stored answers (storedCalls); a callable with no creation has
// none, and is not closed (as the sub-query's answer from no start).
func (r *run) callersOf(c uint32) (sites []uint32, closed bool) {
	made := r.gr.creations(c)
	closed = len(made) > 0
	seen := map[uint32]bool{}
	for _, mv := range made {
		s, cl := r.gr.storedCalls(mv)
		closed = closed && cl
		for _, x := range s {
			if !seen[x] {
				seen[x] = true
				sites = append(sites, x)
			}
		}
	}
	sortNodes(sites)
	return sites, closed
}

// storedCalls are the indirect calls the trajectories of creation mv reach as the callee, and whether every one
// closed: the reach run's stored answer (model.ReachRecord Creations, reachcalls.go), never a tabulation of its own.
// A generation without a present reach record, a creation the record does not hold, and a call this load does not
// hold leave the answer Open (not closed): the call's edges are then Open, and it keeps its open_dispatch break. The calls
// that read a field of an object not told apart are among them (field_calls.go), and leave it Open too; they are read from
// the value-flow record, and known without the reach record.
func (gr *Graph) storedCalls(mv uint32) (sites []uint32, closed bool) {
	gr.fieldCallEdges(false, mv, func(a *Adj, k uint32) { sites = append(sites, a.To[k]) })
	fields := len(sites) > 0
	rr := gr.reach
	row, ok := gr.reachCreation[mv]
	if rr == nil || !ok {
		return sites, false
	}
	closed = rr.CreationClosed[row] == 1 && !fields
	sp := rr.CreationCalls[row]
	for _, x := range rr.CallSites[sp.Off : sp.Off+sp.N] {
		n := gr.reachSites[x]
		if n == model.NoIndex {
			closed = false
			continue
		}
		sites = append(sites, n)
	}
	return sortedOnce(sites), closed
}

// mayCall reports whether the function value creation n makes can be the callee of indirect call s, by the
// parameters of their function types: a function requiring more arguments than the call's callee type passes is
// assignable to that type in no language that types it (a Go func(*gin.Context) is never a func() *gorm.DB; a
// TypeScript (a: string) => void is no () => void), so it never runs there. The trajectories reach such a call where
// the memory model joins cells of different types (two parameters' pointees: a gin handler closure written into a
// router group read back as a repository's func() *gorm.DB field). Optional and variadic parameters are not
// required; a callee type that is variadic, or a type that is not a function signature on either side (an untyped
// value), decides nothing. The counts are decided when the parameter types themselves come from a dependency that
// is not indexed. Where a call may leave parameters out (Profile.OmittedParameter: JavaScript), only a type the code
// declares says anything, so a file that declares none decides nothing, and neither does a call every value of whose
// callee is known (closed): those values do reach it, and it runs each.
func (gr *Graph) mayCall(n, s uint32, closed bool) bool {
	if c := gr.Owner[s]; c != model.NoIndex && gr.Fn(c) {
		_, p, ok := gr.profileOf(gr.fns[c].fileNode)
		if ok && p.OmittedParameter == model.OmittedParameterGivesNothing && (closed || p.TypeExcludesNothing == model.TypeExcludesNothingInvalid) {
			return true
		}
	}
	c, cok := gr.funcArity(n)
	f, i, ok := gr.opOf(s)
	if !cok || !ok || f.b.Ops.Kind[i] != model.OpCall {
		return true
	}
	callee := uint32(f.b.Ops.A[i])
	if callee >= uint32(len(f.b.Ops.Kind)) {
		return true
	}
	t, tok := gr.funcArity(f.value(callee))
	return !tok || t.variadic || c.required <= t.params
}

// arity is a function type's parameter count, how many of them a call must pass, and whether it is variadic.
type arity struct {
	params, required int
	variadic         bool
}

// funcArity is the arity of value n's function type: its op's type, or a named type's underlying signature — the
// signature the body's type table reaches through Elem (a Go named type's, followed while it is named; a type met
// again names no signature), else the arity the last named type's repository declaration resolves to through its
// stored underlying type (typeArity, primitive T5: an alias's target, through any chain of aliases).
func (gr *Graph) funcArity(n uint32) (arity, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || i >= uint32(len(f.b.Ops.Type)) {
		return arity{}, false
	}
	ts := &f.b.Types
	t := f.b.Ops.Type[i]
	var named []model.TypeIx
	for t != model.NoType && int(t) < len(ts.Kind) && ts.Kind[t] == model.TypeNamed && !slices.Contains(named, t) {
		named = append(named, t)
		t = ts.Elem[t]
	}
	if a, ok := sigArity(ts, &f.b.TypeMembers, t); ok {
		return a, true
	}
	if len(named) == 0 {
		return arity{}, false
	}
	if s := ts.Sym[named[len(named)-1]]; s != model.NoSym && int(s) < len(f.b.Syms.Name) {
		if key, ok := symKey(f.b, s); ok {
			if td, ok := gr.typeByKey[key]; ok && td != noType {
				a, ok := gr.typeArity[td]
				return a, ok
			}
		}
	}
	return arity{}, false
}

// sigArity is the arity of function type t of a type table (ts, ms); false when t is no function type.
func sigArity(ts *model.Types, ms *model.TypeMembers, t model.TypeIx) (arity, bool) {
	if t == model.NoType || int(t) >= len(ts.Kind) || ts.Kind[t] != model.TypeFunc {
		return arity{}, false
	}
	a := arity{variadic: ts.Flags[t]&model.TypeVariadic != 0}
	sp := ts.Members[t]
	last := false // whether the last parameter counted as required
	for m := sp.Off; m < sp.Off+sp.N; m++ {
		if ms.Kind[m] != model.MemberParam {
			continue
		}
		a.params++
		last = ms.Flags[m]&model.MemberOptional == 0
		if last {
			a.required++
		}
	}
	if a.variadic && last {
		a.required-- // the variadic parameter may take no argument at all
	}
	return a, true
}
