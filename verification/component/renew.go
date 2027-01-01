package component

import "slices"

// A name that begins with a value of the function stands for what the value is now. Where control comes round to the operations
// that compute it, it may be another object from there on, and what is held by that name before has no name any more.

// renewals keeps of the steps that say so those where the value may be computed anew: control may come to the block again, and
// may come to it first without another block that computes the value.
func renewals(blocks []*run) {
	computes := map[string]map[int]bool{}
	for i, b := range blocks {
		for _, o := range b.ops {
			if o.renews != "" {
				if computes[o.renews] == nil {
					computes[o.renews] = map[int]bool{}
				}
				computes[o.renews][i] = true
			}
		}
	}
	for i, b := range blocks {
		b.ops = slices.DeleteFunc(b.ops, func(o step) bool {
			if o.renews == "" {
				return false
			}
			anew := comes(blocks, i, i, nil) && (i == 0 || comes(blocks, 0, i, computes[o.renews]))
			return !anew
		})
	}
}

// comes says whether control that leaves the block from may come to the block to, through none of the blocks but.
func comes(blocks []*run, from, to int, but map[int]bool) bool {
	if but[from] && from != to {
		return false
	}
	seen := map[int]bool{}
	for work := []int{from}; len(work) > 0; {
		b := blocks[work[len(work)-1]]
		work = work[:len(work)-1]
		for _, w := range b.out {
			if w.to == to {
				return true
			}
			if w.to >= 0 && !seen[w.to] && !but[w.to] {
				seen[w.to] = true
				work = append(work, w.to)
			}
		}
	}
	return false
}

// renewed is what is held when the value is computed anew.
func (s holding) renewed(value string) holding {
	out := holding{}
	for t := range s {
		if t.instance == value || len(t.instance) > len(value) && t.instance[:len(value)+len(field)] == value+field {
			t.instance = unclear
		}
		out[t] = true
	}
	return out
}
