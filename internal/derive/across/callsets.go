package across

import (
	"fmt"
	"math/bits"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Call sets (spec 3 A1): per other-code op, the variables a write defined
// since the other-code node before it on some path, each with its node at the op (the write, or the merge after
// it). A set is a map from variable to node held as a hash-consed trie of pairs (variable<<32 | node code), so
// calls that see the same writes name one set and a set extended by a write shares the rest: n writes seen by b
// calls are n pairs and b references, never n·b.
//
// The pass runs before placement, with two values per point: the variables pending (written since the last
// other-code op) and the map cur from every variable written so far to its node. A write replaces its variable's
// pair in cur and adds it to pending; an other-code op takes cur restricted to pending as its set, then empties
// pending. cur at a block's start is cur at the end of its immediate dominator with every variable that may have a
// merge at the block (derive.MergeBlocks: the block is in the iterated dominance frontier of the variable's writes)
// mapped to that merge, which placement places (the variable is used at the block's start): one visit per block,
// each costing the block's merges and writes. Joining the predecessors' maps instead meets, at a loop's head, a map
// from the pass before, which disagrees on every variable an earlier loop writes: a merge no placement places, at
// every later loop, for every such variable. pending is a union over the paths, iterated in reverse postorder until
// nothing changes. A node code is an op (a write) or nops + block (the merge of the pair's variable at that block).

// callFlow is one function's call sets and exit set: per other-code op its set (0: none), the interned sets, and
// at the join of the function's return exits (after their cleanup ops; the recovered-return block's included) the set of every written variable's
// node, the other-code variable's included (a private variable only when its owner is returned).
type callFlow struct {
	a     *fn
	ps    *sets // the call and exit sets: tries over pair keys
	set   []setID
	nops  uint32
	nb    uint32
	exits []int   // the live normal return exit blocks
	ends  []setID // per exit block, its set: the kept part of the map at its end
	exit  setID   // the exit set at the join; emptySet without a live normal return
}

// exitCode is the node code of a merge at the exit join (not a block of the body).
func (cf *callFlow) exitCode() uint32 { return cf.nops + cf.nb }

// pairKey is the trie key of variable v at node code n.
func pairKey(v int, n uint32) uint64 { return uint64(v)<<32 | uint64(n) }

// callSets runs the pass (callFlow) over the plans of the live ops; oc is the other-code variable, never listed.
func (a *fn) callSets(plans []opPlan, oc int) *callFlow {
	nops := uint32(len(a.b.Ops.Kind))
	nb := len(a.b.Blocks.Ops)
	cf := &callFlow{a: a, ps: newSets(a.w), set: make([]setID, len(plans)), nops: nops, nb: uint32(nb)}
	t := cf.ps.t
	var order []int
	for blk, n := range a.flow.RPONum {
		a.w.Add(1)
		if n >= 0 {
			order = append(order, blk)
		}
	}
	sort.Slice(order, func(i, j int) bool { return a.flow.RPONum[order[i]] < a.flow.RPONum[order[j]] })
	defBlocks := make([][]int, len(a.pt.rows)) // per variable the blocks writing it, each once
	other, writes := false, 0                  // whether a live op is other code; the live ops' writes
	for _, blk := range order {
		a.w.Add(1)
		sp := a.b.Blocks.Ops[blk]
		for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
			a.w.Add(1)
			if !a.live[i] {
				continue
			}
			other = other || plans[i].other
			writes += len(plans[i].defs)
			for _, v := range plans[i].defs {
				a.w.Add(1)
				if d := defBlocks[v]; len(d) == 0 || d[len(d)-1] != blk {
					defBlocks[v] = append(d, blk)
				}
			}
		}
	}
	merges := derive.MergeBlocks(a.flow, defBlocks, a.w)
	if !other && a.recovered < 0 {
		if outCur, ok := cf.exitMaps(plans, order, merges, writes); ok {
			cf.exitSet(outCur, oc)
			return cf
		}
	}
	outCur := make([]trieID, nb)
	cur := make([]trieID, len(plans)) // per other-code op, cur at it
	set := func(c trieID, v int, code uint32) trieID {
		return t.merge(t.removeHigh(c, uint64(v), a.w), t.leaf(pairKey(v, code)), a.w)
	}
	for _, blk := range order { // a block's immediate dominator is before it in reverse postorder
		a.w.Add(1)
		c := trieID(0)
		if d := a.flow.Idom[blk]; d != blk {
			c = outCur[d]
		}
		for _, v := range merges[blk] {
			a.w.Add(1)
			c = set(c, v, nops+uint32(blk))
		}
		sp := a.b.Blocks.Ops[blk]
		for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
			a.w.Add(1)
			if !a.live[i] {
				continue
			}
			if plans[i].other {
				cur[i] = c
			}
			for _, v := range plans[i].defs {
				a.w.Add(1)
				c = set(c, v, uint32(i))
			}
		}
		outCur[blk] = c
	}
	vt := newTries() // pending variable sets
	outPend := make([]trieID, nb)
	seenPend := make([]trieID, nb) // per block, the union of pending at every point in it (a raise may follow any op)
	done := make([]bool, nb)
	pend := make([]trieID, len(plans)) // per other-code op, pending at it
	ranges := map[int][]int{}          // per catcher block, its range's blocks: pending at its start is every point's in the range
	for _, c := range a.flow.Catchers {
		a.w.Add(1)
		ranges[c.Block] = c.Range
	}
	for changed := true; changed; {
		a.w.Add(1)
		changed = false
		for _, blk := range order {
			a.w.Add(1)
			p := trieID(0)
			if rng, ok := ranges[blk]; ok {
				for _, q := range rng {
					a.w.Add(1)
					if done[q] {
						p = vt.merge(p, seenPend[q], a.w)
					}
				}
			} else {
				for _, q := range a.flow.Pred[blk] {
					a.w.Add(1)
					if a.flow.RPONum[q] >= 0 && done[q] { // a predecessor not reached yet says nothing
						p = vt.merge(p, outPend[q], a.w)
					}
				}
			}
			seen := p
			sp := a.b.Blocks.Ops[blk]
			for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
				a.w.Add(1)
				if !a.live[i] {
					continue
				}
				if plans[i].other {
					pend[i] = p
					p = 0
				}
				for _, v := range plans[i].defs {
					a.w.Add(1)
					if v != oc && a.pt.rows[v].owner == 0 { // a private object is never a call's operand
						p = vt.merge(p, vt.leaf(uint64(v)), a.w)
						seen = vt.merge(seen, p, a.w)
					}
				}
			}
			if !done[blk] || outPend[blk] != p || seenPend[blk] != seen {
				outPend[blk], seenPend[blk], done[blk], changed = p, seen, true, true
			}
		}
	}
	cf.recoveredSets(plans, oc, cur, pend, outCur, vt)
	cf.exitSet(outCur, oc)
	memo, copied := map[[2]trieID]trieID{}, map[trieID]trieID{}
	for i := range plans {
		a.w.Add(1)
		if plans[i].other && pend[i] != 0 {
			cf.set[i] = cf.ps.ofRoot(t.restrictHigh(copyInto(t, vt, pend[i], copied, a.w), cur[i], memo, a.w))
		}
	}
	return cf
}

// exitMaps is, for a body with no other-code op (no call, no op of code outside it) and no recovered-return block,
// the map the pass would have at the end of each live return exit block (outCur there; 0 elsewhere): nothing in the
// body reads a map at an op, only the exit set does, for the body's callers. A walk of the dominator tree over the
// exits and their dominators keeps one plain map from variable to node code, written at each block's merges and
// writes and restored on the way back, and each exit's trie is built from it in one pass over its sorted pairs
// (tries.fromSorted): the pass builds a new trie at every write instead, O(log) nodes each. A trie is canonical for
// its keys, so the maps are the pass's. The caller calls it only for a body with no other-code op and no
// recovered-return block; ok is false when the exits' builds (exits × variables) would cost more than the pass's
// writes (the live ops' writes, defs, and the merges, each × the trie depth).
func (cf *callFlow) exitMaps(plans []opPlan, order []int, merges [][]int, defs int) (outCur []trieID, ok bool) {
	a := cf.a
	nb := int(cf.nb)
	writes := defs
	reached := make([]bool, nb)
	for _, blk := range order {
		a.w.Add(1)
		reached[blk] = true
		writes += len(merges[blk])
	}
	needed := make([]bool, nb) // the exits and their dominators
	exits := 0
	for blk, e := range a.b.Blocks.Exit {
		a.w.Add(1)
		if e != model.ExitReturn || !a.exits[blk] || !reached[blk] {
			continue
		}
		exits++
		for b := blk; !needed[b]; b = a.flow.Idom[b] {
			a.w.Add(1)
			needed[b] = true
			if a.flow.Idom[b] == b {
				break
			}
		}
	}
	vars := len(a.pt.rows)
	if exits*vars > writes*bits.Len(uint(vars)) {
		return nil, false
	}
	children := make([][]int, nb)
	var roots []int
	for _, blk := range order { // reverse postorder: a block's dominator is before it, so children are in that order
		a.w.Add(1)
		switch d := a.flow.Idom[blk]; {
		case !needed[blk]:
		case d == blk:
			roots = append(roots, blk)
		default:
			children[d] = append(children[d], blk)
		}
	}
	t := cf.ps.t
	outCur = make([]trieID, nb)
	cur := map[int]uint32{} // variable → its node code at the point of the walk
	type undo struct {
		v    int
		code uint32
		had  bool
	}
	var log []undo
	write := func(v int, code uint32) {
		old, had := cur[v]
		log = append(log, undo{v: v, code: old, had: had})
		cur[v] = code
	}
	type frame struct{ blk, next, mark int }
	for _, root := range roots {
		a.w.Add(1)
		stack := []frame{{blk: root, mark: -1}}
		for len(stack) > 0 {
			a.w.Add(1)
			f := &stack[len(stack)-1]
			if f.mark < 0 { // entering the block: its merges, then its writes in order
				f.mark = len(log)
				for _, v := range merges[f.blk] {
					a.w.Add(1)
					write(v, cf.nops+uint32(f.blk))
				}
				sp := a.b.Blocks.Ops[f.blk]
				for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
					a.w.Add(1)
					if !a.live[i] {
						continue
					}
					for _, v := range plans[i].defs {
						a.w.Add(1)
						write(v, uint32(i))
					}
				}
				if e := a.b.Blocks.Exit[f.blk]; e == model.ExitReturn && a.exits[f.blk] {
					keys := make([]uint64, 0, len(cur))
					for v, code := range cur {
						a.w.Add(1)
						keys = append(keys, pairKey(v, code))
					}
					slices.Sort(keys)
					outCur[f.blk] = t.fromSorted(keys, a.w)
				}
			}
			if f.next < len(children[f.blk]) {
				c := children[f.blk][f.next]
				f.next++
				stack = append(stack, frame{blk: c, mark: -1})
				continue
			}
			for len(log) > f.mark { // leaving the block: restore the map its dominator had
				a.w.Add(1)
				u := log[len(log)-1]
				log = log[:len(log)-1]
				if u.had {
					cur[u.v] = u.code
				} else {
					delete(cur, u.v)
				}
			}
			stack = stack[:len(stack)-1]
		}
	}
	return outCur, true
}

// exitSet joins the maps at the ends of the live return exits (each after its cleanup op; the recovered-return
// block's when a deferred call may recover) into the exit set: a variable they map to different nodes, or that some do not map, maps to its merge at the exit join. A
// shared variable and the other-code variable are kept; a private variable only when its owner is a member of a
// returned value's origins.
func (cf *callFlow) exitSet(outCur []trieID, oc int) {
	a := cf.a
	t := cf.ps.t
	returned := a.returnedPrivate()
	keep := func(h uint64) bool {
		o := a.pt.rows[h].owner
		return int(h) == oc || o == 0 || returned[o-1]
	}
	kept := map[trieID]trieID{}
	var ends []trieID
	for blk, e := range a.b.Blocks.Exit {
		a.w.Add(1)
		if e == model.ExitReturn && a.exits[blk] { // the recovered-return block's exit too, when it is reachable
			end := t.filterHigh(outCur[blk], keep, kept, a.w)
			cf.exits, cf.ends, ends = append(cf.exits, blk), append(cf.ends, cf.ps.ofRoot(end)), append(ends, end)
		}
	}
	if len(cf.exits) == 0 {
		return
	}
	code := uint64(cf.exitCode())
	j := &highJoin{t: t, w: a.w, conflict: func(h uint64) uint64 { return h<<32 | code }, joins: map[[2]trieID]trieID{}, remaps: map[trieID]trieID{}}
	c := ends[0]
	for _, e := range ends[1:] {
		a.w.Add(1)
		c = j.join(c, e)
	}
	cf.exit = cf.ps.ofRoot(c)
}

// returnedPrivate marks the private objects that are members of a returned value's origins (in the last solve):
// their variables are part of the exit state. None before privacy is decided.
func (a *fn) returnedPrivate() []bool {
	if a.exp == nil {
		if a.first != nil {
			// privacy assumed before the first solve: no solve has named what is returned; firstHolds requires the
			// decided exposure to return none of them
			return make([]bool, len(a.first.priv))
		}
		return nil
	}
	out := make([]bool, len(a.exp.priv))
	a.returnRows(func(_ int, _ uint32, _ model.Operand, s setID) {
		for _, r := range a.closedMembersOf(s) {
			a.w.Add(1)
			ob := a.org.os.rows[r]
			if p, ok := a.exp.priv[objKey{kind: ob.kind, op: ob.op}]; ok {
				out[p] = true
			}
		}
	})
	return out
}

// closedMembersOf is set s's members; none for an Open set.
func (a *fn) closedMembersOf(s setID) []uint32 {
	if _, open := a.org.ss.isOpen(s); open {
		return nil
	}
	return a.org.ss.at(s)
}

// copyInto is trie n of src as a trie of dst (the same keys), each src node copied once (copied). The pending sets
// live in their own tries, apart from the pair maps (a variable's key could equal a pair's), and are copied into the
// maps' tries for restrictHigh.
func copyInto(dst, src *tries, n trieID, copied map[trieID]trieID, w *work) trieID {
	if n == 0 {
		return 0
	}
	if r, ok := copied[n]; ok {
		return r
	}
	w.Add(1)
	x := src.nodes[n]
	var r trieID
	if x.kind == trieLeaf {
		r = dst.leaf(x.key)
	} else {
		r = dst.branch(x.key, x.bit, copyInto(dst, src, x.l, copied, w), copyInto(dst, src, x.r, copied, w))
	}
	copied[n] = r
	return r
}

// mergeUses are, per block, the variables whose merge at that block a call set names: each set's trie nodes are
// visited once over all sets.
func (cf *callFlow) mergeUses() map[int][]int {
	t := cf.ps.t
	out := map[int][]int{}
	seen := map[trieID]bool{}
	var visit func(n trieID)
	visit = func(n trieID) {
		if n == 0 || seen[n] {
			return
		}
		seen[n] = true
		cf.a.w.Add(1)
		x := t.nodes[n]
		if x.kind == trieBranch {
			visit(x.l)
			visit(x.r)
			return
		}
		if code := uint32(x.key); code >= cf.nops {
			out[int(code-cf.nops)] = append(out[int(code-cf.nops)], int(x.key>>32))
		}
	}
	for _, s := range cf.set {
		cf.a.w.Add(1)
		visit(cf.ps.root[s])
	}
	visit(cf.ps.root[cf.exit])
	for _, e := range cf.ends { // the exit merges' inputs: each exit block's set
		cf.a.w.Add(1)
		visit(cf.ps.root[e])
	}
	return out
}

// record writes the call sets: per other-code op with a set, its row of Calls; the sets over their pairs in
// CallSets, each pair (variable, node) a CallPairs row in the order the sets first reach it; the pairs' order by
// node. A merge code resolves to the merge placement placed for the pair's variable at that block; a merge it did
// not place fails the function (the row would name another node).
func (cf *callFlow) record(x *model.AcrossFacts, m *memory) error {
	a := cf.a
	var missing error
	merges := map[[2]int]uint32{} // (block, variable) → merge row
	for r, blk := range m.pl.Block {
		a.w.Add(1)
		merges[[2]int{blk, m.pl.Var[r]}] = uint32(r)
	}
	exitMerge := map[int]uint32{} // variable → its merge row at the exit join
	node := func(v int, code uint32) (model.MemNodeKind, uint32) {
		switch {
		case code < cf.nops:
			return model.MemDef, code
		case code == cf.exitCode():
			return model.MemMerge, exitMerge[v]
		}
		r, ok := merges[[2]int{int(code - cf.nops), v}]
		if !ok && missing == nil {
			missing = fmt.Errorf("%w: a call set names the merge of variable %d at block %d, which placement did not place",
				store.ErrCorrupt, v, code-cf.nops)
		}
		return model.MemMerge, r
	}
	cf.exitMerges(x, node, exitMerge)
	pairRow := map[uint64]uint32{}
	pairs := &x.CallPairs
	row := func(k uint64) uint32 {
		if r, ok := pairRow[k]; ok {
			return r
		}
		v := int(k >> 32)
		kind, ref := node(v, uint32(k))
		r := uint32(len(pairs.Partition))
		pairs.Partition, pairs.Kind, pairs.Ref = append(pairs.Partition, uint32(v)), append(pairs.Kind, kind), append(pairs.Ref, ref)
		pairRow[k] = r
		return r
	}
	for i, s := range cf.set {
		a.w.Add(1)
		if s != emptySet {
			x.Calls.Op, x.Calls.Set = append(x.Calls.Op, model.OpIx(i)), append(x.Calls.Set, s)
		}
	}
	if cf.exit != emptySet {
		x.Exits.Block, x.Exits.Set = append(x.Exits.Block, model.NoBlock), append(x.Exits.Set, cf.exit)
		if len(cf.exits) > 1 { // the join's merges take their inputs from each exit block's set
			for n, blk := range cf.exits {
				a.w.Add(1)
				x.Exits.Block, x.Exits.Set = append(x.Exits.Block, model.BlockIx(blk)), append(x.Exits.Set, cf.ends[n])
			}
		}
	}
	cf.ps.storeInto(&x.CallSets, [][]setID{x.Calls.Set, x.Exits.Set}, row)
	pairs.ByNode = a.byNode(pairs.Kind, pairs.Ref, pairs.Partition)
	return missing
}

// exitMerges writes the merges at the exit join (MemMerges rows with Block NoBlock and no MemIn rows: their inputs
// are the variable's pairs in each exit block's set, AcrossExits): per variable the exit set maps to one, and the
// other-code node at the join. node resolves a node code; the rows are numbered after placement's.
func (cf *callFlow) exitMerges(x *model.AcrossFacts, node func(v int, code uint32) (model.MemNodeKind, uint32), rows map[int]uint32) {
	a := cf.a
	ok, oref := model.MemEntry, uint32(0)
	oc := -1
	for v, p := range a.pt.rows {
		a.w.Add(1)
		if p == otherCodeVar {
			oc = v
		}
	}
	n := 0
	cf.ps.t.each(cf.ps.root[cf.exit], a.w, func(k uint64) {
		v := int(k >> 32)
		if k&0xFFFFFFFF != uint64(cf.exitCode()) {
			if v == oc {
				ok, oref = node(oc, uint32(k))
			}
			return
		}
		rows[v] = uint32(len(x.MemMerges.Block))
		x.MemMerges.Block, x.MemMerges.Partition = append(x.MemMerges.Block, model.NoBlock), append(x.MemMerges.Partition, uint32(v))
		x.MemMerges.In = append(x.MemMerges.In, model.Span{Off: uint32(len(x.MemIn.From))})
		n++
	})
	if r, merged := rows[oc]; merged {
		ok, oref = model.MemMerge, r
	}
	for range n {
		a.w.Add(1)
		x.MemMerges.Other, x.MemMerges.OtherRef = append(x.MemMerges.Other, ok), append(x.MemMerges.OtherRef, oref)
	}
}
