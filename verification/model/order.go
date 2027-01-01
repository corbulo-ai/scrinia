package model

import "slices"

// Order is the order of a function's blocks: which has always run before which, and what each loop holds. A loop is
// found from the ways themselves, whatever kind the graph gives them. A block has two nodes, its start and its end:
// a way that a failure takes leaves from the start, so that nothing in the block is taken to have run before it.
type Order struct {
	Ways [][]Into // into each block, the ways back to a loop's head apart
	Back [][]Into // the ways back to each block, a loop's head
	// Tangled is a block that is entered into a loop beside its head; None: none is.
	Tangled int
	rank    []int // of a node, in an order in which a node comes before all it leads to but by a way back
	above   []int // of a node, the nearest one that has always run before it; the root's is itself
}

// Into is a way of the graph into a block: From is a block, or None where it is not known what comes before, Edge the row of
// the flow's edges, and Raises says that a failure takes it.
type Into struct {
	From, Edge int
	Raises     bool
}

// StartOf is the node of a block's start.
func StartOf(b int) int { return b + b }

// EndOf is the node of its end.
func EndOf(b int) int { return b + b + 1 }

func (w Into) node(root int) int {
	switch {
	case w.From == None:
		return root
	case w.Raises:
		return StartOf(w.From)
	}
	return EndOf(w.From)
}

// Ordered orders blocks by the ways into each; block 0 is the entry. A block that nothing leads to is entered from None.
func Ordered(in [][]Into) *Order {
	root := StartOf(len(in))
	o := &Order{Ways: make([][]Into, len(in)), Back: make([][]Into, len(in)), Tangled: None}
	in = slices.Clone(in)
	var after []int
	for {
		after = leadsTo(in, root)
		reached := make([]bool, root+1)
		for _, n := range after {
			reached[n] = true
		}
		lost := 0
		for lost < len(in) && reached[StartOf(lost)] {
			lost++
		}
		if lost == len(in) {
			break
		}
		in[lost] = append(slices.Clone(in[lost]), Into{From: None, Edge: None})
	}
	slices.Reverse(after)
	o.rank = make([]int, root+1)
	for i, n := range after {
		o.rank[n] = i
	}
	o.dominate(in, after, root)
	for b, ws := range in {
		for _, w := range ws {
			if from := w.node(root); o.rank[StartOf(b)] > o.rank[from] {
				o.Ways[b] = append(o.Ways[b], w)
				continue
			} else if !o.Before(StartOf(b), from) {
				o.Tangled = b
			}
			o.Back[b] = append(o.Back[b], w)
		}
	}
	return o
}

// leadsTo are the nodes the root leads to, each after all it leads to but by a way back.
func leadsTo(in [][]Into, root int) []int {
	next := make([][]int, root+1)
	next[root] = []int{StartOf(0)}
	for b, ws := range in {
		next[StartOf(b)] = append(next[StartOf(b)], EndOf(b))
		for _, w := range ws {
			next[w.node(root)] = append(next[w.node(root)], StartOf(b))
		}
	}
	var out []int
	seen := make([]bool, root+1)
	type visit struct{ node, next int }
	stack := []visit{{node: root}}
	seen[root] = true
	for len(stack) > 0 {
		v := &stack[len(stack)-1]
		if v.next == len(next[v.node]) {
			out = append(out, v.node)
			stack = stack[:len(stack)-1]
			continue
		}
		n := next[v.node][v.next]
		v.next++
		if !seen[n] {
			seen[n] = true
			stack = append(stack, visit{node: n})
		}
	}
	return out
}

// dominate fills above, by the nodes in the order of rank.
func (o *Order) dominate(in [][]Into, nodes []int, root int) {
	o.above = make([]int, root+1)
	for n := range o.above {
		o.above[n] = -1
	}
	o.above[root] = root
	meet := func(a, b int) int {
		for a != b {
			for o.rank[a] > o.rank[b] {
				a = o.above[a]
			}
			for o.rank[b] > o.rank[a] {
				b = o.above[b]
			}
		}
		return a
	}
	for changed := true; changed; {
		changed = false
		for _, n := range nodes[1:] {
			b := n / 2
			var before []int
			switch {
			case n == EndOf(b):
				before = []int{StartOf(b)}
			case b == 0:
				before = []int{root}
			}
			if n == StartOf(b) {
				for _, w := range in[b] {
					before = append(before, w.node(root))
				}
			}
			above := -1
			for _, p := range before {
				switch {
				case o.above[p] < 0:
				case above < 0:
					above = p
				default:
					above = meet(above, p)
				}
			}
			if o.above[n] != above {
				o.above[n], changed = above, true
			}
		}
	}
}

// Sequence are the blocks in an order in which each comes before all that it leads to but by a way back.
func (o *Order) Sequence() []int {
	out := make([]int, len(o.Ways))
	for b := range out {
		out[b] = b
	}
	slices.SortFunc(out, func(a, b int) int { return o.rank[StartOf(a)] - o.rank[StartOf(b)] })
	return out
}

// Before says whether node a has always run when control is at node b.
func (o *Order) Before(a, b int) bool {
	for o.rank[b] > o.rank[a] {
		b = o.above[b]
	}
	return a == b
}

// Loop are the blocks of the loop that head is the head of; empty where it is of none.
func (o *Order) Loop(head int) map[int]bool {
	if len(o.Back[head]) == 0 {
		return nil
	}
	in := map[int]bool{head: true}
	var next []int
	add := func(ws []Into) {
		for _, w := range ws {
			if w.From != None && !in[w.From] {
				in[w.From] = true
				next = append(next, w.From)
			}
		}
	}
	add(o.Back[head])
	for len(next) > 0 {
		b := next[len(next)-1]
		next = next[:len(next)-1]
		add(o.Ways[b])
		add(o.Back[b])
	}
	return in
}
