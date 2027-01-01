package bindings

import (
	"context"
	"fmt"
	"maps"
	"slices"
)

// below is a function with all that its calls lead to, and what each of these runs and makes a value.
type below struct {
	runsRow
	Callees struct {
		Gaps []gap     `json:"gaps"`
		Rows []runsRow `json:"rows"`
	} `json:"transitiveCallees"`
}

type runsRow struct {
	named
	Ops list[belowOp] `json:"ops"`
}

type belowOp struct {
	ID     string  `json:"id"` // of the function itself
	Whole  bool    `json:"calleeComplete"`
	Callee []named `json:"callee"`
	Gaps   []gap   `json:"calleeGaps"`
}

// holding is what is below the function. The graph follows the calls, so it is one question for each function that something starts from.
func (c *Code) holding(ctx context.Context, ask Ask, of named, tests bool) (*below, error) {
	return made(ctx, c, c.belows, fmt.Sprint(of.key(), " ", tests), func() (*below, error) {
		var data struct {
			Functions list[below] `json:"functions"`
		}
		if err := read(ctx, ask, "holding", of.with(tests), &data); err != nil {
			return nil, fmt.Errorf("what is below %s: %w", of.Name, err)
		}
		return one(data.Functions.Rows, of, func(r *below) named { return r.named })
	})
}

// reaching is what a function runs, or makes a value: whoever is handed that may run it, a library too.
type reaching struct {
	to     []string // by their keys
	silent bool     // it has a call of which nothing is known that it runs, or it is not known what it does
}

// looksBelow finds which functions below these come to what the rule names, and of which that is not known: one answer for each function, the
// same wherever it is called. What is above the row's function is not looked at but where the chain goes there: what a rule names may be called in half of the
// application.
func (c *chain) looksBelow(ctx context.Context, of ...named) error {
	m := c.mark
	for next := of; len(next) > 0; {
		next = slices.DeleteFunc(slices.Clone(next), func(f named) bool { return m.below[f.key()] != nil || f.Place == "" })
		err := c.many.each(ctx, "what is below the functions of a rule", next, func(ctx context.Context, ask Ask, f named) error {
			_, err := c.code.holding(ctx, ask, f, m.tested)
			return err
		})
		if err != nil {
			return err
		}
		var more []named
		for _, f := range next {
			is, err := c.code.holding(ctx, c.ask, f, m.tested)
			if err != nil {
				return err
			}
			if slices.ContainsFunc(is.Callees.Gaps, func(g gap) bool { line, _ := Of(Gaps, g.Kind); return !line.Itself }) && !slices.Contains(m.rests, partsUnread) {
				m.rests = append(m.rests, partsUnread)
			}
			for _, row := range append([]runsRow{is.runsRow}, is.Callees.Rows...) {
				if m.below[row.key()] == nil {
					r := &reaching{silent: row.Place != "" && !row.Ops.Complete}
					m.below[row.key()] = r
					for _, o := range row.Ops.Rows {
						for _, f := range o.Callee {
							r.to, more = append(r.to, f.key()), append(more, f)
						}
						if o.Whole {
							continue
						}
						if !givesOne(o.Callee, o.Gaps) {
							r.silent = true
						} else if !slices.Contains(m.rests, oneGiven) {
							m.rests = append(m.rests, oneGiven)
						}
					}
				}
			}
		}
		next = more
	}
	c.settles()
	return nil
}

// settles goes back from what comes to the names of the rule, and from what is not known, to all that lead there.
func (c *chain) settles() {
	m, leads := c.mark, c.leading[c.mark.key]
	by := map[string][]string{}
	for key, r := range m.below {
		for _, f := range r.to {
			by[f] = append(by[f], key)
		}
		if r.silent {
			m.unsure[key] = true
		}
	}
	back := func(is map[string]bool, also []string) {
		seen := map[string]bool{}
		for next := append(slices.Collect(maps.Keys(is)), also...); len(next) > 0; next = next[1:] {
			if !seen[next[0]] {
				seen[next[0]] = true
				next = append(next, by[next[0]]...)
				for _, key := range by[next[0]] {
					is[key] = true
				}
			}
		}
	}
	back(leads, slices.Collect(maps.Keys(m.called)))
	back(m.unsure, nil)
}

// givesOne says of a call of which the graph does not know all that it runs whether it gives what it runs: functions that it names for it, or
// some of a library alone. That is then taken for all (oneGiven). Where it has only functions of the application that would fit, such as
// all that take nothing for a value that is called with nothing, it is not known what runs, and what those come to says nothing.
func givesOne(callees []named, gaps []gap) bool {
	if len(callees) > 0 {
		return true
	}
	gives := false
	for _, g := range gaps {
		if g.Candidates == nil {
			continue
		}
		for _, f := range g.Candidates.Rows {
			if f.Function == nil || f.Function.Place != "" {
				return false
			}
			gives = true
		}
	}
	return gives
}

// oneOf is a call that runs one of several functions, or one that is not known.
type oneOf struct {
	may  []named // those of the ones that it may run which come to what the rule names, or may
	any  bool    // it may run others that do
	name string  // what a library calls it that is all that is known of it, else ""
}

// calledOneOf finds the calls of the function that run one of several, or what is not known.
func (c *chain) calledOneOf(ctx context.Context, p *part) error {
	p.oneOf = map[at]*oneOf{}
	own, err := c.code.holding(ctx, c.ask, p.row.named, c.mark.tested)
	if err != nil {
		return err
	}
	gaps := make(map[string][]gap, len(own.Ops.Rows)) // with what may run there, which the rest of the function is not asked with
	for _, o := range own.Ops.Rows {
		gaps[o.ID] = o.Gaps
	}
	for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		call := p.calls[at]
		if call.whole && len(call.callees) == 1 {
			continue
		}
		may, err := c.mayCome(ctx, call.callees)
		if err != nil {
			return err
		}
		is := &oneOf{may: may, any: !call.whole && !givesOne(call.callees, gaps[call.of.ID])}
		for _, g := range gaps[call.of.ID] {
			if len(call.callees) == 0 && g.Candidates != nil && len(g.Candidates.Rows) > 0 {
				is.name = g.Candidates.Rows[0].Name
			}
		}
		p.oneOf[at] = is
	}
	return nil
}

// mayCome are those of the functions that come to what the rule names, or of which it is not known whether they do.
func (c *chain) mayCome(ctx context.Context, of []named) (may []named, err error) {
	if err := c.looksBelow(ctx, of...); err != nil {
		return nil, err
	}
	for _, f := range of {
		if c.mayDo(f) && !slices.ContainsFunc(may, func(had named) bool { return had.key() == f.key() }) {
			may = append(may, f)
		}
	}
	return may, nil
}
