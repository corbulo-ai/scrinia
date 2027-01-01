package function

import (
	"context"
	"errors"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// noRun is why nothing fails at a place that no run comes to.
const noRun = "no run comes here"

// Checking is how the position of a check that something never holds is examined.
type Checking struct {
	Engine
	Room int64 // the bytes that one run may take
	// Full says that the memory of the program is used up: a run ends then whatever it has counted. nil: nobody says it.
	Full func() bool
	All  bool // opens all that there is, and not what a failure rests on alone: no result may be another for it
	// Grower gives what a model does not have yet; nil where it has all.
	Grower
	Time time.Duration // what one check may take; 0: as long as it takes
	// Always says of what a failure rests on whether that is always to be expected, and is then no blank but what it fails with; nil: of nothing.
	Always func(ctx context.Context, of *model.Model, is *verification.Missing) (*verification.Value, error)
}

// Grower gives a model with what is asked for besides, by the names that it has in model.Open.More and model.Procedure.Before.
// Its procedures and its checks stay where they are.
type Grower interface {
	Grow(ctx context.Context, of *model.Model, what []string) (*model.Model, error)
}

// Checked is what comes of it.
type Checked struct {
	Found []verification.Found
	Runs  int          // how many runs were examined
	Alone bool         // the procedure alone settles it: who calls it was not looked at
	Grew  string       // the function in which a run had no more room, "" for none
	Of    *model.Model // the model as far as it was asked for
	Check model.Check  // the check in it
}

// Check examines the procedure that has the position alone, with whatever it is given: what never fails there needs no more. Where
// it may fail, the answer names what that rests on. Of this the model may know more: a call gives it, or who calls the procedure.
// That is opened and it is asked again, until nothing is left that would tell more. What the model does not have the Grower is
// asked for, just then: a check that needs less of the code never asks for more. Where its time is over, or no model can be made of
// what it needs, that is what is found of it.
//
// Of a check that what is begun is ended the positions are the ways out (ends).
func (k Checking) Check(ctx context.Context, m *model.Model, c model.Check) (out Checked, err error) {
	engine, end := keep(k.Engine)
	k.Engine = engine
	defer func() { err = errors.Join(err, end()) }()
	bounded := ctx
	if k.Time > 0 {
		var done context.CancelFunc
		bounded, done = context.WithTimeout(ctx, k.Time)
		defer done()
	}
	var x *checking
	if c.Form == model.CheckEnded && !ofRule(m, c) {
		x, err = k.ends(bounded, m, c)
	} else {
		x = &checking{Checking: k, runs: prepared(m, c, k.Room).within(k.Full), check: slices.IndexFunc(m.Checks, func(is model.Check) bool { return reflect.DeepEqual(is, c) }),
			next: []beginning{{c.At[0].Procedure, whatever}}}
		err = x.all(bounded)
		x.out.Alone = len(x.runs.leads) == 0
	}
	x.out.Of, x.out.Check = x.runs.of, x.runs.check
	left := verification.Missing{Kind: verification.LacksTime, What: "it was still being asked"}
	if len(x.opening) > 0 {
		left.What = "this was still being opened: " + strings.Join(x.opening, "; ")
	}
	var no *noModel
	switch {
	case err == nil:
		// That one way does not come here is only said where none does.
		comes := func(f verification.Found) bool { return f.Not == "" }
		x.out.Found = append(x.out.Found, x.perhaps...)
		if slices.ContainsFunc(x.out.Found, comes) {
			x.out.Found = slices.DeleteFunc(x.out.Found, func(f verification.Found) bool { return !comes(f) })
		}
		return x.out, nil
	case ctx.Err() != nil:
		return x.out, err
	case bounded.Err() != nil:
	case errors.As(err, &no):
		left = verification.Missing{Kind: verification.LacksModel, What: no.Error()}
	default:
		return x.out, err
	}
	x.out.Found = slices.Concat(x.perhaps, []verification.Found{{Lacks: append([]verification.Missing{left}, x.known()...)}})
	return x.out, nil
}

// ofRule says whether the check is of a rule: a mark, which is gone with the function, so none of its callers can end it.
func ofRule(m *model.Model, c model.Check) bool {
	return c.On != model.None && m.State[c.On].Mark != nil
}

// noModel is that a model could not be had with what is asked for.
type noModel struct{ error }

func (n *noModel) Unwrap() error { return n.error }

type checking struct {
	Checking
	runs    *runs
	check   int // in the checks of the model
	next    []beginning
	done    map[beginning]bool     // examined since the model grew last: what grew may be a longer way from one of them to the check
	opening []string               // what the model is being asked for
	perhaps []verification.Found   // by which it fails if something is so that the code does not say
	without []verification.Taken   // of each of these one thing that is so: whether it fails in another way is asked where it is not
	lacks   []verification.Missing // of the last run that was examined, what nothing would tell more of
	out     Checked
	// Of a check that what is begun is ended: who called may end it, so the ways out of the callers are asked, and up is what is
	// found of the ways out where nobody knows them all.
	above bool
	up    []verification.Found
}

// known is what was missing when the check ended before it was through: of each beginning that was, what it needs, and of the last run
// what nothing that could still be opened tells more of.
func (x *checking) known() []verification.Missing {
	var out []verification.Missing
	add := func(is verification.Missing) {
		if !slices.ContainsFunc(out, func(m verification.Missing) bool { return reflect.DeepEqual(m, is) }) {
			out = append(out, is)
		}
	}
	for _, f := range x.out.Found {
		for _, is := range f.Needs {
			add(is)
		}
	}
	for _, is := range x.lacks {
		add(is)
	}
	return out
}

// all examines the runs of next, and those that they lead to.
func (x *checking) all(ctx context.Context) error {
	for x.done = map[beginning]bool{}; len(x.next) > 0; {
		// Those near to the check come first: who calls a procedure is examined when it is known of all that it calls whether they lead on.
		near := slices.MaxFunc(x.next, func(a, b beginning) int { return x.runs.rank[a.procedure] - x.runs.rank[b.procedure] })
		x.next = slices.DeleteFunc(x.next, func(b beginning) bool { return b == near })
		if x.done[near] {
			continue
		}
		if err := x.examine(ctx, near); err != nil || x.out.Grew != "" {
			return err
		}
		x.done[near] = true
	}
	return nil
}

type beginning struct {
	procedure int
	by        begins
}

func (x *checking) examine(ctx context.Context, at beginning) error {
	for {
		r := x.runs.cut(at.procedure, at.by)
		x.out.Runs++
		if r.grew != nil {
			x.out.Grew = r.grew.Of.Name
			x.out.Found = []verification.Found{{Lacks: []verification.Missing{{Kind: verification.LacksRoom, What: "the calls in " + r.grew.Of.Name + " take more", Places: placesOf(r.grew.Of.Place)}}}}
			return nil
		}
		var more bool
		var settled []verification.Found
		var err error
		if !x.All {
			more, settled, err = x.touches(ctx, r)
		}
		switch {
		case err != nil:
			return err
		case settled != nil:
			x.next, x.out.Found = nil, settled
			return nil
		case more:
			continue
		}
		above, up := x.above, len(x.up)
		once := x.runs.ended != nil && !x.runs.ended.rounds
		found, needs, err := x.asks(ctx, r)
		if err != nil {
			return err
		}
		if once && x.runs.ended.rounds { // the run was cut as if no round of a loop left the mark
			continue
		}
		x.lacks = needs.lacks
		if x.All {
			needs.values = slices.Sorted(maps.Keys(r.shut))
		}
		var callers, inside []string
		for _, name := range needs.values {
			if ofCallers(name) {
				callers = append(callers, name)
			} else {
				inside = append(inside, name)
			}
		}
		others := x.runs.others(at.procedure)
		more, err = x.opens(ctx, r, inside)
		asked := slices.ContainsFunc(callers, func(name string) bool { return r.more[name] != "" })
		if err == nil && !more && (len(callers) == 0 || others != model.None && !asked) {
			more, err = x.opens(ctx, r, needs.past)
		}
		if err == nil && !more && asked {
			more, err = x.opens(ctx, r, callers)
		}
		switch {
		case err != nil:
			return err
		case more: // it is all asked again
			x.above, x.up = above, x.up[:up]
		case len(callers) > 0:
			x.asksTheCallers(at.procedure)
			if others != model.None { // of what they give it nothing more is known, so this is what comes of it
				x.out.Found = append(x.out.Found, found...)
			}
			return nil
		default:
			x.out.Found = append(x.out.Found, found...)
			return nil
		}
	}
}

// touches opens what the run may fail by, as long as something of that can be opened, and says whether something was. A place of the run that
// rests on nothing that can be opened stays what it is whatever is opened for the others, so it is looked at closely now: where it fails, that
// settles the check. What rests on who calls waits until the run is whole.
func (x *checking) touches(ctx context.Context, r *run) (more bool, settled []verification.Found, err error) {
	places := r.Places
	if x.runs.ended == nil {
		places = []Failure{r.Place}
	}
	var on shut
	for _, at := range places {
		if at.ID == "" || (&running{run: r}).is(at.If, "false") {
			continue
		}
		before := len(on.values) + len(on.past)
		may, err := (examiner{engine: x.Engine, Question: Question{Of: r.Function, Place: at}, shut: &on, without: x.without}).touches(ctx)
		if err != nil {
			return false, nil, err
		}
		if !may || len(on.values)+len(on.past) > before || x.runs.ended == nil || r.afterRound[at.ID] {
			continue
		}
		of, err := x.each(ctx, func() ([]verification.Found, *shut, error) {
			of, needs, _, err := x.asksAt(ctx, r, at)
			return of, &needs, err
		})
		if err != nil || slices.ContainsFunc(of, verification.Found.Broken) {
			return false, of, err
		}
	}
	inside := slices.DeleteFunc(slices.Clone(on.values), func(s string) bool { return s == whoCalled || ofCallers(s) })
	more, err = x.opens(ctx, r, inside)
	if err != nil || more || len(inside) < len(on.values) {
		return more, nil, err
	}
	more, err = x.opens(ctx, r, on.past)
	return more, nil, err
}

// each is what is found of a place, asked again for as long as it fails if something is so that the code does not say: each time it is asked
// where one more of that is not so, until it fails without any or not at all. What is asked after it takes these not to be so too, so each is
// said once. Of a number one value is taken not to be so and no second: there is always another that fails, such as each index past the end.
// As long as something can be opened nothing is said yet.
func (x *checking) each(ctx context.Context, ask func() ([]verification.Found, *shut, error)) ([]verification.Found, error) {
	for {
		of, needs, err := ask()
		if err != nil || len(needs.values)+len(needs.past) > 0 {
			return of, err
		}
		again := false
		for i := range of {
			if err := x.always(ctx, &of[i]); err != nil {
				return nil, err
			}
			if !of[i].Perhaps() {
				continue
			}
			if at := weakest(of[i].Needs); at != nil && !slices.ContainsFunc(x.without, at.Settles) {
				x.without, again, of[i].Ruled = append(x.without, *at), true, true
				x.perhaps = append(x.perhaps, of[i])
			}
		}
		if slices.ContainsFunc(of, verification.Found.Broken) || !again {
			return of, nil
		}
	}
}

// weakest is what may be the least of what a failure needs together. Which function runs may turn out to be impossible, and so may what a library
// gives; what something holds is one of the values that it may hold, and another run has another. nil where of none it can be asked what comes
// without it.
func weakest(needs []verification.Missing) *verification.Taken {
	may := slices.DeleteFunc(slices.Clone(needs), func(m verification.Missing) bool { return m.Not == nil })
	for _, of := range []func(m verification.Missing) bool{
		func(m verification.Missing) bool { return m.Kind == verification.Lack(model.WhatRuns) },
		func(m verification.Missing) bool { return m.Outside },
		func(verification.Missing) bool { return true },
	} {
		if i := slices.IndexFunc(may, of); i >= 0 {
			return may[i].Not
		}
	}
	return nil
}

// always takes from what a failure needs that which is always to be expected.
func (x *checking) always(ctx context.Context, f *verification.Found) error {
	if x.Always == nil || !f.Perhaps() {
		return nil
	}
	var left []verification.Missing
	for _, m := range f.Needs {
		v, err := x.Always(ctx, x.runs.of, &m)
		if err != nil {
			return err
		}
		if v != nil {
			f.Input = append(f.Input, *v)
			continue
		}
		left = append(left, m)
	}
	f.Needs = left
	return nil
}

// opens opens what is shut in the run, and says whether some of it was not. What the model does not have it is asked for first.
func (x *checking) opens(ctx context.Context, r *run, names []string) (bool, error) {
	more := false
	x.opening = nil
	for _, name := range names {
		if of := r.more[name]; of != "" && !slices.Contains(x.opening, of) {
			x.opening = append(x.opening, of)
		}
		if !ofCallers(name) && !x.runs.opened[name] {
			x.runs.opened[name], more = true, true
		}
	}
	if len(x.opening) == 0 {
		return more, nil
	}
	m, err := x.Grow(ctx, x.runs.of, x.opening)
	if err != nil {
		return false, &noModel{err}
	}
	before := x.runs
	x.runs = prepared(m, m.Checks[x.check], x.Room).within(x.Full)
	x.runs.leads, x.runs.opened, x.opening = before.leads, before.opened, nil
	clear(x.done)
	return true, nil
}

// asksTheCallers has the runs examined that come to the procedure from where it begins, and from who calls it.
func (x *checking) asksTheCallers(of int) {
	x.runs.leads[of] = true
	if x.runs.enters(of) {
		x.next = append(x.next, beginning{of, atStart})
	}
	for _, c := range x.runs.into[of] {
		if x.runs.back[[2]int{c.from, of}] {
			x.next = append(x.next, beginning{of, again})
			continue
		}
		x.next = append(x.next, beginning{c.from, whatever})
	}
}

// asks is what the engine finds of the run, and what that rests on that is not opened in it.
func (x *checking) asks(ctx context.Context, r *run) (found []verification.Found, needs shut, err error) {
	if e := x.runs.ended; e != nil && (len(r.Places) > 0 || e.mark != nil) {
		return x.asksEach(ctx, r)
	}
	found, err = x.each(ctx, func() ([]verification.Found, *shut, error) {
		needs = shut{}
		of, err := x.asksOne(ctx, r, &needs)
		return of, &needs, err
	})
	return found, needs, err
}

// asksOne is what it finds of the place of the run.
func (x *checking) asksOne(ctx context.Context, r *run, needs *shut) (found []verification.Found, err error) {
	found = []verification.Found{{Not: noRun}}
	if r.Place.ID != "" || !r.Complete {
		if found, err = (examiner{engine: x.Engine, Question: Question{Of: r.Function, Place: r.Place}, shut: needs, without: x.without}).examine(ctx); err != nil {
			return nil, err
		}
	}
	lacks := x.runs.check.Open
	for i, f := range found {
		if f.Never {
			stopped, err := r.stopped(ctx, x.Engine, f.Bits)
			if err != nil {
				return nil, err
			}
			if stopped != "" {
				f = verification.Found{Bits: f.Bits, Not: stopped, RestsOn: f.RestsOn}
			}
		}
		holds := f.Never || f.Not != ""
		for _, o := range lacks {
			switch of := &x.runs.of.Open[o]; {
			case holds && of.Reason.Everywhere():
				f.RestsOn = append(f.RestsOn, everywhere(of))
			case holds: // that nothing fails rests on what no value names
				f.Not, f.Never, f.Needs = "", false, append(f.Needs, missingOf(of))
			case of.Reason == model.WhatStarts: // that it fails, only on how control comes there at all
				f.Needs = append(f.Needs, missingOf(of))
			}
		}
		f.As, f.ReachNotKnown = r.from.Of.Name, r.reachNotKnown
		found[i] = f
	}
	return found, nil
}

// stopped is why no run comes to the place, "" where one may.
func (r *run) stopped(ctx context.Context, e Engine, bits int) (string, error) {
	x := examiner{engine: e, Question: Question{Of: r.Function, Place: r.Place, Bits: bits}}
	if comes, err := x.reached(ctx); err != nil || comes {
		return "", err
	}
	for _, b := range slices.Sorted(maps.Keys(x.blocks())) {
		x.Place = Failure{Block: b}
		comes, err := x.reached(ctx)
		if err != nil {
			return "", err
		}
		if in := r.Blocks[b].In; !comes && len(in) == 1 && in[0].Past {
			return noRun + ": " + r.Blocks[b].Place + " always fails before", nil
		} else if !comes {
			break
		}
	}
	return noRun, nil
}
