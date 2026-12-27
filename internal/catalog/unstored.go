package catalog

import (
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Unstored lists, by what it names, each form rule e states that no stored row holds yet (rather than rows that would
// drop it): a wiring in a form the wiring rows do not hold (Wiring.Deferred); a part of a value anywhere but the
// elements or keys of a position one level deep (heldPart: a value relation's, a write's or an external value's ends,
// an input's element or key a callback is passed, the elements or keys a callback's result goes into) — a part of a
// part or of a member, a rejection; the last function-valued argument of a call (no
// operand slot names it); a callback's function that is a member of an input's member (memberFunction; one member
// deep has rows: MemberOf); a promise's rejection reason no declared cell holds that a callback is passed or raises
// into (unheldRaise); a callback's rest arguments in a form restHops does not hold or a
// condition; a site state's condition on the call's form (SiteState.condition: a call site decides it). Each holds
// until its row form is built. A callback's passed receiver (LibThis), accumulator (LibAccumulated), awaited result
// (LibAwaited), disposer result (LibDisposer) and raise (LibRaised: into its Rejects target, or out of the call) have
// rows. It is
// the decision for a signature, which has no call site (link gives a dispatch candidate whose rule states any no
// hops); a call is decided by AtCall.
func (e *Entry) Unstored() []string {
	var forms []string
	for i, wr := range e.Wiring {
		if wr.Deferred(e.Callee.Recv != "") {
			forms = append(forms, fmt.Sprintf("wiring %d (kind %d) has a form no wiring row holds yet", i, wr.Kind))
		}
	}
	if e.Summary == nil {
		return forms
	}
	refused, dropped := unstoredSummary(e.Summary, false)
	return append(append(forms, refused...), dropped...)
}

// AtCall is how rule e applies at a call site, whose arguments state their forms (the one decision
// derive across reads): the last function-valued argument (LastFunc) and a condition on an argument's form (If, of a
// callback or a wiring) are decided at each call (Positions.Holds); a relation the call's rows still cannot hold — a
// value relation naming a part of a value (an element or a key of an input, of a result's member), a callback whose
// function is a member of an input's member (memberFunction) or whose result goes into a part of a member
// (unheldResult), a promise's rejection reason no declared cell holds that a callback is passed (its parameter is
// passed nothing a row states: catalog.Hops makes no row of it) or raises into — is left out of the
// summary applied (kept, then not Complete), each named in dropped: every call of the rule is a NotBuilt gap, and the
// rows of what is kept are made; any other form Unstored lists is refused (the rule is not applied at all).
func (e *Entry) AtCall() (kept *Summary, dropped, refused []string) {
	for i, wr := range e.Wiring {
		if wr.deferredAtCall(e.Callee.Recv != "") {
			refused = append(refused, fmt.Sprintf("wiring %d (kind %d) has a form no wiring row holds yet", i, wr.Kind))
		}
	}
	if e.Summary == nil {
		return nil, nil, refused
	}
	r, dropped := unstoredSummary(e.Summary, true)
	if refused = append(refused, r...); len(refused) > 0 || len(dropped) == 0 {
		return e.Summary, dropped, refused
	}
	k := *e.Summary
	k.Complete = false
	k.Flows = nil
	held := heldFlows(e.Summary)
	for i, f := range e.Summary.Flows {
		if held[i] {
			k.Flows = append(k.Flows, f)
		}
	}
	k.Callbacks = nil
	for _, cb := range e.Summary.Callbacks {
		if _, unheld := unheldResult(&cb); !memberFunction(&cb) && !unheld {
			k.Callbacks = append(k.Callbacks, cb)
		}
	}
	return &k, dropped, nil
}

// memberFunction reports whether callback cb invokes a function value that is a member of an input path deeper than
// one member (a member of a member): no row holds it. A function value that is one member of an input (MemberOf) is
// held; a method of an input's member the rule names is link's callback row.
func memberFunction(cb *Callback) bool {
	return cb.Function.Field != "" && cb.Method == nil && cb.MemberOf() == ""
}

// MemberOf is the name of the member of its input whose function value callback cb invokes, one member deep
// (options.queryFn: "queryFn"; a memo element's type): the call loads that member under the input's operand and
// invokes the function values it gives (model.AcrossLibrary.Member, Invoked). Empty for a callback invoking the input
// itself, a method of it the rule names, or a member path deeper than one member.
func (cb *Callback) MemberOf() string {
	f := cb.Function
	if f.Field == "" || cb.Method != nil || f.Below || f.Part != PartWhole || strings.Contains(f.Field, ".") {
		return ""
	}
	return f.Field
}

// wholeValue reports whether endpoint x names a value itself, not a part of it.
func wholeValue(x Endpoint) bool { return x.Part == PartWhole && x.Inner == PartWhole }

// heldPart reports whether endpoint x of a value relation, a write or an external value is a form the rows hold: the
// value itself, or the elements or the keys of the value at a position, one level deep with no field path and not
// below it (a flow's source passed as PassElement or PassKey; a target flagged LibPartElem or LibPartKey, whose cells
// derive across writes: partStore). A part of a part, a part of a member and a rejection reason are no such form.
func heldPart(x Endpoint) bool {
	return wholeValue(x) || (x.Part == PartElem || x.Part == PartKey) && x.Inner == PartWhole && x.Field == "" && !x.Below
}

// elemOfElem reports whether endpoint x is the elements or the keys of the elements of the value at a position, with
// no field path and not below it: a part of a part, read or written one level at a time.
func elemOfElem(x Endpoint) bool {
	return x.Part == PartElem && (x.Inner == PartElem || x.Inner == PartKey) && x.Field == "" && !x.Below
}

// memberPart reports whether endpoint x is the elements or the keys of a member of the value at a position (one
// member name, no deeper path, not below it): read or written one level at a time, the member, then its part
// (Hop.Member, model.AcrossLibrary.MemberPart).
func memberPart(x Endpoint) bool {
	return (x.Part == PartElem || x.Part == PartKey) && x.Inner == PartWhole && x.Field != "" && !strings.Contains(x.Field, ".") &&
		!x.Below && x.Depth <= 1
}

// indexAt is where a value relation's target x puts its value when x is a part of a part of a result: in the index
// object the call makes in the result's elements (at "") or at a member of the result (at the member's name); ok
// false for any other target.
func indexAt(x Endpoint) (at string, ok bool) {
	switch {
	case x.Kind != model.PositionResult:
	case elemOfElem(x):
		return "", true
	case memberPart(x):
		return x.Field, true
	}
	return "", false
}

// heldFlows reports, per value relation of s, whether the rows hold it. Its source is heldPart, a part of an input's
// elements (model.PassElemElement, PassElemKey: two loads at the call) or a part of an input's member (a load of the
// member, then of its part: Hop.Member). Its target is heldPart; a part of a result's elements or member, which is
// the index object the call makes there (model.PassIndex: an entry pair, the array Promise.all fulfils with, an
// element's props), written one level at a time (model.EndIndex) — one index object per result slot, so a slot whose
// relations name two places for it holds neither; or a part of an input's member (Hop.Member on an EndMemory row,
// whose one member is then the target's: a relation from a member's part into an input is not held).
func heldFlows(s *Summary) []bool {
	where := map[uint8]map[string]bool{} // result slot → the places its relations put its index object
	for _, f := range s.Flows {
		if at, ok := indexAt(f.To); ok {
			if where[f.To.Index] == nil {
				where[f.To.Index] = map[string]bool{}
			}
			where[f.To.Index][at] = true
		}
	}
	out := make([]bool, len(s.Flows))
	for i, f := range s.Flows {
		src := heldPart(f.From) || f.From.Kind != model.PositionResult && (elemOfElem(f.From) || memberPart(f.From))
		to := heldPart(f.To)
		if _, ok := indexAt(f.To); ok {
			to = len(where[f.To.Index]) == 1
		} else if memberPart(f.To) {
			to = !memberPart(f.From)
		}
		if memberPart(f.From) && f.To.Kind != model.PositionResult {
			to = false // an EndMemory row's member is its target's
		}
		out[i] = src && to
	}
	return out
}

// unstoredSummary is Unstored of a summary: refused, the forms that keep the rule out; dropped, the relations a call
// applies the rule without (AtCall: a value relation naming a part of a value, a callback whose function is a member
// of an input, a rejection reason no declared cell holds that a callback is passed or raises into). atCall: the forms a call site decides (the last function-valued argument, a callback's condition on
// the call's form) are no unstored form.
func unstoredSummary(s *Summary, atCall bool) (refused, dropped []string) {
	endIn := func(what string, x Endpoint, held func(Endpoint) bool) {
		if !held(x) {
			refused = append(refused, fmt.Sprintf("%s %v names a part of a value, which no across row holds", what, x))
		}
		if x.Kind == model.PositionArg && x.Index == LastFuncIndex && !atCall {
			refused = append(refused, what+" names the last function-valued argument, which no operand slot holds")
		}
	}
	end := func(what string, x Endpoint) { endIn(what, x, wholeValue) }
	part := func(what string, x Endpoint) { endIn(what, x, heldPart) }
	for _, x := range s.Invokes {
		end("an invoked input", x)
	}
	held := heldFlows(s)
	for i, f := range s.Flows {
		if !held[i] {
			dropped = append(dropped, fmt.Sprintf("a flow from %v to %v names a part of a value, which no across row holds", f.From, f.To))
			continue
		}
		heldEnd := func(Endpoint) bool { return true } // heldFlows decided its ends
		endIn("a flow's source", f.From, heldEnd)
		endIn("a flow's target", f.To, heldEnd)
	}
	for _, x := range s.Writes {
		part("a write", x)
	}
	for _, k := range s.Conditional {
		if k.Write != nil {
			part("a conditional write", *k.Write)
		}
	}
	for _, x := range s.Externals {
		part("an external value's target", x.To)
	}
	for _, f := range s.Facts {
		end("a fact", f.Of)
		if f.Term != nil {
			end("a fact's term", f.Term.Of)
		}
		for _, k := range f.When {
			end("a fact's condition", k.Of)
		}
	}
	for i, cb := range s.Callbacks {
		what := fmt.Sprintf("callback %d", i)
		if memberFunction(&cb) {
			dropped = append(dropped, fmt.Sprintf("%s's function %v is a member of an input, which no operand slot holds", what, cb.Function))
			continue
		}
		if to, ok := unheldResult(&cb); ok {
			dropped = append(dropped, fmt.Sprintf("%s's result goes into %v, which names a part of a value no across row holds", what, to))
			continue
		}
		end(what+"'s function", cb.Function)
		passed := append([]Passed(nil), cb.Params...)
		for _, b := range cb.ParamsByType {
			if b.Pass != nil {
				passed = append(passed, *b.Pass)
			}
		}
		if cb.This != nil {
			passed = append(passed, *cb.This)
		}
		for _, p := range passed {
			if p.From == nil {
				continue
			}
			from := *p.From
			if rejection(from) {
				// a promise's rejection reason: no memory row holds it (a rejection is a throw at the await), so the
				// parameter is passed nothing a row states (memgraph's unstated parameter)
				dropped = append(dropped, fmt.Sprintf("%s's passed value %v is a promise's rejection reason, which no across row holds", what, from))
				continue
			}
			if p.Kind == PassValue && from.Inner == PartWhole && (from.Part == PartElem || from.Part == PartKey) {
				from.Part = PartWhole // stored as PassElement or PassKey
			}
			end(what+"'s passed value", from)
		}
		for _, r := range cb.Results {
			if r.To != nil {
				to := *r.To
				if partTarget(to) {
					to.Part = PartWhole // stored as LibPartElem or LibPartKey
				}
				end(what+"'s result target", to)
			}
		}
		if cb.Rejects != nil {
			// where what it raises goes (Hops' raise row, model.LibRaised): a target as a result's; a rejection reason not
			// held as a declared cell (no rejection cell, or below another part) no row holds
			if to, unheld := unheldRaise(&cb); unheld {
				dropped = append(dropped, fmt.Sprintf("%s's raise goes to %v, a promise's rejection reason, which no across row holds", what, to))
			} else {
				end(what+"'s raise target", to)
			}
		}
		for _, form := range []struct {
			set  bool
			name string
		}{{cb.Rest != nil && !restHeld(*cb.Rest), "rest arguments"}, {cb.If != nil && !atCall, "a condition on the call's form"}} {
			if form.set {
				refused = append(refused, fmt.Sprintf("%s states %s, which no across row holds", what, form.name))
			}
		}
	}
	for i, st := range s.SiteStates {
		if st.condition() != nil && !atCall {
			refused = append(refused, fmt.Sprintf("site state %d states a condition on the call's form", i))
		}
	}
	return refused, dropped
}

// unheldResult is the first target of callback cb's results that names a part of a value no callback result row
// holds (a part below a field path: an infinite query's data.pages elements); ok false when every target is held.
// AtCall applies the rule without such a callback.
func unheldResult(cb *Callback) (Endpoint, bool) {
	for _, r := range cb.Results {
		if r.To == nil {
			continue
		}
		to := *r.To
		if partTarget(to) {
			to.Part = PartWhole // stored as LibPartElem or LibPartKey
		}
		if !wholeValue(to) {
			return *r.To, true
		}
	}
	return Endpoint{}, false
}

// unheldRaise is callback cb's raise target (Rejects) as its row states it (Hops: a part target as its object, flagged
// LibPartElem or LibPartKey), and whether no row holds it: a promise's rejection reason that is no declared cell
// (RejectionsAsCell leaves a rejection below another part, or one with no rejection cell declared, a part).
func unheldRaise(cb *Callback) (Endpoint, bool) {
	to := *cb.Rejects
	if rejection(to) {
		return to, true
	}
	if partTarget(to) {
		to.Part = PartWhole
	}
	return to, false
}

// partTarget reports whether endpoint x, where a callback's result goes, is the elements or the keys of a result or
// of the memory below an input, which a callback result row holds (model.LibPartElem, LibPartKey): a part one level
// deep, with no field path.
func partTarget(x Endpoint) bool {
	return (x.Part == PartElem || x.Part == PartKey) && x.Inner == PartWhole && x.Field == ""
}

// rejection reports whether endpoint x names a promise's rejection reason (at either part level).
func rejection(x Endpoint) bool { return x.Part == PartRejected || x.Inner == PartRejected }

// restHeld reports whether a callback's rest arguments r have a form the across rows hold (restHops): the call's
// arguments from an index on, or an argument's elements.
func restHeld(r Endpoint) bool {
	return r.Kind == model.PositionArg && !r.Below && r.Field == "" && r.Inner == PartWhole && (r.Part == PartWhole || r.Part == PartElem)
}
