package function

import (
	"slices"
)

// part is a function of a joined model, with where its calls lead: into[i] is the part that Calls[i] of it runs.
type part struct {
	*Function
	into []int
}

// join makes one model of the functions on the ways by which a place is called: the first part is where control begins,
// each other is entered only by the calls of parts before it, and the last has the place. Each function is in it once:
// on a run that fails at the place each stands once among the calls that have not returned, for none of them comes to
// itself. What holds in the one model holds for every such run.
//
// Between a caller and what it calls nothing is carried over but the values of the parameters: a parameter is what the
// call that led there passes. A field that both read is two values, for nothing says that it stays the same.
func join(parts []part) *Function {
	j := &joining{Function: &Function{Name: parts[0].Name, Language: parts[0].Language, Complete: true}, parts: parts,
		calls: make([][]incoming, len(parts)), at: make([]int, len(parts))}
	for i := range parts {
		j.at[i] = len(j.Blocks)
		j.add(i)
	}
	return j.Function
}

type joining struct {
	*Function
	parts []part
	calls [][]incoming // into each part
	at    []int        // the first block of each part
}

// incoming is a call that leads into a part, with the block of the joined model that ends before it.
type incoming struct {
	from  int
	place string
	sure  bool
	args  map[int]int // as Call.Args, in the joined model
}

// add adds the part i. A block of it is cut where one of its calls stands: what comes after the call has not run when
// control is in the function that is called.
func (j *joining) add(i int) {
	p := j.parts[i]
	values := j.values(i)
	cuts := make([][]Call, len(p.Blocks))
	for _, c := range p.Calls {
		cuts[c.Block] = append(cuts[c.Block], c)
	}
	first, last, next := make([]int, len(p.Blocks)), make([]int, len(p.Blocks)), len(j.Blocks)
	for b := range p.Blocks {
		slices.SortFunc(cuts[b], func(x, y Call) int { return x.At - y.At })
		first[b] = next
		last[b] = next + len(cuts[b])
		next = last[b] + 1
	}
	for _, v := range values.meets {
		j.Values[v].Block = first[j.Values[v].Block]
	}
	for b, of := range p.Blocks {
		in := make([]Way, 0, len(of.In))
		for _, w := range of.In {
			if w.When != Always {
				w.When = values.at[w.When]
			}
			switch {
			case w.From == Nowhere:
			case w.MayRaise:
				w.From = first[w.From]
			default:
				w.From = last[w.From]
			}
			in = append(in, w)
		}
		switch {
		case b == 0:
			for _, c := range j.calls[i] {
				in = append(in, Way{From: c.from, When: Always, Call: c.place, Unsure: !c.sure})
			}
		case len(in) == 0: // no way into it is known
			in = append(in, Way{From: Nowhere, When: Always})
		}
		runs, past := values.all(of.Runs), 0
		for _, c := range cuts[b] {
			j.Blocks = append(j.Blocks, Block{ID: of.ID, Of: p.Name, Place: of.Place, In: in, Runs: runs[past:c.Past]})
			in, past, of.Place = []Way{{From: len(j.Blocks) - 1, When: Always}}, c.Past, c.Place
		}
		j.Blocks = append(j.Blocks, Block{ID: of.ID, Of: p.Name, Place: of.Place, In: in, Runs: runs[past:]})
	}
	for _, f := range p.Places {
		at, past := first[f.Block], 0
		for _, c := range cuts[f.Block] {
			if c.At < f.At {
				at, past = at+1, c.Past
			}
		}
		f.Block, f.Past, f.If, f.Numbers = at, f.Past-past, values.at[f.If], values.all(f.Numbers)
		j.Places = append(j.Places, f)
	}
	for n, c := range p.Calls {
		args := map[int]int{}
		for position, v := range c.Args {
			args[position] = values.at[v]
		}
		before := slices.IndexFunc(cuts[c.Block], func(x Call) bool { return x.ID == c.ID })
		to := p.into[n]
		j.calls[to] = append(j.calls[to], incoming{from: first[c.Block] + before, place: c.Place, sure: c.Sure, args: args})
	}
}

// moved are the values of a part where they are in the joined model: at[v] is where its v is.
type moved struct {
	at    []int
	meets []int // those that meet in a block of the part, which they name by its number there
}

func (m moved) all(vs []int) []int {
	out := make([]int, 0, len(vs))
	for _, v := range vs {
		out = append(out, m.at[v])
	}
	return out
}

// values adds the values of the part i, its parameters as what its calls pass.
func (j *joining) values(i int) moved {
	p := j.parts[i]
	out := moved{at: make([]int, len(p.Values))}
	for at, v := range p.Values {
		v.Args = moved{at: out.at[:at]}.all(v.Args)
		if v.Does == Parameter && i > 0 {
			v = j.passed(i, v)
		} else if v.Does == Meet {
			out.meets = append(out.meets, len(j.Values))
		}
		out.at[at] = len(j.Values)
		j.Values = append(j.Values, v)
	}
	return out
}

// passed is the parameter p of the part i as what each of the calls passes.
func (j *joining) passed(i int, p Value) Value {
	out := Value{Does: Meet, Of: p.Of, Block: j.at[i], Name: p.Name}
	for _, c := range j.calls[i] {
		arg, ok := c.args[p.Position]
		if ok {
			arg, ok = j.as(arg, p.Of)
		}
		if !ok {
			j.Values = append(j.Values, Value{Does: Unknown, Of: p.Of, Cause: NotPassed, Name: p.Name, Source: "Param", Places: placesOf(c.place)})
			arg = len(j.Values) - 1
		}
		out.Args = append(out.Args, arg)
	}
	return out
}

// as is the value v as one of the domain, if the call passes it as what it is. To a parameter that may be anything only a
// number is passed, one of any kind that may be a number, and what is no number: a truth may count as a number or not. Nor
// does a type that the graph only names say whether a floating number is one there.
func (j *joining) as(v int, of Domain) (int, bool) {
	is := j.Values[v]
	switch {
	case of.Kind == Other:
		return v, is.Of.Kind != Truth && (is.Of.Kind != Number || of.Named == "")
	case is.Of.Same(of):
		return v, true
	case is.Does == Constant && is.Of.Kind == Whole && of.Kind == Whole && of.Holds(is.Constant):
		j.Values = append(j.Values, Value{Does: Constant, Of: of, Constant: is.Constant})
		return len(j.Values) - 1, true
	}
	return none, false
}

// along is the model where each function is entered only by the call that control came by in the answer: on that run it is
// that call that has not returned, whatever other calls control came past before.
func (f *Function) along(ways map[int]int) *Function {
	out := *f
	out.Blocks = slices.Clone(f.Blocks)
	by := map[int]int{}
	for b, block := range f.Blocks {
		if len(block.In) > 1 && block.In[0].Call != "" {
			by[b] = ways[b]
			out.Blocks[b].In = block.In[ways[b] : ways[b]+1]
		}
	}
	if len(by) == 0 {
		return f
	}
	out.Values = slices.Clone(f.Values)
	for v, of := range f.Values {
		if way, ok := by[of.Block]; ok && of.Does == Meet {
			out.Values[v].Args = of.Args[way : way+1]
		}
	}
	return &out
}

// certain is the model without the ways of which it is open whether control takes them, or whether they lead here; nil where it has none, or
// where control does not come to the block without one.
func (f *Function) certain(block int) *Function {
	out := *f
	out.Blocks = slices.Clone(f.Blocks)
	never, dropped := len(f.Values), false
	for b, is := range f.Blocks {
		if !slices.ContainsFunc(is.In, Way.open) {
			continue
		}
		dropped = true
		in := slices.Clone(is.In)
		for i, w := range in {
			if w.open() {
				in[i] = Way{From: w.From, When: never}
			}
		}
		out.Blocks[b].In = in
	}
	comes := map[int]bool{}
	for next := []int{block}; len(next) > 0; next = next[1:] {
		b := next[0]
		if comes[b] {
			continue
		}
		comes[b] = true
		in := out.Blocks[b].In
		if len(in) == 0 && dropped { // where the run begins
			out.Values = append(slices.Clone(f.Values), Value{Does: Constant, Of: truth, Constant: "true"})
			return &out
		}
		for _, w := range in {
			if w.When != never && w.From != Nowhere {
				next = append(next, w.From)
			}
		}
	}
	return nil
}

func (w Way) open() bool { return w.MayRaise || w.Unsure }
