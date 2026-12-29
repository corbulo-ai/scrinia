package function

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// examiner asks the questions about one place. Its question is whether the place may fail.
type examiner struct {
	engine Engine
	Question
	shut    *shut                // of a run, what the answers rest on that is not opened
	without []verification.Taken // what is taken not to be so when it is asked whether the place may fail
	near    bool                 // what a failure needs is not brought down to the least: the engine's own reason for it will do
}

// Examine is what the engine finds of the place, on each width a platform may have where that makes a difference.
func Examine(ctx context.Context, e Engine, f *Function, p Failure) ([]verification.Found, error) {
	return (&examiner{engine: e, Question: Question{Of: f, Place: p}, shut: &shut{}}).examine(ctx)
}

func (x examiner) examine(ctx context.Context) ([]verification.Found, error) {
	f, p := x.Of, x.Place
	if !f.Complete {
		lacks := []verification.Missing{{Kind: verification.LacksFlow, What: "a flow of the function that is whole"}}
		for _, g := range f.Gaps {
			lacks = append(lacks, verification.Missing{Kind: verification.LacksFlow, What: g.Reason, Places: placesOf(g.Place)})
		}
		return []verification.Found{{Lacks: lacks}}, nil
	}
	if p.ByNoNumber {
		not := "what it divides is no number"
		if by := p.Numbers[len(p.Numbers)-1]; f.Values[by].Of.Kind == NoNumber {
			not = "it divides by no number"
		}
		return []verification.Found{{Not: not}}, nil
	}
	var out []verification.Found
	for _, bits := range x.widths() {
		x.Bits = bits
		found, err := x.found(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, found)
	}
	return out, nil
}

// widths are those that a platform may have where that makes a difference to the place, else 0 alone.
func (x examiner) widths() []int {
	widths := map[int]bool{}
	about := x.cone(nil)
	for _, v := range x.Place.Numbers {
		x.args(v, nil, about)
	}
	for v := range about {
		if bits := x.Of.Values[v].Of.Bits; len(bits) > 1 {
			for _, b := range bits {
				widths[b] = true
			}
		}
	}
	if len(widths) == 0 {
		widths[0] = true
	}
	return slices.Sorted(maps.Keys(widths))
}

// touches notes what is not opened of that by which the place may fail: of the first answer of the engine on each width, and all that the
// engine names as its reason. It may be more than the failure needs. To find the least takes a question for each value, and as long as
// something can be opened the answer to them is of a run that is not the last. May says that it may fail as far as the run says.
func (x examiner) touches(ctx context.Context) (may bool, err error) {
	if !x.Of.Complete || x.Place.ByNoNumber {
		return false, nil
	}
	x.near = true
	all := x.Of
	for _, bits := range x.widths() {
		x.Of, x.Bits, x.Always, x.Given, x.Left = all, bits, false, nil, nil
		a, err := x.asked(ctx)
		if err != nil {
			return may, err
		}
		if a.Verdict != Possible {
			continue
		}
		may, x.Of = true, all.along(a.Ways)
		needs, err := x.needs(ctx, a)
		if err != nil {
			return may, err
		}
		x.opens(needs)
	}
	return may, nil
}

// shut are the calls of a run that are not opened, or theCallers: values are those that give what a failure rests on or change
// it, and past those of which it only has to be so that they come back, or that they fail. Lacks is what else it rests on: nothing
// that is not opened tells more of that.
type shut struct {
	values, past []string
	lacks        []verification.Missing
}

// add adds what would tell more of the value, or of those that it is computed from: with other ones it may not be what it is.
func (s *shut) add(f *Function, at int) {
	seen := map[int]bool{at: true}
	for next := []int{at}; len(next) > 0; next = next[1:] {
		v := f.Values[next[0]]
		switch {
		case v.shut == "":
		case v.Open.Reason == model.ComesBack:
			s.past = append(s.past, v.shut)
		default:
			s.values = append(s.values, v.shut)
		}
		for _, a := range v.Args {
			if !seen[a] {
				seen[a] = true
				next = append(next, a)
			}
		}
	}
}

func (x examiner) found(ctx context.Context) (verification.Found, error) {
	out := verification.Found{Bits: x.Bits}
	a, err := x.asked(ctx)
	if err != nil {
		return out, err
	}
	switch a.Verdict {
	case Undecided:
		out.Undecided = a.Why
		return out, nil
	case Impossible:
		if out.RestsOn, err = x.restsOn(ctx); err != nil {
			return out, err
		}
		if x.Of.Blocks[x.Place.Block].Of != "" { // of a caller: that another does not come there says nothing of the place
			out.Never = true
			return out, nil
		}
		reached, err := x.reached(ctx)
		if out.Never = reached; !reached {
			out.Not = "control never comes to it"
		}
		return out, err
	case Possible:
	default:
		return out, fmt.Errorf("the engine's verdict is %q", a.Verdict)
	}
	out.Way, out.Through = x.way(a)
	all := x.Of
	x.Of = all.along(a.Ways)
	needs, err := x.needs(ctx, a)
	if err != nil {
		return out, err
	}
	needs = append(needs, x.unsure(a)...)
	known, err := x.known(ctx, all, needs)
	if err != nil {
		return out, err
	}
	if known != nil {
		return *known, nil
	}
	sure, more, err := x.surely(ctx, all, needs)
	if err != nil {
		return out, err
	}
	if sure != nil {
		if len(sure.Needs) > 0 && !more { // what the open way rests on is all that can be opened
			x.opens(needs)
		}
		return *sure, nil
	}
	if len(needs) == 0 {
		out.RestsOn = append(x.assumed(nil), verification.Assumption{Text: "the operations before it do not fail"})
	}
	which, fails := false, map[int]bool{}
	x.args(x.Place.If, nil, fails)
	x.opens(needs)
	for _, v := range needs {
		if v.at < 0 {
			out.Needs = append(out.Needs, v.is)
			if v.shut == "" {
				x.shut.lacks = append(x.shut.lacks, v.is)
			}
			continue
		}
		which = which || x.Of.Values[v.at].Cause == WhichOne
		is := x.Of.missing(v.at, a.Values[v.at])
		// Whether what begins a function ever gives it nothing is not known; that a call gives nothing is what it does where it fails.
		if of := x.Of.Values[v.at]; of.Entry && (of.Does != Parameter || is.With.Is != model.Nothing) {
			out.Input = append(out.Input, verification.Value{Name: is.With.Name, Is: is.With.Is, Places: is.Places})
			continue
		}
		out.Asks = out.Asks || x.Of.Values[v.at].Does == Parameter
		_, ok := fails[v.at]
		is.OnWay = !ok
		out.Needs = append(out.Needs, is)
		var more shut
		more.add(x.Of, v.at)
		if len(more.values)+len(more.past) == 0 {
			x.shut.lacks = append(x.shut.lacks, is)
		}
	}
	if which && !x.Sure {
		x.Sure, x.Of = true, all
		sure, err := x.found(ctx)
		if err != nil {
			return out, err
		}
		out.Sure = &sure
	}
	return out, nil
}

// otherwise is the question where none of that is so which is taken not to be. Only the way is found by it: what the way needs is asked without
// it, so what is said of the way holds whether or not one of these is so.
func (x examiner) otherwise() Question {
	q := x.Question
	if len(x.without) == 0 {
		return q
	}
	of := *x.Of
	of.Values = slices.Clone(of.Values)
	add := func(does Operation, args ...int) int {
		of.Values = append(of.Values, Value{Does: does, Of: truth, Args: args})
		return len(of.Values) - 1
	}
	for v, is := range x.Of.Values {
		for _, no := range x.without {
			if is.ID != no.Of || is.why() != no.Why {
				continue
			}
			if (no.Is == "true" || no.Is == "false") && is.Of.Kind != Truth {
				continue // it is no truth, so it is neither: the way is found without it
			}
			holds := v
			switch no.Is {
			case "true":
			case "false":
				holds = add(Neither, v)
			case model.Nothing:
				holds = add(IsNothing, v)
			case NoNumberAtAll:
				holds = add(Neither, add(IsNothing, v))
			default:
				of.Values = append(of.Values, Value{Does: Constant, Of: is.Of, Constant: no.Is})
				holds = add(Eq, v, len(of.Values)-1)
			}
			q.Place.If = add(Both, q.Place.If, add(Neither, holds))
		}
	}
	q.Of = &of
	return q
}

// asked is the answer to the question otherwise makes, as far as it is of the model: what that question adds to say what is taken not to be so
// is no value of the model, so nothing is asked of it again.
func (x examiner) asked(ctx context.Context) (Answer, error) {
	a, err := x.engine.Ask(ctx, x.otherwise())
	maps.DeleteFunc(a.Values, func(v int, _ string) bool { return v >= len(x.Of.Values) })
	return a, err
}

// why is why the value is not known, "" of one that is computed.
func (v Value) why() string {
	if v.Open == nil {
		return ""
	}
	return v.Open.Why
}

// opens notes what of the needs can be opened.
func (x examiner) opens(needs []need) {
	for _, v := range needs {
		if v.at >= 0 {
			x.shut.add(x.Of, v.at)
		} else if v.shut != "" {
			x.shut.past = append(x.shut.past, v.shut)
		}
	}
}

// known is what is found of those reasons to fail of the place that rest on no value that stays unknown whatever is opened, where the
// failure that was found needs such a one; nil where there are no others, or it cannot fail for them. As with surely, which of the
// reasons the engine gives is not to decide what is said.
func (x examiner) known(ctx context.Context, all *Function, needs []need) (*verification.Found, error) {
	stays := func(n need) bool { return n.at >= 0 && all.Values[n.at].shut == "" && !all.Values[n.at].Entry }
	if all.Values[x.Place.If].Does != Either || !slices.ContainsFunc(needs, stays) {
		return nil, nil //nolint:nilnil // there is nothing else to say
	}
	of := *all
	of.Values = slices.Clone(all.Values)
	truths := none
	for next := []int{x.Place.If}; len(next) > 0; next = next[1:] {
		if v := all.Values[next[0]]; v.Does == Either {
			next = append(next, v.Args...)
			continue
		}
		on := map[int]bool{}
		x.args(next[0], nil, on)
		switch {
		case all.Values[next[0]].Does == Constant || slices.ContainsFunc(needs, func(n need) bool { _, is := on[n.at]; return is && stays(n) }):
		case truths == none:
			truths = next[0]
		default:
			of.Values = append(of.Values, Value{Does: Either, Of: truth, Args: []int{truths, next[0]}})
			truths = len(of.Values) - 1
		}
	}
	if truths == none {
		return nil, nil //nolint:nilnil // likewise
	}
	open := x.shut
	x.Of, x.Place.If, x.shut = &of, truths, &shut{}
	is, err := x.found(ctx)
	if err != nil || len(is.Way) == 0 {
		return nil, err
	}
	open.values, open.past = append(open.values, x.shut.values...), append(open.past, x.shut.past...)
	return &is, nil
}

// surely is what is found by the ways alone of which nothing is open, where the failure that was found needs one of the others and it may
// fail by these too; else nil. The engine gives any one of the ways to fail, and which one is not to decide what is said of the place.
// more says that something can be opened which that rests on.
func (x examiner) surely(ctx context.Context, all *Function, needs []need) (found *verification.Found, more bool, err error) {
	if !slices.ContainsFunc(needs, func(n need) bool { return n.at < 0 && n.is.Kind == verification.LacksWay }) {
		return nil, false, nil // the failure needs no such way
	}
	if x.Of = all.certain(x.Place.Block); x.Of == nil {
		return nil, false, nil // likewise
	}
	opens := x.shut
	x.shut = &shut{}
	is, err := x.found(ctx)
	if err != nil || len(is.Way) == 0 {
		return nil, false, err
	}
	opens.values, opens.past = append(opens.values, x.shut.values...), append(opens.past, x.shut.past...)
	opens.lacks = append(opens.lacks, x.shut.lacks...)
	return &is, len(x.shut.values)+len(x.shut.past) > 0, nil
}

// reached says whether control may come to the place at all.
func (x examiner) reached(ctx context.Context) (bool, error) {
	of := *x.Of
	of.Values = append(slices.Clone(of.Values), Value{Does: Constant, Of: truth, Constant: "true"})
	x.Of, x.Place.If = &of, len(of.Values)-1
	a, err := x.engine.Ask(ctx, x.Question)
	return a.Verdict != Impossible, err
}

// need is a value of the function, or with at below 0 something else that is missing.
type need struct {
	at   int
	is   verification.Missing
	shut string // the call of a run that would say it, were it opened
}

// needs are the values of the answer without which the place need not fail: with them it fails, whatever the others are.
// As few parameters as unknown values allow are left out, for the callers can tell what they pass.
func (x examiner) needs(ctx context.Context, a Answer) ([]need, error) {
	x.Always, x.Left = true, x.left(a)
	var undecided string
	var enough, tooFew [][]int // sets of values of which it is known: with more than enough, or less than too few, it is so too
	fails := func(given []int) (bool, error) {
		if slices.ContainsFunc(enough, func(s []int) bool { return within(s, given) }) {
			return true, nil
		}
		if slices.ContainsFunc(tooFew, func(s []int) bool { return within(given, s) }) {
			return false, nil
		}
		x.Given = map[int]string{}
		for _, v := range given {
			x.Given[v] = a.Values[v]
		}
		b, err := x.engine.Ask(ctx, x.Question)
		undecided = b.Why
		switch {
		case err != nil:
		case b.Verdict == Impossible && b.RestsOn != nil:
			enough = append(enough, b.RestsOn)
		case b.Verdict == Impossible:
			enough = append(enough, slices.Clone(given))
		case b.Verdict == Possible:
			tooFew = append(tooFew, slices.Clone(given))
		}
		return b.Verdict == Impossible, err
	}
	all := slices.SortedFunc(maps.Keys(a.Values), func(v, w int) int {
		return cmp.Or(cmp.Compare(x.Of.Values[v].order(), x.Of.Values[w].order()), cmp.Compare(v, w))
	})
	always, err := fails(all)
	if err != nil {
		return nil, err
	}
	if always && x.near {
		return needed(slices.Sorted(slices.Values(enough[0]))), nil
	}
	if always {
		// One after another, as fewest would leave them out: the reasons the engine gives answer for most of them.
		kept := all
		for _, v := range all {
			less := slices.DeleteFunc(slices.Clone(kept), func(k int) bool { return k == v })
			enough, err := fails(less)
			if err != nil {
				return nil, err
			}
			if enough {
				kept = less
			}
		}
		kept = slices.Sorted(slices.Values(kept))
		return needed(kept), x.may(ctx, a, all, kept)
	}
	if undecided != "" {
		return []need{{at: none, is: verification.Missing{Kind: verification.LacksDecision, What: "what it fails with: " + undecided}}}, nil
	}
	// It came there by a failure of something else, or from where nobody knows.
	var out []need
	at := x.Place.Block
	for in := x.Of.Blocks[at].In; len(in) > 0; in = x.Of.Blocks[at].In {
		w := in[0]
		if len(in) > 1 {
			w = in[a.Ways[at]]
		}
		if w.From == Nowhere {
			out = append(out, need{at: none, is: verification.Missing{Kind: verification.LacksWay, What: "what leads to this block", OnWay: true, Places: placesOf(x.Of.Blocks[at].Place)}})
			break
		}
		at = w.From
		if w.MayRaise {
			out = append(out, need{at: none, is: verification.Missing{Kind: verification.LacksWay, What: someFails, OnWay: true, Places: placesOf(x.Of.Blocks[at].Place)}, shut: w.shut})
		}
	}
	if len(out) == 0 {
		return []need{{at: none, is: verification.Missing{Kind: verification.LacksDecision, What: "what it fails with: the engine's answer does not tell all of it"}}}, nil
	}
	of := map[int]bool{}
	x.args(x.Place.If, nil, of)
	return append(out, needed(slices.DeleteFunc(all, func(v int) bool { _, ok := of[v]; return !ok }))...), nil
}

// left is where control went on to from each block that it came through in the answer.
func (x examiner) left(a Answer) map[int]int {
	out := map[int]int{}
	at := x.Place.Block
	for in := x.Of.Blocks[at].In; len(in) > 0; in = x.Of.Blocks[at].In {
		w := in[0]
		if len(in) > 1 {
			w = in[a.Ways[at]]
		}
		if w.From == Nowhere {
			break
		}
		out[w.From], at = at, w.From
	}
	return out
}

// unsure are the calls on the way of the answer that may run another function than the one the place is in.
func (x examiner) unsure(a Answer) []need {
	var out []need
	at := x.Place.Block
	for in := x.Of.Blocks[at].In; len(in) > 0; in = x.Of.Blocks[at].In {
		w := in[0]
		if len(in) > 1 {
			w = in[a.Ways[at]]
		}
		if w.Unsure {
			out = append(out, need{at: none, is: verification.Missing{Kind: verification.LacksWay, What: "whether the call runs " + x.Of.Blocks[at].Of, OnWay: true, Places: placesOf(w.Call)}})
		}
		if at = w.From; at == Nowhere {
			break
		}
	}
	return out
}

// within says whether every one of a is one of b.
func within(a, b []int) bool {
	return !slices.ContainsFunc(a, func(v int) bool { return !slices.Contains(b, v) })
}

// may is an error unless the place may fail with the values of the answer that are kept: values that contradict each other
// fail in every way, and in none. If it may with all values given it may with any of them, and that is told at once.
func (x examiner) may(ctx context.Context, a Answer, all, kept []int) error {
	x.Always = false
	var verdict Verdict
	for _, given := range [][]int{all, kept} {
		x.Given = map[int]string{}
		for _, v := range given {
			x.Given[v] = a.Values[v]
		}
		b, err := x.engine.Ask(ctx, x.Question)
		if err != nil || b.Verdict == Possible {
			return err
		}
		verdict = b.Verdict
	}
	if verdict == Impossible {
		return fmt.Errorf("it cannot fail at %s with the values of the engine's own answer: %v", x.Place.Place, x.Given)
	}
	return nil
}

func needed(vs []int) []need {
	out := make([]need, 0, len(vs))
	for _, v := range vs {
		out = append(out, need{at: v})
	}
	return out
}

// order is the order in which a value is tried to be left out of what a failure needs.
func (v Value) order() int {
	switch {
	case v.computed():
		return 0
	case v.Cause == WhichOne, v.Open != nil && !v.Open.Reason.Blank(): // where it fails without, that says more
		return 1
	case v.Does == Parameter:
		return 3
	}
	return 2
}

// fewest are the members of group that enough needs beside those of rest, where all of both are enough. Those in front are
// left out first.
func fewest(rest, group []int, enough func([]int) (bool, error)) ([]int, error) {
	if ok, err := enough(rest); err != nil || ok {
		return nil, err
	}
	if len(group) < 1+1 {
		return group, nil
	}
	front, back := group[:len(group)/2], group[len(group)/2:]
	kept, err := fewest(slices.Concat(rest, back), front, enough)
	if err != nil {
		return nil, err
	}
	more, err := fewest(slices.Concat(rest, kept), back, enough)
	return slices.Concat(kept, more), err
}

// way are the places of the blocks that control goes through to the place in the answer, and the calls it goes through: each
// function with the place of its call of the next, and the last with the place. through is nil where no call is on the way.
func (x examiner) way(a Answer) (places []string, through []verification.Step) {
	out := []string{x.Place.Place}
	add := func(place string) {
		if place != "" && place != out[len(out)-1] {
			out = append(out, place)
		}
	}
	at := x.Place.Block
	add(x.Of.Blocks[at].Place)
	steps := []verification.Step{{Function: x.Of.Blocks[at].Of, Place: x.Place.Place}}
	for in := x.Of.Blocks[at].In; len(in) > 0; in = x.Of.Blocks[at].In {
		w := in[0]
		if len(in) > 1 {
			w = in[a.Ways[at]]
		}
		if w.From == Nowhere {
			break
		}
		at = w.From
		if w.Call != "" {
			add(w.Call)
			steps = append(steps, verification.Step{Function: x.Of.Blocks[at].Of, Place: w.Call})
		}
		add(x.Of.Blocks[at].Place)
	}
	slices.Reverse(out)
	if len(steps) > 1 {
		slices.Reverse(steps)
		through = steps
	}
	return out, through
}

// restsOn is what the model takes for true where the engine finds no way to fail: that of the truths without which it would
// find one.
func (x examiner) restsOn(ctx context.Context) ([]verification.Assumption, error) {
	// What fails at the place is told, also where a way is decided by it: it is of the same value only if the reads are.
	told := x.whens()
	for b := range x.blocks() {
		for _, v := range x.Passed(b) {
			told[v] = true
		}
	}
	delete(told, x.Place.If)
	truths := slices.Sorted(maps.Keys(told))
	kept, err := fewest(nil, truths, func(told []int) (bool, error) {
		x.Open = slices.DeleteFunc(slices.Clone(truths), func(v int) bool { return slices.Contains(told, v) })
		a, err := x.engine.Ask(ctx, x.Question)
		return a.Verdict == Impossible, err
	})
	if err != nil {
		return nil, err
	}
	open := map[int]bool{}
	for _, v := range truths {
		open[v] = !slices.Contains(kept, v)
	}
	return x.assumed(open), nil
}

// assumed is what the model takes for true of the values that the question is about, but for what only the truths of open
// are computed from.
func (x examiner) assumed(open map[int]bool) []verification.Assumption {
	var out []verification.Assumption
	numbers, seen := map[int]bool{}, map[int]bool{}
	cone := x.cone(open)
	for _, v := range slices.Sorted(maps.Keys(cone)) {
		of := x.Of.Values[v]
		if of.Does == Unknown && (of.twice || len(of.Places) > 1) {
			name := of.name()
			if of.Open != nil { // of a run: it is of the state that is read
				name = of.Open.About[0].Name
			}
			out = append(out, verification.Assumption{Text: "nothing else changes " + name + " between its reads", Places: x.Of.placesOf(v)})
			if of.shut != "" { // it may be known that something does
				x.shut.values = append(x.shut.values, of.shut)
			}
		}
		if cone[v] {
			x.Of.numbers(v, seen, numbers)
		}
		for _, first := range of.First {
			out = append(out, verification.Assumption{Text: "the first assignment to " + first.Name + " is one to the variable that is read", Places: placesOf(first.Place)})
		}
	}
	for _, v := range slices.Sorted(maps.Keys(numbers)) {
		out = append(out, verification.Assumption{Text: x.Of.Values[v].name() + " is a number", Places: x.Of.placesOf(v)})
	}
	return out
}

// numbers adds to out the values of any kind that v is, for v is taken for a number: itself, or what the ways bring.
// Seen are those that were looked at: where ways part and meet again one value is come to by each, and with many of these by more ways than
// can be gone.
func (f *Function) numbers(v int, seen, out map[int]bool) {
	if seen[v] {
		return
	}
	seen[v] = true
	of := f.Values[v]
	switch {
	case of.Does == Meet || of.Does == Choice:
		args := of.Args
		if of.Does == Choice {
			args = args[1:] // the first is the truth that chooses
		}
		for _, arg := range args {
			f.numbers(arg, seen, out)
		}
	case of.Of.Kind == Other && of.Does != Constant:
		out[v] = true
	}
}

// placesOf are the places of the value: its own, or for one that is computed or brought by several ways those of what it
// is made of.
func (f *Function) placesOf(v int) []string {
	var out []string
	seen := map[int]bool{} // as in numbers
	var add func(v int)
	add = func(v int) {
		if seen[v] {
			return
		}
		seen[v] = true
		of := f.Values[v]
		for _, place := range of.Places {
			if !slices.Contains(out, place) {
				out = append(out, place)
			}
		}
		if len(of.Places) == 0 && of.computed() {
			for _, arg := range of.Args {
				add(arg)
			}
		}
	}
	add(v)
	return out
}

// name is what the value is called in a result.
func (v Value) name() string {
	switch {
	case v.Does == Constant:
		return v.Constant
	case v.Name != "" && v.Name[0] != '[':
		return v.Name
	case slices.Contains(reads, v.Source): // a global, whose name the graph does not say, or an element of a value
		return "what is read"
	}
	return "the result of " + cmp.Or(v.Source, string(v.Does))
}

// blocks are the blocks from which control may come to the place.
func (x examiner) blocks() map[int]bool {
	out := map[int]bool{x.Place.Block: true}
	next := []int{x.Place.Block}
	for len(next) > 0 {
		b := next[len(next)-1]
		next = next[:len(next)-1]
		for _, w := range x.Of.Blocks[b].In {
			if w.From != Nowhere && !out[w.From] {
				out[w.From] = true
				next = append(next, w.From)
			}
		}
	}
	return out
}

// whens are the truths that decide the ways to the place.
func (x examiner) whens() map[int]bool {
	out := map[int]bool{}
	for b := range x.blocks() {
		for _, w := range x.Of.Blocks[b].In {
			if w.When != Always {
				out[w.When] = true
			}
		}
	}
	return out
}

// cone are the values that the question is about, but for what only the truths of open are computed from; true for one that
// is compared, as what the place divides by is with 0.
func (x examiner) cone(open map[int]bool) map[int]bool {
	out := map[int]bool{}
	x.args(x.Place.If, open, out)
	for v := range x.whens() {
		x.args(v, open, out)
	}
	for b := range x.blocks() {
		for _, v := range x.Of.Blocks[b].Runs {
			x.args(v, open, out)
		}
		for _, v := range x.Passed(b) {
			x.args(v, open, out)
		}
	}
	return out
}

// args adds the value and all it is computed from to out; true for one that is compared.
func (x examiner) args(v int, open, out map[int]bool) {
	if open[v] {
		return
	}
	if _, ok := out[v]; ok {
		return
	}
	out[v] = false
	of := x.Of.Values[v]
	if !of.computed() && of.Does != Length && of.Does != KeyOf && of.Does != AtLeast && of.Does != AtMost { // two reads of what is measured give one length only if nothing changes it
		return
	}
	for _, arg := range of.Args {
		x.args(arg, open, out)
		switch of.Does {
		case Eq, Ne, Lt, Le, Gt, Ge:
			out[arg] = true
		}
	}
}

// missingOf is what is open in a model as what is missing for a result.
func missingOf(o *model.Open) verification.Missing {
	out := verification.Missing{Kind: verification.Lack(o.Reason), What: o.Why, Places: placesOf(o.About[0].Place), Ours: !o.Reason.Blank()}
	for _, is := range o.Offers {
		out.Among = append(out.Among, is.Name)
	}
	return out
}

// everywhere is what is open and the same on every way, as what a result rests on.
func everywhere(o *model.Open) verification.Assumption {
	return verification.Assumption{Text: "the code does not say it, and what is said here is of the code that is seen: " + o.Why, Places: placesOf(o.About[0].Place)}
}

// missing is what has to be known of the value v, which is as given where the place fails.
func (f *Function) missing(v int, is string) verification.Missing {
	of := f.Values[v]
	out := verification.Missing{Kind: of.lack(), With: &verification.Value{Name: of.name(), Is: is}, Places: f.placesOf(v)}
	if is != NotANumber && of.ID != "" {
		out.Not = &verification.Taken{Of: of.ID, Why: of.why(), Is: is}
	}
	name := of.name()
	switch {
	case of.Open != nil:
		is := missingOf(of.Open)
		out.Kind, out.What, out.Among, out.Ours, out.Of, out.Held = is.Kind, is.What, is.Among, is.Ours, of.ID, of.held()
		out.Outside, out.Beside = of.Open.Reason == model.OtherCode, of.Open.Reason == model.NotNeeded && of.Open.Why == whichWay
	case of.Does == Constant:
		out.What = "what number the constant is"
	case of.Does == Parameter:
		out.What = "what the callers pass: no test on the way keeps this value out"
	case of.Does == Length:
		out.What = "how long it is"
	case of.Does == KeyOf:
		out.Kind, out.What = verification.LacksLoop, "in which round of the loop it is"
	case of.Overflow == WrapsStops:
		out.What = "whether the build stops where the operation overflows"
	case f.comparesBlank(of) != none:
		return f.compared(of, is, out)
	case of.computed():
		out.What = "what the operation gives: the graph does not say it for these values"
	case of.Cause == ByLoop:
		out.What = "what a round of the loop leaves in " + name
	case of.Cause == ByRaise:
		out.What = "what " + name + " is where the block fails"
	case of.Cause == OtherCode:
		out.What = "what other code gives " + name
	case of.Cause == NoValue:
		out.What = "what gives " + name + " its value"
	case of.Cause == WhichOne:
		out.What, out.With = "which assignment gives "+name+" its value is not published", nil
	case of.Cause == Untold:
		out.What = "whether the condition holds"
	case of.Cause == NotPassed:
		out.What = "what the call passes for " + name
	case of.Cause == FromNowhere:
		out.What = "what " + name + " is where other code leads to"
	default:
		out.What = "what the operation gives"
	}
	return out
}

// held says of what is open that it is a value that is held somewhere, and not what a call gives.
func (v Value) held() bool {
	op, _, _ := strings.Cut(v.Source, " ")
	return v.Open.Reason.Held() || slices.Contains(reads, op)
}

func (v Value) ofCall() bool {
	op, _, _ := strings.Cut(v.Source, " ")
	return slices.Contains(calls, op)
}

// comparesBlank is the operand of a comparison of two that are no numbers, such as texts, that the code does not say: it may be what it is
// compared with, and it may be another. Of one that is chosen from several by the way it is what it may be of those. none where there is no such.
func (f *Function) comparesBlank(of Value) int {
	if of.Does != Eq && of.Does != Ne {
		return none
	}
	seen := map[int]bool{}
	for next := slices.Clone(of.Args); len(next) > 0; next = next[1:] {
		v := f.Values[next[0]]
		switch {
		case seen[next[0]] || v.Of.Kind != NoNumber:
		case v.Open != nil && v.Open.Reason.Blank():
			return next[0]
		case v.Does == Choice || v.Does == Meet:
			next = append(next, v.Args...)
		}
		seen[next[0]] = true
	}
	return none
}

// compared says what such an operand has to be for the comparison to give this.
func (f *Function) compared(of Value, is string, out verification.Missing) verification.Missing {
	at := f.comparesBlank(of)
	v := f.Values[at]
	o := missingOf(v.Open)
	out.Kind, out.What, out.Among, out.Ours, out.Of, out.Held, out.Places = o.Kind, o.What, o.Among, o.Ours, v.ID, !v.ofCall(), f.placesOf(at)
	with := "what it is compared with"
	for _, a := range of.Args {
		if by := f.Values[a]; by.Does == Constant {
			with = strconv.Quote(by.Constant)
		}
	}
	if (is == "true") != (of.Does == Eq) {
		with = "other than " + with
	}
	out.With = &verification.Value{Name: v.name(), Is: with}
	return out
}

// lack is the kind of what is missing where the value is.
func (v Value) lack() verification.Lack {
	switch v.Cause {
	case WhichOne:
		return verification.LacksAssignment
	case ByLoop:
		return verification.LacksLoop
	case NotPassed:
		return verification.LacksCallers
	case OtherCode, NoValue:
		return verification.LacksRead
	case ByRaise, FromNowhere, Untold:
		return verification.LacksWay
	}
	op, _, _ := strings.Cut(v.Source, " ")
	switch {
	case v.Does == Parameter:
		return verification.LacksCallers
	case v.Does == Unknown && slices.Contains(calls, op):
		return verification.LacksCall
	case v.Does == Unknown && slices.Contains(reads, op):
		return verification.LacksRead
	}
	return verification.LacksOperation
}
