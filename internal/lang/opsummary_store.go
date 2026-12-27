package lang

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The stores of a summary: what else than its result a callee leaves behind: which value it writes to which place, and what
// must hold for the run to come to that write. They are read where the source gives the code as deployed (OpSummarizer.AsDeployed): elsewhere
// a method named may be another's, and no list would be the callee's. A place is state that outlives the call: of the object the code runs
// on, of a variable of the program, or of what the callee was handed; an object the code itself makes is none.
//
// What is not told has a row that says so (LibStoreNotRead). A run that ends in a raise leaves nothing, so a write that only such runs come to
// has none. What the callee is handed and runs (LibrarySummary.Callbacks) is its caller's code, and has none either.

// SummaryStore is one write a callee makes.
type SummaryStore struct {
	Kind  model.LibraryStoreKind
	Place *SummaryValue // LibStoreWritten: the place
	Value *SummaryValue // what is stored there (Unknown: not told); of a LibStoreDelegated, the address whose code runs
	// When is what must hold for the run to come to the write, not for the callee to return after it (LibrarySummary.Returns).
	When *SummaryCondition
}

func (s *SummaryStore) key() string {
	k := s.Kind.String()
	for _, v := range []*SummaryValue{s.Place, s.Value} {
		k += "|"
		if v != nil {
			k += v.key
		}
	}
	return k
}

// String prints the store: place = value if condition.
func (s *SummaryStore) String() string {
	when := ""
	if !s.When.Always() {
		when = " if " + s.When.String()
	}
	switch s.Kind {
	case model.LibStoreWritten:
		return s.Place.String() + " = " + s.Value.String() + when
	case model.LibStoreDelegated:
		return "code at " + s.Value.String() + when
	case model.LibStoreInvalid, model.LibStoreNotRead:
	}
	return "not read" + when
}

// with is store s of a callee at a call handing input k the value actual(k), where the run comes to the call past before.
func (s *SummaryStore) with(before *SummaryCondition, actual func(int32) *SummaryValue) SummaryStore {
	return SummaryStore{Kind: s.Kind, Place: s.Place.with(actual), Value: s.Value.with(actual), When: allConditions(before, s.When.with(actual))}
}

// storeSet collects a body's stores: one of each place and value, with every way to it.
type storeSet struct {
	at   map[string]int
	list []SummaryStore
	ways [][]*SummaryCondition
}

func (t *storeSet) add(s SummaryStore) {
	if s.When.Never() {
		return
	}
	if s.Kind == model.LibStoreWritten && !toldPlace(s.Place) {
		s = SummaryStore{Kind: model.LibStoreNotRead, When: s.When}
	}
	k := s.key()
	i, ok := t.at[k]
	if !ok {
		i = len(t.list)
		t.at[k] = i
		t.list, t.ways = append(t.list, s), append(t.ways, nil)
	}
	t.ways[i] = append(t.ways[i], s.When)
}

// toldPlace reports whether place v is a part of an input or of a variable of the program. A pointer that code not followed gave is none: it
// may be to anything. Nor is a cell of the object by its number, which assembly writes: which variable it is, is not told.
func toldPlace(v *SummaryValue) bool {
	for at := v; (at.Kind == model.LibValueField || at.Kind == model.LibValueElement) && len(at.Of) > 0; at = at.Of[0] {
		if b := at.Of[0]; at.Kind == model.LibValueElement && b.Kind == model.LibValueInput && b.Input == model.InputReceiver {
			return false
		}
	}
	k := placeRoot(v).Kind
	return k == model.LibValueInput || k == model.LibValueField
}

// placeRoot is what place v is a part of: an input, a variable of the program, or a value not told.
func placeRoot(v *SummaryValue) *SummaryValue {
	for (v.Kind == model.LibValueField || v.Kind == model.LibValueElement) && len(v.Of) > 0 {
		v = v.Of[0]
	}
	return v
}

// stores are the writes a run of the body that leaves anything may make. How many and how large: bounded.
func (x *condBody) stores() []SummaryStore {
	if x.ord == 0 && x.onlyReads(x.code.Name) {
		return nil
	}
	t := &storeSet{at: map[string]int{}}
	b := x.b
	kept := x.keeps()
	for i, kind := range b.Ops.Kind {
		op := model.OpIx(i)
		if x.block[i] < 0 || !kept[x.block[i]] {
			continue
		}
		var before *SummaryCondition
		way := func() *SummaryCondition {
			if before == nil {
				before = x.way(x.block[i], op)
			}
			return before
		}
		write := func(base model.ValIx, place func(*SummaryValue) *SummaryValue, v *SummaryValue) {
			if !x.fresh(base) {
				t.add(SummaryStore{Kind: model.LibStoreWritten, Place: place(x.val(base)), Value: v, When: way()})
			}
		}
		notRead := func() { t.add(SummaryStore{Kind: model.LibStoreNotRead, When: way()}) }
		switch {
		case kind == model.OpFieldWrite:
			w, _ := b.AsFieldWrite(op)
			write(w.Base(), func(base *SummaryValue) *SummaryValue {
				return newSummaryValue(SummaryValue{Kind: model.LibValueField, Name: x.names.symName(w.Field()), Of: []*SummaryValue{base}})
			}, x.val(w.Value()))
		case kind == model.OpElemWrite:
			w, _ := b.AsElemWrite(op)
			write(w.Base(), func(base *SummaryValue) *SummaryValue {
				return newSummaryValue(SummaryValue{Kind: model.LibValueElement, Of: []*SummaryValue{base, x.val(w.Index())}})
			}, x.val(w.Value()))
		case kind == model.OpOpaqueCall:
			x.opaqueStores(op, way, t)
		case kind == model.OpCall:
			x.callStores(op, way, t)
		case kind == model.OpOpaqueStmt || doesOf(kind) == doesWrite:
			notRead() // code not read, or a write in a form no language whose code is given as deployed has today
		}
	}
	return x.bounded(t)
}

// bounded are the rows of t. Each place, value and condition is a tree of its own within bound, and one that is larger is not told: what a
// row says takes nothing from the others. There are no more rows than ops in the bodies read, since a body's write is one op: more are the
// writes of a callee that a chain of callers repeats over other places, twice as many at each, and those past that are one NotRead.
func (x *condBody) bounded(t *storeSet) []SummaryStore {
	most := x.bound()
	out := make([]SummaryStore, 0, len(t.list))
	var over []*SummaryCondition
	for i, s := range t.list {
		s.When = x.told(anyCondition(t.ways[i]...))
		if s.Value != nil && s.Value.size > most {
			s.Value = summaryUnknown()
		}
		if s.Place != nil && s.Place.size > most || len(out) >= most/2 {
			over = append(over, s.When)
			continue
		}
		out = append(out, s)
	}
	if len(over) > 0 {
		when := conditionNotRead(summaryUnknown())
		if slices.ContainsFunc(over, (*SummaryCondition).Always) {
			when = conditionAlways()
		}
		if at := slices.IndexFunc(out, func(s SummaryStore) bool { return s.Kind == model.LibStoreNotRead }); at >= 0 {
			when = x.told(anyCondition(out[at].When, when))
			out = slices.Delete(out, at, at+1)
		}
		out = append(out, SummaryStore{Kind: model.LibStoreNotRead, When: when})
	}
	return out
}

// keeps are the blocks from which a run may come to an end that leaves what it did: a return, or an end of the whole call that is no raise.
func (x *condBody) keeps() map[int]bool {
	out := map[int]bool{}
	for blk, e := range x.b.Blocks.Exit {
		if e != model.ExitReturn && e != model.ExitNoReturn || !x.reached(blk) {
			continue
		}
		out[blk] = true
		for b := range x.leadsTo(blk)() {
			out[b] = out[b] || x.reached(b)
		}
	}
	return out
}

// opaqueStores adds what opaque call i stores. One of the language's own that enters code at an address (OpSummarizer.EntersOther) writes
// that code's state, or, run on this state, what that code does. Any other is a call whose callee is not known: it may be the program's own.
func (x *condBody) opaqueStores(i model.OpIx, way func() *SummaryCondition, t *storeSet) {
	if x.b.Ops.Flags[i]&model.OpDelegated != 0 {
		at := summaryUnknown()
		if v, ok := x.b.CallOperand(i, 1); ok { // operand 1 is the receiver
			at = x.val(model.ValIx(v))
		}
		t.add(SummaryStore{Kind: model.LibStoreDelegated, Value: at, When: way()})
		return
	}
	if s := x.b.Opaques.Sym[x.b.Ops.A[i]]; s != model.NoSym && x.z.EntersOther != nil && x.z.EntersOther(x.names.symName(s)) {
		return
	}
	t.add(SummaryStore{Kind: model.LibStoreNotRead, When: way()})
}

// callStores adds what call op i stores: what a followed callee does, over the call's arguments, and what the closures it is
// handed do where the callee runs them.
func (x *condBody) callStores(i model.OpIx, way func() *SummaryCondition, t *storeSet) {
	c, _ := x.b.AsCall(i)
	notRead := func(when *SummaryCondition) { t.add(SummaryStore{Kind: model.LibStoreNotRead, When: when}) }
	name, how, on := x.target(&c)
	if declared := x.declares(&c); declared != (CalleeName{}) && x.onlyReads(declared) {
		return
	}
	switch how {
	case targetInput:
		if placeRoot(on).Input == model.InputReceiver {
			notRead(way()) // a function the repository gives the object: it writes the same state, and is not followed
		}
		return // what the callee is handed is its caller's code
	case targetStatic:
	default:
		if x.runsOutside(&c) {
			return // another object's state
		}
		if f := x.val(c.Callee()); f.closure != nil {
			f.closure.storesAt(way(), x.arguments(&c), t)
			return
		}
		notRead(way())
		return
	}
	if x.z.OwnFunction != nil && x.z.OwnFunction(name) {
		if x.z.StoresArgument != nil && x.z.StoresArgument(name) > 0 {
			notRead(way()) // a cell by its number: which variable it is, is not told
		}
		return
	}
	callee := x.callees[i]
	if callee == nil {
		notRead(way())
		return
	}
	actual := x.actual(&c)
	for k := range callee.stores {
		s := &callee.stores[k]
		if s.Kind == model.LibStoreWritten {
			if root := placeRoot(s.Place); root.Kind == model.LibValueInput && x.freshInput(&c, root.Input) {
				continue
			}
		}
		t.add(s.with(way(), actual))
	}
	for _, k := range sortedCallbacks(callee.callbacks) {
		if k.bound {
			continue
		}
		when := func() *SummaryCondition { return allConditions(way(), callee.callbacks[k].with(actual)) }
		switch v := actual(k.input); {
		case v.closure != nil:
			v.closure.storesAt(when(), nil, t)
		case v.Kind != model.LibValueInput:
			notRead(when())
		}
	}
}

// storesAt adds to t what a call of the closure handed args stores, where the run comes to the call past before.
func (c *condClosure) storesAt(before *SummaryCondition, args []*SummaryValue, t *storeSet) {
	for k := range c.stores {
		t.add(c.stores[k].with(before, c.actual(args)))
	}
}

// freshInput reports whether call c hands input k of its callee an object this body makes.
func (x *condBody) freshInput(c *model.CallView, k int32) bool {
	switch {
	case k == model.InputReceiver:
		return c.Receiver() != model.NoOp && x.fresh(c.Receiver())
	case k >= 0 && int(k) < len(c.Args()):
		return x.fresh(c.Args()[k])
	}
	return false
}

// onlyReads reports a function that by its declaration writes no state.
func (x *condBody) onlyReads(c CalleeName) bool { return x.z.OnlyReads != nil && x.z.OnlyReads(c) }

// reference is the reference call c calls; ok is false where its callee is none.
func (x *condBody) reference(c *model.CallView) (r model.FuncRefView, ok bool) {
	v := c.Callee()
	for n := 0; n <= len(x.def); n++ {
		d, defined := x.def[v]
		if !defined {
			break
		}
		v = d
	}
	return x.b.AsFuncRef(v)
}

// declares is the function call c names, whichever overrides it.
func (x *condBody) declares(c *model.CallView) CalleeName {
	r, ok := x.reference(c)
	if !ok {
		return CalleeName{}
	}
	return x.names.symName(r.Target())
}

// runsOutside reports whether call c runs code outside, whatever declares it.
func (x *condBody) runsOutside(c *model.CallView) bool {
	r, ok := x.reference(c)
	if !ok {
		return false
	}
	_, runs := x.names.refers(r)
	return runs == RunsOutside
}
