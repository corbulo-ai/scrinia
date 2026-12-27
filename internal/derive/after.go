package derive

// afterIndex answers whether a block is reachable after another (from its successors) over one body's block graph,
// without a walk of every block after each question: the strongly connected components (components) settle most
// questions by their numbers alone — a block reaches only its own component or lower-numbered ones, and every
// block of a cyclic component reaches every other — and the rest take a walk confined to the components between
// the two blocks, stopping at the first block sought. Across a body's closures the cost is then the blocks each
// question's region holds, not every block once per closure.
type afterIndex struct {
	succ   [][]int
	comp   []int
	cyclic []bool // per component: a cycle runs through it (several blocks, or a block that is its own successor)
	w      Charge
	// seen and want are the walk's marks, current when equal to stamp: no clearing per question
	seen, want []uint32
	stamp      uint32
	stack      []int
}

// newAfterIndex is the index over succ of the blocks reachable (rpoNum ≥ 0).
func newAfterIndex(succ [][]int, rpoNum []int, w Charge) *afterIndex {
	var roots []int
	for v, r := range rpoNum {
		if r >= 0 {
			roots = append(roots, v)
		}
	}
	comp := components(succ, roots, w)
	n := 0
	for _, c := range comp {
		n = max(n, c+1)
	}
	size := make([]int, n)
	cyclic := make([]bool, n)
	for v, c := range comp {
		if c < 0 {
			continue
		}
		size[c]++
		for _, u := range succ[v] {
			if u == v {
				cyclic[c] = true
			}
		}
	}
	for c, s := range size {
		if s > 1 {
			cyclic[c] = true
		}
	}
	w.Add(len(succ))
	return &afterIndex{succ: succ, comp: comp, cyclic: cyclic, w: w, seen: make([]uint32, len(succ)), want: make([]uint32, len(succ))}
}

// reachesAny reports whether a block of blocks is reachable from v's successors (v itself only through a cycle).
func (x *afterIndex) reachesAny(v int, blocks []int) bool {
	cv := x.comp[v]
	lowest := -1 // the lowest component of a block that only a walk can decide
	for _, d := range blocks {
		x.w.Add(1)
		switch cd := x.comp[d]; {
		case cd < 0 || cd > cv:
			// unreachable, or of a component v's cannot reach
		case cd == cv:
			if x.cyclic[cv] {
				return true
			}
		default:
			if lowest < 0 || cd < lowest {
				lowest = cd
			}
		}
	}
	if lowest < 0 {
		return false
	}
	x.stamp++
	if x.stamp == 0 { // wrapped: the old marks would read as current
		clear(x.seen)
		clear(x.want)
		x.stamp = 1
	}
	for _, d := range blocks {
		if c := x.comp[d]; c >= lowest && c < cv {
			x.want[d] = x.stamp
		}
	}
	x.stack = append(x.stack[:0], x.succ[v]...)
	for len(x.stack) > 0 {
		u := x.stack[len(x.stack)-1]
		x.stack = x.stack[:len(x.stack)-1]
		if x.seen[u] == x.stamp || x.comp[u] < lowest {
			continue // a path through a lower component never comes back up to a sought one
		}
		if x.want[u] == x.stamp {
			return true
		}
		x.seen[u] = x.stamp
		x.w.Add(1 + len(x.succ[u]))
		x.stack = append(x.stack, x.succ[u]...)
	}
	return false
}
