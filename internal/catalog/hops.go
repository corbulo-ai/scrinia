package catalog

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Positions maps a rule's endpoints to the positions its hops are stated in: the operand slots of one call (derive
// across), or the positions of the callee's signature (a dispatch node's library candidate). Positions are numbered
// alike in both: 1 the receiver, 3+i argument i.
type Positions interface {
	// Of are the positions input endpoint e of a rule with summary s names; none when the mapping has no such input.
	Of(e Endpoint, s *Summary) []uint32
	// Inputs is the number of inputs (the receiver and the arguments).
	Inputs() int
	// Invocable reports whether what is at position p can be what the library invokes: a function value, or, for a
	// method the rule names, a value that may have methods.
	Invocable(p uint32, method bool) bool
	// ParamTypes are the declared types of the parameters of the function value at position p, in order (a zero
	// Callee for a parameter of no named type); ok false when they are not known (Callback.ParamsByType then states
	// no parameter).
	ParamTypes(p uint32) (types []Callee, ok bool)
	// Holds reports whether argument-form condition c holds at the mapping's call (Condition.Form; the last
	// function-valued argument found as the call site states it); known is false when the call site does not
	// establish the form (an argument whose type does not say whether it is a function value).
	Holds(c *Condition) (holds, known bool)
	// Absent reports whether input endpoint e of a rule with summary s is an argument the mapping passes nothing for
	// (an omitted optional argument, an empty variadic list), with the position it would have.
	Absent(e Endpoint, s *Summary) (uint32, bool)
}

// Hop is one hop a rule states, in the positions of a mapping: the columns of model.AcrossLibrary without the call
// and the rule.
type Hop struct {
	End      model.LibraryEnd
	From, To uint32 // From: the source's position, NoIndex for no input; To: a result slot (EndResult) or a position
	Slot     uint32 // callback ends: the parameter or result position in the invoked function
	How      model.FlowHow
	Pass     model.PassKind
	Source   model.InputSource
	Field    model.KeyHash
	Flags    model.LibraryFlags
	Depth    uint8              // the declared cell's depth below its operand (FieldDepth); 0 or 1: under the operand's own objects
	When     model.CallbackWhen // callback ends: when the callee invokes the function (the rule's Callback.When)
	// Member is the name of the member of an operand the hop's position is, which the call loads by that name first
	// (stored as its key, model.AcrossLibrary.Member): on every hop of a callback whose function is a member of its
	// input (Callback.MemberOf) that member, whose value is the function invoked, not the operand; on a flow hop from
	// or into a part of a member (memberPart) that member, whose elements or keys the hop reads or writes; empty
	// otherwise.
	Member string
}

// callbackWhens are the stored timings of a callback's When.
var callbackWhens = map[When]model.CallbackWhen{WhenNow: model.WhenNow, WhenEach: model.WhenEach, WhenMaybe: model.WhenMaybe,
	WhenLater: model.WhenLater, WhenRepeated: model.WhenRepeated}

var hopHows = map[How]model.FlowHow{HowCopy: model.HowCopy, HowDerived: model.HowDerived, HowTransformed: model.HowTransformed}

// partFlags are the flags of a callback result row into a part of its target (partTarget).
var partFlags = map[Part]model.LibraryFlags{PartElem: model.LibPartElem, PartKey: model.LibPartKey}

var hopPasses = map[PassKind]model.PassKind{PassValue: model.PassValue, PassBelow: model.PassBelow, PassMade: model.PassMade,
	PassExternal: model.PassExternal, PassSiteSetter: model.PassSiteSetter, PassSiteGetter: model.PassSiteGetter,
	PassSiteState: model.PassSiteState, PassSiteAction: model.PassSiteAction}

// hopPass is how a passed value is stored: an element or a key of the input (From's part) as PassElement or PassKey.
// A rejection makes no hop (Hops), and an inner part is refused before hops are made (derive across's library
// validation); here it is the value's pass kind.
func hopPass(p Passed) model.PassKind {
	if p.Kind == PassValue && p.From != nil && p.From.Inner == PartWhole {
		switch p.From.Part {
		case PartElem:
			return model.PassElement
		case PartKey:
			return model.PassKey
		case PartWhole, PartRejected, partTooDeep:
		}
	}
	return hopPasses[p.Kind]
}

// FieldKey is the key of the field path, or declared cell, endpoint to names (else from), with its flag.
func FieldKey(to, from Endpoint) (model.KeyHash, model.LibraryFlags) {
	path := to.Field
	if path == "" {
		path = from.Field
	}
	if path == "" {
		return model.KeyHash{}, 0
	}
	return Key("field:" + path), model.LibFieldPath
}

// FieldDepth is the depth of the cell FieldKey names (Endpoint.Depth): 1 for a cell under the operand's own objects,
// and when no cell is named.
func FieldDepth(to, from Endpoint) uint8 {
	e := to
	if e.Field == "" {
		e = from
	}
	if e.Depth > 1 {
		return e.Depth
	}
	return 1
}

// Hops are the hops summary s states, in the positions of pos, in rule order: per value relation into a result one
// hop per source position (EndResult), or one hop saying the call passes no argument for the source (PassAbsent); per value relation into an argument or the receiver one hop per written and
// source position (EndMemory); per write (a conditional one too) with no relation into its target and field one hop with no source — some
// input, not stated which (PassAnyInput), or made by the library when there is at most one input; per external
// source one hop. A source that is the elements or the keys of an input passes PassElement or PassKey; a target that
// is the elements or the keys of a position is flagged LibPartElem or LibPartKey (below a result: LibBelowResult); a
// source or a target that is a part of a member of a position names the member (Hop.Member). A
// source that is a part of an input's elements passes PassElemElement or PassElemKey; a target that is a part of a
// result's elements is, once per result slot, a hop putting the index object the call makes in the result's elements
// (PassIndex, below the result into its elements), and per source position an EndIndex hop into that object's part.
// Per result that is a function value bound to another result one hop saying so (LibBoundResult); per call-site state
// its positions (siteHops: the state, its setter, getter or hook, model.SitePass);
// then what the callee invokes (Invocations, a site state's initialiser and reducer among them: siteCallbacks): per
// invocable position one EndCallback hop (a queued later one: LibQueued), or one
// EndMethod hop for a method the rule names, with one EndCallbackParam hop per stated parameter and source position
// (a passed receiver's flagged LibThis, an accumulator's LibAccumulated; a rejection reason makes none) and one
// EndCallbackResult hop per stated result (into the elements or keys of its target: LibPartElem, LibPartKey; an
// awaited one: LibAwaited), one EndCallbackResult hop flagged LibRaised of what the function raises — into its Rejects
// target as a result's, or, when it Unwinds, To NoIndex: the call raises it (a rejection no declared cell holds makes
// none) —, and for a disposer one EndCallbackResult hop of result 0 flagged LibDisposer (To NoIndex)
// — every hop of a callback whose function is a member of its input naming the member
// (Hop.Member); then per result the library made one hop saying so (madeHops).
func Hops(s *Summary, pos Positions) []Hop {
	var out []Hop
	indexed := map[uint8]bool{} // the result slots whose index object a PassIndex hop has put in their elements
	for _, f := range s.Flows {
		pass := model.PassValue
		switch {
		case f.From.Below:
			pass = model.PassBelow
		case elemOfElem(f.From) && f.From.Inner == PartElem:
			pass = model.PassElemElement // an element of an element of the source (heldSource: two loads)
		case elemOfElem(f.From):
			pass = model.PassElemKey
		case f.From.Part == PartElem:
			pass = model.PassElement // an element of the source (heldPart: one level, no field path; memberPart: of a member)
		case f.From.Part == PartKey:
			pass = model.PassKey
		case f.From.Part == PartWhole, f.From.Part == PartRejected, f.From.Part == partTooDeep:
		}
		field, flags := FieldKey(f.To, f.From)
		flags |= partFlags[f.To.Part] // into the elements or keys of the target (heldPart): cells of the object it is
		if f.To.Field != "" && f.From.Field == f.To.Field && f.To.Part == PartWhole && f.From.Part == PartWhole {
			flags |= model.LibFieldBoth
		}
		depth := FieldDepth(f.To, f.From)
		srcMember := "" // a part of a member of the source (memberPart): its row loads the member first (Hop.Member)
		if memberPart(f.From) {
			srcMember = f.From.Field
			field, flags = model.KeyHash{}, flags&^model.LibFieldPath
		}
		if at, ok := indexAt(f.To); ok {
			// into a part of the result's elements or member (heldFlows): the index object the call makes there, put
			// once per slot (PassIndex), whose own part the value goes into (EndIndex; a member of the source: its Member)
			if !indexed[f.To.Index] {
				indexed[f.To.Index] = true
				h := Hop{End: model.EndResult, From: model.NoIndex, To: uint32(f.To.Index), How: model.HowCopy, Pass: model.PassIndex,
					Flags: model.LibPartElem | model.LibBelowResult, Depth: 1}
				if at != "" {
					h.Flags, h.Member = model.LibBelowResult, at
				}
				out = append(out, h)
			}
			inner := partFlags[f.To.Inner]
			if at != "" {
				inner = partFlags[f.To.Part]
			}
			for _, from := range pos.Of(f.From, s) {
				out = append(out, Hop{End: model.EndIndex, From: from, To: uint32(f.To.Index), How: hopHows[f.How], Pass: pass, Flags: inner,
					Depth: 1, Member: srcMember})
			}
			continue
		}
		member := srcMember // the member a member-part row loads: the source's, or an EndMemory row's target's
		if memberPart(f.To) {
			// into a part of a member of an input (heldFlows): the row loads the member, then writes its part
			field, flags, member = model.KeyHash{}, flags&^model.LibFieldPath, f.To.Field
		}
		if at, absent := pos.Absent(f.From, s); absent && f.To.Kind == model.PositionResult {
			// the call passes no argument for the source: the result may hold the language's absent value (C11-F15);
			// no member of it is loaded
			h := Hop{End: model.EndResult, From: at, To: uint32(f.To.Index), How: hopHows[f.How], Pass: model.PassAbsent, Field: field, Flags: flags, Depth: depth}
			if belowResult(f.To) {
				h.Flags |= model.LibBelowResult
			}
			out = append(out, h)
		}
		for _, from := range pos.Of(f.From, s) {
			h := Hop{From: from, How: hopHows[f.How], Pass: pass, Field: field, Flags: flags, Depth: depth, Member: member}
			if f.To.Kind == model.PositionResult {
				h.End, h.To = model.EndResult, uint32(f.To.Index)
				if belowResult(f.To) {
					h.Flags |= model.LibBelowResult
				}
				out = append(out, h)
				continue
			}
			if f.To.Field == "" && f.From.Field != "" && member == "" {
				h.Flags |= model.LibFieldFrom // the field is below the source: the target is written whole
			}
			for _, to := range pos.Of(f.To, s) {
				h.End, h.To = model.EndMemory, to
				out = append(out, h)
			}
		}
	}
	// A conditional write is a write the call may make (Summary.Conditional): a write hop, as an unconditional one —
	// the call is a node that may have changed what the target reaches; the condition is the reader's.
	writes := append([]Endpoint(nil), s.Writes...)
	for _, k := range s.Conditional {
		if k.Write != nil {
			writes = append(writes, *k.Write)
		}
	}
	for _, w := range writes {
		sourced := false
		for _, f := range s.Flows {
			sourced = sourced || f.To.Kind == w.Kind && f.To.Index == w.Index && f.To.Field == w.Field && f.To.Part == w.Part
		}
		if sourced {
			continue
		}
		field, flags := FieldKey(w, Endpoint{})
		flags |= partFlags[w.Part] // a write of the elements or keys (a removal, a clear): those cells of the object
		for _, to := range pos.Of(w, s) {
			pass := model.PassAnyInput // never "built from nothing" while there is another input
			if pos.Inputs() <= 1 {
				pass = model.PassMade
			}
			out = append(out, Hop{End: model.EndMemory, From: model.NoIndex, To: to, How: model.HowTransformed, Pass: pass, Field: field, Flags: flags, Depth: FieldDepth(w, Endpoint{})})
		}
	}
	for _, x := range s.Externals {
		field, flags := FieldKey(x.To, Endpoint{})
		if x.Body != "" { // a message value's payload member: the key of its field or declared cell
			field, flags = Key("field:"+x.Body), model.LibFieldPath
		}
		h := Hop{From: model.NoIndex, How: model.HowCopy, Pass: model.PassExternal, Source: x.Source, Field: field, Flags: flags | partFlags[x.To.Part]}
		if x.To.Kind == model.PositionResult {
			h.End, h.To = model.EndResult, uint32(x.To.Index)
			if belowResult(x.To) {
				h.Flags |= model.LibBelowResult
			}
			out = append(out, h)
			continue
		}
		for _, to := range pos.Of(x.To, s) {
			h.End, h.To = model.EndMemory, to
			out = append(out, h)
		}
	}
	for _, r := range s.Results {
		if r.Bound != nil {
			out = append(out, Hop{End: model.EndResult, From: model.NoIndex, To: uint32(r.Slot), Slot: uint32(*r.Bound), How: model.HowCopy,
				Pass: model.PassMade, Flags: model.LibBoundResult})
		}
	}
	out = append(out, siteHops(s, pos)...)
	Invocations(s, pos, func(p uint32, cb *Callback) {
		end := model.EndCallback
		if cb != nil && cb.Method != nil {
			end = model.EndMethod
		}
		member := ""
		if cb != nil {
			member = cb.MemberOf()
		}
		if member != "" {
			// a function value that is a member of the input: every hop of the invocation names the member (the
			// call loads it under the operand, whose own type says nothing of what is invoked)
			start := len(out)
			defer func() {
				for n := start; n < len(out); n++ {
					out[n].Member = member
				}
			}()
		} else if !pos.Invocable(p, end == model.EndMethod) {
			return // not a function value, or a type with no methods: the library calls nothing the rule states
		}
		var flags model.LibraryFlags
		when := model.WhenInvalid
		if cb != nil {
			when = callbackWhens[cb.When]
			if cb.When.Later() {
				flags = model.LibLater
			}
		}
		inv := flags
		if cb != nil && cb.Queued && cb.When.Later() {
			inv |= model.LibQueued // the invocation row only: its parameter and result rows are as any later one's
		}
		out = append(out, Hop{End: end, From: p, To: p, How: model.HowCopy, Pass: model.PassValue, Flags: inv, When: when})
		if cb == nil {
			return
		}
		passHop := func(j int, prm Passed, extra model.LibraryFlags) {
			if prm.From != nil && rejection(*prm.From) {
				return // a rejection reason: no row holds it, the parameter is passed nothing a row states (AtCall drops it)
			}
			h := Hop{End: model.EndCallbackParam, From: model.NoIndex, To: p, Slot: uint32(j), How: model.HowCopy,
				Pass: hopPass(prm), Source: prm.Source, Flags: flags | extra, When: when}
			if prm.Derived {
				h.How = model.HowDerived
			}
			if prm.From == nil {
				if prm.Body != "" { // a request value's body member: the key of its field or declared cell
					h.Field, h.Flags = Key("field:"+prm.Body), h.Flags|model.LibFieldPath
				}
				if prm.Into != nil {
					out = append(out, setterIntoHops(s, pos, h, *prm.Into)...)
					return
				}
				out = append(out, h)
				return
			}
			h.Field, h.Flags = FieldKey(*prm.From, Endpoint{})
			h.Flags |= flags | extra
			for _, from := range pos.Of(*prm.From, s) {
				h.From = from
				out = append(out, h)
			}
		}
		param := func(j int, prm Passed) { passHop(j, prm, 0) }
		if cb.This != nil {
			passHop(0, *cb.This, model.LibThis) // the invoked function's receiver: Slot names no parameter
		}
		for j, prm := range cb.Params {
			param(j, prm)
		}
		if cb.Accumulate {
			// each invocation after the first receives the one before's result as its parameter 0
			out = append(out, Hop{End: model.EndCallbackParam, From: p, To: p, Slot: 0, How: model.HowCopy, Pass: model.PassValue,
				Flags: flags | model.LibAccumulated, When: when})
		}
		if r := cb.Rest; r != nil {
			restHops(s, pos, p, cb, flags, when, &out, param)
		}
		if types, ok := pos.ParamTypes(p); ok && len(cb.ParamsByType) > 0 {
			for j, t := range types {
				if b, ok := cb.ByTypeOf(t); ok && b.Pass != nil {
					param(j, *b.Pass)
				}
			}
		}
		// a result row (h) into to: the memory it lands in, as a flow's target states it — a field path or declared
		// cell, its depth; the elements or the keys of the target (partTarget): cells of the object the target is
		into := func(h Hop, to *Endpoint) {
			if to != nil {
				if field, fl := FieldKey(*to, Endpoint{}); fl != 0 {
					h.Field, h.Flags, h.Depth = field, h.Flags|fl, FieldDepth(*to, Endpoint{})
				}
				h.Flags |= partFlags[to.Part]
			}
			switch {
			case to == nil: // consumed by the library
				out = append(out, h)
			case to.Kind == model.PositionResult:
				// below the result (a Later invocation can write only there: the call's own value is fixed when it
				// returns) — what it points at, or the elements or keys of the object it is —, else the result itself
				h.To = uint32(to.Index)
				if to.Below || h.Flags&(model.LibPartElem|model.LibPartKey) != 0 {
					h.Flags |= model.LibBelowResult
				}
				out = append(out, h)
			default:
				h.Flags |= model.LibToMemory
				for _, at := range pos.Of(*to, s) {
					h.To = at
					out = append(out, h)
				}
			}
		}
		for k, res := range cb.Results {
			h := Hop{End: model.EndCallbackResult, From: p, To: model.NoIndex, Slot: uint32(k), How: hopHows[res.How],
				Pass: model.PassValue, Flags: flags, When: when}
			if cb.Awaited {
				h.Flags |= model.LibAwaited
			}
			if res.To == nil && res.State {
				h.Pass = model.PassSiteState // consumed by the library as the call's site state (Returned.State)
			}
			into(h, res.To)
		}
		// what the invoked function raises (LibRaised): where the callee catches it (Rejects, explicit after Raises), or
		// out of the call (Unwinds: the row's To is NoIndex)
		raised := Hop{End: model.EndCallbackResult, From: p, To: model.NoIndex, How: model.HowCopy, Pass: model.PassValue,
			Flags: flags | model.LibRaised, When: when}
		if cb.Awaited {
			raised.Flags |= model.LibAwaited // and the rejection of the promise it returns
		}
		switch {
		case cb.Rejects != nil:
			if _, unheld := unheldRaise(cb); !unheld {
				into(raised, cb.Rejects)
			}
		case cb.Unwinds:
			out = append(out, raised)
		}
		if cb.Disposer {
			// the invoked function's result 0 is a function the library invokes later (an effect's cleanup)
			out = append(out, Hop{End: model.EndCallbackResult, From: p, To: model.NoIndex, How: model.HowCopy, Pass: model.PassValue,
				Flags: flags | model.LibDisposer, When: when})
		}
	})
	markFresh(s, out)
	return append(out, madeHops(s, out)...)
}

// setterIntoHops are the hops of a setter an invocation passes whose calls write into the memory at into (Passed.Into,
// a cell below an input): the parameter's row h (PassSiteSetter) naming that cell — its field path or declared cell
// and depth, its part (LibPartElem, LibPartKey) —, and per position into names the call's write of that cell, of no
// input the call has (PassSiteState: what the setter's calls pass, which publication links: memgraph's site-state
// payloads), which the parameter's row is matched to by the cell it names (model.AcrossLibrary.SetterWrite).
func setterIntoHops(s *Summary, pos Positions, h Hop, into Endpoint) []Hop {
	field, fl := FieldKey(into, Endpoint{})
	fl |= partFlags[into.Part]
	h.Field, h.Flags, h.Depth = field, h.Flags|fl, FieldDepth(into, Endpoint{})
	out := []Hop{h}
	for _, at := range pos.Of(into, s) {
		out = append(out, Hop{End: model.EndMemory, From: model.NoIndex, To: at, How: model.HowCopy, Pass: model.PassSiteState,
			Field: field, Flags: fl, Depth: h.Depth})
	}
	return out
}

// belowResult reports whether result endpoint x names memory below the result, not the result's own value: what it
// points at (Below), or its elements or keys (LibPartElem, LibPartKey).
func belowResult(x Endpoint) bool { return x.Below || partFlags[x.Part] != 0 }

// madeHops are, per result slot no hop reaches, the hop saying the library made the result: a slot the rule says is
// a fresh object (LibFresh), and a slot of a complete rule (a complete rule states every source, so the result has
// none). A fresh slot other hops reach has no made hop: where its value comes from is stated, and that the object is
// the call's own is the LibFresh flag markFresh sets on those hops.
func madeHops(s *Summary, hops []Hop) []Hop {
	fresh := freshSlots(s)
	reached := map[uint32]bool{}
	for _, h := range hops {
		if resultHop(h) {
			reached[h.To] = true
		}
	}
	var out []Hop
	for slot := uint32(0); slot < uint32(s.NResults); slot++ {
		if reached[slot] || !fresh[slot] && !s.Complete {
			continue
		}
		h := Hop{End: model.EndResult, From: model.NoIndex, To: slot, How: model.HowTransformed, Pass: model.PassMade}
		if fresh[slot] {
			h.Flags = model.LibFresh
		}
		out = append(out, h)
	}
	return out
}

// freshSlots are the result slots summary s says are fresh objects.
func freshSlots(s *Summary) map[uint32]bool {
	fresh := map[uint32]bool{}
	for _, r := range s.Results {
		fresh[uint32(r.Slot)] = fresh[uint32(r.Slot)] || r.Fresh
	}
	return fresh
}

// resultHop reports whether hop h reaches a result slot's value (To), not only what that result points at.
func resultHop(h Hop) bool {
	if h.Flags&model.LibBelowResult != 0 {
		return false // what the result points at, not the result
	}
	return h.End == model.EndResult || h.End == model.EndCallbackResult && h.Flags&model.LibToMemory == 0 && h.To != model.NoIndex
}

// markFresh flags the hops into a result slot summary s says is a fresh object: the result is an object the call
// made, whatever its value was made from.
func markFresh(s *Summary, hops []Hop) {
	fresh := freshSlots(s)
	for n := range hops {
		if resultHop(hops[n]) && fresh[hops[n].To] {
			hops[n].Flags |= model.LibFresh
		}
	}
}

// Invocations visits what summary s says the callee invokes, per position: a stated callback (cb), or an input the
// rule only says is invoked (cb nil). A callback made only under a form of the call (If) is visited where the form
// holds. One whose function is a member of an input (Callback.MemberOf) is visited at the input's position; one
// whose function is a member of an input's member is not (no row holds it).
func Invocations(s *Summary, pos Positions, visit func(p uint32, cb *Callback)) {
	stated := map[Endpoint]bool{}
	cbs := append(append([]Callback(nil), s.Callbacks...), siteCallbacks(s)...) // a site state's initialiser and reducer too
	for n := range cbs {
		cb := &cbs[n]
		stated[cb.Function] = true
		if memberFunction(cb) {
			continue // a member of an input's member: no row holds it (Unstored), the rule is applied without it
		}
		if cb.If != nil {
			if holds, known := pos.Holds(cb.If); !holds || !known {
				continue // the call's form does not make this invocation, or the call site does not say (CallUndecided)
			}
		}
		for _, p := range pos.Of(cb.Function, s) {
			visit(p, cb)
		}
	}
	for _, e := range s.Invokes {
		if stated[e] {
			continue
		}
		for _, p := range pos.Of(e, s) {
			visit(p, nil)
		}
	}
}

// restHops are the hops of what invocation cb of the function at position p receives after its Params (Callback.Rest):
// for an argument endpoint, the call's arguments from its index on, each in turn to the next parameter (a spread
// among them stands for the arguments from it on: its parameter's row passes from that position on); for an
// argument's elements, an element to each further parameter the function value's type declares (none when the
// type is not stated).
func restHops(s *Summary, pos Positions, p uint32, cb *Callback, flags model.LibraryFlags, when model.CallbackWhen, out *[]Hop,
	param func(int, Passed)) {
	r := *cb.Rest
	if r.Part == PartWhole {
		for k, from := range pos.Of(r, s) {
			*out = append(*out, Hop{End: model.EndCallbackParam, From: from, To: p, Slot: uint32(len(cb.Params) + k), How: model.HowCopy,
				Pass: model.PassValue, Flags: flags, When: when})
		}
		return
	}
	types, ok := pos.ParamTypes(p)
	if !ok {
		return
	}
	for j := len(cb.Params); j < len(types); j++ {
		param(j, Passed{Kind: PassValue, From: &r})
	}
}
