package bindings

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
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
	return made(ctx, c, c.belows, fmt.Sprint(of.key(), " ", tests), func(ctx context.Context) (*below, error) {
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
						if gives, _, _, err := c.givesOne(ctx, o.Callee, o.Gaps); err != nil {
							return err
						} else if !gives {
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
// all that take nothing for a value that is called with nothing, it is not known what runs, and what those come to says nothing. Nor
// is it where the one name is that of a method of the application's own that has no body: an interface's that nothing implements (none).
// Where types of a library alone do, one of these runs: by is the method with their names.
func (c *chain) givesOne(ctx context.Context, callees []named, gaps []gap) (gives bool, none, by string, err error) {
	if len(callees) > 0 {
		for _, f := range callees {
			if f.Place != "" {
				return true, "", "", nil
			}
		}
		var is *declaredType
		for _, f := range callees {
			if !chosen(f.Name, gaps) {
				return true, "", "", nil // what a compiler makes, such as the values of an enum: no other runs
			}
			if is, err = c.code.declared(ctx, c.ask, typeOf(f.Name)); err != nil || !is.ours {
				return true, "", "", err
			}
			if len(is.outside) > 0 {
				return true, "", running(f.Name, is.outside), nil
			}
		}
		return false, is.unknown(callees[len(callees)-1].Name), "", nil
	}
	for _, g := range gaps {
		if g.Candidates == nil {
			continue
		}
		for _, f := range g.Candidates.Rows {
			if f.Function == nil || f.Function.Place != "" {
				return false, "", "", nil
			}
			method := strings.TrimPrefix(f.Name, dispatches)
			is, err := c.code.declared(ctx, c.ask, typeOf(method))
			if err != nil {
				return false, "", "", err
			}
			if is.ours && len(is.outside) == 0 {
				return false, is.unknown(method), "", nil
			}
			if is.ours {
				by = running(method, is.outside)
			}
			gives = true
		}
	}
	return gives, "", by, nil
}

// dispatches stands before the name of a method where it is that of whatever has it, chosen when the call runs.
const dispatches = "node "

// chosen says whether the gaps of a call have the method as one that is chosen when it runs.
func chosen(method string, gaps []gap) bool {
	for _, g := range gaps {
		if g.Candidates == nil {
			continue
		}
		for _, f := range g.Candidates.Rows {
			if f.Name == dispatches+method {
				return true
			}
		}
	}
	return false
}

// typeOf is the name of the type whose method has that name; "" where it is none's.
func typeOf(method string) string {
	method, _, _ = strings.Cut(method, "(")
	return method[:max(strings.LastIndex(method, "."), 0)]
}

// declaredType is a type by its name: whether it is one of the application's, and the types of libraries that have its methods.
type declaredType struct {
	ours    bool
	outside []string
	inside  []string // the application's own that have its methods
}

// running is the method with the types that have it, the first of them where they are many.
func running(method string, types []string) string {
	const most = 3
	if n := len(types) - most; n > 0 {
		types = append(slices.Clone(types[:most]), fmt.Sprint(n, " more"))
	}
	return method + " (" + strings.Join(types, ", ") + ")"
}

// unknown says why it is not known what runs where the method is called: nothing has it, or what has it is not given for the call,
// such as a type that only tests make.
func (d *declaredType) unknown(method string) string {
	if len(d.inside) == 0 {
		return "nothing in the graph implements it, so what runs there is not known: " + method
	}
	return "the graph has types that implement it and gives none for the call, so what runs there is not known: " + running(method, d.inside)
}

// declared is what the graph has of the type of that name.
func (c *Code) declared(ctx context.Context, ask Ask, name string) (*declaredType, error) {
	if name == "" {
		return &declaredType{}, nil
	}
	return made(ctx, c, c.declares, name, func(ctx context.Context) (*declaredType, error) {
		var data struct {
			Types list[struct {
				object
				Subtypes list[object] `json:"subtypes"`
			}] `json:"types"`
		}
		if err := read(ctx, ask, "declared", map[string]string{"name": name}, &data); err != nil {
			return nil, fmt.Errorf("where %s is declared: %w", name, err)
		}
		out := &declaredType{}
		for _, t := range data.Types.Rows {
			if t.Name != name || t.Place == "" {
				continue
			}
			out.ours = true
			for _, by := range t.Subtypes.Rows {
				if by.Place == "" {
					out.outside = append(out.outside, by.Name)
				} else {
					out.inside = append(out.inside, by.Name)
				}
			}
		}
		slices.Sort(out.outside)
		slices.Sort(out.inside)
		out.outside, out.inside = slices.Compact(out.outside), slices.Compact(out.inside)
		return out, nil
	})
}

// oneOf is a call that runs one of several functions, or one that is not known.
type oneOf struct {
	may  []named // those of the ones that it may run which come to what the rule names, or may
	any  bool    // it may run others that do
	name string  // what a library calls it that is all that is known of it, else ""
	none string  // why it is not known what a method of the application's own runs, else "" (unknown)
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
		is := &oneOf{may: may}
		if !call.whole {
			gives, none, by, err := c.givesOne(ctx, call.callees, gaps[call.of.ID])
			if err != nil {
				return err
			}
			is.any, is.none, is.name = !gives, none, by
		}
		if is.name != "" {
			p.oneOf[at] = is
			continue
		}
		for _, g := range gaps[call.of.ID] {
			if len(call.callees) == 0 && g.Candidates != nil && len(g.Candidates.Rows) > 0 {
				is.name = g.Candidates.Rows[0].Name
			}
		}
		if len(call.callees) > 0 && !slices.ContainsFunc(call.callees, func(f named) bool { return f.Place != "" }) {
			is.name = call.callees[0].Name // no function of the application, and others may run: a method that has no body, a library's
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
