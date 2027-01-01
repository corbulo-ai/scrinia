package memgraph

import (
	"context"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog/stdlib"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// untoldCall: why it is not known what a call of the repository's code does beyond it. The call runs code that is not in
// the graph and that no rule describes, or its callee is not known. A question of what the program does at any distance
// (which tables a function changes) cannot say "none, complete" past such a call. Not untold is:
//   - a call that is followed: into a function of the repository, or through a dispatch whose candidates are;
//   - a call with a label or a library row: a rule states what it does, unless it says that methods of an operand run that it doesn't
//     name (runsUnnamed);
//   - a call whose callee's source was read to the end (a complete library summary), or that a rule states: its effects are labels;
//   - a call into the language or its standard library, but for the parts that are a store (stdlib.Reaches). What the others may do beyond
//     the program is another attribute (mayReach): it is a gap only of a question about that.
//
// Of a dispatch that code outside may take part in, one with no function of the repository to run is untold: the others are
// followed, and that they are open is a break of its own. So of a call of a function value (OpenDispatch, Indirect).
func init() {
	registerAttrs(&heldAttr{Name: "untoldCall", Carriers: kinds(KindValue), Vocab: subtypesVocab, Reasons: true, Asked: true, Joined: true,
		Valid: func(v uint32) bool { return v == setClosed || model.Reason(v).Valid() },
		Has:   func(gr *Graph, n uint32) bool { _, ok := gr.untoldCall(n); return ok },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if r, ok := gr.untoldCall(n); ok {
				visit(uint32(r))
			}
		}},
		// mayReach: what a call into the standard library may do beyond the program, where no rule states what it does (stdlib.Reaches)
		&heldAttr{Name: "mayReach", Carriers: kinds(KindValue), Vocab: enumVocab(model.LabelKindValues()), Valid: func(v uint32) bool { return model.LabelKind(v).Valid() },
			Asked: true, Joined: true, Each: func(gr *Graph, n uint32, visit func(uint32)) {
				for _, l := range gr.mayReach(n) {
					visit(uint32(l))
				}
			}},
		// storeHanded: yes on a store call whose statement its function is handed (untoldStoreCall)
		&heldAttr{Name: "storeHanded", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Asked: true, Joined: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if _, handed := gr.untoldStoreCall(n); handed {
					visit(yesNoOf(true))
				}
			}},
		// runsUnnamed: yes on a library call that runs methods of an operand beside what its rule states (runsUnnamed)
		&heldAttr{Name: "runsUnnamed", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Asked: true, Joined: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindValue && gr.runsUnnamed(n) {
					visit(yesNoOf(true))
				}
			}},
		// standardCallee: yes on a call of a function that the language or its standard library declares
		&heldAttr{Name: "standardCallee", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, Asked: true, Joined: true,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindValue && gr.anyTarget(n, func(t uint32) bool { return gr.standardCode(n, t) }) {
					visit(yesNoOf(true))
				}
			}})
}

// standardCode reports whether the callee t of call value n is a function of the language or its standard library, or of a library known to
// keep nothing.
func (gr *Graph) standardCode(n, t uint32) bool {
	if gr.standard[t] {
		return true
	}
	if gr.Fn(t) {
		return false
	}
	return stdlib.Plain(gr.keys[t]) || gr.inStandardLibrary(n, t) && !slices.Contains(stdlib.Reaches(gr.keys[t]), model.LabelStore)
}

func (gr *Graph) inStandardLibrary(n, t uint32) bool {
	l, _ := gr.languageOf(n)
	return !gr.Fn(t) && stdlib.Declares(gr.langNames[l], gr.keys[t])
}

// reachTold reports whether a rule states what call n reaches beyond the program. One that states only that it waits, or for how long, does
// not.
func (gr *Graph) reachTold(n uint32) bool {
	return slices.ContainsFunc(gr.labels[n], func(l model.LabelKind) bool {
		return l == model.LabelStore || l == model.LabelFile || l == model.LabelNetwork || l == model.LabelProcExec
	})
}

// mayReach is what call n of a function of the standard library may do beyond the program: nothing where a rule states what the call does.
func (gr *Graph) mayReach(n uint32) (out []model.LabelKind) {
	if gr.Kinds[n] != KindValue || gr.Op[n] != model.OpCall && gr.Op[n] != model.OpOpaqueCall || gr.reachTold(n) {
		return nil
	}
	gr.callTargets(n, func(t uint32) {
		if gr.inStandardLibrary(n, t) {
			out = append(out, stdlib.Reaches(gr.keys[t])...)
		}
	})
	slices.Sort(out)
	return slices.Compact(out)
}

// bySummary is what the library's source, read for the call n, tells of what it does: told, all of it; held, that it runs what its receiver
// holds (a driver, a function), which the source does not name. Where the summaries cannot be read it is neither: the call is then a gap.
func (gr *Graph) bySummary(n uint32) (told, held bool) {
	t, err := gr.slice.told.get(context.Background(), gr.loadToldSites)
	if err != nil {
		return false, false
	}
	told, read := t.at[[2]uint32{gr.Owner[n], gr.Local(n)}]
	return told, read && !told
}

// loadToldSites reads the calls whose callee a rule states, or a complete summary that comes to no store, file, network or program: one that
// does has that as a label.
func (gr *Graph) loadToldSites(ctx context.Context) (*siteBodies, error) {
	r, absent, err := gr.libraryCallRecord(ctx)
	if err != nil || r == nil {
		return &siteBodies{absent: absent}, err
	}
	sites, err := gr.librarySites(r)
	if err != nil {
		return nil, err
	}
	out := map[uint32]bool{}
	for i, s := range r.Effects.Summary {
		out[s] = out[s] || slices.Contains([]model.LabelKind{model.LabelStore, model.LabelFile, model.LabelNetwork, model.LabelProcExec}, r.Effects.Label[i])
	}
	held := map[uint32]bool{}
	for i, s := range r.Callbacks.Summary {
		held[s] = held[s] || r.Callbacks.Input[i] == model.InputReceiver && r.Flags[s]&model.LibSumRuled == 0
	}
	at := map[[2]uint32]bool{}
	for i, s := range sites {
		if of := r.SiteSummary[i]; r.Flags[of]&(model.LibSumRuled|model.LibSumComplete) != 0 && !out[of] {
			at[s] = !held[of]
		}
	}
	gr.lifeGrew(capacity.MapBytes(len(at), capacity.SlotOf[[2]uint32, bool]())) // held for the graph's life
	return &siteBodies{at: at}, nil
}

// runsUnnamed reports whether the rule of library call n states what it does beyond the program and says beside it that the library runs
// methods of an operand that it doesn't name (derive across's unstatedMethod: the callbacks and dependent associations of a record that is
// destroyed). Its effect is known then, and what those methods do is not.
func (gr *Graph) runsUnnamed(n uint32) bool {
	f, i, ok := gr.opOf(n)
	if !ok || gr.Op[n] != model.OpCall || gr.Flags[n]&(FlagIndirect|FlagOpenDispatch) != 0 || !gr.reachTold(n) {
		return false
	}
	for r, op := range f.x.Gaps.Op {
		if uint32(op) == i && f.x.Gaps.Reason[r] == model.ReasonOpenDispatch {
			return true
		}
	}
	return false
}

func (gr *Graph) untoldCall(n uint32) (model.Reason, bool) {
	f, i, ok := gr.opOf(n)
	if !ok {
		return model.ReasonInvalid, false
	}
	if r, ok := callsUnknown(f.b, i); ok {
		return r, true
	}
	if gr.runsUnnamed(n) {
		return model.ReasonOpenDispatch, true
	}
	if slices.Contains(gr.labels[n], model.LabelStore) {
		return model.ReasonInvalid, false // a layer over the store that the reader named, where no callee is known
	}
	if gr.Op[n] != model.OpOpaqueCall {
		if gr.Op[n] != model.OpCall || gr.reachTold(n) {
			return model.ReasonInvalid, false
		}
		if gr.Flags[n]&FlagIndirect != 0 {
			return model.ReasonOpenDispatch, !gr.anyTarget(n, func(uint32) bool { return true })
		}
		if gr.Flags[n]&FlagOpenDispatch != 0 {
			candidates := false
			gr.callTargetsOf(n, func(uint32) { candidates = true })
			if candidates || gr.anyTarget(n, func(t uint32) bool { return gr.standardCode(n, t) }) {
				return model.ReasonInvalid, false
			}
			return model.ReasonOpenDispatch, true
		}
		if told, held := gr.bySummary(n); told || !held && !gr.noRule(f, i) {
			return model.ReasonInvalid, false
		}
	}
	known, named := true, false
	gr.callTargets(n, func(t uint32) {
		named = true
		known = known && (gr.layerCode(t) || gr.standardCode(n, t))
	})
	if named && known {
		return model.ReasonInvalid, false
	}
	return gr.callOpenReason(n), true
}

// untoldStore is how store calls state nothing of what they touch where no access and no gap of theirs is recorded.
const untoldStore = "StatementNotRead: a call of a store, and no table, view or key space it touches is recorded"

// untoldStoreCall reports whether value n is a call that a rule states reads or writes a store, of which the
// persisted-data run has neither an access nor why it has none: a store that no statement is sent to (a browser's
// localStorage), a batch, a statement of no known text. handed: its statement is a parameter of its function, and
// what it touches is recorded at the function's calls (persist_wrap.go). A call that begins or ends a transaction, one
// whose statement is written there and touches nothing (BEGIN), and one that opens the store, touch no data.
func (gr *Graph) untoldStoreCall(n uint32) (untold, handed bool) {
	if gr.persist.rec == nil || len(gr.persist.open[n]) > 0 || !slices.Contains(gr.labels[n], model.LabelStore) {
		return false, false
	}
	touches := false
	gr.Fwd.Edges(n, FamStoreTouch, func(uint32) { touches = true })
	f, i, ok := gr.opOf(n)
	if touches || !ok || slices.Contains(f.x.Events.Op, model.OpIx(i)) {
		return false, false
	}
	e, sends := &f.x.Effects, false
	for r, c := range e.Call {
		if uint32(c) != i || e.Label[r] != model.LabelStore || e.Role[r] != model.EffectQuery || e.Operand[r] == model.NoIndex {
			continue
		}
		sends = true
		if _, ok := paramOp(f.b, c, e.Operand[r]); ok {
			return false, true
		}
		if v, ok := f.b.CallOperand(c, e.Operand[r]); ok && uint32(v) < uint32(len(f.b.Ops.Kind)) &&
			f.b.Ops.Kind[source(f.b, model.OpIx(v))] == model.OpLiteral {
			return false, false
		}
	}
	return sends || gr.storeMethod(n), false
}

// storeMethod reports whether call n is of a method: what works on a store that is there, and not what opens one (sql.Open, a constructor).
func (gr *Graph) storeMethod(n uint32) bool {
	return gr.anyTarget(n, func(t uint32) bool {
		_, ok := gr.recvType(t)
		return ok && !strings.HasSuffix(query.WithoutParams(gr.keys[t]), ".constructor")
	})
}
