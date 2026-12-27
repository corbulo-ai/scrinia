package run

// Restrict keeps the units of s that roots name and every unit they depend on, transitively, in their original
// order, with dependencies renumbered; the roots run even when cached (Spec.Rerun). It is how -explain settles
// only what one unit needs.
func Restrict(s Step, roots []int) Step {
	keep := make([]bool, len(s.Units))
	var visit func(i int)
	visit = func(i int) {
		if keep[i] {
			return
		}
		keep[i] = true
		for _, d := range s.Units[i].Deps {
			visit(d)
		}
	}
	isRoot := map[int]bool{}
	for _, r := range roots {
		isRoot[r] = true
		visit(r)
	}
	index := make([]int, len(s.Units))
	out := Step{Stage: s.Stage, Memory: s.Memory}
	for i, u := range s.Units {
		if !keep[i] {
			continue
		}
		index[i] = len(out.Units)
		u.Rerun = isRoot[i]
		out.Units = append(out.Units, u)
	}
	for j := range out.Units {
		deps := make([]int, len(out.Units[j].Deps))
		for k, d := range out.Units[j].Deps {
			deps[k] = index[d]
		}
		out.Units[j].Deps = deps
	}
	return out
}
