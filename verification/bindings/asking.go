package bindings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// gets says whether a function gets a value that is asked about in its position n.
type gets func(f *function, n int) bool

// asking is a search through functions for what becomes of the values that they get; seen are those it has come to.
type asking struct {
	code *Code
	many *many
	ask  Ask
	seen map[string]bool
	any  bool // one was not looked into, for it calls one of several functions
	own  bool // that an operation fails for what the function gets counts too, and not only a way out on purpose
}

// about is the function, and those of its values that it gets there; none where it gets none, has no steps, or was come to.
func (a *asking) about(ctx context.Context, what string, of named, gets gets) (*function, map[int]bool, error) {
	f, err := a.code.function(ctx, a.ask, of)
	if errors.Is(err, errNoFlow) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	values := map[int]bool{}
	key := what + of.key()
	for n, v := range f.is.Takes {
		if gets(f, n) {
			values[v] = true
			key += fmt.Sprint(" ", n)
		}
	}
	if a.seen[key] {
		return f, nil, nil
	}
	a.seen[key] = true
	return f, values, nil
}

// leaves says whether what the function gets decides that it does not come back: it fails for it itself, it tests it and has a way out on
// purpose, or it hands it on to a function of which one of these holds.
func (a *asking) leaves(ctx context.Context, of named, gets gets) (bool, error) {
	way, err := a.code.leavingOf(ctx, a.ask, of)
	if err != nil {
		return false, err
	}
	a.any = a.any || !way.may && way.any
	if !way.may && !a.own { // nothing below it does: its steps need not be asked for
		return false, nil
	}
	f, values, err := a.about(ctx, "leaves ", of, gets)
	if err != nil || len(values) == 0 {
		return false, err
	}
	row, err := a.code.calling(ctx, a.ask, of)
	if err != nil {
		return false, err
	}
	var decides []int
	if a.own {
		decides = f.failures()
	}
	if row.stops() {
		decides = append(decides, f.guards...)
	}
	if on, err := a.rest(ctx, f, decides, values); err != nil || on {
		return on, err
	}
	var calls []*call
	for _, at := range slices.SortedFunc(maps.Keys(f.calls), compareSteps) {
		calls = append(calls, f.calls[at])
	}
	if err := a.many.each(ctx, "functions that a function hands a value to", handed(calls, values), func(ctx context.Context, ask Ask, f named) error {
		if way, err := a.code.leavingOf(ctx, ask, f); err != nil || !way.may && !a.own {
			return err
		}
		_, err := a.code.function(ctx, ask, f)
		return err
	}); err != nil {
		return false, err
	}
	for _, call := range calls {
		if leaves, err := a.anyOf(ctx, call, values, a.leaves); err != nil || leaves {
			return leaves, err
		}
	}
	return false, nil
}

// anyOf says whether that is so of one of the functions that the call may run, for the values that it passes.
func (a *asking) anyOf(ctx context.Context, call *call, values map[int]bool, is func(context.Context, named, gets) (bool, error)) (bool, error) {
	for i, to := range call.callees {
		if !call.inside[i] {
			continue
		}
		if so, err := is(ctx, to, func(q *function, n int) bool { return values[q.passed(call, n)] }); err != nil || so {
			return so, err
		}
	}
	return false, nil
}

// answers says whether the result of the function depends on the values themselves that it gets, not on what is remembered in
// them.
func (a *asking) answers(ctx context.Context, of named, result int, gets gets) (bool, error) {
	f, values, err := a.about(ctx, fmt.Sprint("answers ", result, " "), of, gets)
	if err != nil || len(values) == 0 {
		return false, err
	}
	var given []int
	leaves := 0
	for _, b := range f.is.Blocks {
		for _, w := range b.Ways {
			if w.To == model.None && w.Kind == model.Leave {
				leaves++
				if result >= 0 && result < len(w.Gives) {
					given = append(given, w.Gives[result])
				}
			}
		}
	}
	if leaves > 1 {
		given = append(given, f.guards...)
	}
	return a.rest(ctx, f, given, values)
}

// rest says whether one of them depends on the values: it is computed from one, or a call gives it whose answer depends on one.
func (a *asking) rest(ctx context.Context, f *function, of []int, values map[int]bool) (bool, error) {
	seen := map[int]bool{model.None: true}
	var given []int // by calls
	for next := slices.Clone(of); len(next) > 0; {
		v := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[v] {
			continue
		}
		seen[v] = true
		if values[v] {
			return true, nil
		}
		is := f.is.Values[v]
		next = append(next, is.Args...)
		if is.Does == model.OfStep && f.calls[at{is.By.Block, is.By.Step}] != nil {
			given = append(given, v)
		}
	}
	var calls []*call
	for _, v := range given {
		by := f.is.Values[v].By
		calls = append(calls, f.calls[at{by.Block, by.Step}])
	}
	if err := a.many.each(ctx, "functions whose answer a function tests", handed(calls, values), func(ctx context.Context, ask Ask, f named) error {
		_, err := a.code.function(ctx, ask, f)
		return err
	}); err != nil {
		return false, err
	}
	for i, call := range calls {
		on, err := a.anyOf(ctx, call, values, func(ctx context.Context, to named, gets gets) (bool, error) {
			return a.answers(ctx, to, slices.Index(call.gives, given[i]), gets)
		})
		if err != nil || on {
			return on, err
		}
	}
	return false, nil
}

// handed are the functions that one of the calls hands one of the values to.
func handed(calls []*call, values map[int]bool) []named {
	var to []named
	for _, call := range calls {
		if values[call.on] || slices.ContainsFunc(slices.AppendSeq(slices.Clone(call.ordered), maps.Values(call.passes)), func(v int) bool { return values[v] }) {
			for i, callee := range call.callees {
				if call.inside[i] {
					to = append(to, callee)
				}
			}
		}
	}
	return to
}
