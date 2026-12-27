package derive

// dominanceFrontiers returns DF per block (Cooper, Harvey, Kennedy). The entry block (block 0) is also entered from
// the call, so it is a join as soon as one block of the body leads back to it, and by the definition it is in the
// frontier of every block on the dominator path from such a predecessor up to and including itself (it does not
// strictly dominate itself): the runner of the entry goes up to the root, where every other block's stops below its
// immediate dominator.
func dominanceFrontiers(f Flow, w Charge) [][]int {
	n := len(f.Succ)
	df := make([][]int, n)
	for v := 0; v < n; v++ {
		if f.RPONum[v] < 0 || len(f.Pred[v])+entryEdges(v) < 2 {
			continue
		}
		for _, p := range f.Pred[v] {
			for r := p; r >= 0 && f.RPONum[r] >= 0 && (v == 0 || r != f.Idom[v]) && !w.Over(); r = f.Idom[r] {
				w.Add(1)
				if k := len(df[r]); k > 0 && df[r][k-1] == v {
					break // an earlier predecessor's walk passed here and went on to v's dominator
				}
				df[r] = append(df[r], v)
				if f.Idom[r] == r {
					break
				}
			}
		}
	}
	return df
}

// entryEdges is the number of edges into block v from outside the body: one into the entry block (the call), none
// into any other.
func entryEdges(v int) int {
	if v == 0 {
		return 1
	}
	return 0
}
