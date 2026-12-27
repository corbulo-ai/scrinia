package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The reach run's dispatch candidates (rapid type analysis): a call through a dispatch node runs a candidate
// only on a value of the candidate's receiver type, and a value of a type exists only where code makes one. So from
// the non-test entries (Main, Init, Outside) the run follows a dispatch node's row to a candidate only when a value of
// the candidate's receiver type is made in code those entries reach (live), or may be made where no op is seen
// (undecided); a type becomes live when a callable that makes it is reached, and the candidates waiting on it are
// followed then (monotone: a type only ever becomes live, so one pass per entry kind). Test entries follow every
// candidate, as before. What makes a type is link's construction rows (EdgeTConstructs); a live type makes live what
// its values hold in place (the containment rows, EdgeTOwnerEscape AuxContained not through a pointer) and the types
// whose members it embeds or inherits (EdgeTEmbeds, EdgeTInherits). A reached box (a conversion to an interface, the
// construction rows with AuxBoxed) makes live every type the boxed value reaches through a pointer, a slice, a map or a
// channel element, over its own type and the containment rows: its receiver (a decoder, reflection) may make them;
// never the boxed value's own type, which was made before it was boxed. Each
// dispatch candidate row is then stored live, test-only or undecided (model.ReachRecord.Dispatch); a reader drops a
// test-only row for a caller outside test code.
//
// A type is undecided (its candidates followed from every entry, and kept for every caller) when its values may be
// made where no op is seen: an Open construction row (a library call's result holds it, ReasonOutsideCode), an unsafe
// conversion to it (ReasonUnsafeAccess), a constructor of it taken as a value (ReasonUsedAsValue: a construction of a
// value of no stated type may run it), no construction row at all, or a type that is no struct or class
// (ReasonLanguageStatesNone: its values are made by ops the index states no construction of: literals, constants,
// conversions, variants), or a maker production code may reach through code the index does not see (openReach over
// the non-test entry kinds, of a reach that follows every candidate: ReasonOpenDispatch; a callable a library holds
// and calls, a handler a router calls). A candidate is test-only only when every op making its type is in code a test
// entry reaches or in test code (testMade). A candidate is undecided when it is no repository callable with facts
// (ReasonOutsideCode), when its receiver type is not a repository type the graph holds (ReasonMissingType), and, from
// the Outside entries, when code outside the repository may name it (CallableOutside: outside code may make its
// type, ReasonOutsideCode). An entry kind that reaches a callable whose facts are absent may make any type of that
// callable's language there (ReasonNotBuilt).

// rta is the reach run's type facts, made once per run.
type rta struct {
	makes   map[uint32][]uint32   // callable → the types its ops make (exact construction rows)
	makers  map[uint32][]uint32   // type → the callables whose ops make it (exact construction rows)
	holds   map[uint32][]uint32   // type → the types live with it
	heldBy  map[uint32][]uint32   // holds reversed
	boxes   map[uint32][]typeStep // callable → the types a value it boxes into an interface holds (box rows)
	boxedBy map[uint32][]typeStep // type → the callables boxing a value holding it (boxes reversed)
	// contains: type → the types its values hold in place or through a pointer, slice, map or channel, or embed or
	// inherit: a box's receiver may make those it reaches through a pointer
	contains    map[uint32][]typeStep
	containedBy map[uint32][]typeStep       // contains reversed
	undecided   map[uint32]model.Reason     // type → why its values may be made where no op is seen
	typeOf      map[uint32]uint32           // candidate callable → its receiver type's declaration node
	langOf      map[uint32]model.LanguageID // type → its language
	madeBy      map[uint32][]uint32         // type → makersOf, once computed (the rows above are fixed by then)
	computed    int64                       // makersOf's computations
}

// newRTA reads the held construction, containment, embedding and inheritance rows.
func (gr *Graph) newRTA() *rta {
	a := &rta{makes: map[uint32][]uint32{}, makers: map[uint32][]uint32{}, holds: map[uint32][]uint32{}, heldBy: map[uint32][]uint32{},
		boxes: map[uint32][]typeStep{}, boxedBy: map[uint32][]typeStep{}, contains: map[uint32][]typeStep{}, containedBy: map[uint32][]typeStep{},
		undecided: map[uint32]model.Reason{}, typeOf: map[uint32]uint32{}, langOf: map[uint32]model.LanguageID{},
		madeBy: map[uint32][]uint32{}}
	for t := range gr.typeKinds {
		gr.Rev.Edges(t, graphaccess.FamLink, func(e uint32) {
			from, k := gr.Rev.To[e], gr.Rev.Kind[e]
			switch {
			case k == model.EdgeTConstructs && gr.Rev.Compl[e] == model.CompletenessOpen:
				a.undecide(t, gr.Rev.Reason[e])
			case k == model.EdgeTConstructs && gr.Owner[from] == model.NoIndex:
			case k == model.EdgeTConstructs && gr.Rev.Aux[e]&model.AuxBoxed != 0:
				behind := gr.Rev.Aux[e]&model.AuxThroughPointer != 0
				a.boxes[gr.Owner[from]] = append(a.boxes[gr.Owner[from]], typeStep{t, behind})
				a.boxedBy[t] = append(a.boxedBy[t], typeStep{gr.Owner[from], behind})
			case k == model.EdgeTConstructs:
				a.makes[gr.Owner[from]] = append(a.makes[gr.Owner[from]], t)
				a.makers[t] = append(a.makers[t], gr.Owner[from])
			case k == model.EdgeTOwnerEscape && gr.Rev.Reason[e] == model.ReasonUnsafeAccess && gr.Rev.Aux[e]&model.AuxContained == 0:
				a.undecide(t, model.ReasonUnsafeAccess)
			}
		})
		gr.Fwd.Edges(t, graphaccess.FamLink, func(e uint32) {
			to := gr.Fwd.To[e]
			k, aux := gr.Fwd.Kind[e], gr.Fwd.Aux[e]
			if !gr.isTypeDecl(to) {
				return
			}
			if k == model.EdgeTEmbeds || k == model.EdgeTInherits || k == model.EdgeTOwnerEscape && aux&model.AuxContained != 0 {
				ptr := k == model.EdgeTOwnerEscape && aux&model.AuxThroughPointer != 0
				a.contains[t] = append(a.contains[t], typeStep{to, ptr})
				a.containedBy[to] = append(a.containedBy[to], typeStep{t, ptr})
			}
			if k == model.EdgeTEmbeds || k == model.EdgeTInherits ||
				k == model.EdgeTOwnerEscape && aux&model.AuxContained != 0 && aux&model.AuxThroughPointer == 0 {
				a.holds[t] = append(a.holds[t], to)
				a.heldBy[to] = append(a.heldBy[to], t)
			}
		})
		if d, ok := gr.Decl(t); ok && d.Unit != model.NoIndex && int(d.Unit) < len(gr.g.Manifest.Units.Lang) {
			a.langOf[t] = model.LanguageID(gr.g.Manifest.Units.Lang[d.Unit])
		}
	}
	for t, kind := range gr.typeKinds {
		switch {
		case kind != model.TypeDeclStruct && kind != model.TypeDeclClass:
			// a defined type's values come from literals, constants, conversions and arithmetic, an enum's from its
			// variants: no construction op states them
			a.undecide(t, model.ReasonLanguageStatesNone)
		case len(a.makersOf(t)) == 0:
			a.undecide(t, model.ReasonLanguageStatesNone) // made by no op the index states, in place or alone
		}
	}
	for c := range gr.cl.Nodes.Unit {
		if !gr.Fn(uint32(c)) {
			continue
		}
		t, ok := gr.receiverDecl(uint32(c))
		if ok {
			a.typeOf[uint32(c)] = t
		}
		if !ok || !gr.created(uint32(c)) {
			continue
		}
		if p, i, ok := gr.aggRow(uint32(c)); !ok || i >= uint32(len(p.Metrics.Kind)) || p.Metrics.Kind[i] == model.CallableConstructor {
			a.undecide(t, model.ReasonUsedAsValue) // a constructor taken as a value (or a callable of no stated kind)
		}
	}
	return a
}

// makersOf are the callables whose ops make a value of type t: alone, or holding it in place (or embedding or
// inheriting it) in a value of another type; and the callables boxing a value that holds it, in place or through
// pointers, whose receiver may make it. Computed once per type: the rows it reads are all read in newRTA, before
// its first call, and every dispatch row of a candidate of t asks it again.
func (a *rta) makersOf(t uint32) []uint32 {
	if out, ok := a.madeBy[t]; ok {
		return out
	}
	out := a.computeMakers(t)
	a.madeBy[t] = out
	return out
}

// computeMakers is makersOf, computed.
func (a *rta) computeMakers(t uint32) []uint32 {
	a.computed++
	out := closure(t, a.heldBy, a.makers)
	// a box makes t when a pointer lies between the boxed value and t: the box row's own, or a containment row's
	seen := map[typeStep]bool{}
	stack := []typeStep{{t, false}}
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[s] {
			continue
		}
		seen[s] = true
		for _, b := range a.boxedBy[s.n] {
			if b.ptr || s.ptr {
				out = append(out, b.n)
			}
		}
		for _, h := range a.containedBy[s.n] {
			stack = append(stack, typeStep{h.n, s.ptr || h.ptr})
		}
	}
	return out
}

// typeStep is a type (or a boxing callable) and whether a pointer, a slice, a map or a channel element lies on the
// way to it.
type typeStep struct {
	n   uint32
	ptr bool
}

// closure is what by gives for t and every type up gives from it, transitively.
func closure(t uint32, up, by map[uint32][]uint32) []uint32 {
	var out []uint32
	seen := map[uint32]bool{}
	stack := []uint32{t}
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[x] {
			continue
		}
		seen[x] = true
		out = append(out, by[x]...)
		stack = append(stack, up[x]...)
	}
	return out
}

// undecide records why type t's values may be made where no op is seen (the least reason).
func (a *rta) undecide(t uint32, why model.Reason) {
	if was, ok := a.undecided[t]; !ok || why < was {
		a.undecided[t] = why
	}
}

// receiverDecl is the repository type declaration node of callable c's receiver type (false: c is no method of a
// repository type the graph holds one declaration of).
func (gr *Graph) receiverDecl(c uint32) (uint32, bool) {
	k, ok := gr.recvType(c)
	if !ok {
		return 0, false
	}
	t, ok := gr.typeByKey[k]
	if !ok || t == noType {
		return 0, false
	}
	return t, true
}

// candidateWhy is why a dispatch candidate row to callable m is undecided from entry kind bit, with the languages
// notBuilt whose absent facts the entry kind reached (ReasonInvalid: decided, followed when its type is live), and
// the candidate's receiver type when it has one the graph holds (hasType).
func (a *rta) candidateWhy(gr *Graph, m uint32, bit uint8, notBuilt map[model.LanguageID]bool) (why model.Reason, t uint32, hasType bool) {
	if !gr.Fn(m) {
		return model.ReasonMissingType, 0, false // a library implementation: no repository type of it is held
	}
	t, ok := a.typeOf[m]
	if !ok {
		return model.ReasonMissingType, 0, false
	}
	switch why, undecided := a.undecided[t]; {
	case bit == model.CallableOutside && gr.cl.Nodes.Flags[m]&model.CallableOutside != 0:
		return model.ReasonOpenDispatch, t, true // code outside the repository may make the type and hand it in
	case undecided:
		return why, t, true
	case notBuilt[a.langOf[t]]:
		return model.ReasonNotBuilt, t, true
	}
	return model.ReasonInvalid, t, true
}

// rtaPass is one entry kind's reach state over the types.
type rtaPass struct {
	a        *rta
	live     map[uint32]bool
	boxSeen  map[typeStep]bool   // the types a reached box holds, and whether behind a pointer (then made live)
	waiting  map[uint32][]uint32 // type → the candidates its dispatch rows wait on it to be followed
	notBuilt map[model.LanguageID]bool
}

// reached records that callable c is reached: the types it makes become live, and the candidates waiting on them
// are pushed. A callable whose facts are absent may make any type of its language.
func (p *rtaPass) reached(gr *Graph, c uint32, push func(uint32)) {
	if gr.Fn(c) && gr.fns[c].absent {
		if l, ok := gr.languageOf(c); ok && !p.notBuilt[l] {
			p.notBuilt[l] = true
			for t, ms := range p.waiting {
				if p.a.langOf[t] == l {
					for _, m := range ms {
						push(m)
					}
					delete(p.waiting, t)
				}
			}
		}
	}
	for _, t := range p.a.makes[c] {
		p.makeLive(t, push)
	}
	// the box's receiver may make the boxed types and whatever they hold (each type's holdings walked once a pass)
	stack := append([]typeStep(nil), p.a.boxes[c]...)
	for len(stack) > 0 {
		s := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if p.boxSeen[s] {
			continue
		}
		p.boxSeen[s] = true
		if s.ptr {
			p.makeLive(s.n, push) // behind a pointer: the receiver may make it
		}
		for _, h := range p.a.contains[s.n] {
			stack = append(stack, typeStep{h.n, s.ptr || h.ptr})
		}
	}
}

// makeLive makes type t live, with what its values hold in place and what they embed or inherit.
func (p *rtaPass) makeLive(t uint32, push func(uint32)) {
	stack := []uint32{t}
	for len(stack) > 0 {
		t := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if p.live[t] {
			continue
		}
		p.live[t] = true
		for _, m := range p.waiting[t] {
			push(m)
		}
		delete(p.waiting, t)
		stack = append(stack, p.a.holds[t]...)
	}
}

// reachPending is the flag of a dispatch candidate's row on a publication load before its reach record is joined:
// the decision is the record's, put on the row by the join (holdDispatchDecisions). Until then the row runs for any
// code, as an undecided row does.
const reachPending uint8 = 0xFF

// candidateRuns is the one rule of which dispatch candidates code runs, applied by every reader of candidate rows:
// row k of adjacency a runs for code unless it carries a test-only candidate decision (CandidateTestOnly: only code
// test entries reach makes the candidate's receiver type) and code does not read test code. The rows carrying the
// decision in their flag: the call layer's rows from a dispatch node to a candidate (load.go), the value rows binding
// a dispatch call's arguments and results to a candidate (FamArg, FamRet, FamBinds: dispatchCandidates) and the control-flow
// rows into and out of a candidate's body at a dispatch call (FamCflowCall, FamCflowRet: fnCflowRows). The engine
// applies it per question (candidateLeftOut, break candidates); an expansion at a call site per the site's code
// (callRows, codeAt).
func candidateRuns(a *Adj, k uint32, code Code) bool {
	switch a.Fam[k] {
	case graphaccess.FamCall, FamArg, FamRet, FamBinds, FamCflowCall, FamCflowRet:
		return code == WithTestCode || model.CandidateReach(a.Flag[k]) != model.CandidateTestOnly
	}
	return true
}

// codeAt is the code a call at node site runs as: a call in test code runs the test-only candidates too.
func (gr *Graph) codeAt(site uint32) Code {
	if gr.testCode(site) {
		return WithTestCode
	}
	return ProductionCode
}

// callRows visits the call rows of call-layer node x in adjacency a (forward: its callees, a dispatch node's
// candidates; reverse: its callers, through dispatch nodes) that run for code (candidateRuns). Every reader of the
// call layer's rows reads them here. A reader that needs every candidate passes WithTestCode: a fact of the
// candidate's own (the sites calling it), rows that carry the decision on (fnCflowRows, dispatchCandidates), a run
// stored before the decisions are (the below run).
func (gr *Graph) callRows(a *Adj, x uint32, code Code, visit func(r uint32)) {
	a.Edges(x, graphaccess.FamCall, func(r uint32) {
		if candidateRuns(a, r, code) {
			visit(r)
		}
	})
}

// madeUnseen are the reasons of an undecided candidate row that some code makes values of its receiver type where no
// op is seen (a library, an unsafe conversion, a constructor taken as a value, code with absent facts): its call may
// or may not run it, and the answer says so. The others decide nothing the call layer did not already state: a type
// no op makes in a language that states none (LanguageStatesNone), a candidate of no repository type
// (MissingType, OutsideCode on a library candidate), one code outside the repository may name (OpenDispatch: the
// dispatch node's own openness says it), or one whose makers no entry reaches (OpenDispatch).
var madeUnseen = map[model.Reason]bool{model.ReasonOutsideCode: true, model.ReasonUnsafeAccess: true, model.ReasonUsedAsValue: true,
	model.ReasonNotBuilt: true}

// candidateGap records, for a question that does not read test code stepping row k of adjacency a (n → m), the gap of
// an undecided dispatch candidate row whose receiver type is made where no op is seen (madeUnseen): the call may or
// may not run it (the row's reason says why).
func (r *run) candidateGap(n, m uint32, a *Adj, k uint32) {
	if r.candidateCode() == WithTestCode || a.Fam[k] != graphaccess.FamCall || model.CandidateReach(a.Flag[k]) != model.CandidateUndecided || !madeUnseen[a.Reason[k]] {
		return
	}
	from, to := n, m
	if a.rev {
		from, to = m, n
	}
	r.brkKey("", ResBreak{At: from, Kind: "open_dispatch", Reason: a.Reason[k], Far: to,
		Detail:     "a candidate of the call whose receiver type's values may be made where no op is seen: the call may run it",
		Candidates: []ResEdge{{From: from, To: to, Via: "candidate of undecided making", Candidate: true}}})
}

// candidateCode is the code whose dispatch candidates run r follows: the question's, or every candidate for the reach
// run's own trajectories (everyCandidate: they serve every entry kind and decide the candidates themselves).
func (r *run) candidateCode() Code {
	if r.res.TestCode || r.everyCandidate {
		return WithTestCode
	}
	return ProductionCode
}

// candidateLeftOut reports whether a question's step over row k of adjacency a (n → m) is left out: a candidate row
// that does not run for the question's code (candidateRuns). Counted as a hop into test code is.
func (r *run) candidateLeftOut(n, m uint32, a *Adj, k uint32, via string) bool {
	if candidateRuns(a, k, r.candidateCode()) {
		return false
	}
	r.leaveOut(ResEdge{From: n, To: m, Via: via})
	return true
}
