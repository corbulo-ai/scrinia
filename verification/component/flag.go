package component

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

func (k facts) all() map[int]bool {
	out := map[int]bool{}
	for _, one := range strings.Fields(string(k)) {
		number, truth, _ := strings.Cut(one, "=")
		if flag, err := strconv.Atoi(number); err == nil {
			out[flag] = truth == "true"
		}
	}
	return out
}

func factsOf(all map[int]bool) facts {
	var b strings.Builder
	for _, flag := range slices.Sorted(maps.Keys(all)) {
		b.WriteString(strconv.Itoa(flag) + "=" + strconv.FormatBool(all[flag]) + " ")
	}
	return facts(b.String())
}

func (k facts) of(flag int) (truth, known bool) {
	truth, known = k.all()[flag]
	return truth, known
}

func (k facts) with(flag int, truth bool) facts {
	all := k.all()
	all[flag] = truth
	return factsOf(all)
}

func (k facts) only(flags map[int]bool) facts {
	if k == "" {
		return k
	}
	all := k.all()
	maps.DeleteFunc(all, func(flag int, _ bool) bool { return !flags[flag] })
	return factsOf(all)
}

// flags are the variables of a function that nothing but the literals true and false is assigned to.
type flags struct {
	given  map[string]need // by the operation that assigns
	tested map[string]int  // by the operation that is tested
}

// assignments are the operations that assign the literals true and false to a variable: the name of it and the truth, by the
// literal.
type assignment struct {
	by, name string
	truth    bool
}

func (a *function) assignments() map[string]assignment {
	truths := map[string]bool{}
	out := map[string]assignment{}
	for _, b := range a.Flow.Blocks.Rows {
		for _, o := range b.Ops {
			switch o.Op {
			case "Literal":
				if t := text(o.Literal); strings.EqualFold(t, "true") || strings.EqualFold(t, "false") {
					truths[o.ID] = strings.EqualFold(t, "true")
				}
			case "Define", "Assign":
				for _, of := range o.Operands {
					if truth, ok := truths[of.Op.ID]; ok {
						out[of.Op.ID] = assignment{by: o.ID, name: text(o.Local), truth: truth}
					}
				}
			}
		}
	}
	return out
}

// mayHaveFlags says whether a variable is tested whose name a literal truth is assigned to: only then is it worth
// asking where the value has its value from.
func (a *function) mayHaveFlags() bool {
	if a.Flow == nil {
		return false
	}
	names := map[string]bool{}
	for _, as := range a.assignments() {
		names[as.name] = true
	}
	tested := map[string]bool{}
	for _, e := range a.Flow.Edges.Rows {
		maps.Copy(tested, e.Condition.truths(true))
		maps.Copy(tested, e.Condition.truths(false))
	}
	for _, b := range a.Flow.Blocks.Rows {
		for _, o := range b.Ops {
			if _, is := tested[o.ID]; is && o.Local != nil && names[*o.Local] {
				return true
			}
		}
	}
	return false
}

// flags finds them. Which assignments one variable has its value from is the graph's answer: two variables may have one name.
func (a *function) flags() flags {
	out := flags{given: map[string]need{}, tested: map[string]int{}}
	if len(a.valuesOf) == 0 {
		return out
	}
	assigned := a.assignments()
	number := map[string]int{} // of the flag, by the literal
	for _, b := range a.Flow.Blocks.Rows {
		for _, o := range b.Ops {
			literals := a.valuesOf[o.ID]
			if len(literals) == 0 || o.Local == nil || slices.ContainsFunc(literals, func(l string) bool { return assigned[l].by == "" || assigned[l].name != *o.Local }) {
				continue
			}
			flag := len(number) + 1
			for _, l := range literals { // another test of the same variable
				if n, ok := number[l]; ok {
					flag = min(flag, n)
				}
			}
			for _, l := range literals {
				if n, ok := number[l]; ok && n != flag {
					for other, m := range number {
						if m == n {
							number[other] = flag
						}
					}
					for other, m := range out.tested {
						if m == n {
							out.tested[other] = flag
						}
					}
				}
				number[l] = flag
			}
			out.tested[o.ID] = flag
		}
	}
	for l, flag := range number {
		out.given[assigned[l].by] = need{flag: flag, truth: assigned[l].truth}
	}
	return out
}

// readsOf finds at each block the flags whose truth there decides a way from it on.
func readsOf(blocks []*run) {
	for _, b := range blocks {
		b.reads = map[int]bool{}
	}
	for changed := true; changed; {
		changed = false
		for i := len(blocks) - 1; i >= 0; i-- {
			b := blocks[i]
			reads := map[int]bool{}
			for _, w := range b.out {
				if !w.middle && w.to >= 0 {
					maps.Copy(reads, blocks[w.to].reads)
				}
				for _, n := range w.needs {
					reads[n.flag] = true
				}
			}
			for _, o := range b.ops {
				if o.flag != 0 {
					delete(reads, o.flag)
				}
			}
			for _, w := range b.out {
				if w.middle && w.to >= 0 { // it may leave before the block assigns
					maps.Copy(reads, blocks[w.to].reads)
				}
			}
			if len(reads) > len(b.reads) {
				b.reads = reads
				changed = true
			}
		}
	}
}
