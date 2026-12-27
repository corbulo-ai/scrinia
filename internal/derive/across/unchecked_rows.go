package across

import "github.com/corbulo-ai/scrinia/internal/model"

// uncheckedRows are the rows of a call whose one callee rests on a declared type the run time does not check (link's
// Open UncheckedType row: a TypeScript method of a standard or library type, xs.map, s.replace, express Router#get,
// so no closed row names the callee): the declared callee's rule's rows, as at a closed call (ruleRows). They are
// the declared callee's candidates, never the whole truth: the call keeps its Open row's gap (gaps), so an answer
// through them stays open; a write they state is no definition that settles the memory (the call is other code).
// The rule's facts are not applied (libraryFacts reads closed rows only): a fact is a guarantee, which the declared
// type does not give.
//
// A function the rule's wiring takes for an error handler (its declared parameter count is the wiring's
// ErrorParams: express's (err, req, res, next)) is not called with the parameters the rule's callback states: none
// of its invocation's rows is made, decided by the same declared count as its ItemCatch item (elementItems).
func (a *fn) uncheckedRows(i int, calls Calls, lib *Library) []libRow {
	op := model.OpIx(i)
	if len(calls.LibCall[op]) > 0 || len(calls.Open[op]) != 1 {
		return nil
	}
	o := calls.Open[op][0]
	if o.Reason != model.ReasonUncheckedType || o.Gap.Kind != GapCallee {
		return nil
	}
	c, ok := calls.Callees[o.Gap.Ref]
	if !ok {
		return nil
	}
	rule, _ := lib.Rule(c.Name)
	if rule == nil || rule.Summary == nil {
		return nil
	}
	rs := a.ruleRows(i, rule, lib)
	out := rs[:0]
	for _, r := range rs {
		a.w.Add(1)
		invoked := model.NoIndex
		switch r.end {
		case model.EndCallback, model.EndCallbackParam, model.EndMethod:
			invoked = r.to
		case model.EndCallbackResult:
			invoked = r.from
		case model.LibraryEndInvalid, model.EndResult, model.EndMemory, model.EndIndex, model.EndRead:
		}
		if invoked != model.NoIndex && a.errorHandler(i, invoked, rule) {
			continue
		}
		if c.Assumed {
			r.flags |= model.LibVersionAssumed
		}
		r.candidate = true
		out = append(out, r)
	}
	return out
}

// errorHandler reports whether the function at operand slot of call op i declares the parameter count a wiring of
// rule calls an error handler.
func (a *fn) errorHandler(i int, slot uint32, rule *Rule) bool {
	for _, wr := range rule.Wiring {
		a.w.Add(1)
		if wr.Wiring.ErrorParams == 0 || slot < 3 {
			continue
		}
		if n, form := a.elementArity(a.operand(i, slot), a.spreadAt(i, int(slot-3))); form == elementArity && n == int(wr.Wiring.ErrorParams) {
			return true
		}
	}
	return false
}
