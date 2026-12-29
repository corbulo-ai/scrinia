package function

import (
	"math/big"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// length is how many elements the object has, of one that keeps its length: one number for all who ask for it in the run. of is
// the value of the model that asks.
func (f *frame) length(object int, of model.Value) int {
	if at, known := f.lengths[object]; known {
		in := joining{Function: f.Function}
		if as, ok := in.as(at, f.lengthIn(of.Is)); ok {
			return as
		}
		return f.add(Value{Does: Length, Of: of.Is, Args: []int{object}, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)})
	}
	of.Is = f.lengthIn(of.Is)
	var out int
	is := f.Values[object]
	switch {
	case is.Does == Default || is.Does == Constant && is.Of.Kind == NoNumber && (is.Constant == "" || is.Constant == model.Nothing):
		out = f.add(Value{Does: Constant, Of: of.Is, Constant: "0"})
	case is.Does == Meet || is.Does == Choice:
		args := slices.Clone(is.Args)
		for i := range args {
			if is.Does == Meet || i > 0 {
				args[i] = f.length(args[i], of)
			}
		}
		out = f.add(Value{Does: is.Does, Of: of.Is, Block: is.Block, Args: args, Name: is.Name, Source: is.Source, ID: is.ID, Places: is.Places})
	default:
		out = f.add(Value{Does: Length, Of: of.Is, Args: []int{object}, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place)})
	}
	f.lengths[object] = out
	return out
}

// lengthIn are the numbers that a length may be which a check asks for: where that function has no operator that gives one, those
// of the others, for the check compares it with a number and no more.
func (f *frame) lengthIn(is Domain) Domain {
	if len(is.Bits) > 0 {
		return is
	}
	for _, p := range f.of.Procedures {
		for _, v := range p.Values {
			if v.Does == model.Length && v.Open == model.None && len(v.Is.Bits) > 0 {
				return v.Is
			}
		}
	}
	return is
}

// leftByLoop is the value that the variable has at the head of a loop, in whatever round. Where each round adds to it, it is
// not below the one that it had when the loop began, and where each takes away, not above.
func (f *frame) leftByLoop(v int) int {
	of := f.p.Values[v]
	out := Value{Does: Unknown, Of: of.Is, Name: of.Of.Name, Source: of.Of.Type, ID: of.Of.ID, Places: placesOf(of.Of.Place), Open: open(of.Of, model.LeftByLoop)}
	if does := f.goesOneWay(v); does != "" {
		var each []int
		for _, a := range f.into[of.Block] {
			each = append(each, f.value(of.Args[a.number]))
		}
		out.Does, out.Args = does, []int{f.meet(f.at[of.Block], each, of.Of, of.Is)}
	}
	return f.add(out)
}

// goesOneWay is AtLeast where each round of the loop adds 1 to the variable or leaves it as it is, AtMost where each takes 1 away,
// and "" where neither is so, or where the type may have no room for the next number.
func (f *frame) goesOneWay(v int) Operation {
	of := f.p.Values[v]
	out := Operation("")
	for i, a := range of.Args {
		if a == v || slices.ContainsFunc(f.into[of.Block], func(in arrival) bool { return in.number == i }) {
			continue
		}
		next := f.p.Values[a]
		by, wraps := f.adds(next, v)
		if by == "" || out != "" && by != out || wraps && !f.hasRoom(of.Block, v, by) {
			return ""
		}
		out = by
	}
	return out
}

// adds says whether the value is v and 1 more, or 1 less, and whether it may be another number for want of room.
func (f *frame) adds(next model.Value, v int) (by Operation, wraps bool) {
	if next.Is.Kind != Whole || len(next.Args) != 2 {
		return "", false
	}
	wraps = len(next.Is.Bits) > 0 && next.Overflow != Stops
	for i, one := range next.Args {
		n := f.p.Values[one]
		if next.Args[1-i] != v || n.Does != Constant {
			continue
		}
		switch {
		case next.Does == model.Add && n.Constant == "1", next.Does == model.Sub && i == 1 && n.Constant == "-1":
			return AtLeast, wraps
		case next.Does == model.Add && n.Constant == "-1", next.Does == model.Sub && i == 1 && n.Constant == "1":
			return AtMost, wraps
		}
	}
	return "", false
}

// hasRoom says whether control comes to another round of the loop only where the value v at its head is not the last of its type,
// on the side to which it goes.
func (f *frame) hasRoom(head, v int, by Operation) bool {
	back := map[int]bool{} // the blocks from which control comes to the head again
	for next := []int{head}; len(next) > 0; next = next[1:] {
		for b, block := range f.p.Blocks {
			if b != head && !back[b] && slices.ContainsFunc(block.Ways, func(w model.Way) bool { return w.To == next[0] }) {
				back[b] = true
				next = append(next, b)
			}
		}
	}
	for _, w := range f.p.Blocks[head].Ways {
		if (w.To == head || back[w.To]) && (w.When == model.None || !f.notLast(w.When, w.Is, v, by)) {
			return false
		}
	}
	return true
}

// notLast says whether v is not the last number of its type, on the side to which it goes, where the truth is so.
func (f *frame) notLast(truth int, is bool, v int, by Operation) bool {
	of := f.p.Values[truth]
	switch {
	case of.Does == model.Neither:
		return f.notLast(of.Args[0], !is, v, by)
	case of.Does == model.Both && is, of.Does == model.Either && !is:
		return slices.ContainsFunc(of.Args, func(a int) bool { return f.notLast(a, is, v, by) })
	case len(of.Args) != 2 || of.Args[0] != v && of.Args[1] != v || of.Args[0] == of.Args[1]:
		return false
	}
	does, other := of.Does, of.Args[1]
	if other == v {
		does, other = map[Operation]Operation{Lt: Gt, Le: Ge, Gt: Lt, Ge: Le}[does], of.Args[0]
	}
	if !is {
		does = map[Operation]Operation{Lt: Ge, Le: Gt, Gt: Le, Ge: Lt}[does]
	}
	if by == AtLeast && does == Lt || by == AtMost && does == Gt {
		return true
	}
	n, whole := new(big.Int).SetString(f.p.Values[other].Constant, 10)
	if !whole || f.p.Values[other].Does != Constant {
		return false
	}
	return by == AtLeast && does == Le && f.p.Values[v].Is.Holds(n.Add(n, big.NewInt(1)).String()) ||
		by == AtMost && does == Ge && f.p.Values[v].Is.Holds(n.Sub(n, big.NewInt(1)).String())
}
