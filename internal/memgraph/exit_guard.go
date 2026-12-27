package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamExitGuard is the exit-guard relation (spec 8 §11): a view over each body's stored exit facts (model.ExitGuards,
// which derive stores), made when a question steps it and never held.
//   - a callable → each branch block whose side every normal exit of its body runs past (the body returns normally
//     only past that check: a require's true side), Aux the successor taken and Kind its side, as FamGuardOf's;
//   - a call that runs before every normal exit of its body (its stored Exit.Call row) → each such branch block of
//     the callable it calls (its link call rows to a callable, a spawn or a creation excepted): a delegated check, a
//     helper that reverts unless the caller is allowed, guards the caller's normal exits too.
//
// Against the stored direction: a branch block → the callable whose exit it guards, and each call that delegates to
// it. A body with no stored derived facts has none.
const FamExitGuard graphaccess.Family = 128

func init() {
	Families = append(Families, FamExitGuard)
	familyNames[FamExitGuard] = "exit-guard"
}

// exitBody is callable c's body with its stored exit facts, when it has them.
func (gr *Graph) exitBody(c uint32) (*fnInfo, bool) {
	if c == model.NoIndex || !gr.Fn(c) {
		return nil, false
	}
	f := gr.fns[c]
	if f.absent || f.d == nil || f.d.Head.Status != model.DeriveComplete {
		return nil, false
	}
	return f, true
}

// exitCallees are the callables call value v runs, when v is a call its body's stored Exit.Call holds.
func (gr *Graph) exitCallees(v uint32) []uint32 {
	if gr.Kinds[v] != KindValue {
		return nil
	}
	f, ok := gr.exitBody(gr.Owner[v])
	if !ok {
		return nil
	}
	i := gr.Local(v)
	calls := f.d.Exit.Call
	if k := sort.Search(len(calls), func(j int) bool { return uint32(calls[j]) >= i }); k >= len(calls) || uint32(calls[k]) != i {
		return nil
	}
	var out []uint32
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		t, kind := gr.Fwd.To[k], gr.Fwd.Kind[k]
		if !callKinds[kind] || gr.Kinds[t] != KindCallable || kind == model.EdgeKCallback ||
			callFlags(kind, gr.Fwd.Aux[k])&(model.AuxCreation|model.AuxSpawn) != 0 {
			return
		}
		out = append(out, t)
	})
	return out
}

// exitGuardEdges calls visit with each FamExitGuard edge at node n (exit_guard.go's doc), through a table of the
// answer's own.
func (gr *Graph) exitGuardEdges(reverse bool, n uint32, visit func(a *Adj, k uint32)) {
	v := Adj{rev: reverse}
	guards := func(c uint32, to func(blk uint32, succ uint32, kind model.EdgeKind)) {
		f, ok := gr.exitBody(c)
		if !ok {
			return
		}
		gt := &f.d.Guards
		for _, r := range f.d.Exit.Guard {
			if int(r) < len(gt.Branch) {
				to(f.block(gt.Branch[r]), gt.Succ[r], succKind(f.b, gt.Branch[r], gt.Succ[r]))
			}
		}
	}
	add := func(to, succ uint32, kind model.EdgeKind) {
		v.To, v.Aux, v.Kind = append(v.To, to), append(v.Aux, succ), append(v.Kind, kind)
	}
	switch {
	case !reverse && gr.Kinds[n] == KindCallable:
		guards(n, func(blk, succ uint32, kind model.EdgeKind) { add(blk, succ, kind) })
	case !reverse && gr.Kinds[n] == KindValue:
		for _, c := range gr.exitCallees(n) {
			guards(c, func(blk, succ uint32, kind model.EdgeKind) { add(blk, succ, kind) })
		}
	case reverse && gr.Kinds[n] == KindBlock:
		c := gr.Owner[n]
		var succ uint32
		var kind model.EdgeKind
		held := false
		guards(c, func(blk, s uint32, k model.EdgeKind) {
			if blk == n && !held {
				succ, kind, held = s, k, true
			}
		})
		if !held {
			return
		}
		add(c, succ, kind)
		gr.Rev.Edges(c, graphaccess.FamLink, func(k uint32) {
			site := gr.Rev.To[k]
			for _, callee := range gr.exitCallees(site) {
				if callee == c {
					add(site, succ, kind)
					return
				}
			}
		})
	}
	m := len(v.To)
	v.Fam = make([]graphaccess.Family, m)
	for i := range v.Fam {
		v.Fam[i] = FamExitGuard
	}
	v.Compl, v.Reason, v.Flag, v.Slot = make([]model.Completeness, m), make([]model.Reason, m), make([]uint8, m), make([]uint32, m)
	for k := range v.To {
		visit(&v, uint32(k))
	}
}
