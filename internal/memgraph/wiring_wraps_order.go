package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// The registration order the stored rows hold: within a function, each wiring item's previous item (or the merge of
// the branches it follows); across functions, a function's first items → the Pass item at each call running it. An
// item u is registered before item r of the same function when u is an ancestor of r over those previous rows, after
// it when r is one of u's; neither (parallel branches) is not decided. Items of two functions are ordered through the
// calls that run them: the innermost function both are in, or are run from, orders them by the two items (or the
// call items standing for them) there, when every function between is run by exactly one call.

// fnOrder is one function's ancestor sets: per item or merge node, the nodes it follows, as a bit set over the
// function's items then merges.
type fnOrder struct {
	f      *fnInfo
	n5     uint32 // items
	anc    map[uint32][]uint64
	active map[uint32]bool
}

func (fo *fnOrder) index(n uint32) uint32 {
	if n >= fo.f.off[6] {
		return fo.n5 + n - fo.f.off[6]
	}
	return n - fo.f.off[5]
}

// prevs visits the nodes node n directly follows: its previous item, or the inputs of its merge.
func (fo *fnOrder) prevs(n uint32, visit func(uint32)) {
	x := fo.f.x
	if n >= fo.f.off[6] {
		sp := x.WiringMerges.In[n-fo.f.off[6]]
		in := &x.WiringMergeIn
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			switch in.Kind[k] {
			case model.WiringPrevItem:
				visit(fo.f.off[5] + in.Ref[k])
			case model.WiringPrevMerge:
				visit(fo.f.off[6] + in.Ref[k])
			case model.WiringPrevInvalid, model.WiringPrevEntry:
			}
		}
		return
	}
	i := n - fo.f.off[5]
	switch x.Wiring.PrevKind[i] {
	case model.WiringPrevItem:
		visit(fo.f.off[5] + x.Wiring.Prev[i])
	case model.WiringPrevMerge:
		visit(fo.f.off[6] + x.Wiring.Prev[i])
	case model.WiringPrevInvalid, model.WiringPrevEntry:
	}
}

// ancestors is the set of nodes node n follows (n itself included). A cycle (a registration in a loop) is cut where
// it closes.
func (fo *fnOrder) ancestors(n uint32) []uint64 {
	if s, ok := fo.anc[n]; ok {
		return s
	}
	set := make([]uint64, (fo.n5+uint32(len(fo.f.x.WiringMerges.In))+63)/64)
	i := fo.index(n)
	set[i/64] |= 1 << (i % 64)
	if fo.active[n] {
		return set
	}
	fo.active[n] = true
	fo.prevs(n, func(p uint32) {
		for k, w := range fo.ancestors(p) {
			set[k] |= w
		}
	})
	delete(fo.active, n)
	fo.anc[n] = set
	return set
}

func (fo *fnOrder) has(set []uint64, n uint32) bool {
	i := fo.index(n)
	return set[i/64]&(1<<(i%64)) != 0
}

// sameFn is the order of item a against item b of one function: a is before b, after it, or not decided.
func (c *wrapper) sameFn(a, b uint32) (before, decided bool) {
	if a == b {
		return false, false
	}
	fo := c.orderOf(c.gr.Owner[a])
	if fo.has(fo.ancestors(b), a) {
		return true, true
	}
	if fo.has(fo.ancestors(a), b) {
		return false, true
	}
	return false, false
}

func (c *wrapper) orderOf(fn uint32) *fnOrder {
	if fo, ok := c.orders[fn]; ok {
		return fo
	}
	f := c.gr.fns[fn]
	fo := &fnOrder{f: f, n5: f.n[5], anc: map[uint32][]uint64{}, active: map[uint32]bool{}}
	c.orders[fn] = fo
	return fo
}

// lift is a node an item stands for in a function that runs its own: the item itself, or a Pass item at a call that runs
// the item's function, or the function of that call, and so on; steps is how many calls up it is.
type lift struct {
	node  uint32
	steps int
}

// lifts are the nodes item n stands for, nearest first: n, the calls running its function, the calls running those
// calls' functions (each call once: a recursion is cut).
func (c *wrapper) lifts(n uint32) []lift {
	out := []lift{{n, 0}}
	seen := map[uint32]bool{n: true}
	for i := 0; i < len(out); i++ {
		for _, p := range c.runners[c.gr.Owner[out[i].node]] {
			if !seen[p] {
				seen[p] = true
				out = append(out, lift{p, out[i].steps + 1})
			}
		}
	}
	return out
}

// before reports whether item u is registered before item r. In one function, the stored order says; otherwise the
// calls that run their functions stand for the items: in the nearest functions both reach, u (or the call standing for
// it) is before r (or the call standing for it) there or is not. A function run by several calls stands in each of
// them: the verdicts at the nearest depth must agree. Not decided when neither item follows the other where they
// meet, the two share the call that runs them, or no function reaches both.
func (c *wrapper) before(u, r uint32) (before, decided bool) {
	if c.gr.Owner[u] == c.gr.Owner[r] {
		c.gr.Stats.WrapWork.Add(1)
		return c.sameFn(u, r)
	}
	lu, lr := c.lifts(u), c.lifts(r)
	for d := 1; d <= len(lu)+len(lr); d++ {
		found, agree, verdict := false, true, false
		for _, a := range lu {
			for _, b := range lr {
				if a.steps+b.steps != d || c.gr.Owner[a.node] != c.gr.Owner[b.node] {
					continue
				}
				c.gr.Stats.WrapWork.Add(1)
				bf, dec := c.sameFn(a.node, b.node)
				if !dec {
					continue
				}
				if found && bf != verdict {
					agree = false
				}
				found, verdict = true, bf
			}
		}
		if found {
			return verdict, agree
		}
	}
	return false, false
}
