package function

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// ended is what is asked of a check that what is begun at a position is ended on every way out: whether control leaves the
// procedure level while it is still held. That is a check that something never holds, at each way out, and is examined as one:
// a run remembers how many times it is held since the position (kept), and each way out fails if that is above 0.
type ended struct {
	at    model.Position
	step  model.Step // the one at the position
	level int        // the procedure whose ways out are asked
	thing bool       // what is begun is what the call gives, so that whoever gets that may end it; else it is found by its state alone
	// unsaid says that the graph does not say which operation ends it: each that gets it may.
	unsaid  bool
	touches []bool      // of a procedure: it may change the number, itself or by what it calls
	ends    []bool      // likewise: it may end what it has not begun
	any     bool        // one of all does, or it is not known who does
	mark    *model.Mark // of a rule; nil of any other check
	owned   bool        // it is of an object that whoever gets it may end: what is a thing, and a mark that is of one object
	// rounds says that a round of a loop leaves the mark, so at the head it may be there; came that one does whatever is not known.
	rounds, came bool
}

// kept is what a run knows of it where control is, as values of the run.
type kept struct{ times, whose int }

const (
	// whoCalled is, of a value of a run, that those who call the procedure level say what it is: they may end what it leaves.
	whoCalled = "who called ends it"

	mayEnd   = "whether what was begun before is ended here, or by what gets it here"
	fromUp   = "whether who called the function ends what was begun in it"
	byOthers = "whether somebody else ends later what was begun here"
	oneOfTwo = "whether what is ended here is what was begun at the place that is looked at"
	eachTime = "which of those that are begun here one after the other is still there"
	byRound  = "whether a round of the loop leaves more of it than there was before the round"
	earlier  = "whether a round of the loop before has ended it"
	noWay    = "how control comes here: no way that is known in the function leads to it"
	hasIt    = "how the call says whether it has begun it"
	itEnds   = "what ends it does so also where that call says that it failed"

	mayAct    = "whether what is called here comes to an operation that the rule names"
	roundOf   = "whether a round of the loop before has come past the place that the rule begins at"
	givenBack = "whether whoever it is given back to from here does with it what the rule asks"
	someFails = "whether something fails in this block"
)

var number = Domain{Kind: Whole}

func isBegun(a model.Action) bool {
	return slices.Contains([]model.Action{model.Take, model.Share, model.Try, model.Opens}, a)
}

func isEnded(a model.Action) bool {
	return slices.Contains([]model.Action{model.Give, model.End, model.Keep, model.Undo}, a)
}

func asksEnded(m *model.Model, c model.Check) *ended {
	at := c.At[0]
	p := m.Procedures[at.Procedure]
	e := &ended{at: at, step: p.Blocks[at.Block].Steps[at.Step], level: at.Procedure, touches: make([]bool, len(m.Procedures)), ends: make([]bool, len(m.Procedures))}
	if e.step.Object != model.None {
		by := p.Values[e.step.Object].By
		e.thing = (c.On == model.None || m.State[c.On].Mark == nil) && e.step.Does == model.Opens && by != nil && p.Blocks[by.Block].Steps[by.Step].Of.ID == e.step.Of.ID
	}
	for _, o := range c.Open {
		e.unsaid = e.unsaid || m.Open[o].Reason == model.WhatEnds
	}
	if s := e.step.On; s != model.None && !e.unsaid && m.State[s].Others != model.None {
		why := m.Open[m.State[s].Others].Reason
		e.any = why != model.WhoCalls // else all that change it are here
	}
	if c.On != model.None {
		e.mark = m.State[c.On].Mark
	}
	e.owned = e.thing || e.mark != nil && e.mark.Ends && !m.State[c.On].One
	keeps := make([]bool, len(m.Procedures))
	for more := true; more; {
		more = false
		for i, p := range m.Procedures {
			touches, ends, keep := e.touches[i] || e.touchedBy(m, p), e.ends[i], false
			if !ends || !keeps[i] {
				ends, keep = e.leaves(p, keeps)
			}
			if touches != e.touches[i] || ends && !e.ends[i] || keep && !keeps[i] {
				e.touches[i], e.ends[i], keeps[i], more = touches, ends || e.ends[i], keep || keeps[i], true
			}
		}
	}
	e.any = e.any || slices.Contains(e.ends, true)
	return e
}

// about says whether the step begins or ends what may be of the state of the check.
func (e *ended) about(st model.Step) bool {
	return (isBegun(st.Does) || isEnded(st.Does) || st.Does == model.Refuse) && (st.On == e.step.On || st.On == model.None)
}

// acts says of a call that is not followed whether it may come to an operation that the rule names: it leads to one, or runs what is
// not known.
func (e *ended) acts(m *model.Model, to model.Run) bool {
	return to.Procedure == model.None && (to.Open != model.None && m.Open[to.Open].Form == model.Callees || slices.Contains(to.Changes, e.step.On))
}

func (e *ended) touchedBy(m *model.Model, p *model.Procedure) bool {
	return slices.ContainsFunc(steps(p), func(st model.Step) bool {
		if e.mark != nil && (e.about(st) || slices.ContainsFunc(st.Runs, func(to model.Run) bool { return e.acts(m, to) || to.Procedure != model.None && e.touches[to.Procedure] })) {
			return true
		}
		return e.about(st) || e.thing && isEnded(st.Does) || st.Does != model.Start && slices.ContainsFunc(st.Runs, func(to model.Run) bool { return to.Procedure != model.None && e.touches[to.Procedure] })
	})
}

// leaves says whether the procedure may end what it has not begun, and whether it comes back only with more begun than ended.
// Whose it is does not count here, nor does a failure before anything is begun.
func (e *ended) leaves(p *model.Procedure, keeps []bool) (ends, keep bool) {
	const most = 3
	type place struct{ block, step, begun int }
	seen, even, more := map[place]bool{}, false, false
	for next := []place{{}}; len(next) > 0; next = next[1:] {
		at := next[0]
		if seen[at] {
			continue
		}
		seen[at] = true
		b := p.Blocks[at.block]
		if at.step == len(b.Steps) {
			for _, w := range b.Ways {
				switch {
				case w.At != model.None || w.Kind == model.Raise && at.begun == 0:
				case w.To != model.None:
					next = append(next, place{block: w.To, begun: at.begun})
				case w.Kind == model.Leave:
					even, more = even || at.begun == 0, more || at.begun > 0
				}
			}
			continue
		}
		st, begun := b.Steps[at.step], at.begun
		switch {
		case st.On == e.step.On && isEnded(st.Does):
			ends = ends || begun == 0
			begun = max(begun-1, 0)
		case st.On == e.step.On && isBegun(st.Does):
			begun = min(begun+1, most)
		case st.Does == model.Enter:
			all := len(st.Runs) > 0
			for _, to := range st.Runs {
				all = all && to.Procedure != model.None && keeps[to.Procedure]
				if to.Procedure != model.None && e.ends[to.Procedure] {
					ends = ends || begun == 0
					begun = max(begun-1, 0)
				}
			}
			if all {
				begun = min(begun+1, most)
			}
		}
		if begun > 0 {
			for _, w := range b.Ways {
				if w.At == at.step && w.To != model.None {
					next = append(next, place{block: w.To, begun: begun})
				}
			}
		}
		next = append(next, place{at.block, at.step + 1, begun})
	}
	return ends, more && !even
}

// outOf are the runs to the ways out of the procedure.
func (r *runs) outOf(procedure int) *runs {
	out, e := *r, *r.ended
	e.level = procedure
	out.ended, out.back, out.rank, out.leads, out.opened = &e, map[[2]int]bool{}, make([]int, len(r.rank)), map[int]bool{}, map[string]bool{}
	out.orders(procedure)
	return &out
}

// ends examines the ways out of the procedure that has the position. Where whoever called it may end what it leaves, those of its
// callers are examined instead, and so on up to where the application begins.
func (k Checking) ends(ctx context.Context, m *model.Model, c model.Check) (*checking, error) {
	base := prepared(m, c, k.Room).within(k.Full)
	all := &checking{Checking: k, runs: base, out: Checked{Alone: true}}
	seen := map[beginning]bool{}
	for next := []beginning{{c.At[0].Procedure, whatever}}; len(next) > 0; next = next[1:] {
		at := next[0]
		if seen[at] {
			continue
		}
		seen[at] = true
		x := checking{Checking: k, runs: base.outOf(at.procedure), next: []beginning{at}}
		err := x.all(ctx)
		all.perhaps = append(all.perhaps, x.perhaps...) // what fails only if something is so is no less found than what fails
		if all.lacks = x.lacks; err != nil {
			return all, err
		}
		out := &all.out
		out.Found, out.Runs, out.Grew = append(out.Found, x.out.Found...), out.Runs+x.out.Runs, x.out.Grew
		out.Alone = out.Alone && len(x.runs.leads) == 0 && !x.above
		if out.Grew != "" {
			break
		}
		if !x.above {
			continue
		}
		// Who only starts the function is not where control goes from its ways out, nor is the function itself.
		asks, only := false, x.runs.others(at.procedure) == model.None
		if x.runs.enters(at.procedure) {
			next, asks = append(next, beginning{at.procedure, atStart}), true
		}
		for _, by := range x.runs.into[at.procedure] {
			only = only && !by.starts
			if !by.starts && by.from != at.procedure {
				next, asks = append(next, beginning{by.from, whatever}), true
			}
		}
		if !asks || !only {
			out.Found = append(out.Found, x.up...)
		}
	}
	return all, nil
}

// notHeld is what a run holds of it before the position.
func (r *running) notHeld() kept {
	return kept{r.whole(0), r.noValue()}
}

func (r *running) whole(n int) int {
	return r.add(Value{Does: Constant, Of: number, Constant: strconv.Itoa(n)})
}

func (r *running) says(is bool) int {
	return r.add(Value{Does: Constant, Of: truth, Constant: strconv.FormatBool(is)})
}

// is says whether the value is that constant.
func (r *running) is(v int, constant string) bool {
	return r.Values[v].Does == Constant && r.Values[v].Constant == constant
}

// noValue is the constant that is no value.
func (r *running) noValue() int {
	if r.nothing == none {
		r.nothing = r.add(Value{Does: Constant, Of: Domain{Kind: NoNumber}, Constant: model.Nothing})
	}
	return r.nothing
}

// isNothing is the truth that the first argument of the value is nothing, the same one wherever that is asked.
func (r *running) isNothing(v Value) int {
	key := [2]int{v.Args[0], none}
	if at, is := r.equal[key]; is {
		return at
	}
	v.Does, v.Of, v.Args, v.Entry = IsNothing, truth, v.Args[:1], r.Values[v.Args[0]].Entry
	r.equal[key] = r.add(v)
	return r.equal[key]
}

// so is the value that is computed so, where that is a truth or a number; a constant decides what it can.
func (r *running) so(does Operation, of Domain, args ...int) int {
	switch {
	case does == Choice && r.is(args[0], "true"):
		return args[1]
	case does == Choice && (r.is(args[0], "false") || args[1] == args[2]):
		return args[2]
	case does == Both && r.is(args[0], "true"):
		return args[1]
	case does == Both && r.is(args[1], "true"):
		return args[0]
	}
	return r.add(Value{Does: does, Of: of, Args: args})
}

func (r *running) notKnown(of model.Subject, why string, is Domain, shut string, args ...int) int {
	return r.unsaid(of, &model.Open{Form: model.SameObject, About: []model.Subject{of}, Reason: reasonOf[why], Why: why}, is, shut, args...)
}

func (r *running) unsaid(of model.Subject, why *model.Open, is Domain, shut string, args ...int) int {
	return r.lies(shut, r.add(Value{Does: Unknown, Of: is, Args: args, Name: of.Name, Source: of.Type, ID: of.ID, Places: placesOf(of.Place), Open: why}))
}

// reasonOf is why each of these is not known, where the run itself does not know it.
var reasonOf = map[string]model.Reason{
	mayEnd: model.NotFollowed, fromUp: model.NotFollowed, givenBack: model.NotFollowed, byOthers: model.WhoCalls, oneOfTwo: model.WhichObject,
	eachTime: model.LeftByLoop, earlier: model.LeftByLoop, roundOf: model.LeftByLoop, hasIt: model.OfEntry,
}

// byRun is that something may be so by what is run at the step, which is not looked at: why it is not is then why this is not known.
func (f *frame) byRun(st model.Step, why string, to model.Run, shut string) int {
	o := model.Open{Form: model.SameObject, Reason: model.NotOpened}
	if to.Procedure == model.None && to.Open != model.None {
		o = f.of.Open[to.Open]
	}
	o.About, o.Why = []model.Subject{st.Of}, why
	return f.unsaid(st.Of, &o, truth, shut)
}

// less is the number without one of them, or without any where one ending ends it all.
func (r *running) less(now kept, when int) kept {
	left := r.whole(0)
	if v := r.Values[now.times]; !r.ended.thing && r.ended.mark == nil && !r.is(now.times, "1") {
		if n, err := strconv.Atoi(v.Constant); v.Does == Constant && err == nil {
			left = r.whole(n - 1)
		} else {
			left = r.so(Max, number, left, r.so(Sub, number, now.times, r.whole(1)))
		}
	}
	now.times = r.so(Choice, number, when, left, now.times)
	return now
}

// step is what is held after the step, which is no call.
func (f *frame) step(at model.Position, here int, st model.Step, object int, now kept) kept {
	e := f.ended
	switch {
	case e == nil:
		return now
	case at == e.at:
		f.begun = Failure{ID: cmp.Or(st.Of.ID, st.Of.Key, st.Of.Name), Place: st.Of.Place, Block: here, Past: len(f.Blocks[here].Runs)}
		got := f.got(st, true)
		one := f.so(Choice, number, got, f.whole(1), f.whole(0))
		if f.is(now.times, "0") {
			return kept{one, object}
		}
		if e.mark != nil && f.of.State[st.On].One { // it is there, or it is not
			return kept{f.so(Choice, number, got, f.whole(1), now.times), object}
		}
		again := f.so(Choice, number, f.same(now.whose, object, st), f.so(Add, number, now.times, one), f.notKnown(st.Of, eachTime, number, ""))
		return kept{f.so(Choice, number, f.so(Eq, truth, now.times, f.whole(0)), one, again), object}
	case f.is(now.times, "0"):
		return now
	case e.mark != nil && (isEnded(st.Does) || st.Does == model.Refuse) && e.about(st):
		is := f.same(now.whose, object, st)
		if st.Open != model.None { // it is one of several, or not known
			is = f.so(Both, truth, is, f.unsaid(st.Of, &f.of.Open[st.Open], truth, ""))
		}
		if st.Does == model.Refuse {
			f.refuse(here, st, is, now)
			return now
		}
		return f.less(now, is)
	case isEnded(st.Does) && e.mark == nil && (e.about(st) || e.thing && object != none && f.carries(object, now.whose)):
		return f.less(now, f.same(now.whose, object, st))
	case isBegun(st.Does) && st.On == e.step.On && st.On != model.None:
		more := f.so(Both, truth, f.so(Gt, truth, now.times, f.whole(0)), f.so(Both, truth, f.same(now.whose, object, st), f.got(st, false)))
		now.times = f.so(Choice, number, more, f.so(Add, number, now.times, f.whole(1)), now.times)
	case e.owned && st.Does == model.Write && st.Value != model.None && f.madeWith(st.Value, now.whose):
		return f.less(now, f.notKnown(st.Of, mayEnd, truth, ""))
	case st.Does == model.Start && e.mark != nil: // another actor comes to it, and when is not known
		for _, to := range st.Runs {
			if f.mayAct(to) {
				now = f.mayDo(here, st, to, now, "")
			} else if f.gets(to, now) {
				now = f.less(now, f.byRun(st, mayEnd, to, ""))
			}
		}
	case st.Does == model.Start:
		for _, to := range st.Runs {
			if f.mayEnd(to, now) {
				now = f.less(now, f.byRun(st, mayEnd, to, ""))
			}
		}
	}
	return now
}

// mayAct says of a run that is not looked at whether it may come to an operation that the rule names.
func (f *frame) mayAct(to model.Run) bool {
	return f.ended.acts(f.of, to) || to.Procedure != model.None && f.ended.touches[to.Procedure]
}

// gets says whether what is run gets the object, so that it may end it, or keep it for somebody who does.
func (f *frame) gets(to model.Run, now kept) bool {
	if e := f.ended; !e.owned || e.mark != nil && e.mark.Stays && to.Procedure == model.None && f.of.Open[to.Open].Reason == model.OtherCode {
		return false
	}
	for i, v := range to.Passes {
		if v != model.None && (i > 0 || !to.Own || f.ended.unsaid) && f.madeWith(v, now.whose) {
			return true
		}
	}
	return false
}

// refuse asks that nothing is held where control comes to the step, if that is one that refuses it.
func (f *frame) refuse(here int, st model.Step, is int, now kept) {
	f.Places = append(f.Places, Failure{ID: f.key + " " + strconv.Itoa(len(f.Places)), Place: st.Of.Place, Block: here, Past: len(f.Blocks[here].Runs),
		If: f.so(Both, truth, f.so(Gt, truth, now.times, f.whole(0)), is)})
}

// mayDo is what is held after a step that may come to what the rule names, as far as that is not looked at.
func (f *frame) mayDo(here int, st model.Step, to model.Run, now kept, shut string) kept {
	is := f.byRun(st, mayAct, to, shut)
	if f.ended.mark.Refuses {
		f.refuse(here, st, is, now)
	}
	if f.ended.mark.Ends {
		now = f.less(now, is)
	}
	return now
}

// failing is what is held where the call at the position, which is not followed, fails: a call that ends something and says that it
// failed is taken to have ended it (itEnds).
func (f *frame) failing(at model.Position, here int, now kept) kept {
	of := f.p.Blocks[at.Block].Steps
	call := of[at.Step]
	for at.Step++; f.ended != nil && at.Step < len(of) && of[at.Step].Of.ID == call.Of.ID; at.Step++ {
		if st := of[at.Step]; isEnded(st.Does) && st.Object != model.None {
			now = f.step(at, here, st, f.value(st.Object), now)
		}
	}
	return now
}

// got is the truth that the step has begun it. That it can is no question where it is what is looked at: with what the call gives
// then it is as with what the function is given.
func (f *frame) got(st model.Step, asked bool) int {
	if asked && st.Value != model.None {
		if v := &f.Values[f.value(st.Value)]; v.Does == Unknown && v.shut == "" {
			v.Entry = true
		}
	}
	switch st.Does {
	case model.Try:
		if st.Value != model.None && f.p.Values[st.Value].Is.Kind == Truth {
			return f.value(st.Value)
		}
	case model.Opens:
		if st.Value != model.None {
			return f.isNothing(Value{Args: []int{f.value(st.Value)}, Name: "no failure of " + st.Of.Name, Places: placesOf(st.Of.Place)})
		}
		if st.Open == model.None { // it leaves by a failure where it has not
			return f.says(true)
		}
	default:
		return f.says(true)
	}
	return f.notKnown(st.Of, hasIt, truth, "")
}

// same is the truth that the two are one object, whatever they are where nothing is held.
func (f *frame) same(a, b int, st model.Step) int {
	switch s, m := f.ended.step.On, f.ended.mark; {
	case s != model.None && s == st.On && f.of.State[s].One:
		return f.says(true)
	case m != nil && m.Dropped:
		return f.says(false)
	case a == none || b == none:
		return f.notKnown(st.Of, oneOfTwo, truth, "")
	case a == b:
		return f.says(true)
	}
	key := [2]int{a, b}
	if v, is := f.equal[key]; is {
		return v
	}
	v := f.Values[a]
	var out int
	switch {
	case v.Does == Constant && v.Constant == model.Nothing:
		out = f.says(true)
	case v.Does == Meet:
		each := make([]int, len(v.Args))
		for i, x := range v.Args {
			each[i] = f.same(x, b, st)
		}
		if !slices.ContainsFunc(each, func(v int) bool { return !f.is(v, "true") }) {
			out = f.says(true)
			break
		}
		out = f.meet(v.Block, each, st.Of, truth)
	case v.Does == Choice:
		out = f.so(Choice, truth, v.Args[0], f.same(v.Args[1], b, st), f.same(v.Args[2], b, st))
	default:
		out = f.notKnown(st.Of, oneOfTwo, truth, "", a, b)
	}
	f.equal[key] = out
	return out
}

// madeWith says whether the value of the procedure may be the object, or be made with it: a collection that it is put into is one.
func (f *frame) madeWith(v, object int) bool {
	seen := map[int]bool{}
	for next := []int{v}; len(next) > 0; next = next[1:] {
		if next[0] == model.None || seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		if f.carries(f.value(next[0]), object) {
			return true
		}
		if of := f.p.Values[next[0]]; of.Is.Kind == Other || of.Is.Kind == NoNumber {
			next = append(next, of.Args...)
		}
	}
	return false
}

// carries says whether the value may be the object, or be made of it: a conversion of it, or what holds a reference to it.
func (r *running) carries(v, object int) bool {
	among := func(v int, all bool) map[int]bool {
		seen := map[int]bool{}
		for next := []int{v}; len(next) > 0; next = next[1:] {
			if next[0] == none || seen[next[0]] {
				continue
			}
			seen[next[0]] = true
			switch of := r.Values[next[0]]; {
			case of.Does == Choice:
				next = append(next, of.Args[1:]...)
			case of.Does == Meet, all && of.Of.Kind == Other:
				next = append(next, of.Args...)
			}
		}
		return seen
	}
	of := among(object, false)
	for v := range among(v, true) {
		if of[v] && r.Values[v].Does != Constant && r.Values[v].Does != Meet && r.Values[v].Does != Choice {
			return true
		}
	}
	return false
}

// mayEnd says whether what is run may end it, as far as that is not looked at.
func (f *frame) mayEnd(to model.Run, now kept) bool {
	e := f.ended
	if f.gets(to, now) {
		return true
	}
	switch {
	case e.unsaid:
		return false
	case to.Procedure != model.None:
		return e.ends[to.Procedure]
	}
	return e.any && (f.of.Open[to.Open].Form == model.Callees || slices.Contains(to.Changes, e.step.On))
}

// past is what is held after a call that is not opened: by opening it more is known where shut names it.
func (f *frame) past(here int, st model.Step, to model.Run, now kept, shut string) kept {
	e := f.ended
	switch {
	case e == nil:
	case e.mark != nil:
		switch {
		case f.is(now.times, "0"):
		case f.mayAct(to):
			return f.mayDo(here, st, to, now, shut)
		case f.gets(to, now):
			return f.less(now, f.byRun(st, mayEnd, to, shut))
		}
	case to.Procedure == model.None:
		if !f.is(now.times, "0") && f.mayEnd(to, now) {
			return f.less(now, f.byRun(st, mayEnd, to, ""))
		}
	case shut == "" && to.Procedure == e.level && f.onTheWay: // each way out is asked, so what it begins it ends
		if !f.is(now.times, "0") {
			return f.less(now, f.notKnown(st.Of, mayEnd, truth, ""))
		}
	case e.touches[to.Procedure]:
		return kept{f.notKnown(st.Of, mayEnd, number, shut), f.notKnown(st.Of, oneOfTwo, Domain{Kind: Other}, shut)}
	case !f.is(now.times, "0") && f.mayEnd(to, now):
		return f.less(now, f.byRun(st, mayEnd, to, shut))
	}
	return now
}

// atHead is what is held at the head of a loop: no more than before it, for that no round leaves more is asked too, and as much where
// nothing in the loop may end it.
func (f *frame) atHead(loop map[int]bool, now kept) kept {
	e := f.ended
	if e == nil {
		return now
	}
	if !f.is(now.times, "0") && f.mayEndIn(loop) {
		now = f.less(now, f.notKnown(e.step.Of, earlier, truth, ""))
	}
	if e.mark != nil && f.of.State[e.step.On].One {
		if !e.rounds || !loop[e.at.Block] || f.number != e.at.Procedure {
			return now
		}
		return kept{f.so(Choice, number, f.notKnown(e.step.Of, roundOf, truth, ""), f.whole(1), now.times), now.whose}
	}
	for b := range loop {
		for s, st := range f.p.Blocks[b].Steps {
			if (model.Position{Procedure: f.number, Block: b, Step: s}) == e.at || slices.ContainsFunc(st.Runs, func(to model.Run) bool { return to.Procedure != model.None && e.touches[to.Procedure] }) {
				if !f.is(now.times, "0") {
					now.whose = f.notKnown(e.step.Of, oneOfTwo, Domain{Kind: Other}, "")
				}
				return now
			}
		}
	}
	return now
}

// mayEndIn says whether a step in one of the blocks may end what was begun before, whatever object it is of.
func (f *frame) mayEndIn(blocks map[int]bool) bool {
	e := f.ended
	for b := range blocks {
		for _, st := range f.p.Blocks[b].Steps {
			if isEnded(st.Does) && (e.thing || e.about(st)) || e.owned && st.Does == model.Write {
				return true
			}
			for _, to := range st.Runs {
				if e.mark != nil {
					if e.mark.Ends && f.mayAct(to) || e.owned && len(to.Passes) > 0 {
						return true
					}
					continue
				}
				if e.thing && len(to.Passes) > 0 || to.Procedure == model.None && e.any || to.Procedure != model.None && e.ends[to.Procedure] {
					return true
				}
			}
		}
	}
	return false
}

// heldTogether is what is held where the ways come together.
func (f *frame) heldTogether(block int, in []arrival) kept {
	if f.ended == nil {
		return kept{}
	}
	times, whose := make([]int, len(in)), make([]int, len(in))
	for i, a := range in {
		times[i], whose[i] = a.memory.kept.times, a.memory.kept.whose
	}
	out := kept{times: f.meet(block, times, f.ended.step.Of, number)}
	if out.whose = whose[0]; slices.ContainsFunc(whose, func(v int) bool { return v == none }) {
		out.whose = none
	} else {
		out.whose = f.meet(block, whose, f.ended.step.Of, Domain{Kind: Other})
	}
	return out
}

// round asks that a round of the loop leaves no more than there was at the head. That it leaves less is no matter: with less before it,
// no step leaves more after it.
func (f *frame) round(from, head int, a arrival) {
	if f.ended == nil || a.memory.kept.times == f.heads[head].times {
		return
	}
	before, after := f.heads[head].times, a.memory.kept.times
	if f.is(after, "0") {
		return
	}
	if f.ended.mark != nil && f.of.State[f.ended.step.On].One { // that it is there after a round is no fault: it may then be there at the head
		if f.ended.at.Procedure == f.number && !f.ended.rounds {
			f.asks(from, f.p.Of.Place, []arrival{a}, true, func(now kept) int { return f.so(Gt, truth, now.times, f.whole(0)) })
			f.afterRound[f.Places[len(f.Places)-1].ID] = true
		}
		return
	}
	f.asks(from, f.p.Of.Place, []arrival{a}, true, func(now kept) int { return f.so(Gt, truth, now.times, before) })
}

// out asks each way out of the procedure level. Those of a failure that may be are asked together.
func (f *frame) out() {
	if f.ended.mark != nil && f.check.Form == model.CheckApart {
		return
	}
	var perhaps []arrival
	still := func(given []int) func(now kept) int {
		return func(now kept) int {
			fails := f.so(Gt, truth, now.times, f.whole(0))
			gets := f.ended.owned && slices.ContainsFunc(given, func(v int) bool { return f.carries(v, now.whose) })
			if !gets && (f.ended.unsaid || !f.endsAbove()) {
				return fails
			}
			why, shut := fromUp, whoCalled
			if f.ended.mark != nil {
				return f.so(Both, truth, fails, f.so(Neither, truth, f.notKnown(f.p.Of, givenBack, truth, "")))
			}
			if f.by == atStart && f.from == f.p {
				why, shut = byOthers, ""
			}
			return f.so(Both, truth, fails, f.so(Neither, truth, f.notKnown(f.p.Of, why, truth, shut)))
		}
	}
	for _, a := range f.leaves {
		if a.kind == model.Quit && f.ended.mark != nil { // the actor ends: that is no way out
			continue
		}
		if a.kind == model.Raise && (a.MayRaise || a.When != Always) {
			perhaps = append(perhaps, a)
			continue
		}
		f.asks(a.From, f.p.Of.Place, []arrival{a}, false, still(a.gives))
	}
	if f.ended.mark != nil { // each call that fails is asked for itself, so that it is said which these are
		var by []model.Subject
		of := map[model.Subject][]arrival{}
		for _, a := range perhaps {
			if of[a.fails] == nil {
				by = append(by, a.fails)
			}
			of[a.fails] = append(of[a.fails], a)
		}
		for _, call := range by {
			f.asks(of[call][0].From, cmp.Or(call.Place, f.p.Of.Place), of[call], false, still(nil))
			f.byCall[f.Places[len(f.Places)-1].ID] = call
		}
		return
	}
	if len(perhaps) > 0 {
		f.asks(perhaps[0].From, f.p.Of.Place, perhaps, false, still(nil))
	}
}

// endsAbove says whether somebody else than the procedure level and what it calls may end it.
func (f *frame) endsAbove() bool {
	e := f.ended
	if e.thing || e.mark != nil { // only who gets it; and a mark is gone with the function
		return false
	}
	if s := e.step.On; s != model.None && f.of.State[s].Others != model.None && f.of.Open[f.of.State[s].Others].Reason != model.WhoCalls {
		return true
	}
	below := f.below(e.level, model.None)
	for i, ends := range e.ends {
		if ends && !slices.Contains(below, i) {
			return true
		}
	}
	return false
}

// asks puts a place to be asked where the ways come together: it fails if that holds there.
func (f *frame) asks(from int, place string, by []arrival, round bool, fails func(now kept) int) {
	if at := f.Blocks[from].Place; at != "" {
		place = at
	}
	in := make([]Way, 0, len(by))
	for _, a := range by {
		in = append(in, a.Way)
	}
	here := f.splits(place, in...)
	now := f.heldTogether(here, by)
	is := Failure{ID: f.key + " " + strconv.Itoa(len(f.Places)), Place: place, Block: here}
	switch {
	case f.is(now.times, "0") && !round:
		is.If = f.says(false)
	default:
		is.If = fails(now)
	}
	f.Places = append(f.Places, is)
	if round {
		f.rounds[is.ID] = true
	}
}

// asksEach is what the engine finds of each way out of the run, and what that rests on that is not opened. What rests on who called
// is not found here: the ways out of the callers are asked, but of callers that are not known it is all there is to know.
func (x *checking) asksEach(ctx context.Context, r *run) (found []verification.Found, needs shut, err error) {
	if e := x.runs.ended; r.begun.ID == "" && r.from == x.runs.of.Procedures[e.at.Procedure] { // the code is there, so a way to it is missing
		lacks := verification.Missing{Kind: verification.Lack(model.WhichWay), What: noWay, Places: placesOf(e.step.Of.Place)}
		return []verification.Found{{As: r.from.Of.Name, Needs: []verification.Missing{lacks}}}, needs, nil
	}
	fails, mark := false, x.runs.ended.mark != nil
	if mark && !x.runs.ended.rounds {
		if err := x.asksRounds(ctx, r); err != nil || x.runs.ended.rounds {
			return nil, needs, err
		}
	}
	for _, r.Place = range r.Places {
		if r.afterRound[r.Place.ID] {
			continue
		}
		var more shut
		var may bool
		of, err := x.each(ctx, func() (of []verification.Found, opens *shut, err error) {
			of, more, may, err = x.asksAt(ctx, r, r.Place)
			return of, &more, err
		})
		if err != nil {
			return nil, needs, err
		}
		fails = fails || may
		if slices.Contains(more.values, whoCalled) {
			x.above, x.up = true, append(x.up, of...)
			more.values = slices.DeleteFunc(more.values, func(s string) bool { return s == whoCalled || ofCallers(s) })
		} else {
			found = append(found, of...)
		}
		needs.values, needs.past = append(needs.values, more.values...), append(needs.past, more.past...)
		needs.lacks = append(needs.lacks, more.lacks...)
	}
	if mark && len(found) == 0 { // control comes to nothing that is asked
		found = []verification.Found{{Never: true, As: r.from.Of.Name}}
		x.runs.rests(&found[0], false)
	}
	if mark && !r.Complete {
		for _, g := range r.Gaps {
			found = append(found, verification.Found{As: r.from.Of.Name, Lacks: []verification.Missing{{Kind: verification.LacksFlow, What: g.Reason, Places: placesOf(g.Place)}}})
		}
	}
	if !fails && r.begun.ID != "" { // that it is ended wherever control goes says nothing where it is not begun
		at, comes := (examiner{engine: x.Engine, Question: Question{Of: r.Function, Place: r.begun}}), false
		for _, at.Bits = range at.widths() {
			is, err := at.reached(ctx)
			if err != nil {
				return nil, needs, err
			}
			comes = comes || is
		}
		if !comes && (!mark || r.Complete) {
			found = []verification.Found{{Not: noRun, As: r.from.Of.Name}}
		}
	}
	return found, needs, nil
}

// asksAt is what is found of one way out, with what it rests on that is not opened, and whether it may be left so as far as the run says.
func (x *checking) asksAt(ctx context.Context, r *run, at Failure) (of []verification.Found, more shut, fails bool, err error) {
	of = []verification.Found{{Never: true}}
	if !(&running{run: r}).is(at.If, "false") {
		if of, err = (examiner{engine: x.Engine, Question: Question{Of: r.Function, Place: at}, shut: &more, without: x.without}).examine(ctx); err != nil {
			return nil, more, false, err
		}
	}
	for i := range of {
		fails = fails || !of[i].Never
		x.runs.rests(&of[i], r.rounds[at.ID])
		of[i].Of, of[i].As, of[i].ReachNotKnown = at.ID, r.from.Of.Name, r.reachNotKnown
		if x.runs.ended.mark != nil {
			x.runs.named(&of[i], r.byCall[at.ID])
		}
	}
	return of, more, fails, nil
}

// asksRounds asks whether a round of a loop may leave the mark. Where none does, it is at the head of a loop as it was before the loop.
func (x *checking) asksRounds(ctx context.Context, r *run) error {
	e := x.runs.ended
	for _, at := range r.Places {
		if !r.afterRound[at.ID] {
			continue
		}
		of, err := (examiner{engine: x.Engine, Question: Question{Of: r.Function, Place: at}, shut: &shut{}}).examine(ctx)
		if err != nil {
			return err
		}
		for _, f := range of {
			if !f.Never && f.Not == "" {
				e.rounds, e.came = true, e.came || len(f.Needs)+len(f.Lacks) == 0 && f.Undecided == ""
			}
		}
	}
	return nil
}

// named says of what is missing which call it is that would have to fail, and leaves out what a round is known to leave.
func (r *runs) named(f *verification.Found, call model.Subject) {
	f.Needs = slices.DeleteFunc(f.Needs, func(m verification.Missing) bool { return m.What == roundOf && r.ended.came })
	for i := range f.Needs {
		if is := &f.Needs[i]; is.What == someFails && call.Name != "" {
			is.Kind, is.What, is.Outside = verification.LacksFailure, call.Name, r.outside(call.ID)
			is.Places = placesOf(call.Place)
		}
	}
}

// outside says whether the call runs no code of the application.
func (r *runs) outside(call string) bool {
	runs := false
	for _, p := range r.of.Procedures {
		for _, b := range p.Blocks {
			for _, st := range b.Steps {
				if st.Of.ID != call {
					continue
				}
				for _, to := range st.Runs {
					if to.Procedure != model.None || to.Open == model.None || r.of.Open[to.Open].Reason != model.OtherCode {
						return false
					}
					runs = true
				}
			}
		}
	}
	return runs
}

// rests adds to what is found of a way out what it rests on beside values. That nothing fails holds whichever object it is done
// to, for that can only end it too.
func (r *runs) rests(f *verification.Found, round bool) {
	e := r.ended
	holds := f.Never || f.Not != ""
	add := func(o *model.Open) {
		if holds && o.Reason.Everywhere() {
			f.RestsOn = append(f.RestsOn, everywhere(o))
			return
		}
		f.Not, f.Never = "", false
		f.Needs = append(f.Needs, missingOf(o))
	}
	if round && !holds {
		add(&model.Open{About: []model.Subject{e.step.Of}, Reason: model.LeftByLoop, Why: byRound})
	}
	for _, at := range r.check.Open {
		o := &r.of.Open[at]
		switch {
		case e.step.Does == model.Opens && at == e.step.Open: // asked where it stands
		case o.Reason == model.WhatEnds && e.thing: // likewise
		case o.Reason == model.WhichObject && holds && e.mark == nil:
		default:
			add(o)
		}
	}
	if f.Never {
		for _, text := range r.check.RestsOn {
			f.RestsOn = append(f.RestsOn, verification.Assumption{Text: text})
		}
	}
	if f.Never && e.thing {
		f.RestsOn = append(f.RestsOn, verification.Assumption{Text: itEnds})
	}
}
