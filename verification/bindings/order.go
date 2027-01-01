package bindings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// waited is what somebody may wait for: the objects that are taken there, by their ids, whether for something else, and whether it is
// not known of a call which function runs, so that it may be for anything.
type waited struct {
	objects map[string]bool
	other   bool
	open    bool
}

func (w *waited) add(by *waited) {
	maps.Copy(w.objects, by.objects)
	w.other, w.open = w.other || by.other, w.open || by.open
}

// waitedIn is what the function, or one that its calls lead to, may wait for.
func (c *Code) waitedIn(ctx context.Context, ask Ask, of named) (*waited, error) {
	waiting, err := made(ctx, c, c.waiting, "", func() (*waitsRow, error) { return c.whereWaits(ctx, ask) })
	if err != nil {
		return nil, err
	}
	below, err := c.belowOf(ctx, ask, of)
	if err != nil {
		return nil, err
	}
	out := &waited{objects: map[string]bool{}, open: !below.Callees.Complete || !waiting.all}
	for _, f := range append([]named{of}, below.Callees.Rows...) {
		out.open = out.open || f.Place != "" && f.Key == "" // code that is here, and which of the functions that wait it is is not known
		if by := waiting.in[f.key()]; by != nil {
			out.add(by)
		}
	}
	return out, nil
}

func (c *Code) belowOf(ctx context.Context, ask Ask, of named) (*belowRow, error) {
	return made(ctx, c, c.below, of.key(), func() (*belowRow, error) {
		var data struct {
			Functions list[belowRow] `json:"functions"`
		}
		if err := read(ctx, ask, "below", of.asked(), &data); err != nil {
			return nil, fmt.Errorf("what %s leads to: %w", of.Name, err)
		}
		return one(data.Functions.Rows, of, func(r *belowRow) named { return r.named })
	})
}

// waitsRow is what each function waits for in its own operations, as far as an event states it, and whether these are all.
type waitsRow struct {
	in  map[string]*waited
	all bool
}

func (c *Code) whereWaits(ctx context.Context, ask Ask) (*waitsRow, error) {
	var data struct {
		Ops list[struct {
			touch
			Events []struct {
				Kind string `json:"kind"`
			} `json:"events"`
		}] `json:"ops"`
	}
	var calls struct {
		Ops list[struct {
			Owner named `json:"owner"`
		}] `json:"ops"`
	}
	var effects, unknown []string
	for _, b := range Table() {
		switch {
		case b.List == Effects && b.Waits:
			effects = append(effects, b.Entry)
		case b.List == Operations && b.Open != "" && b.Form == model.Callees:
			unknown = append(unknown, b.Entry)
		}
	}
	if err := read(ctx, ask, "waiting", map[string]any{"effects": effects}, &data); err != nil {
		return nil, fmt.Errorf("where the application waits: %w", err)
	}
	if err := read(ctx, ask, "unresolved", map[string]any{"operations": unknown}, &calls); err != nil {
		return nil, fmt.Errorf("which calls run a function that is not known: %w", err)
	}
	all, err := c.syncObjects(ctx, ask)
	if err != nil {
		return nil, err
	}
	on := map[string][]string{} // by the operation, the objects that it acts on
	for id, t := range all {
		for _, by := range t.writers {
			on[by.ID] = append(on[by.ID], id)
		}
	}
	out := &waitsRow{in: map[string]*waited{}, all: data.Ops.Complete && calls.Ops.Complete}
	of := func(owner named) *waited {
		if out.in[owner.key()] == nil {
			out.in[owner.key()] = &waited{objects: map[string]bool{}}
		}
		return out.in[owner.key()]
	}
	for _, o := range calls.Ops.Rows {
		of(o.Owner).open = true
	}
	for _, o := range data.Ops.Rows {
		is := of(o.Owner)
		known := len(on[o.ID]) > 0 && len(o.Events) > 0
		for _, e := range o.Events {
			line, _ := Of(Events, e.Kind)
			known = known && line.Acts.Takes()
		}
		if is.other = is.other || !known; !known {
			continue
		}
		for _, id := range on[o.ID] {
			is.objects[id] = true
		}
	}
	return out, nil
}

// meanwhile is what is done from the steps that take an object on, for as long as those have it who took it.
type meanwhile struct {
	takers []named // the functions that take it
	waited         // what they wait for themselves
	calls  []named // and the functions that they call
	far    bool    // a function is left with it, and so is one that calls that and that several call: which of these have it is not followed, for that goes up to nearly all
}

func (c *Code) whileHad(ctx context.Context, ask Ask, id string) (*meanwhile, error) {
	return made(ctx, c, c.meanwhiles, id, func() (*meanwhile, error) {
		out := &meanwhile{waited: waited{objects: map[string]bool{}}}
		all, err := c.syncObjects(ctx, ask)
		if err != nil {
			return nil, err
		}
		if all[id] == nil {
			out.open = true
			return out, nil
		}
		out.open = !all[id].whole
		done, seen := map[string]bool{}, map[string]bool{}
		for _, t := range all[id].writers {
			if seen[t.Owner.key()] {
				continue
			}
			seen[t.Owner.key()] = true
			f, err := c.function(ctx, ask, t.Owner)
			if errors.Is(err, errNoFlow) {
				out.open = true
				continue
			}
			if err != nil {
				return nil, err
			}
			n := len(out.takers)
			for b, block := range f.is.Blocks {
				for i, st := range block.Steps {
					if !st.Does.Takes() || st.On == model.None || f.states[st.On].Of.ID != id {
						continue
					}
					if len(out.takers) == n {
						out.takers = append(out.takers, t.Owner)
					}
					if err := c.from(ctx, ask, f, at{b, i}, id, f.states[st.On].key, false, done, out); err != nil {
						return nil, err
					}
				}
			}
		}
		return out, nil
	})
}

// from adds what is done from the step on, and in the callers where the function is left with what was taken; caller
// says that it is one of these.
func (c *Code) from(ctx context.Context, ask Ask, f *function, from at, id, key string, caller bool, done map[string]bool, out *meanwhile) error {
	mark := fmt.Sprint(f.row.key(), from)
	if done[mark] {
		return nil
	}
	done[mark] = true
	back, err := c.givingBack(ctx, ask, f, id, key)
	if err != nil {
		return err
	}
	steps, leaves := f.until(&from, key, back)
	for _, at := range append(steps, f.apart()...) {
		st := f.is.Blocks[at.block].Steps[at.step]
		switch {
		case st.Does == model.Wait || st.Waits:
			out.other = true
		case !st.Does.Takes():
		case st.On == model.None:
			out.open = true
		case f.states[st.On].Of.Type == syncObject:
			out.objects[f.states[st.On].Of.ID] = true
		default:
			out.other = true
		}
		call := f.calls[at]
		if call == nil || st.Does != model.Enter {
			continue
		}
		out.open = out.open || !call.whole
		for i, to := range call.callees {
			if call.inside[i] && !slices.Contains(out.calls, to) {
				out.calls = append(out.calls, to)
			}
		}
	}
	if !leaves {
		return nil
	}
	callers, err := c.callersOf(ctx, ask, f.row.named)
	if err != nil {
		return err
	}
	if caller && len(callers.Callers.Rows) > 1 {
		out.far = true
		return nil
	}
	out.open = out.open || !callers.Callers.Complete
	for _, by := range callers.Callers.Rows {
		q, err := c.function(ctx, ask, by.Owner)
		if errors.Is(err, errNoFlow) {
			out.open = true
			continue
		}
		if err != nil {
			return err
		}
		at, ok := q.steps[by.ID]
		if !ok {
			out.open = true
			continue
		}
		if call := q.calls[at]; call != nil && call.begun { // who starts another actor does not have what that one has
			continue
		}
		if err := c.from(ctx, ask, q, at, id, key, true, done, out); err != nil {
			return err
		}
	}
	return nil
}

// back is what leads to a wait for an object: the functions, by their keys, that lead to a step that takes it, or one under which it
// may be waited for, and so on; and these objects, itself one of them.
type back struct {
	functions, objects map[string]bool
}

// backTo goes from the object back, for few lead to one, and one that leads anywhere leads to nearly all.
func (c *Code) backTo(ctx context.Context, ask Ask, id string) (*back, error) {
	return made(ctx, c, c.backs, id, func() (*back, error) {
		all, err := c.syncObjects(ctx, ask)
		if err != nil {
			return nil, err
		}
		out := &back{map[string]bool{}, map[string]bool{}}
		if err := c.leadingTo(ctx, ask, id, out); err != nil {
			return nil, err
		}
		for more := true; more; {
			more = false
			for _, o := range slices.Sorted(maps.Keys(all)) {
				if out.objects[o] {
					continue
				}
				if near, err := c.mayLead(ctx, ask, all[o].writers, out.functions); err != nil {
					return nil, err
				} else if !near {
					continue
				}
				had, err := c.whileHad(ctx, ask, o)
				if err != nil {
					return nil, err
				}
				if !slices.ContainsFunc(had.calls, func(f named) bool { return out.functions[f.key()] }) && !shares(had.objects, out.objects) {
					continue
				}
				if err := c.leadingTo(ctx, ask, o, out); err != nil {
					return nil, err
				}
				more = true
			}
		}
		return out, nil
	})
}

// mayLead says whether one of those who act on an object, or a caller that may be left with it, is among the functions. Where none is,
// nothing that is done under the object leads to them, and what is done there need not be read.
func (c *Code) mayLead(ctx context.Context, ask Ask, by []touch, functions map[string]bool) (bool, error) {
	type one struct {
		of     named
		caller bool
	}
	var next []one
	for _, t := range by {
		next = append(next, one{of: t.Owner})
	}
	for seen := map[string]bool{}; len(next) > 0; next = next[1:] {
		f := next[0]
		if functions[f.of.key()] {
			return true, nil
		}
		if seen[f.of.key()] {
			continue
		}
		seen[f.of.key()] = true
		callers, err := c.callersOf(ctx, ask, f.of)
		if err != nil {
			return false, err
		}
		if f.caller && len(callers.Callers.Rows) > 1 { // from does not follow these either
			for _, g := range callers.Callers.Rows {
				if functions[g.Owner.key()] {
					return true, nil
				}
			}
			continue
		}
		for _, g := range callers.Callers.Rows {
			next = append(next, one{g.Owner, true})
		}
	}
	return false, nil
}

func shares(a, b map[string]bool) bool {
	for k := range a {
		if b[k] {
			return true
		}
	}
	return false
}

// leadingTo adds the object and the functions that lead to one that takes it. The graph goes from an entry to nobody who calls it, so
// from one that takes the object its callers are asked for too.
func (c *Code) leadingTo(ctx context.Context, ask Ask, id string, out *back) error {
	out.objects[id] = true
	had, err := c.whileHad(ctx, ask, id)
	if err != nil {
		return err
	}
	for _, f := range had.takers {
		callers, err := c.callersOf(ctx, ask, f)
		if err != nil {
			return err
		}
		from := []named{f}
		for _, by := range callers.Callers.Rows {
			from = append(from, by.Owner)
		}
		for i, g := range from {
			if i > 0 && out.functions[g.key()] {
				continue
			}
			leading, err := c.leading(ctx, ask, g, true)
			if err != nil {
				return err
			}
			for key := range leading {
				if key != anyFunction {
					out.functions[key] = true
				}
			}
		}
	}
	return nil
}

// apart are the steps to which no way that is known in the function leads: what an actor has there is not known, so it may be
// whatever the function takes.
func (f *function) apart() (out []at) {
	seen := map[int]bool{0: true}
	for next := []int{0}; len(next) > 0; next = next[1:] {
		for _, w := range f.is.Blocks[next[0]].Ways {
			if w.To != model.None && !seen[w.To] {
				seen[w.To] = true
				next = append(next, w.To)
			}
		}
	}
	for b, block := range f.is.Blocks {
		for i := range block.Steps {
			if !seen[b] {
				out = append(out, at{b, i})
			}
		}
	}
	return out
}

// comesBack says of a call that is made while the object is had whether it may lead to a wait for that object, over whoever has what is
// waited for there; and where it does not, why it is not known, if it is not.
func (c *Code) comesBack(ctx context.Context, ask Ask, to named, id string) (leads bool, why because, err error) {
	back, err := c.backTo(ctx, ask, id)
	if err != nil {
		return false, because{}, err
	}
	if back.functions[to.key()] {
		return true, because{}, nil
	}
	by, err := c.waitedIn(ctx, ask, to)
	switch {
	case err != nil:
		return false, because{}, err
	case shares(by.objects, back.objects):
		return true, because{}, nil
	case by.open:
		return false, mayWait, nil
	case by.other:
		return false, waitsElse, nil
	}
	seen := maps.Clone(by.objects)
	for next := slices.Sorted(maps.Keys(by.objects)); len(next) > 0; next = next[1:] {
		had, err := c.whileHad(ctx, ask, next[0])
		if err != nil {
			return false, because{}, err
		}
		all := &waited{objects: maps.Clone(had.objects), other: had.other, open: had.open}
		for _, f := range had.calls {
			if all.open || all.other {
				break
			}
			in, err := c.waitedIn(ctx, ask, f)
			if err != nil {
				return false, because{}, err
			}
			all.add(in)
		}
		switch {
		case all.open:
			return false, waitsForOpen, nil
		case had.far:
			return false, waitsForFar, nil
		case all.other:
			return false, waitsForElse, nil
		}
		for _, o := range slices.Sorted(maps.Keys(all.objects)) {
			if !seen[o] {
				seen[o] = true
				next = append(next, o)
			}
		}
	}
	return false, because{}, nil
}
