package lang

import (
	"slices"
	"sort"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// condSides are the branches a block stands past: per deciding block, the successor taken.
type condSides map[int]uint32

func (x *condBody) sides(blk int) condSides {
	out := condSides{}
	g := &x.d.Guards
	for r := g.First[blk]; r != model.NoIndex; r = g.Up[r] {
		out[int(g.Branch[r])] = g.Succ[r]
	}
	return out
}

// way is what a run that comes to block t passed; with op at, to that op of it.
func (x *condBody) way(t int, at model.OpIx) *SummaryCondition {
	type placed struct {
		pre  uint32 // of the block it stands in, in dominator preorder: a block's dominators come before it
		op   model.OpIx
		asks *SummaryCondition
	}
	var on []placed
	var unread []*SummaryValue
	skipped := false
	past := x.sides(t)
	for b, succ := range past {
		if c := x.guard(b, succ, t); !c.Always() {
			on = append(on, placed{x.d.Dom.Pre[b], model.NoOp, c})
		}
	}
	leads := x.leadsTo(t)
	for _, e := range x.events {
		before := e.block == t && (at == model.NoOp || e.op < at)
		if (before || e.block != t && x.dominates(e.block, t)) && !x.caught(e.block, t) {
			on = append(on, placed{x.d.Dom.Pre[e.block], e.op, e.asks})
			continue
		}
		if e.asks.Never() {
			continue // a stop, below
		}
		if leads()[e.block] && !x.apart(past, e.block) {
			skipped, unread = true, append(unread, e.asks.values()...)
		}
	}
	for _, s := range x.stops() {
		switch {
		case s == t:
			continue // told by the call that stands in t
		case x.dominates(t, s) && !leads()[t], x.apart(past, s):
			continue // it comes after, or on the other side of a branch
		}
		skipped, unread = true, append(unread, x.deciding(s, past)...)
	}
	sort.Slice(on, func(i, j int) bool { return on[i].pre < on[j].pre || on[i].pre == on[j].pre && on[i].op < on[j].op })
	cs := make([]*SummaryCondition, 0, len(on)+1)
	for _, p := range on {
		cs = append(cs, p.asks)
	}
	if skipped {
		cs = append(cs, conditionNotRead(unread...))
	}
	return x.told(allConditions(cs...))
}

func (x *condBody) dominates(d, t int) bool {
	return x.d.Dom.Pre[d] <= x.d.Dom.Pre[t] && x.d.Dom.Post[t] <= x.d.Dom.Post[d]
}

// caught reports whether a raise in block s may be caught by a handler that does not stand around block t: then a run may
// come to t past the raise.
func (x *condBody) caught(s, t int) bool {
	r := &x.b.Regions
	around := map[model.RegionIx]bool{}
	for i := x.b.Blocks.Try[t]; i != model.NoRegion; i = r.Parent[i] {
		around[i] = true
	}
	for i := x.b.Blocks.Try[s]; i != model.NoRegion && !around[i]; i = r.Parent[i] {
		if r.Handler[i] != model.NoBlock {
			return true
		}
	}
	return false
}

// leadsTo gives, when asked, the blocks from which a run may come to block t (t itself when it is in a loop).
func (x *condBody) leadsTo(t int) func() map[int]bool {
	var out map[int]bool
	return func() map[int]bool {
		if out != nil {
			return out
		}
		out = map[int]bool{}
		if x.preds == nil {
			x.preds = make([][]int, len(x.b.Blocks.Exit))
			edge := func(from int, to model.BlockIx) {
				if to != model.NoBlock {
					x.preds[to] = append(x.preds[to], from)
				}
			}
			for b, sp := range x.b.Blocks.Succs {
				for _, to := range x.b.Succs.To[sp.Off : sp.Off+sp.N] {
					edge(b, to)
				}
				for i := x.b.Blocks.Try[b]; i != model.NoRegion; i = x.b.Regions.Parent[i] {
					edge(b, x.b.Regions.Handler[i])
					edge(b, x.b.Regions.Finally[i])
				}
			}
		}
		work := []int{t}
		for len(work) > 0 {
			b := work[len(work)-1]
			work = work[:len(work)-1]
			for _, p := range x.preds[b] {
				if !out[p] {
					out[p] = true
					work = append(work, p)
				}
			}
		}
		return out
	}
}

// stops are the blocks a run that comes to them does not leave: a raise, or a call that never returns (stopsAt).
func (x *condBody) stops() []int {
	if x.halts != nil {
		return x.halts
	}
	x.halts = []int{}
	seen := map[int]bool{}
	add := func(b int) {
		if !seen[b] && x.reached(b) {
			seen[b] = true
			x.halts = append(x.halts, b)
		}
	}
	for b, e := range x.b.Blocks.Exit {
		if e == model.ExitPanic || e == model.ExitNoReturn && !x.z.AsDeployed {
			add(b)
		}
	}
	for _, e := range x.events {
		if e.asks.Never() {
			add(e.block)
		}
	}
	return x.halts
}

// apart reports whether no run through a block of sides past comes to block s: they take different sides of a branch a run
// comes to once.
func (x *condBody) apart(past condSides, s int) bool {
	for b, succ := range x.sides(s) {
		if t, ok := past[b]; ok && t != succ && len(x.loops[b]) == 0 {
			return true
		}
	}
	return false
}

// deciding are the values of the branches that lead to stop s and that a run of sides past does not pass alike.
func (x *condBody) deciding(s int, past condSides) []*SummaryValue {
	var bs []int
	sides := x.sides(s)
	for b, succ := range sides {
		if t, ok := past[b]; !ok || t != succ || len(x.loops[b]) > 0 {
			bs = append(bs, b)
		}
	}
	sort.Ints(bs)
	var out []*SummaryValue
	for _, b := range bs {
		out = append(out, x.guardCondition(b, sides[b]).values()...)
	}
	if len(bs) == 0 {
		out = append(out, summaryUnknown()) // several ways lead to it
	}
	return out
}

// guard is what a block t past side succ of block b's branch asks. The end of a loop over a collection asks nothing; another
// test a loop repeats is not told to what is after the loop.
func (x *condBody) guard(b int, succ uint32, t int) *SummaryCondition {
	c := x.guardCondition(b, succ)
	for head := range x.loops[b] {
		if x.loops[t][head] {
			continue
		}
		if r := x.d.Preds.Root[b]; r != model.NoIndex && x.d.Preds.Kind[r] == model.PredIterMore {
			return conditionAlways()
		}
		return conditionNotRead(c.values()...)
	}
	return c
}

func (x *condBody) guardCondition(b int, succ uint32) *SummaryCondition {
	if r := x.d.Preds.Root[b]; x.b.Blocks.Exit[b] == model.ExitBranch && r != model.NoIndex {
		return x.pred(r, succ == 0)
	}
	return conditionNotRead(summaryUnknown())
}

// pred is predicate row r with the outcome side.
func (x *condBody) pred(r uint32, side bool) *SummaryCondition {
	p := &x.d.Preds
	kids := func() []*SummaryCondition {
		sp := p.Children[r]
		var out []*SummaryCondition
		for _, k := range p.Child[sp.Off : sp.Off+sp.N] {
			out = append(out, x.pred(k, side != (p.Kind[r] == model.PredNot)))
		}
		return out
	}
	test := func(op model.OperatorKind, right *SummaryValue) *SummaryCondition {
		return &SummaryCondition{Kind: model.LibCondTest, Op: op, Left: x.val(model.ValIx(p.Subject[r])), Right: right, Side: side}
	}
	switch p.Kind[r] {
	case model.PredNot:
		return allConditions(kids()...)
	case model.PredAnd, model.PredOr:
		if (p.Kind[r] == model.PredAnd) == side {
			return allConditions(kids()...)
		}
		return anyCondition(kids()...)
	case model.PredTruth, model.PredTruthy:
		return test(model.OperatorInvalid, nil)
	case model.PredCompare:
		if p.Other[r] != model.NoIndex {
			return test(p.Op[r], x.val(model.ValIx(p.Other[r])))
		}
		return test(p.Op[r], x.literal(p.Lit[r]))
	case model.PredIsNil:
		return test(model.OperatorEq, literalValue("nil"))
	case model.PredIsUndefined:
		return test(model.OperatorEq, literalValue("undefined"))
	case model.PredInvalid, model.PredTypeTest, model.PredCommaOk, model.PredIterMore, model.PredUntyped, model.PredIsNullish:
	}
	if p.Subject[r] == model.NoIndex {
		return conditionNotRead(summaryUnknown())
	}
	return conditionNotRead(x.val(model.ValIx(p.Subject[r])))
}

func literalValue(text string) *SummaryValue {
	return newSummaryValue(SummaryValue{Kind: model.LibValueLiteral, Text: text})
}

func (x *condBody) literal(l model.LitIx) *SummaryValue {
	t := &x.b.Lits
	if l == model.NoLit || int(l) >= len(t.Kind) {
		return summaryUnknown()
	}
	text := ""
	if t.Text[l] != model.NoStr {
		text = x.b.Strings.At(t.Text[l])
	}
	switch t.Kind[l] {
	case model.LitBool:
		return literalValue(strconv.FormatBool(t.Bits[l] != 0))
	case model.LitNil:
		return literalValue("nil")
	case model.LitUndefined:
		return literalValue("undefined")
	case model.LitString:
		return literalValue(strconv.Quote(text))
	case model.LitInt:
		if t.Text[l] == model.NoStr {
			return literalValue(strconv.FormatInt(int64(t.Bits[l]), 10))
		}
	case model.LitRune:
		return literalValue(strconv.QuoteRune(rune(t.Bits[l])))
	case model.LitInvalid, model.LitFloat, model.LitImaginary, model.LitRegex:
	}
	if text == "" {
		return summaryUnknown()
	}
	return literalValue(text)
}

// val is value v as an expression over the inputs.
func (x *condBody) val(v model.ValIx) *SummaryValue {
	if int(v) >= len(x.b.Ops.Kind) {
		return summaryUnknown() // a merge of several values
	}
	if s, ok := x.vals[v]; ok {
		return s
	}
	if x.open[v] {
		return summaryUnknown()
	}
	x.open[v] = true
	s := x.expression(v)
	delete(x.open, v)
	if s == nil || s.size > x.bound() {
		s = summaryUnknown()
	}
	x.vals[v] = s
	return s
}

func (x *condBody) expression(i model.OpIx) *SummaryValue {
	b := x.b
	made := func() *SummaryValue {
		var of []*SummaryValue
		model.ValueOperands(b, int(i), func(v model.OpIx, _ uint32) { of = append(of, x.val(v)) })
		if len(of) == 0 {
			return summaryUnknown()
		}
		if m := summaryMade(of...); m != nil {
			return m
		}
		return newSummaryValue(SummaryValue{Kind: model.LibValueMade}) // of constants alone
	}
	switch b.Ops.Kind[i] {
	case model.OpParam:
		p, _ := b.AsParam(i)
		if p.Sub() == model.ParamReceiver {
			return summaryInputValue(model.InputReceiver)
		}
		if k := p.Sub(); x.ord != 0 && (k == model.ParamVariadic || k == model.ParamRest || k == model.ParamKeywordOnly || k == model.ParamKeywordRest) {
			return summaryUnknown() // not one argument by its position
		}
		if int(p.Position()) < x.code.Params {
			return summaryInputValue(int32(p.Position()))
		}
	case model.OpUse:
		if d, ok := x.def[i]; ok {
			return x.held(d)
		}
	case model.OpCaptureIn:
		c, _ := b.AsCaptureIn(i)
		if pos, ok := x.captures[c.Local()]; ok {
			return summaryInputValue(captureInput(pos))
		}
	case model.OpClosure:
		return x.closure(i)
	case model.OpLiteral:
		return x.literal(model.LitIx(b.Ops.A[i]))
	case model.OpZero:
		return literalValue("0")
	case model.OpGlobalRead:
		g, _ := b.AsGlobalRead(i)
		return newSummaryValue(SummaryValue{Kind: model.LibValueField, Name: x.names.symName(g.Global())})
	case model.OpFieldRead:
		r, _ := b.AsFieldRead(i)
		return newSummaryValue(SummaryValue{Kind: model.LibValueField, Name: x.names.symName(r.Field()), Of: []*SummaryValue{x.val(r.Base())}})
	case model.OpElemRead:
		r, _ := b.AsElemRead(i)
		return newSummaryValue(SummaryValue{Kind: model.LibValueElement, Of: []*SummaryValue{x.val(r.Base()), x.val(r.Index())}})
	case model.OpConvert:
		c, _ := b.AsConvert(i)
		if k := c.Sub(); k == model.ConvertValue || k == model.ConvertToInterface || k == model.ConvertTypeOnly {
			return x.val(c.Value())
		}
		return made()
	case model.OpOperator:
		return made()
	case model.OpExtract:
		e, _ := b.AsExtract(i)
		if c, ok := b.AsCall(e.Tuple()); ok {
			return x.result(&c, e.Slot())
		}
	case model.OpCall:
		c, _ := b.AsCall(i)
		return x.result(&c, 0)
	case model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend,
		model.OpAssign, model.OpAwait, model.OpCatch, model.OpChanClose, model.OpChanMake,
		model.OpChanRecv, model.OpChanSend, model.OpCleanup, model.OpConstructCollection,
		model.OpConstructObject, model.OpCopyElems, model.OpCopyMembers, model.OpDefine, model.OpElemWrite,
		model.OpFieldWrite, model.OpFuncRef, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived,
		model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpLoad, model.OpMerge, model.OpOpaqueCall,
		model.OpOpaqueStmt, model.OpOpaqueValue, model.OpRecover, model.OpSlice, model.OpStore,
		model.OpTypeAssert, model.OpYield:
		// not told here: a merge of several values, a part of a collection, a value made or received
	}
	return summaryUnknown()
}

// held is value v as a local holds it: the zero a local starts with is not known to be there still where a statement of the body is not
// read, as that may set the local (assembly's r.slot := slot of a storage pointer).
func (x *condBody) held(v model.ValIx) *SummaryValue {
	if int(v) < len(x.b.Ops.Kind) && x.b.Ops.Kind[v] == model.OpZero && slices.Contains(x.b.Ops.Kind, model.OpOpaqueStmt) {
		return summaryUnknown()
	}
	return x.val(v)
}

// result is result slot of call c: a result of a callee a rule states or of what the callee was handed; what a followed callee
// returns, over the call's own arguments; else not read.
func (x *condBody) result(c *model.CallView, slot uint32) *SummaryValue {
	name, how, base := x.target(c)
	switch how {
	case targetInput:
		of := []*SummaryValue{base}
		for _, a := range c.Args() {
			of = append(of, x.val(a))
		}
		return newSummaryValue(SummaryValue{Kind: model.LibValueResult, Name: name, Slot: slot, Of: of})
	case targetStatic:
	default:
		return summaryUnknown()
	}
	if len(x.z.rules.RulesOf(name, x.z.src.Version(name.Pkg))) > 0 {
		return newSummaryValue(SummaryValue{Kind: model.LibValueResult, Name: name, Slot: slot, Of: x.arguments(c)})
	}
	s, err := x.callee(name)
	if err != nil {
		x.err = err
	}
	if s == nil || int(slot) >= len(s.results) || !x.z.AsDeployed && name.Recv != "" && x.ofInput(c.Receiver()) {
		return summaryUnknown()
	}
	return s.results[slot].with(x.actual(c))
}
