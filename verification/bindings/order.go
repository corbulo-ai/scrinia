package bindings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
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
	waiting, err := made(ctx, c, c.waiting, "", func(ctx context.Context) (*waitsRow, error) { return c.whereWaits(ctx, ask) })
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
	return made(ctx, c, c.below, of.key(), func(ctx context.Context) (*belowRow, error) {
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
	return made(ctx, c, c.meanwhiles, id, func(ctx context.Context) (*meanwhile, error) {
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

// backTo goes from the object back, for few lead to one, and one that leads anywhere leads to nearly all. It is done in rounds: what a
// round needs of the code is asked side by side, and what it finds is taken up one after the other. A round only adds, so what is there
// when one adds nothing is the same in whatever order they are looked at.
func (c *Code) backTo(ctx context.Context, many *many, ask Ask, id string) (*back, error) {
	return made(ctx, c, c.backs, id, func(ctx context.Context) (*back, error) {
		all, err := c.syncObjects(ctx, ask)
		if err != nil {
			return nil, err
		}
		out := &back{map[string]bool{}, map[string]bool{}}
		if err := c.leadingTo(ctx, many, ask, []string{id}, out); err != nil {
			return nil, err
		}
		for more := true; more; {
			rest := slices.DeleteFunc(slices.Sorted(maps.Keys(all)), func(o string) bool { return out.objects[o] })
			may, err := together(ctx, many, "who acts on a lock", unitsOf(rest), func(ctx context.Context, ask Ask, i int) (bool, error) {
				return c.mayLead(ctx, ask, all[rest[i]].writers, out.functions)
			})
			if err != nil {
				return nil, err
			}
			var near []string
			for i, o := range rest {
				if may[i] {
					near = append(near, o)
				}
			}
			if err := c.aheadOf(ctx, many, near, all); err != nil {
				return nil, err
			}
			var led []string
			for _, o := range near {
				had, err := c.whileHad(ctx, ask, o)
				if err != nil {
					return nil, err
				}
				if slices.ContainsFunc(had.calls, func(f named) bool { return out.functions[f.key()] }) || shares(had.objects, out.objects) {
					led = append(led, o)
				}
			}
			more = len(led) > 0
			c.mu.Lock()
			for _, o := range led { // whatever leads to a wait for that one leads to one for this
				if known := c.ledBack[o]; known != nil && !out.objects[o] {
					maps.Copy(out.functions, known.functions)
					maps.Copy(out.objects, known.objects)
					restsOnOthers(ctx, c.backs[o].rests.all())
				}
			}
			c.mu.Unlock()
			led = slices.DeleteFunc(led, func(o string) bool { return out.objects[o] })
			if err := c.leadingTo(ctx, many, ask, led, out); err != nil {
				return nil, err
			}
		}
		c.mu.Lock()
		c.ledBack[id] = out
		c.mu.Unlock()
		return out, nil
	})
}

// aheadOf asks for what is done while each of the objects is had, before it is needed: first for the functions that act on them, which are most
// of it and shared among them, then for the rest.
func (c *Code) aheadOf(ctx context.Context, many *many, objects []string, all map[string]*touchers) error {
	var by []named
	seen := map[string]bool{}
	for _, o := range objects {
		c.mu.Lock()
		known := c.meanwhiles[o] != nil
		c.mu.Unlock()
		if known {
			continue
		}
		for _, t := range all[o].writers {
			if !seen[t.Owner.key()] {
				seen[t.Owner.key()] = true
				by = append(by, t.Owner)
			}
		}
	}
	if err := many.each(aheadOfNeed(ctx), "functions that act on a lock", by, func(ctx context.Context, ask Ask, f named) error {
		_, err := c.function(ctx, ask, f)
		return err
	}); err != nil {
		return err
	}
	_, err := together(aheadOfNeed(ctx), many, "what is done while a lock is had", unitsOf(objects), func(ctx context.Context, ask Ask, i int) (bool, error) {
		_, err := c.whileHad(ctx, ask, objects[i])
		return err == nil, ctx.Err() // what is wrong with one is said where it is needed
	})
	return err
}

func unitsOf(names []string) []capacity.Unit {
	units := make([]capacity.Unit, len(names))
	for i, name := range names {
		units[i].Name = name
	}
	return units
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

// leadingTo adds the objects and the functions that lead to one that takes one of them. The graph goes from an entry to nobody who calls it, so
// from one that takes an object its callers are asked for too. Whoever leads to a function that is there already is there too.
func (c *Code) leadingTo(ctx context.Context, many *many, ask Ask, objects []string, out *back) error {
	var from []named
	seen := map[string]bool{}
	add := func(f named) {
		if key := f.key(); !seen[key] && !out.functions[key] {
			seen[key] = true
			from = append(from, f)
		}
	}
	var takers []named
	for _, id := range objects {
		out.objects[id] = true
		had, err := c.whileHad(ctx, ask, id)
		if err != nil {
			return err
		}
		takers = append(takers, had.takers...)
	}
	if err := many.each(aheadOfNeed(ctx), "callers of those who take a lock", slices.Clone(takers), func(ctx context.Context, ask Ask, f named) error {
		_, err := c.callersOf(ctx, ask, f)
		return err
	}); err != nil {
		return err
	}
	for _, f := range takers {
		callers, err := c.callersOf(ctx, ask, f)
		if err != nil {
			return err
		}
		add(f)
		for _, by := range callers.Callers.Rows {
			add(by.Owner)
		}
	}
	all, err := c.leadingToAny(ctx, ask, from)
	if err != nil {
		return err
	}
	delete(all, anyFunction)
	maps.Copy(out.functions, all)
	return nil
}

// leadingToAny are the functions, by their keys, that lead to one of these by their calls, and these: leading of all of them in one
// question, for what leads to one of many leads mostly to the others too. anyFunction is among them where these are not all.
func (c *Code) leadingToAny(ctx context.Context, ask Ask, of []named) (map[string]bool, error) {
	out := map[string]bool{}
	if len(of) == 0 {
		return out, nil
	}
	var keys []string
	for _, f := range of {
		if f.Key == "" { // code that is here and that nothing tells from another of its name, or a library's
			return c.leadingToEach(ctx, ask, of)
		}
		keys = append(keys, f.Key)
	}
	var data struct {
		Functions list[struct {
			named
			Kind string `json:"kind"`
		}] `json:"functions"`
	}
	if err := read(ctx, ask, "leadingToAny", map[string]any{"keys": keys}, &data); err != nil {
		return nil, fmt.Errorf("what leads to %d functions: %w", len(of), err)
	}
	all := data.Functions.Complete
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, f := range data.Functions.Rows {
		out[f.key()], c.names[f.key()] = true, f.named
		if ofObject(f.Kind) {
			c.ofObject[f.key()] = true
		}
		all = all && (f.Key != "" || f.Place == "")
	}
	out[anyFunction] = !all
	return out, nil
}

// leadingToEach is leadingToAny with a question for each.
func (c *Code) leadingToEach(ctx context.Context, ask Ask, of []named) (map[string]bool, error) {
	out := map[string]bool{}
	for _, f := range of {
		leading, err := c.leading(ctx, ask, f, true)
		if err != nil {
			return nil, err
		}
		unsure := out[anyFunction] || leading[anyFunction]
		maps.Copy(out, leading)
		out[anyFunction] = unsure
	}
	return out, nil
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
func (c *Code) comesBack(ctx context.Context, many *many, ask Ask, to named, id string) (leads bool, why because, err error) {
	back, err := c.backTo(ctx, many, ask, id)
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
		if !all.open && !all.other {
			if err := many.each(aheadOfNeed(ctx), "what may be waited for while a lock is had", had.calls, func(ctx context.Context, ask Ask, f named) error {
				_, err := c.waitedIn(ctx, ask, f)
				return err
			}); err != nil {
				return false, because{}, err
			}
		}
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
