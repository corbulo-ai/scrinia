package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// exitKinds are the block exits that leave the callable (an ExitPanic only when no region protects its block).
var exitKinds = map[model.ExitKind]bool{model.ExitReturn: true, model.ExitPanic: true, model.ExitNoReturn: true}

// graph is a body's block graph: successors in Succs order, the flow successors (Succs plus the internal raise
// edges to catchers), predecessors along the flow, exits, reverse postorder.
//
// A raise inside a protected region goes first to its catcher (catcher): the Handler, else the Finally,
// of the innermost RegionTry protecting the block. The block graph routes it by internal edges, never stored as
// Succs rows: one from each region's Head to its catcher (a raise point anywhere in the range: a call, a marked op,
// an implicit failure), and one from each protected block whose exit raises (an ExitPanic, a call cut as Panic or
// Mixed) to its catcher. Such a block is no exit of the callable (a Mixed cut is both: it may exit the process).
// The internal edges enter reachability, dominators, merge placement and loops (flow, pred); they do not enter the
// decisions (succ: guards, predicates, control dependence, cyclomatic) or the post-dominators, where a block whose
// raise is caught ends as an exit ends (a raise is a fact of the raising op and decides no later op).
type graph struct {
	n          int
	succ       [][]int // Succs rows
	flow       [][]int // Succs rows, then the internal raise edges
	pred       [][]int // predecessors along flow, reachable ones only
	exit       []bool  // Return, unprotected Panic or NoReturn, or cut by a call that never returns and is not caught
	caught     []bool  // the block's own exit raises into a catcher (a protected Panic exit, a protected Panic or Mixed cut)
	cut        map[int]cutAt
	catchers   []Catcher // per RegionTry: its catcher, head and range
	catchersOf [][]int   // per block, the catchers whose range holds it (indices into catchers, ascending)
	rpo        []int     // reachable blocks in reverse postorder from the entry
	rpoNum     []int     // position in rpo; -1 if unreachable
}

// catcher is the block a raise in block v goes to first: the Handler, else the Finally, of the innermost RegionTry
// protecting v; -1 when none protects it (the raise leaves the callable). It is the one routing rule every reader of
// the block graph shares (newGraph, BodyGraph, the never-returns scan).
func catcher(b *model.Body, v int) int {
	if v >= len(b.Blocks.Try) {
		return -1
	}
	r := b.Blocks.Try[v]
	if r == model.NoRegion {
		return -1
	}
	if h := b.Regions.Handler[r]; h != model.NoBlock {
		return int(h)
	}
	return int(b.Regions.Finally[r])
}

// CatcherOf is catcher for a reader outside the package (derive across's raises of an await).
func CatcherOf(b *model.Body, v int) int { return catcher(b, v) }

// regionCatcher is the catcher of RegionTry r: its Handler, else its Finally.
func regionCatcher(b *model.Body, r int) int {
	if h := b.Regions.Handler[r]; h != model.NoBlock {
		return int(h)
	}
	return int(b.Regions.Finally[r])
}

// raisesOut reports whether a cut of kind k raises (a Panic, or a Mixed cut's panic).
func raisesOut(k model.NoReturnKind) bool { return k == model.LeavePanic || k == model.LeaveMixed }

// newGraph builds the block graph; a block cut by a call that never returns has no successors and is an exit,
// unless its raise is caught (above).
func newGraph(b *model.Body, cut map[int]cutAt, w Charge) *graph {
	n := len(b.Blocks.Exit)
	g := &graph{n: n, succ: make([][]int, n), flow: make([][]int, n), pred: make([][]int, n), exit: make([]bool, n),
		caught: make([]bool, n), rpoNum: make([]int, n), cut: cut}
	for i := 0; i < n; i++ {
		c := catcher(b, i)
		if x, ok := cut[i]; ok {
			g.exit[i] = c < 0 || x.kind != model.LeavePanic
			if c >= 0 && raisesOut(x.kind) {
				g.caught[i] = true
				g.flow[i] = append(g.flow[i], c)
			}
			w.Add(1)
			continue
		}
		sp := b.Blocks.Succs[i]
		for _, t := range b.Succs.To[sp.Off : sp.Off+sp.N] {
			g.succ[i] = append(g.succ[i], int(t))
		}
		g.flow[i] = append(g.flow[i], g.succ[i]...)
		g.exit[i] = exitKinds[b.Blocks.Exit[i]]
		if b.Blocks.Exit[i] == model.ExitPanic && c >= 0 {
			g.exit[i], g.caught[i] = false, true
			g.flow[i] = append(g.flow[i], c)
		}
		w.Add(1 + len(g.succ[i]))
	}
	at := map[int]int{} // RegionTry row → its catchers row
	for r, k := range b.Regions.Kind {
		if k != model.RegionTry {
			continue
		}
		h, c := int(b.Regions.Head[r]), regionCatcher(b, r)
		g.flow[h] = append(g.flow[h], c)
		at[r] = len(g.catchers)
		g.catchers = append(g.catchers, Catcher{Block: c, Head: h})
		w.Add(1)
	}
	// A block is in the range of the region protecting it and of every region enclosing that one: each range lists
	// its blocks ascending, one entry per block and enclosing region (the blocks × the nesting, never × the regions).
	for v := 0; v < n && len(at) > 0; v++ {
		for r := b.Blocks.Try[v]; r != model.NoRegion; r = b.Regions.Parent[r] {
			w.Add(1)
			c := &g.catchers[at[int(r)]]
			c.Range = append(c.Range, v)
		}
	}
	g.catchersOf = catchersOf(g.catchers, n, w)
	for v := range g.flow {
		for _, t := range g.flow[v] {
			g.pred[t] = append(g.pred[t], v)
		}
	}
	g.rpo = postorder(n, func(v int) []int { return g.flow[v] }, []int{0})
	reverse(g.rpo)
	for i := range g.rpoNum {
		g.rpoNum[i] = -1
	}
	for i, v := range g.rpo {
		g.rpoNum[v] = i
	}
	// An unreachable block is no predecessor: merges, guards and post-dominators see only paths from the entry.
	for v := range g.pred {
		kept := g.pred[v][:0]
		for _, p := range g.pred[v] {
			if g.rpoNum[p] >= 0 {
				kept = append(kept, p)
			}
		}
		g.pred[v] = kept
	}
	return g
}

func reverse(xs []int) {
	for i, j := 0, len(xs)-1; i < j; i, j = i+1, j-1 {
		xs[i], xs[j] = xs[j], xs[i]
	}
}

// postorder lists the nodes reachable from roots in DFS postorder (iterative: no recursion depth limit).
func postorder(n int, next func(int) []int, roots []int) []int {
	seen := make([]bool, n)
	var out []int
	type frame struct{ v, i int }
	for _, r := range roots {
		if seen[r] {
			continue
		}
		seen[r] = true
		stack := []frame{{r, 0}}
		for len(stack) > 0 {
			top := &stack[len(stack)-1]
			ns := next(top.v)
			if top.i < len(ns) {
				s := ns[top.i]
				top.i++
				if !seen[s] {
					seen[s] = true
					stack = append(stack, frame{s, 0})
				}
				continue
			}
			out = append(out, top.v)
			stack = stack[:len(stack)-1]
		}
	}
	return out
}

// idoms computes immediate dominators over nodes in rpo order (Cooper, Harvey, Kennedy: iterative, exact on any
// graph, near-linear on structured code). preds gives a node's predecessors; idom of the root is itself; -1 for
// nodes not in rpo.
func idoms(total int, rpo []int, preds func(int) []int, w *work) []int {
	num := make([]int, total)
	for i := range num {
		num[i] = -1
	}
	for i, v := range rpo {
		num[v] = i
	}
	idom := make([]int, total)
	for i := range idom {
		idom[i] = -1
	}
	if len(rpo) == 0 {
		return idom
	}
	idom[rpo[0]] = rpo[0]
	intersect := func(a, b int) int {
		for a != b {
			for num[a] > num[b] {
				a = idom[a]
				w.Add(1)
			}
			for num[b] > num[a] {
				b = idom[b]
				w.Add(1)
			}
		}
		return a
	}
	for changed := true; changed && !w.Over(); {
		changed = false
		for _, v := range rpo[1:] {
			nd := -1
			for _, p := range preds(v) {
				w.Add(1)
				if num[p] < 0 || idom[p] < 0 {
					continue
				}
				if nd < 0 {
					nd = p
				} else {
					nd = intersect(p, nd)
				}
			}
			if nd >= 0 && idom[v] != nd {
				idom[v], changed = nd, true
			}
		}
	}
	return idom
}

// tree stores a dominator tree over the body's n blocks: the root and nodes outside the tree have no parent;
// virtual is a node index ≥ n (the virtual exit) whose children are listed as roots.
func tree(n int, idom []int, root int, w *work) model.BlockTree {
	t := model.BlockTree{Parent: make([]model.BlockIx, n), Pre: make([]uint32, n), Post: make([]uint32, n)}
	kids := make([][]int, len(idom))
	for v := 0; v < len(idom); v++ {
		if v < n {
			t.Parent[v], t.Pre[v], t.Post[v] = model.NoBlock, model.NoIndex, model.NoIndex
		}
		if idom[v] >= 0 && v != root {
			kids[idom[v]] = append(kids[idom[v]], v)
			if v < n && idom[v] < n {
				t.Parent[v] = model.BlockIx(idom[v])
			}
		}
	}
	pre, post := uint32(0), uint32(0)
	type frame struct{ v, i int }
	stack := []frame{{root, 0}}
	if root < n {
		t.Pre[root] = pre
	}
	pre++
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		if top.i < len(kids[top.v]) {
			c := kids[top.v][top.i]
			top.i++
			if c < n {
				t.Pre[c] = pre
			}
			pre++
			stack = append(stack, frame{c, 0})
			w.Add(1)
			continue
		}
		if top.v < n {
			t.Post[top.v] = post
		}
		post++
		stack = stack[:len(stack)-1]
	}
	return t
}

// dominates reports whether a dominates b in t.
func dominates(t *model.BlockTree, a, b int) bool {
	return t.Pre[a] != model.NoIndex && t.Pre[b] != model.NoIndex && t.Pre[a] <= t.Pre[b] && t.Post[b] <= t.Post[a]
}

// postIdoms computes immediate post-dominators over the Succs rows: node n is the virtual exit every exit block,
// and every block whose raise is caught, reaches.
func (g *graph) postIdoms(w *work) []int {
	ends := func(v int) bool { return g.exit[v] || g.caught[v] }
	npred := make([][]int, g.n)
	for v := 0; v < g.n; v++ {
		if g.rpoNum[v] < 0 {
			continue
		}
		for _, t := range g.succ[v] {
			npred[t] = append(npred[t], v)
		}
	}
	next := func(v int) []int {
		if v == g.n {
			var out []int
			for i := 0; i < g.n; i++ {
				if ends(i) && g.rpoNum[i] >= 0 {
					out = append(out, i)
				}
			}
			return out
		}
		return npred[v]
	}
	rpo := postorder(g.n+1, next, []int{g.n})
	reverse(rpo)
	preds := func(v int) []int {
		if ends(v) {
			return append(append([]int(nil), g.succ[v]...), g.n)
		}
		return g.succ[v]
	}
	return idoms(g.n+1, rpo, preds, w)
}
