package lang

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// call reads call op i: its callee value is invoked with the call's receiver and arguments. A callee that is no
// function the body names, no closure it makes and nothing of an input is not established: when the call is handed a
// value of the inputs, or its value is used, the summary is open (OpenDispatch).
func (f *sumFrame) call(i model.OpIx) {
	c, _ := f.body.AsCall(i)
	callee, recv := f.at(c.Callee()), f.at(c.Receiver())
	var args []sumValue
	for _, a := range c.Args() {
		args = append(args, f.at(a))
	}
	later := f.later || c.Sub() == model.CallSpawn
	in := sumInvocation{recv: recv, args: args, later: later, needed: f.needed[i], at: &c}
	for _, a := range c.Args() {
		in.kinds = append(in.kinds, f.sumArgKind(a))
	}
	res, known := f.invoke(callee, nil, in)
	if f.emit && !f.z.AsDeployed {
		// A method named statically and called on an input: the declared method is read (invoke), and which method
		// runs is also the input's own — a type of the repository may replace it — so it is a callback of the input.
		for _, g := range callee.fns {
			for k := range recv.below {
				if g.static && g.name.Recv != "" {
					f.sumAcc.invoked(f.site(), sumCallback{input: k, method: g.name, bound: true, later: later}, sumArgInputs(args))
				}
			}
		}
	}
	if !known {
		if f.emit && (in.handed() || in.needed) {
			f.sumAcc.opened(model.ReasonOpenDispatch, "")
		}
		for _, a := range args {
			f.escape(a)
		}
	}
	if len(res) == 0 {
		return
	}
	f.set(i, res[0], model.HowCopy)
	if len(res) > 1 {
		f.slots[i] = res
	}
}

// sumInvocation is what one invocation hands its callee, and whether its value is used.
type sumInvocation struct {
	recv   sumValue
	args   []sumValue
	kinds  []sumArgKind // per argument of a call op, what its type says of it; none for an invocation a rule or a summary makes
	later  bool
	needed bool
	at     *model.CallView // the call op making the invocation (nil for one a rule or a summary makes)
}

// made is the op yielding what the invocation hands input k, when a call op makes the invocation and hands that
// input one operand of its own (not the gathered rest of a variadic parameter).
func (in *sumInvocation) made(k int32, params int, variadic bool) (model.OpIx, bool) {
	switch {
	case in.at == nil:
	case k == model.InputReceiver:
		return in.at.Receiver(), in.at.Receiver() != model.NoOp
	case k >= 0 && int(k) < len(in.at.Args()) && (!variadic || int(k) < params-1):
		return in.at.Args()[k], true
	}
	return 0, false
}

// sumArgKind is what an argument's type says of whether it is a function.
type sumArgKind uint8

const (
	sumArgUnknown  sumArgKind = iota // its type is not established
	sumArgFunction                   // a function
	sumArgData                       // a value that is no function
)

// sumArgKind reads the type of argument op a.
func (f *sumFrame) sumArgKind(a model.ValIx) sumArgKind {
	b := f.body
	if uint32(a) >= uint32(len(b.Ops.Type)) {
		return sumArgUnknown
	}
	t := b.Ops.Type[a]
	if t == model.NoType || int(t) >= len(b.Types.Kind) {
		return sumArgUnknown
	}
	switch b.Types.Kind[t] {
	case model.TypeFunc:
		return sumArgFunction
	case model.TypeBasic, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeStruct, model.TypeTuple, model.TypeLiteral,
		model.TypeVariant:
		return sumArgData
	case model.TypeInvalid, model.TypeNamed, model.TypePointer, model.TypeInterface, model.TypeParam, model.TypeInstance, model.TypeUnresolved,
		model.TypeUnion, model.TypeIntersection, model.TypeMeta, model.TypeMemberType:
	}
	return sumArgUnknown
}

// lastFunction is the invocation's last function-valued argument (a rule's position): the last argument that is a
// function by its type or by its value (a closure, a function named). decided is false when none is one and an
// argument of no established type carries an input unchanged: it may be the function, and nothing says so.
func (in *sumInvocation) lastFunction() (sumFn []sumValue, decided bool) {
	for i := len(in.args) - 1; i >= 0; i-- {
		k := sumArgUnknown
		if i < len(in.kinds) {
			k = in.kinds[i]
		}
		if k == sumArgFunction || len(in.args[i].fns) > 0 {
			return in.args[i : i+1], true
		}
	}
	for i, a := range in.args {
		if i < len(in.kinds) && in.kinds[i] == sumArgData {
			continue
		}
		for _, how := range a.in {
			if how == model.HowCopy {
				return nil, false
			}
		}
	}
	return nil, true
}

// handed reports whether the invocation hands a value of the inputs.
func (in *sumInvocation) handed() bool {
	if in.recv.handed() {
		return true
	}
	for _, a := range in.args {
		if a.handed() {
			return true
		}
	}
	return false
}

// invoke invokes value target (method: the method of it invoked, nil for the value itself) and returns its result
// slots. Every function target may be is read: a static callee by its rule or its own summary, a closure by its
// body. What of target is an input is a callback row of the summary: the input itself, or the method of it — the
// one named, else the member target was read as. known is false when target is none of these.
func (f *sumFrame) invoke(target sumValue, method *CalleeName, in sumInvocation) (res []sumValue, known bool) {
	join := func(rs []sumValue) {
		for slot, r := range rs {
			for len(res) <= slot {
				res = append(res, sumValue{})
			}
			res[slot].grow(r, model.HowCopy)
		}
	}
	for _, g := range target.fns {
		known = true
		if g.static {
			if g.outside {
				join(f.outside(g.name, in))
				continue
			}
			join(f.static(g.name, in))
			continue
		}
		join([]sumValue{f.closure(g, in)})
	}
	rows := map[sumCallback]bool{}
	switch {
	case method != nil:
		for k := range target.may {
			rows[sumCallback{input: k, method: *method, bound: true, later: in.later}] = true
		}
	case len(target.of) > 0:
		for m := range target.of {
			rows[sumCallback{input: m.in, method: m.name, bound: true, later: in.later}] = true
		}
	default:
		for k := range target.may {
			rows[sumCallback{input: k, later: in.later}] = true
		}
	}
	for cb := range rows {
		known = true
		if f.emit {
			f.sumAcc.invoked(f.site(), cb, sumArgInputs(in.args))
		}
		join([]sumValue{{cbs: map[sumCallbackResult]bool{{cb: cb, result: 0}: true}}})
	}
	return res, known
}

// sumArgInputs are, per argument position, the inputs the argument carries.
func sumArgInputs(args []sumValue) map[int32]map[int32]bool {
	out := map[int32]map[int32]bool{}
	for p, a := range args {
		for from := range a.in {
			if out[int32(p)] == nil {
				out[int32(p)] = map[int32]bool{}
			}
			out[int32(p)][from] = true
		}
	}
	return out
}

// closure reads closure g invoked with in: its body, with the cells it captured, inside the closures this frame runs
// in, as deep as the code nests them. A closure whose body the front end did not give opens the summary (its code
// is not read); so does a closure invoked while its body is being read (a recursion through a closure: its readings
// are not run to a fixed point as a callee's are).
func (f *sumFrame) closure(g sumFn, in sumInvocation) sumValue {
	if g.body == nil {
		if f.emit {
			f.sumAcc.opened(model.ReasonNotBuilt, "a closure of "+calleeText(f.code.Name)+" is not read")
		}
		return sumValue{}
	}
	for p := f; p != nil; p = p.parent {
		if p.body == g.body {
			if f.emit {
				f.sumAcc.opened(model.ReasonNotBuilt, "recursion through a closure of "+calleeText(f.code.Name))
			}
			return sumValue{}
		}
	}
	key := f.readingKey(g, in)
	if r := f.sumAcc.readings[key]; r != nil && r.current(f.sumAcc) {
		return r.ret
	}
	f.z.closureReads++
	code := f.code
	if g.code != nil {
		code = g.code // a closure made by the code a bound variable's value comes from
	}
	child := &sumFrame{z: f.z, sumAcc: f.sumAcc, code: code, body: g.body, parent: f, params: in.args, recv: f.recv, captures: g.captures,
		later: in.later, emit: f.emit}
	if err := child.run(); err != nil {
		if f.err == nil {
			f.err = err
		}
		return sumValue{}
	}
	out := sumValue{}
	for _, r := range child.ret {
		out.grow(r, model.HowCopy)
	}
	f.sumAcc.readings[key] = newSumReading(f.sumAcc, g, in, out)
	return out
}

// escape reads the closures value v may be as code that may run after the summarised callable returned, handed
// values the library makes: v is returned, stored, or handed to a callee that is not read.
func (f *sumFrame) escape(v sumValue) {
	for _, g := range v.fns {
		if !g.static {
			f.closure(g, sumInvocation{later: true})
		}
	}
}

// outside reads a call of code outside that the declaration name describes: by that declaration's rules, or open.
func (f *sumFrame) outside(name CalleeName, in sumInvocation) []sumValue {
	if rules := f.z.rules.RulesOf(name, f.z.src.Version(name.Pkg)); len(rules) > 0 {
		if f.emit {
			f.sumAcc.calls[sumCallStop][name] = true
		}
		return f.applyRules(rules, in)
	}
	if f.emit {
		f.sumAcc.calls[sumCallNamed][name] = true
		f.sumAcc.opened(model.ReasonOutsideCode, calleeText(name))
	}
	for _, a := range in.args {
		f.escape(a)
	}
	return nil
}

// static reads a call of the callee named name (§2): a callee the catalogue rules stops there; a callee handed
// nothing of the inputs whose value is not used is only named; any other is followed — its own summary is applied —
// or, when its code cannot be read, opens the summary with the front end's reason. A callee whose summary is being
// read (a recursion) gives its summary so far (opsummary_recursion.go).
func (f *sumFrame) static(name CalleeName, in sumInvocation) []sumValue {
	z := f.z
	if rules := z.rules.RulesOf(name, z.src.Version(name.Pkg)); len(rules) > 0 {
		if f.emit {
			f.sumAcc.calls[sumCallStop][name] = true
		}
		return f.applyRules(rules, in)
	}
	if !in.handed() && !in.needed {
		if f.emit {
			f.sumAcc.calls[sumCallNamed][name] = true
		}
		return nil
	}
	if d, reading := z.index[name]; reading {
		return f.recursive(name, d, in)
	}
	code, reason, err := z.src.SummaryCode(name)
	if err != nil {
		if f.err == nil {
			f.err = err
		}
		return nil
	}
	if reason != model.ReasonInvalid {
		if f.emit {
			f.sumAcc.calls[sumCallNamed][name] = true
			f.sumAcc.opened(reason, calleeText(name))
		}
		for _, a := range in.args {
			f.escape(a)
		}
		return nil
	}
	if d, reading := z.index[code.Name]; reading {
		return f.recursive(code.Name, d, in) // the code being read, called under another name of it
	}
	s, err := z.summary(code)
	if err != nil {
		if f.err == nil {
			f.err = err
		}
		return nil
	}
	return f.applySummary(s, in)
}

// actual is the value the invocation hands input k of a callee of params parameters (the last variadic: every
// argument from it on).
func (in *sumInvocation) actual(k int32, params int, variadic bool) sumValue {
	switch {
	case k == model.InputReceiver:
		return in.recv
	case k < 0:
		return sumValue{}
	case variadic && params > 0 && int(k) == params-1:
		out := sumValue{}
		for _, a := range in.args[min(int(k), len(in.args)):] {
			out.grow(a, model.HowCopy)
		}
		return out
	case int(k) < len(in.args):
		return in.args[k]
	}
	return sumValue{}
}

// applySummary applies a followed callee's summary s at an invocation: its flows give the result slots, and its
// writes, callbacks, effects, panics, calls and open reasons become the summary's own, about the inputs the
// invocation's arguments carry.
func (f *sumFrame) applySummary(s *LibrarySummary, in sumInvocation) []sumValue {
	actual := func(k int32) sumValue { return in.actual(k, s.Params, s.Variadic) }
	res := make([]sumValue, max(s.Results, 1))
	slot := func(to int32) *sumValue {
		for int(to) >= len(res) {
			res = append(res, sumValue{})
		}
		return &res[to]
	}
	for _, fl := range s.Flows {
		slot(fl.To).grow(actual(fl.From), fl.How)
	}
	for _, cb := range s.Callbacks {
		n := int32(0)
		for _, a := range cb.Args {
			n = max(n, a.Param+1)
		}
		params := make([]sumValue, n)
		for _, a := range cb.Args {
			params[a.Param].grow(actual(a.From), model.HowDerived)
		}
		rs, _ := f.invoke(actual(cb.Input), cb.Method, sumInvocation{args: params, later: in.later || cb.Later, needed: len(cb.Results) > 0})
		for _, r := range cb.Results {
			if int(r.Result) < len(rs) {
				slot(r.To).grow(rs[r.Result], model.HowCopy)
			}
		}
	}
	for _, w := range s.Writes {
		// A write below an input handed an object the library made (no memory of an input of this summary): that
		// object now holds what was stored, as after a write op of this body (sumFrame.write).
		if len(actual(w.Below).below) == 0 {
			if op, ok := in.made(w.Below, s.Params, s.Variadic); ok {
				f.taint(op, actual(w.From))
			}
		}
	}
	if !f.emit {
		return res
	}
	a := f.sumAcc
	for _, w := range s.Writes {
		for below := range actual(w.Below).below {
			f.wrote(below, actual(w.From))
		}
	}
	for _, e := range s.Effects {
		about := actual(e.Input).in
		if len(about) == 0 {
			a.effects[SummaryEffect{Label: e.Label, Role: e.Role, Input: model.InputNone}] = true
		}
		for k := range about {
			a.effects[SummaryEffect{Label: e.Label, Role: e.Role, Input: k}] = true
		}
	}
	a.sum.Panics = a.sum.Panics || s.Panics
	for i, names := range [][]CalleeName{s.Read, s.Stops, s.Named} {
		for _, n := range names {
			a.calls[i][n] = true
		}
	}
	for _, o := range s.Open {
		a.open[o] = true
	}
	return res
}
