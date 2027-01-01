package bindings

import (
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// callback is a function that a call hands over to be run, and when it is.
type callback struct {
	When     string `json:"when"`
	Function named  `json:"function"`
}

// later takes from the functions that a call may run those that are only handed over with it: they run when it has returned, if they
// do.
func (t *target) later(place string) error {
	for _, c := range t.Callbacks {
		line, ok := Of(Callbacks, c.When)
		if !ok && c.When != "" {
			return unknownWord(Callbacks, c.When, place)
		}
		if line.Acts == model.Start {
			t.hands = append(t.hands, c.Function)
			t.Callee = slices.DeleteFunc(slices.Clone(t.Callee), func(n named) bool { return n.key() == c.Function.key() })
		}
	}
	return nil
}

// begins gives the call that handed over what this one makes another actor run: this one itself, or the one that made the object that
// it is called on. nil: it makes nobody run anything, or that is not known.
func (b *builder) begins(o *placed) *placed {
	if !slices.ContainsFunc(o.Events, func(e event) bool { line, _ := Of(Events, e.Kind); return line.Acts == model.Start }) {
		return nil
	}
	if len(o.hands) > 0 {
		return o
	}
	on := b.ops[o.operand(receiver)]
	if on == nil {
		return nil
	}
	started := b.value(on)
	var by *placed
	for _, ops := range b.blocks {
		for _, made := range ops {
			if len(made.hands) == 0 {
				continue
			}
			is := b.value(made)
			if to := b.ops[made.operand(receiver)]; to != nil && b.value(to) == started || is == started {
				if by != nil { // one or the other
					return nil
				}
				by = made
			}
		}
	}
	return by
}

// boundTo is the object that the function works on that the call hands over, where it is a method of one; else nil.
func (b *builder) boundTo(o *placed) *placed {
	for _, a := range o.Arguments {
		if f := b.ops[a.Op.id()]; f != nil && b.functions[f.ID] != nil {
			return b.ops[f.operand(bound)]
		}
	}
	return nil
}

// startOf is the step that makes another actor run the function that the call hands over.
func (p *part) startOf(call string, of *part) (at, int, bool) {
	by := p.operations()[call]
	if by == nil || !slices.ContainsFunc(by.hands, func(n named) bool { return n.key() == of.row.key() }) {
		return at{}, 0, false
	}
	for _, where := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		c := p.calls[where]
		if i := slices.IndexFunc(c.callees, func(n named) bool { return n.key() == of.row.key() }); i >= 0 && c.begun {
			return where, i, true
		}
	}
	return at{}, 0, false
}
