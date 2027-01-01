package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A modifier's run of the body it wraps, read as an inline call (model.CallableModifier: Solidity's `_`). A front end
// translates a modified callable F as F calling the modifier M with F's body as a closure C (a continuation), which
// M's placeholder calls: C is F's own code, so control flow from inside C goes on, past C's return, in M's code
// after the placeholder, and from M's return back in F after its call of M — F's flow is M's flow with the placeholder
// expanded. No front end inlines anything: the join composes stored facts at load, so it holds across files, for a
// virtual modifier per contract (each candidate M of the call), and M's own code (its guards) stays where it is.
//   - A body: a callable C whose creation (a Closure value whose link creation row names C) in callable P is an
//     argument of a call s in P whose callee, statically or as a dispatch candidate, is a modifier M
//     (signatures.go: its declaration's CallableModifier kind): inline[{C, M}] holds s.
//   - inlineOwner: a body → the callable whose body it is (F, through every continuation of a chain of modifiers):
//     an operation of C is inside F (the callable name an operation is found by).

// FamCflowInline is a body C's return (or raise) → modifier M's continuation of the placeholder call that runs C:
// each FamCflowValueRet row from C into M (cflow_value.go: the call's callee set is closed). Slot the placeholder
// call, Aux the row's. A claim from inside C (the start's context: no caller entered C) steps it as a return taken
// through the call of M that ran the body: it arrives in M as if s had entered M (inlineReturn), so M's own return
// goes back to s alone, never to another callable M wraps.
const FamCflowInline graphaccess.Family = 122

func init() {
	Families = append(Families, FamCflowInline)
	familyNames[FamCflowInline] = "cflow-inline"
	familyDecls[FamCflowInline] = familyDecls[FamCflowRet]
}

// inlineKey is a body and a modifier that runs it.
type inlineKey struct{ body, modifier uint32 }

// holdInline holds inline and inlineOwner from the stored rows (the stored rows' adjacency) and the FamLexicalParent
// rows (lexical: a callable's creating callables), and returns the FamCflowInline rows of the FamCflowValueRet rows
// among valueFlow.
func (gr *Graph) holdInline(valueFlow []row, lexical func(c uint32, visit func(p uint32))) []row {
	gr.inline, gr.inlineOwner = map[inlineKey][]uint32{}, map[uint32]uint32{}
	run := map[uint32]bool{} // the bodies a modifier runs
	for c := range gr.fns {
		if !gr.Fn(uint32(c)) {
			continue
		}
		body := uint32(c)
		gr.Rev.Edges(body, graphaccess.FamLink, func(k uint32) {
			cv := gr.Rev.To[k]
			if !callKinds[gr.Rev.Kind[k]] || callFlags(gr.Rev.Kind[k], gr.Rev.Aux[k])&model.AuxCreation == 0 || gr.Kinds[cv] != KindValue ||
				gr.Op[cv] != model.OpClosure {
				return
			}
			gr.Fwd.Edges(cv, graphaccess.FamOperand, func(e uint32) {
				s := gr.Fwd.To[e]
				if gr.Fwd.Slot[e] < 3 || gr.Kinds[s] != KindValue || gr.Op[s] != model.OpCall {
					return
				}
				gr.modifiersCalled(s, func(m uint32) {
					key := inlineKey{body, m}
					for _, x := range gr.inline[key] {
						if x == s {
							return
						}
					}
					gr.inline[key] = append(gr.inline[key], s)
					run[body] = true
				})
			})
		})
	}
	// the climb goes up the creating callables while the body is one a modifier runs; a body created by more than one
	// callable has no one owner, so the climb stops at it
	for body := range run {
		f, seen := body, map[uint32]bool{}
		for run[f] {
			p, n := uint32(0), 0
			lexical(f, func(q uint32) { p, n = q, n+1 })
			if n != 1 || seen[p] {
				break
			}
			seen[p] = true
			f = p
		}
		gr.inlineOwner[body] = f
	}
	var out []row
	for _, r := range valueFlow {
		if r.fam != FamCflowValueRet {
			continue
		}
		if _, ok := gr.inline[inlineKey{gr.Owner[r.from], gr.Owner[r.to]}]; ok {
			r.fam = FamCflowInline
			out = append(out, r)
		}
	}
	return out
}

// modifiersCalled visits each modifier call node s calls: its static callee, or a candidate of a dispatch node its
// call rows name.
func (gr *Graph) modifiersCalled(s uint32, visit func(m uint32)) {
	gr.Fwd.Edges(s, graphaccess.FamLink, func(k uint32) {
		t := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])&model.AuxCreation != 0 || gr.Kinds[t] != KindCallable {
			return
		}
		if gr.Fn(t) {
			if gr.sigModifiers[t] {
				visit(t)
			}
			return
		}
		gr.Fwd.Edges(t, graphaccess.FamCall, func(r uint32) {
			if m := gr.Fwd.To[r]; gr.Fn(m) && gr.sigModifiers[m] {
				visit(m)
			}
		})
	})
}

// inlineReturn takes, in the start's context, body C's return from node n into modifier M at node m (a FamCflowInline
// edge through placeholder call site): for each call s running C through M, the step arrives under M's entry from s
// — the entry a Push from s into M makes, s one of its incoming sites — so M's return goes back to s.
func (r *run) inlineReturn(n, m, site uint32, lane uint8, read uint32) {
	gr := r.gr
	sites := gr.inline[inlineKey{gr.Owner[n], gr.Owner[m]}]
	if len(sites) == 0 {
		r.fail(fmt.Errorf("memgraph: inline return %d → %d through site %d: no call of modifier %d runs body %d", n, m, site,
			gr.Owner[m], gr.Owner[n]))
		return
	}
	for _, s := range sites {
		entered := false
		gr.Fwd.Edges(s, FamCflowCall, func(k uint32) {
			en := gr.Fwd.To[k]
			if gr.Owner[en] != gr.Owner[m] {
				return
			}
			entered = true
			me := entryKey{node: en, lane: lane}
			ent := incoming{entry: rootEntry, site: s, fact: r.src()}
			known := false
			for _, x := range r.inc[me] {
				known = known || x.entry == ent.entry && x.site == ent.site
			}
			r.enter(me, rootEntry, m, s, lane, read)
			if known {
				return
			}
			r.inc[me] = append(r.inc[me], ent)
			r.incoming++
			r.enteredAgain(me)
			r.reresolve(me)
			for _, p := range r.summary[me] {
				r.pops(p, ent)
			}
		})
		if !entered {
			r.fail(fmt.Errorf("memgraph: inline return %d → %d: call %d of modifier %d has no control-flow row into it", n, m, s,
				gr.Owner[m]))
			return
		}
	}
}
