package lang

import (
	"fmt"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The conditions of a summary are read after the summary has settled, from the same bodies and from the facts
// derive has of each: which blocks a block stands past, what a branch tests, which definition a use reads. Nothing here
// changes a row of the summary.
//
// What a run that comes to a block passed: the guards the block stands past, and the calls and checked subtractions that run
// before it on every way, each with what it asks. A stop (a raise, a call that never returns) or a call that asks something
// and that is not on every way is not told, unless the block stands on the other side of a branch that leads to it: the tree
// says NotRead, over the values that decide. A return is one such block; the callee returns when it comes to one of them.
//
// A call within a recursion is not told, in whichever callable of the recursion it stands: the answer does not depend on which
// of them was asked for first.

// condSummary is what one callable asks: to return (nil: not told), to invoke an input, by callback row, and what its results
// are where every return gives the same expression.
type condSummary struct {
	returns   *SummaryCondition
	callbacks map[sumCallback]*SummaryCondition
	results   []*SummaryValue
	besides   []*SummaryCondition // what it does that no condition tells (opsummary_condition_besides.go)
	stores    []SummaryStore      // what it writes (opsummary_store.go); nil where the source does not give the code as deployed
	reads     map[CalleeName]int  // the callables read for it, with their ops
}

// nestedSite is the site of an invocation that no op of the callable's own body makes: a closure's body does.
const nestedSite = model.NoOp

// condEvent is an op that asks something of the run that comes to it.
type condEvent struct {
	op    model.OpIx
	block int
	asks  *SummaryCondition
}

// condBody reads the conditions of one body.
type condBody struct {
	z    *OpSummarizer
	code *SummaryCode
	b    *model.Body
	d    *model.Derived
	// closures are derive's facts of the closures code makes; ord is this body's ordinal among them (0: the callable itself)
	closures map[SummaryClosure]*model.Derived
	ord      uint32
	// captures is, in a closure's body, the position of each capture whose value the body that makes the closure fixes
	captures map[model.LocalIx]uint32
	names    *sumFrame // names the body's symbols
	scc      int
	block    []int                     // per op: its block, -1 for none
	def      map[model.OpIx]model.OpIx // per use: the op of the one value it reads
	vals     map[model.OpIx]*SummaryValue
	open     map[model.OpIx]bool // the values being read
	loops    map[int]map[model.BlockIx]bool
	events   []condEvent
	reads    map[CalleeName]int
	callees  map[model.OpIx]*condSummary // per call of a followed callable, what it asks
	preds    [][]int                     // per block: the blocks a run comes from
	halts    []int                       // stops()
	all      []*SummaryValue             // any()
	err      error
}

// conditions is what the callable of code asks, read once; nil when nothing derives its body.
func (z *OpSummarizer) conditions(code *SummaryCode) (*condSummary, error) {
	if c, ok := z.conds[code.Name]; ok {
		return c, nil
	}
	s, err := z.summary(code)
	if err != nil {
		return nil, err
	}
	comp, err := z.component(code)
	if err != nil {
		return nil, err
	}
	size := len(code.Body.Ops.Kind)
	for _, b := range code.Closures {
		size += len(b.Ops.Kind)
	}
	x := &condBody{z: z, code: code, b: code.Body, names: &sumFrame{z: z, body: code.Body, code: code}, scc: comp,
		reads: map[CalleeName]int{code.Name: size}}
	never, err := x.stopping()
	if err != nil {
		return nil, err
	}
	d, closures, err := z.rules.DeriveBodies(code.Body, code.Closures, func(c CalleeName) bool { return never[c] })
	if err != nil {
		return nil, fmt.Errorf("conditions of %s: %w", calleeText(code.Name), err)
	}
	if d == nil || d.Head.Status != model.DeriveComplete {
		z.conds[code.Name] = nil
		return nil, nil
	}
	x.d, x.closures = d, closures
	x.index()
	c := x.read(s)
	if x.err != nil {
		return nil, fmt.Errorf("conditions of %s: %w", calleeText(code.Name), x.err)
	}
	z.conds[code.Name] = c
	return c, nil
}

// refs are the callables code's body and its closures run, each once, sorted: not the repository's own, nor code outside.
func (z *OpSummarizer) refs(code *SummaryCode) []CalleeName {
	seen := map[CalleeName]bool{}
	bodies := []*model.Body{code.Body}
	for _, b := range code.Closures {
		bodies = append(bodies, b)
	}
	for _, b := range bodies {
		f := &sumFrame{z: z, body: b, code: code}
		for i := range b.Ops.Kind {
			if r, ok := b.AsFuncRef(model.OpIx(i)); ok {
				if name, runs := f.refers(r); runs == RunsNamed {
					seen[name] = true
				}
			} else if r, ok := b.AsFieldRead(model.OpIx(i)); ok && f.constructedMethod(r) {
				seen[f.symName(r.Field())] = true
			}
		}
	}
	out := make([]CalleeName, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Less(out[j]) })
	return out
}

// stopping are the callables whose every reference in code runs one that never returns, by the name their symbol gives: derive
// knows a call by it.
func (x *condBody) stopping() (map[CalleeName]bool, error) {
	out, known := map[CalleeName]bool{}, map[CalleeName]bool{}
	bodies := []*model.Body{x.code.Body}
	for _, b := range x.code.Closures {
		bodies = append(bodies, b)
	}
	for _, b := range bodies {
		f := &sumFrame{z: x.z, body: b, code: x.code}
		for i := range b.Ops.Kind {
			r, ok := b.AsFuncRef(model.OpIx(i))
			if !ok {
				continue
			}
			name, runs := f.refers(r)
			stops, ok := known[name]
			if !ok && runs == RunsNamed {
				var err error
				if stops, err = x.neverReturns(name); err != nil {
					return nil, err
				}
				known[name] = stops
			}
			stops = stops && runs == RunsNamed
			by := f.symName(r.Target())
			if was, ok := out[by]; ok {
				stops = stops && was
			}
			out[by] = stops
		}
	}
	return out, nil
}

// followed is the code of callee name where the conditions of the callable me follow a call of it: no rule states it, its code is
// read, and me's own summary follows it; with AsDeployed, whatever it is handed (§2: what decides whether me returns or runs
// what it is given).
func (z *OpSummarizer) followed(me, name CalleeName) (*SummaryCode, error) {
	if len(z.rules.RulesOf(name, z.src.Version(name.Pkg))) > 0 {
		return nil, nil
	}
	code, reason, err := z.src.SummaryCode(name)
	if err != nil || reason != model.ReasonInvalid {
		return nil, err
	}
	if !z.AsDeployed {
		s := z.memo[me]
		if s == nil || !slices.Contains(s.Read, code.Name) {
			return nil, nil
		}
	}
	return code, nil
}

// condComponents numbers the recursions: two callables that reach each other have one number (Tarjan's components).
type condComponents struct {
	of    map[CalleeName]int
	index map[CalleeName]int
	low   map[CalleeName]int
	stack []CalleeName
	n     int
}

func (z *OpSummarizer) component(code *SummaryCode) (int, error) {
	c := &z.comps
	if n, ok := c.of[code.Name]; ok {
		return n, nil
	}
	if c.of == nil {
		c.of, c.index, c.low = map[CalleeName]int{}, map[CalleeName]int{}, map[CalleeName]int{}
	}
	if err := z.connect(code); err != nil {
		return 0, err
	}
	return c.of[code.Name], nil
}

func (z *OpSummarizer) connect(code *SummaryCode) error {
	c, me := &z.comps, code.Name
	if _, err := z.summary(code); err != nil {
		return err
	}
	c.index[me], c.low[me] = len(c.index), len(c.index)
	c.stack = append(c.stack, me)
	for _, name := range z.refs(code) {
		next, err := z.followed(me, name)
		if err != nil {
			return err
		}
		if next == nil {
			continue
		}
		if _, done := c.of[next.Name]; done {
			continue
		}
		if at, open := c.index[next.Name]; open {
			c.low[me] = min(c.low[me], at)
			continue
		}
		if err := z.connect(next); err != nil {
			return err
		}
		c.low[me] = min(c.low[me], c.low[next.Name])
	}
	if c.low[me] != c.index[me] {
		return nil
	}
	for {
		n := c.stack[len(c.stack)-1]
		c.stack = c.stack[:len(c.stack)-1]
		c.of[n] = c.n
		if n == me {
			break
		}
	}
	c.n++
	return nil
}

// callee is what the callee name asks; nil when a call of it is not followed, or is one of this callable's own recursion.
func (x *condBody) callee(name CalleeName) (*condSummary, error) {
	code, err := x.z.followed(x.code.Name, name)
	if err != nil || code == nil {
		return nil, err
	}
	comp, err := x.z.component(code)
	if err != nil || comp == x.scc {
		return nil, err
	}
	return x.z.conditions(code)
}

// neverReturns reports whether a call of name is known never to come back.
func (x *condBody) neverReturns(name CalleeName) (bool, error) {
	for _, r := range x.z.rules.RulesOf(name, x.z.src.Version(name.Pkg)) {
		if x.stopsAt(r) {
			return true, nil
		}
	}
	c, err := x.callee(name)
	return c != nil && c.returns != nil && c.returns.Never(), err
}

// stopsAt reports whether a call that rule r states stops the run. In the program as it is deployed, one that ends the program and
// raises nothing (assembly's return and stop) is the run's success, with whatever it did kept: were it a stop, who comes to it would
// read as nobody. A summary has no row for such an end, so the call is a condition not read, on a run that goes on.
func (x *condBody) stopsAt(r LibraryRule) bool {
	return r.NoReturn && (r.Panics || !x.z.AsDeployed)
}

// closure is the closure op i makes, as a value; Unknown where its body is not read.
func (x *condBody) closure(i model.OpIx) *SummaryValue {
	c, _ := x.b.AsClosure(i)
	key := x.names.closureKey(c.Callable())
	b, d := x.code.Closures[key], x.closures[key]
	if b == nil || d == nil || d.Head.Status != model.DeriveComplete {
		return summaryUnknown()
	}
	in := &condBody{z: x.z, code: &SummaryCode{Name: x.code.Name, Body: b, Closures: x.code.Closures}, b: b, d: d, closures: x.closures,
		ord: key.Ord, names: &sumFrame{z: x.z, body: b, code: x.code}, scc: x.scc, reads: x.reads, captures: map[model.LocalIx]uint32{}}
	captured := make([]*SummaryValue, len(c.Captures()))
	for k := range captured {
		captured[k] = summaryUnknown()
	}
	fixed := map[model.LocalIx]uint32{}
	for k, l := range d.Captures.Local {
		if d.Captures.Ord[k] == x.ord { // a value of this body, not of one around it
			fixed[l] = d.Captures.Parent[k]
		}
	}
	for k := range b.Ops.Kind {
		if p, ok := b.AsParam(model.OpIx(k)); ok && p.Sub() != model.ParamReceiver {
			in.code.Params = max(in.code.Params, int(p.Position())+1)
		}
		if p, ok := b.AsCaptureIn(model.OpIx(k)); ok && int(p.Position()) < len(captured) {
			if v, ok := fixed[p.Local()]; ok {
				captured[p.Position()], in.captures[p.Local()] = x.val(model.ValIx(v)), p.Position()
			}
		}
	}
	in.index()
	asks, _ := in.returns()
	if in.err != nil {
		x.err = in.err
	}
	made := condClosure{asks: asks, captured: captured, besides: in.besides()}
	if x.z.AsDeployed {
		made.stores = in.stores()
	}
	return closureValue(made)
}

// index prepares the lookups by op and block, and reads what each op of the body asks.
func (x *condBody) index() {
	b := x.b
	x.block = make([]int, len(b.Ops.Kind))
	for i := range x.block {
		x.block[i] = -1
	}
	for blk, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			x.block[i] = blk
		}
	}
	x.def, x.vals, x.open = map[model.OpIx]model.OpIx{}, map[model.OpIx]*SummaryValue{}, map[model.OpIx]bool{}
	x.callees = map[model.OpIx]*condSummary{}
	for i, use := range x.d.DefUse.To {
		if x.d.DefUse.Reason[i] == model.DefUseExact && int(x.d.DefUse.From[i]) < len(b.Ops.Kind) {
			x.def[use] = model.OpIx(x.d.DefUse.From[i])
		}
	}
	x.loops = map[int]map[model.BlockIx]bool{}
	for i, blk := range x.d.InLoops.Block {
		if x.loops[int(blk)] == nil {
			x.loops[int(blk)] = map[model.BlockIx]bool{}
		}
		x.loops[int(blk)][x.d.InLoops.Head[i]] = true
	}
	for i := range b.Ops.Kind {
		op := model.OpIx(i)
		if x.block[i] < 0 || !x.reached(x.block[i]) {
			continue
		}
		var asks *SummaryCondition
		if k := b.Ops.Kind[i]; k == model.OpCall {
			asks = x.call(op)
		} else if k == model.OpOpaqueCall || k == model.OpOpaqueStmt {
			asks = conditionNotRead(summaryUnknown())
		} else if o, ok := b.AsOperator(op); ok && o.Sub() == model.OperatorSub && b.Ops.Panics[i]&model.PanicOverflow != 0 {
			asks = &SummaryCondition{Kind: model.LibCondTest, Op: model.OperatorGe, Left: x.val(o.X()), Right: x.val(o.Y()), Side: true}
		}
		if asks != nil && !asks.Always() {
			x.events = append(x.events, condEvent{op: op, block: x.block[i], asks: asks})
		}
	}
}

func (x *condBody) reached(blk int) bool { return x.d.Dom.Pre[blk] != model.NoIndex }

// call is what call op i asks of a run that comes to it.
func (x *condBody) call(i model.OpIx) *SummaryCondition {
	c, _ := x.b.AsCall(i)
	if c.Sub() != model.CallPlain {
		return conditionAlways() // it runs later, or elsewhere: this run goes on
	}
	name, how, _ := x.target(&c)
	switch how {
	case targetInput:
		return conditionAsked(x.val(i))
	case targetStatic:
	default:
		if f := x.val(c.Callee()); f.closure != nil {
			return f.closure.called(x.arguments(&c))
		}
		return conditionNotRead(summaryUnknown())
	}
	if rules := x.z.rules.RulesOf(name, x.z.src.Version(name.Pkg)); len(rules) > 0 {
		stated := false
		for _, r := range rules {
			if x.stopsAt(r) {
				return conditionNever()
			}
			if r.NoReturn {
				return conditionNotRead(summaryUnknown())
			}
			stated = stated || r.HasSummary
		}
		if !stated || slices.ContainsFunc(rules, func(r LibraryRule) bool { return r.Panics }) {
			return conditionNotRead(append(x.arguments(&c), summaryUnknown())...)
		}
		return conditionAlways()
	}
	s, err := x.callee(name)
	if err != nil {
		x.err = err
		return conditionAlways()
	}
	if s == nil || s.returns == nil {
		return conditionNotRead(append(x.arguments(&c), summaryUnknown())...)
	}
	x.callees[i] = s
	for n, ops := range s.reads {
		x.reads[n] = ops
	}
	asks := s.returns.with(x.actual(&c))
	if !x.z.AsDeployed && name.Recv != "" && x.ofInput(c.Receiver()) {
		// the method of an object handed in: another type of the caller's may replace it
		return allConditions(asks, conditionNotRead(summaryUnknown()))
	}
	return asks
}

// ofInput reports whether value v is an input itself.
func (x *condBody) ofInput(v model.ValIx) bool {
	return v != model.NoOp && x.val(v).Kind == model.LibValueInput
}

// condTarget is what a call runs.
type condTarget uint8

const (
	targetUnknown condTarget = iota
	targetStatic             // the callable named
	targetInput              // an input, or a method of what is read from one
)

// target is what call c runs, and for a method of what is handed in the value it is read from.
func (x *condBody) target(c *model.CallView) (CalleeName, condTarget, *SummaryValue) {
	v := c.Callee()
	for n := 0; n <= len(x.def); n++ {
		d, ok := x.def[v]
		if !ok {
			break
		}
		v = d
	}
	if int(v) >= len(x.b.Ops.Kind) {
		return CalleeName{}, targetUnknown, nil
	}
	if r, ok := x.b.AsFuncRef(v); ok {
		name, runs := x.names.refers(r)
		switch runs {
		case RunsNamed:
			return name, targetStatic, nil
		case RunsOwn:
			if on := x.val(c.Receiver()); x.handedIn(on) {
				return name, targetInput, on
			}
		case RunsOutside: // it may revert whatever a rule says of its values
		}
		return name, targetUnknown, nil
	}
	if r, ok := x.b.AsFieldRead(v); ok {
		name := x.names.symName(r.Field())
		if x.names.constructedMethod(r) {
			return name, targetStatic, nil
		}
		if base := x.val(r.Base()); x.handedIn(base) {
			return name, targetInput, base
		}
		return name, targetUnknown, nil
	}
	if f := x.val(v); f.Kind == model.LibValueInput {
		return CalleeName{}, targetInput, f
	}
	return CalleeName{}, targetUnknown, nil
}

// handedIn reports whether v is an input or a part of one.
func (x *condBody) handedIn(v *SummaryValue) bool {
	for (v.Kind == model.LibValueField || v.Kind == model.LibValueElement) && len(v.Of) > 0 {
		v = v.Of[0]
	}
	return v.Kind == model.LibValueInput
}

// arguments are the values call c hands on: its receiver, if any, and its arguments.
func (x *condBody) arguments(c *model.CallView) []*SummaryValue {
	var out []*SummaryValue
	if c.Receiver() != model.NoOp {
		out = append(out, x.val(c.Receiver()))
	}
	for _, a := range c.Args() {
		out = append(out, x.val(a))
	}
	return out
}

// actual is what call c hands each input of its callee; of the gathered rest of a variadic parameter it is not told which.
func (x *condBody) actual(c *model.CallView) func(int32) *SummaryValue {
	name, _, _ := x.target(c)
	params, variadic := len(c.Args()), false
	if code, reason, err := x.z.src.SummaryCode(name); err == nil && reason == model.ReasonInvalid {
		params, variadic = code.Params, code.Variadic
	}
	return func(k int32) *SummaryValue {
		switch {
		case k == model.InputReceiver && c.Receiver() != model.NoOp:
			return x.val(c.Receiver())
		case k < 0 || int(k) >= len(c.Args()):
			return summaryUnknown()
		case variadic && int(k) == params-1:
			var rest []*SummaryValue
			for _, a := range c.Args()[k:] {
				rest = append(rest, x.val(a))
			}
			if m := summaryMade(rest...); m != nil {
				return m
			}
			return summaryUnknown()
		}
		return x.val(c.Args()[k])
	}
}

// bound is the most conditions and values one tree may have: one of each per op of the bodies read for it. A tree that
// would have more repeats a callee's conditions (called twice by each of a chain of functions, it doubles at every one).
func (x *condBody) bound() int {
	n := 0
	for _, ops := range x.reads {
		n += ops
	}
	return 2 * n
}

// told is condition c, or that it is not told where it is larger than the code it was read from.
func (x *condBody) told(c *SummaryCondition) *SummaryCondition {
	if c.size() <= x.bound() {
		return c
	}
	if n := conditionNotRead(c.values()...); n.size() <= x.bound() {
		return n
	}
	return conditionNotRead(summaryUnknown())
}

// returns is what a run of the body must pass to return, with the blocks it returns at. A block that ends with the program, which is no
// stop (stopsAt), is one of its ways: the call that ends it stands in the block and is not read.
func (x *condBody) returns() (asks *SummaryCondition, at []int) {
	var ways []*SummaryCondition
	for blk, e := range x.b.Blocks.Exit {
		if e != model.ExitReturn && (e != model.ExitNoReturn || !x.z.AsDeployed) || !x.reached(blk) {
			continue
		}
		if way := x.way(blk, model.NoOp); !way.Never() {
			if ways = append(ways, way); e == model.ExitReturn {
				at = append(at, blk)
			}
		}
	}
	asks = x.told(anyCondition(ways...))
	for _, k := range x.b.Ops.Kind {
		if k == model.OpCleanup || k == model.OpYield {
			// code deferred may recover, and which does is not read here: a raise may still end in a return; and a
			// generator returns before its code runs
			return conditionNotRead(append(asks.values(), summaryUnknown())...), at
		}
	}
	return asks, at
}

// read is what the callable of summary s asks.
func (x *condBody) read(s *LibrarySummary) *condSummary {
	out := &condSummary{callbacks: map[sumCallback]*SummaryCondition{}, reads: x.reads}
	var at []int
	out.returns, at = x.returns()
	for n, blk := range at {
		sp := x.b.Blocks.Args[blk]
		for slot, a := range x.b.Operands[sp.Off : sp.Off+sp.N] {
			v := x.held(model.ValIx(a))
			switch {
			case n == 0:
				out.results = append(out.results, v)
			case slot < len(out.results) && out.results[slot].key != v.key:
				out.results[slot] = summaryUnknown()
			}
		}
	}
	sites := x.z.sites[x.code.Name]
	for _, cb := range s.Callbacks {
		k := sumCallback{input: cb.Input, later: cb.Later}
		if cb.Method != nil {
			k.method, k.bound = *cb.Method, true
		}
		ops := make([]model.OpIx, 0, len(sites[k]))
		for op := range sites[k] {
			ops = append(ops, op)
		}
		sort.Slice(ops, func(i, j int) bool { return ops[i] < ops[j] })
		var ways []*SummaryCondition
		for _, op := range ops {
			ways = append(ways, x.invocation(op, k))
		}
		if len(ways) == 0 {
			ways = append(ways, conditionNotRead(summaryUnknown()))
		}
		out.callbacks[k] = x.told(anyCondition(ways...))
	}
	out.besides = x.besides()
	if x.z.AsDeployed {
		out.stores = x.stores()
	}
	return out
}

// invocation is what a run must pass for op i to invoke callback cb.
func (x *condBody) invocation(i model.OpIx, cb sumCallback) *SummaryCondition {
	if i == nestedSite || x.block[i] < 0 {
		return conditionNotRead(summaryUnknown())
	}
	if !x.reached(x.block[i]) {
		return conditionNever()
	}
	before := x.way(x.block[i], i)
	c, ok := x.b.AsCall(i)
	if !ok {
		return allConditions(before, conditionNotRead(summaryUnknown()))
	}
	if _, how, _ := x.target(&c); how == targetInput {
		return before
	}
	callee := x.callees[i]
	if callee == nil {
		return allConditions(before, conditionNotRead(summaryUnknown()))
	}
	actual := x.actual(&c)
	var ways []*SummaryCondition
	for _, k := range sortedCallbacks(callee.callbacks) {
		if k.bound != cb.bound || k.method != cb.method {
			continue
		}
		switch v := actual(k.input); {
		case v.Kind != model.LibValueInput:
			ways = append(ways, conditionNotRead(summaryUnknown())) // what is invoked there may be this input
		case v.Input == cb.input:
			ways = append(ways, callee.callbacks[k].with(actual))
		}
	}
	if len(ways) == 0 {
		ways = append(ways, conditionNotRead(summaryUnknown()))
	}
	return allConditions(before, anyCondition(ways...))
}

func sortedCallbacks(m map[sumCallback]*SummaryCondition) []sumCallback {
	out := make([]sumCallback, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.input != b.input {
			return a.input < b.input
		}
		if a.method != b.method {
			return a.method.Less(b.method)
		}
		return !a.later && b.later
	})
	return out
}
