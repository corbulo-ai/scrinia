package lang

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a callee does that no condition of it tells, where the identity of whoever calls the program is a value of the code (AsDeployed):
// what has a part in the branches of which both sides go on (LibCondDecides, one), and what it writes that outlasts the call or lies in what it
// was handed (LibCondStores and LibCondStoresUnder, one for each place and value). Both are coarse: a reader takes them for "may", and each names no more than
// inputs and values the callee reads of the program's surroundings (a result of a builtin that is given nothing).

// besides are those of the body and of what it runs.
func (x *condBody) besides() []*SummaryCondition {
	if !x.z.AsDeployed {
		return nil
	}
	stopping := map[int]bool{} // what stops a run is told by the conditions
	for _, s := range x.stops() {
		for b := range x.sides(s) {
			stopping[b] = true
		}
	}
	branch := map[int][]*SummaryValue{} // per branch of which both sides go on, what has a part in it
	var decides []*SummaryValue
	for b, e := range x.b.Blocks.Exit {
		if e != model.ExitBranch || !x.reached(b) || stopping[b] {
			continue
		}
		if r := x.d.Preds.Root[b]; r != model.NoIndex {
			branch[b] = x.partsOfTest(r)
		} else {
			branch[b] = x.any()
		}
		decides = append(decides, branch[b]...)
	}
	all := &besidesSet{seen: map[string]bool{}}
	for i, kind := range x.b.Ops.Kind {
		op := model.OpIx(i)
		if x.block[i] < 0 || !x.reached(x.block[i]) {
			continue
		}
		var under []*SummaryValue
		for b := range x.sides(x.block[i]) {
			under = append(under, branch[b]...)
		}
		// write adds that something made of the values from is written to place, whose entry the values keys pick
		write := func(from, keys []*SummaryValue, place *SummaryValue) {
			all.add(model.LibCondStores, from, place)
			all.add(model.LibCondStoresUnder, append(append(keys, place.keys()...), under...), place)
		}
		var of []*SummaryCondition // of a function that runs here
		switch doesOf(kind) {
		case doesNothing:
		case doesRun:
			if c, ok := x.b.AsCall(op); ok {
				if name, how, _ := x.target(&c); how == targetStatic && x.z.StoresArgument != nil {
					if at := x.z.StoresArgument(name); at > 0 && at < len(c.Args()) {
						write(x.partsOf(c.Args()[at], false), x.partsOf(c.Args()[at-1], true), nil)
					}
				}
				if s := x.callees[op]; s != nil {
					actual := x.actual(&c)
					for _, b := range s.besides {
						of = append(of, b.with(actual))
					}
				}
			} else if f := x.val(op); f.closure != nil {
				of = f.closure.does()
			}
		case doesWriteMember:
			if w, ok := x.b.AsFieldWrite(op); ok && !x.fresh(w.Base()) {
				write(x.partsOf(w.Value(), false), nil, newSummaryValue(SummaryValue{Kind: model.LibValueField, Name: x.names.symName(w.Field()), Of: []*SummaryValue{x.val(w.Base())}}))
			}
		case doesWriteElement:
			if w, ok := x.b.AsElemWrite(op); ok && !x.fresh(w.Base()) {
				write(x.partsOf(w.Value(), false), x.partsOf(w.Index(), true), newSummaryValue(SummaryValue{Kind: model.LibValueElement, Of: []*SummaryValue{x.val(w.Base()), x.val(w.Index())}}))
			}
		case doesWrite:
			var from []*SummaryValue
			model.ValueOperands(x.b, i, func(v model.OpIx, _ uint32) { from = append(from, x.partsOf(v, true)...) })
			write(from, nil, nil)
		}
		for _, b := range of {
			if b.Kind == model.LibCondDecides {
				decides = append(decides, b.Left.sources(true)...)
			} else {
				all.add(b.Kind, b.Left.sources(true), b.Right)
				all.add(model.LibCondStoresUnder, under, b.Right)
			}
		}
	}
	out := all.stores
	if len(out) > x.bound() { // one of each place and value of what it runs, and no more than its code has: else any place
		all = &besidesSet{seen: map[string]bool{}}
		for _, k := range []model.LibraryConditionKind{model.LibCondStores, model.LibCondStoresUnder} {
			var of []*SummaryValue
			for _, s := range out {
				if s.Kind == k {
					of = append(of, s.Left.sources(true)...)
				}
			}
			all.add(k, of, nil)
		}
		out = all.stores
	}
	if v := summaryMade(decides...); v != nil {
		out = append(out, &SummaryCondition{Kind: model.LibCondDecides, Left: v})
	}
	return out
}

// opDoes is what an op does to what outlasts the call.
type opDoes uint8

const (
	doesWrite        opDoes = iota // writes to a place this file does not name: any
	doesNothing                    // writes nothing there: it makes, reads or hands on a value, sets a local, or ends the run
	doesRun                        // what the function it runs, or makes, does
	doesWriteMember                // writes a member of an object
	doesWriteElement               // writes an entry of a collection
)

// doesOf is what an op of kind does. A kind that no case names writes to any place.
func doesOf(kind model.OpKind) opDoes {
	switch kind {
	case model.OpFieldWrite:
		return doesWriteMember
	case model.OpElemWrite:
		return doesWriteElement
	case model.OpCall, model.OpClosure:
		return doesRun
	case model.OpGlobalWrite, model.OpStore, model.OpCopyElems, model.OpCopyMembers, model.OpAppend, model.OpInvalidate, model.OpChanSend:
		return doesWrite // no language whose surroundings are values of the code (AsDeployed) has them today
	case model.OpOpaqueCall, model.OpOpaqueStmt:
		return doesNothing // code that is not read: a condition of its own says so (index)
	case model.OpParam, model.OpCaptureIn, model.OpLiteral, model.OpZero, model.OpUse, model.OpGlobalRead, model.OpFieldRead,
		model.OpElemRead, model.OpSlice, model.OpLoad, model.OpExtract, model.OpOperator, model.OpConvert, model.OpTypeAssert,
		model.OpFuncRef, model.OpMerge, model.OpOpaqueValue, model.OpIterNext, model.OpIterKey, model.OpIterElem, model.OpIterDerived,
		model.OpRecover, model.OpCatch, model.OpAwait, model.OpYield, model.OpChanRecv, model.OpChanClose:
		return doesNothing // a value read or computed
	case model.OpAddrLocal, model.OpAddrGlobal, model.OpAddrField, model.OpAddrElem:
		return doesNothing // an address: what is written through it is a Store
	case model.OpConstructObject, model.OpConstructCollection, model.OpChanMake:
		return doesNothing // a new object, which ends with the call unless a write stores it
	case model.OpDefine, model.OpAssign, model.OpCleanup:
		return doesNothing // of the call's own locals, or its end
	case model.OpInvalid: // never stored
	}
	return doesWrite
}

// partsOf are the sources of value v (SummaryValue.sources): where what v is made of is not told, all that the body has.
func (x *condBody) partsOf(v model.ValIx, keys bool) []*SummaryValue {
	if x.notTold(v) {
		return x.any()
	}
	if int(v) < len(x.b.Ops.Kind) {
		return x.val(v).sources(keys)
	}
	return nil
}

// notTold reports whether something v is made of is not told: one of several values. What code outside answers is told to be that.
func (x *condBody) notTold(v model.ValIx) bool {
	for n := 0; n <= len(x.b.Ops.Kind); n++ {
		if int(v) >= len(x.b.Ops.Kind) {
			return true
		}
		if !x.val(v).unknown() {
			return false
		}
		if d, ok := x.def[v]; ok {
			v = d
			continue
		}
		if e, ok := x.b.AsExtract(v); ok {
			v = e.Tuple()
			continue
		}
		if _, ok := x.b.AsCall(v); ok {
			return x.callees[v] != nil
		}
		if x.b.Ops.Kind[v] == model.OpConstructObject || x.b.Ops.Kind[v] == model.OpConstructCollection {
			return true
		}
		made, not := false, false
		model.ValueOperands(x.b, int(v), func(o model.OpIx, _ uint32) { made, not = true, not || x.notTold(o) })
		return !made || not
	}
	return true
}

// partsOfTest are the sources of what predicate r tests.
func (x *condBody) partsOfTest(r uint32) []*SummaryValue {
	p := &x.d.Preds
	var out []*SummaryValue
	for _, v := range []uint32{p.Subject[r], p.Other[r]} {
		if v != model.NoIndex {
			out = append(out, x.partsOf(model.ValIx(v), true)...)
		}
	}
	sp := p.Children[r]
	for _, k := range p.Child[sp.Off : sp.Off+sp.N] {
		out = append(out, x.partsOfTest(k)...)
	}
	return out
}

// any are all the inputs and surroundings the body reads.
func (x *condBody) any() []*SummaryValue {
	if x.all == nil {
		x.all = []*SummaryValue{}
		for i, k := range x.b.Ops.Kind {
			if x.block[i] < 0 || k != model.OpParam && k != model.OpCaptureIn && k != model.OpCall {
				continue
			}
			for _, s := range x.val(model.OpIx(i)).sources(true) {
				if k != model.OpCall || s.Kind == model.LibValueResult {
					x.all = append(x.all, s)
				}
			}
		}
	}
	return x.all
}

// besidesSet are the writes met so far, each place and value once.
type besidesSet struct {
	seen   map[string]bool
	stores []*SummaryCondition
}

// add adds a row of kind over the sources of, for the variable that place lies in (nil: which is not told).
func (s *besidesSet) add(kind model.LibraryConditionKind, of []*SummaryValue, place *SummaryValue) {
	v := summaryMade(of...)
	if v == nil && kind == model.LibCondStoresUnder {
		return
	}
	place = place.root()
	k := kind.String() + "\x00"
	if v != nil {
		k += v.key
	}
	k += "\x00"
	if place != nil {
		k += place.key
	}
	if !s.seen[k] {
		s.seen[k] = true
		s.stores = append(s.stores, &SummaryCondition{Kind: kind, Left: v, Right: place})
	}
}

// keys are what place v is an entry under, on the way to it.
func (v *SummaryValue) keys() []*SummaryValue {
	var out []*SummaryValue
	for v != nil && len(v.Of) > 0 && (v.Kind == model.LibValueField || v.Kind == model.LibValueElement) {
		if v.Kind == model.LibValueElement {
			for _, k := range v.Of[1:] {
				out = append(out, k.sources(true)...)
			}
		}
		v = v.Of[0]
	}
	return out
}

// does is what running the closure does besides, over the values it captured. What it is handed is not told.
func (c *condClosure) does() []*SummaryCondition {
	out := make([]*SummaryCondition, 0, len(c.besides))
	for _, b := range c.besides {
		out = append(out, b.with(func(k int32) *SummaryValue {
			if pos := int(captureInput(0) - k); pos >= 0 && pos < len(c.captured) {
				return c.captured[pos]
			}
			if k == model.InputReceiver {
				return summaryInputValue(k)
			}
			return summaryUnknown()
		}))
	}
	return out
}

// fresh reports whether v is, or lies in, an object this body makes: what is written there ends with the call.
func (x *condBody) fresh(v model.ValIx) bool {
	for n := 0; n <= len(x.b.Ops.Kind) && int(v) < len(x.b.Ops.Kind); n++ {
		if d, ok := x.def[v]; ok {
			v = d
			continue
		}
		if k := x.b.Ops.Kind[v]; k == model.OpConstructObject || k == model.OpConstructCollection || k == model.OpZero {
			return true
		}
		if r, ok := x.b.AsFieldRead(v); ok {
			v = r.Base()
		} else if r, ok := x.b.AsElemRead(v); ok {
			v = r.Base()
		} else {
			return false
		}
	}
	return false
}

// sources are the inputs, and the values read of the program's surroundings, that v is made of. With keys, also those an entry is looked
// up under: they decide what is found there, and are not what it holds. The receiver is the program itself.
func (v *SummaryValue) sources(keys bool) []*SummaryValue {
	if v == nil {
		return nil
	}
	if v.Kind == model.LibValueInput {
		if v.Input == model.InputReceiver {
			return nil
		}
		return []*SummaryValue{v}
	}
	if v.Kind == model.LibValueResult && len(v.Of) == 0 {
		return []*SummaryValue{v}
	}
	of := v.Of
	if v.Kind == model.LibValueElement && !keys {
		of = of[:1]
	}
	var out []*SummaryValue
	for _, o := range of {
		out = append(out, o.sources(keys)...)
	}
	return out
}

// root is the variable of the program that place v lies in, or the input it lies in; nil where neither is told.
func (v *SummaryValue) root() *SummaryValue {
	for v != nil {
		if v.Kind == model.LibValueInput {
			if v.Input == model.InputReceiver {
				return nil // a place of the program's that has no name
			}
			return v
		}
		if v.Kind != model.LibValueField && v.Kind != model.LibValueElement || len(v.Of) == 0 {
			return nil
		}
		if b := v.Of[0]; v.Kind == model.LibValueField && b.Kind == model.LibValueInput && b.Input == model.InputReceiver {
			return v
		}
		v = v.Of[0]
	}
	return nil
}
