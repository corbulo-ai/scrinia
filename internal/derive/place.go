package derive

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Flow is a body's block graph as merge placement reads it: per block its successors and predecessors among the
// blocks reachable from the entry (a block cut by a call that never returns has no successors), its immediate
// dominator (the entry's is itself; -1 for an unreachable block) and its reverse-postorder number (-1 when
// unreachable). Derive per function builds it from the graph it derives; derive across from a body and its stored
// facts.
type Flow struct {
	Succ, Pred [][]int
	Idom       []int
	RPONum     []int
	Catchers   []Catcher // the catcher blocks of the body's protected regions
}

// FlowOf is body b's block graph as derive per function placed its merges, from b and its stored facts d: a block
// cut by a stored call that never returns (neither a hook nor of an unknown status) has no successors, and the
// immediate dominators are d's (Dom). Derive across places its memory merges over it. Every block charges w.
func FlowOf(b *model.Body, d *model.Derived, w Charge) Flow {
	g := newGraph(b, storedCuts(d, nil), w)
	idom := make([]int, g.n)
	for v := range idom {
		switch p := d.Dom.Parent[v]; {
		case g.rpoNum[v] < 0:
			idom[v] = -1
		case p == model.NoBlock:
			idom[v] = v
		default:
			idom[v] = int(p)
		}
	}
	return Flow{Succ: g.flow, Pred: g.pred, Idom: idom, RPONum: g.rpoNum, Catchers: g.catchers}
}

// storedCuts is per block the first call of d's cuts that never returns: a hook or a call of an unknown status cuts
// nothing. A non-nil w is charged one unit per cut row.
func storedCuts(d *model.Derived, w Charge) map[int]cutAt {
	cut := map[int]cutAt{}
	for r, blk := range d.Cuts.Block {
		if w != nil {
			w.Add(1)
		}
		if k := d.Cuts.Kind[r]; k != model.LeaveHook && k != model.LeaveInvalid {
			cut[int(blk)] = cutAt{kind: k, op: int(d.Cuts.Op[r])}
		}
	}
	return cut
}

// Charge is the work counter placement charges: Add counts work units, Over reports that the budget is passed (the
// caller's fuse: derive per function's or derive across's).
type Charge interface {
	Add(n int)
	Over() bool
}

// Site names a use: the op, and for an op using several variables at once (a closure capturing locals) the
// position of the use; Pos is model.NoIndex for an op's single use.
type Site struct{ Op, Pos uint32 }

// Access is one variable access of an op: a definition of Var storing Value, or a use of Var at Site.
type Access struct {
	Var   int
	Def   bool
	Value uint32 // a definition's value
	Site  Site   // a use's site
}

// VarSource is a set of variables of one body that placement places merges for and renames: the body's locals
// (derive per function) or its memory partitions (derive across).
type VarSource interface {
	// Vars is the number of variables.
	Vars() int
	// Accesses visits the variable accesses of block v's ops in op order, charging w for the ops it reads.
	Accesses(v int, w Charge, visit func(Access))
}

// Placement is where merges go and what reaches each use.
type Placement struct {
	Block, Var []int      // per merge its block and variable, in placement order; merge m's value is the base + m
	In         [][]uint32 // per merge, per predecessor of its block (Flow.Pred order), the value reaching it; NoIndex when none. A merge at the entry block has one more input, last: the value on entry (NoIndex)
	From       [][]int    // per merge at a catcher, the block of each input (In is not in predecessor order); nil for the others
	Uses       []Reached  // per use, in renaming order, the value reaching it
}

// Reached is the value reaching a use: a definition's value, a merge's (the base + its row), or model.NoIndex when
// no definition reaches it.
type Reached struct {
	Site  Site
	Value uint32
}

// PlaceMerges places merges where a variable's definitions meet and it is live (pruned SSA: the iterated dominance
// frontier of its definitions, without the merges no use reads), then renames along the dominator tree so that every
// use names the value reaching it. Merge m's value is mergeBase + m. Every loop charges w; when w is over its budget
// the placement stops early, and the caller discards it (its fuse tripped).
//
// A merge is live exactly when a use reads it, directly or through the merges it flows into, so the dead ones are
// found from the renamed uses (prune) and no liveness is walked per variable: a variable written in a loop and read
// only there would otherwise walk every block before the loop, n such variables n times.
//
// A catcher block (Flow.Catchers) takes no ordinary merge: a raise reaches it from anywhere in its range, so the
// edges into it carry no block-end state. Per variable its range defines, it has one entry merge (From set) whose
// inputs are the value reaching the region's head (From the head) and every definition of the variable in the
// range (From the definition's block), in block and op order (never narrowed to the definitions a raise
// point follows); a variable the range does not define holds at the catcher the value reaching the head, which the
// dominator walk already gives (the head dominates the catcher). The catcher counts as a defining block of the
// variables it merges, so the joins after it merge its path with the others.
func PlaceMerges(f Flow, vars VarSource, mergeBase uint32, w Charge) Placement {
	n := len(f.Succ)
	nv := vars.Vars()
	defBlocks := make([][]int, nv)
	used := make([]bool, nv) // some block uses the variable before defining it
	defs := make([][]Access, n)
	for v := 0; v < n; v++ {
		if f.RPONum[v] < 0 {
			continue
		}
		defined := map[int]bool{}
		vars.Accesses(v, w, func(a Access) {
			if a.Def {
				if !defined[a.Var] {
					defBlocks[a.Var] = append(defBlocks[a.Var], v)
				}
				defined[a.Var] = true
				defs[v] = append(defs[v], a)
			} else if !defined[a.Var] {
				used[a.Var] = true
			}
		})
	}
	cs := catcherDefs(f, defs, w)
	isCatcher := make([]bool, n)
	for _, c := range cs {
		isCatcher[c.block] = true
		for _, x := range c.vars {
			if k := len(defBlocks[x]); k == 0 || defBlocks[x][k-1] != c.block {
				defBlocks[x] = append(defBlocks[x], c.block)
			}
		}
	}
	var p Placement
	df := dominanceFrontiers(f, w)
	for x := 0; x < nv && !w.Over(); x++ {
		if len(defBlocks[x]) == 0 || !used[x] {
			continue
		}
		for _, y := range iteratedFrontier(df, defBlocks[x], w) {
			if isCatcher[y] {
				continue
			}
			p.Block, p.Var = append(p.Block, y), append(p.Var, x)
			ins := make([]uint32, len(f.Pred[y])+entryEdges(y))
			for i := range ins {
				ins[i] = model.NoIndex
			}
			p.In = append(p.In, ins)
			p.From = append(p.From, nil)
		}
	}
	p.rename(f, vars, cs, mergeBase, w)
	p.prune(mergeBase, w)
	return p
}

// iteratedFrontier is the iterated dominance frontier of blocks defs, in the order the worklist finds its blocks: the
// joins where a variable defined in defs may have a merge.
func iteratedFrontier(df [][]int, defs []int, w Charge) []int {
	var out []int
	placed := map[int]bool{}
	todo := append([]int(nil), defs...)
	for len(todo) > 0 {
		b := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, y := range df[b] {
			w.Add(1)
			if placed[y] {
				continue
			}
			placed[y] = true
			out = append(out, y)
			todo = append(todo, y)
		}
	}
	return out
}

// MergeBlocks is, per block, the variables that may have a merge there, in variable order: the block is in the
// iterated dominance frontier of the variable's defining blocks (defBlocks, per variable), or the block is a catcher
// whose range defines it. They are the merges
// PlaceMerges places before it drops the ones no use reads, so a merge a caller names from this list and uses at its
// block's start is one PlaceMerges places.
func MergeBlocks(f Flow, defBlocks [][]int, w Charge) [][]int {
	out := make([][]int, len(f.Succ))
	df := dominanceFrontiers(f, w)
	isCatcher := make([]bool, len(f.Succ))
	for _, c := range f.Catchers {
		isCatcher[c.Block] = isCatcher[c.Block] || f.RPONum[c.Block] >= 0
	}
	// A variable's catchers are read from its defining blocks' lists (catchersOf): its definitions × their nesting,
	// never every catcher per variable.
	holding := catchersOf(f.Catchers, len(f.Succ), w)
	hitBy := make([]int, len(f.Catchers)) // per catcher, 1 + the last variable whose definitions it holds
	var hit []int
	for x, defs := range defBlocks {
		if w.Over() {
			break
		}
		// A catcher merges every variable its range defines and counts as a block defining it (PlaceMerges).
		hit = hit[:0]
		for _, d := range defs {
			for _, c := range holding[d] {
				w.Add(1)
				if hitBy[c] != x+1 && f.RPONum[f.Catchers[c].Block] >= 0 {
					hitBy[c] = x + 1
					hit = append(hit, c)
				}
			}
		}
		all := defs
		if len(hit) > 0 {
			slices.Sort(hit) // in catcher order
			all = slices.Clone(defs)
			for _, c := range hit {
				blk := f.Catchers[c].Block
				out[blk] = append(out[blk], x)
				all = append(all, blk)
			}
		}
		for _, y := range iteratedFrontier(df, all, w) {
			if !isCatcher[y] {
				out[y] = append(out[y], x)
			}
		}
	}
	return out
}

// prune drops the merges no use reads, directly or through a merge that is read, and renumbers the rest in their
// placement order.
func (p *Placement) prune(mergeBase uint32, w Charge) {
	live := make([]bool, len(p.Block))
	var todo []uint32
	mark := func(v uint32) {
		if v != model.NoIndex && v >= mergeBase && !live[v-mergeBase] {
			live[v-mergeBase] = true
			todo = append(todo, v-mergeBase)
		}
	}
	for _, u := range p.Uses {
		w.Add(1)
		mark(u.Value)
	}
	for len(todo) > 0 {
		m := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		for _, v := range p.In[m] {
			w.Add(1)
			mark(v)
		}
	}
	to := make([]uint32, len(p.Block))
	kept := 0
	for m := range p.Block {
		w.Add(1)
		if !live[m] {
			continue
		}
		to[m] = uint32(kept)
		p.Block[kept], p.Var[kept], p.In[kept], p.From[kept] = p.Block[m], p.Var[m], p.In[m], p.From[m]
		kept++
	}
	p.Block, p.Var, p.In, p.From = p.Block[:kept], p.Var[:kept], p.In[:kept], p.From[:kept]
	renumber := func(v uint32) uint32 {
		if v == model.NoIndex || v < mergeBase {
			return v
		}
		return mergeBase + to[v-mergeBase]
	}
	for _, in := range p.In {
		for i, v := range in {
			w.Add(1)
			in[i] = renumber(v)
		}
	}
	for i := range p.Uses {
		p.Uses[i].Value = renumber(p.Uses[i].Value)
	}
}

// rename walks the dominator tree with a stack of reaching values per variable (iterative). Entering a region's head
// it notes, per variable a catcher of the region merges, the value reaching the head; entering the catcher it adds
// the catcher's entry merges (PlaceMerges).
func (p *Placement) rename(f Flow, vars VarSource, cs []catcherDef, mergeBase uint32, w Charge) {
	n := len(f.Succ)
	kids := make([][]int, n)
	for v := 1; v < n; v++ {
		if f.Idom[v] >= 0 && f.RPONum[v] >= 0 && v != f.Idom[v] {
			kids[f.Idom[v]] = append(kids[f.Idom[v]], v)
		}
	}
	stacks := make([][]uint32, vars.Vars())
	byBlock := make([][]int, n)
	for m, v := range p.Block {
		byBlock[v] = append(byBlock[v], m)
	}
	type frame struct {
		v, i   int
		pushed []int
	}
	top := func(x int) uint32 {
		if k := len(stacks[x]); k > 0 {
			return stacks[x][k-1]
		}
		return model.NoIndex
	}
	headOf, catcherAt := map[int][]int{}, map[int][]int{}
	for i, c := range cs {
		headOf[c.head] = append(headOf[c.head], i)
		catcherAt[c.block] = append(catcherAt[c.block], i)
	}
	atHead := make([]map[int]uint32, len(cs)) // per catcher, per variable it merges: the value reaching its head
	enter := func(v int) []int {
		var pushed []int
		for _, m := range byBlock[v] {
			x := p.Var[m]
			stacks[x] = append(stacks[x], mergeBase+uint32(m))
			pushed = append(pushed, x)
		}
		for _, i := range headOf[v] {
			atHead[i] = map[int]uint32{}
			for _, x := range cs[i].vars {
				w.Add(1)
				atHead[i][x] = top(x)
			}
		}
		for _, i := range catcherAt[v] {
			c := cs[i]
			for _, x := range c.vars {
				in, from := []uint32{atHead[i][x]}, []int{c.head}
				for _, d := range c.defs[x] {
					w.Add(1)
					in, from = append(in, d.value), append(from, d.block)
				}
				stacks[x] = append(stacks[x], mergeBase+uint32(len(p.Block)))
				pushed = append(pushed, x)
				p.Block, p.Var, p.In, p.From = append(p.Block, v), append(p.Var, x), append(p.In, in), append(p.From, from)
			}
		}
		vars.Accesses(v, w, func(a Access) {
			if a.Def {
				stacks[a.Var] = append(stacks[a.Var], a.Value)
				pushed = append(pushed, a.Var)
				return
			}
			def := model.NoIndex
			if k := len(stacks[a.Var]); k > 0 {
				def = stacks[a.Var][k-1]
			}
			p.Uses = append(p.Uses, Reached{Site: a.Site, Value: def})
		})
		for _, t := range f.Succ[v] {
			for _, m := range byBlock[t] {
				x := p.Var[m]
				for pi, q := range f.Pred[t] {
					if q == v && len(stacks[x]) > 0 {
						p.In[m][pi] = stacks[x][len(stacks[x])-1]
					}
				}
			}
		}
		return pushed
	}
	if n == 0 {
		return
	}
	stack := []frame{{0, 0, enter(0)}}
	for len(stack) > 0 && !w.Over() {
		top := &stack[len(stack)-1]
		if top.i < len(kids[top.v]) {
			c := kids[top.v][top.i]
			top.i++
			stack = append(stack, frame{c, 0, enter(c)})
			continue
		}
		for _, x := range top.pushed {
			stacks[x] = stacks[x][:len(stacks[x])-1]
		}
		stack = stack[:len(stack)-1]
	}
}
