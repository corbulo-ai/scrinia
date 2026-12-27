package model

import (
	"fmt"
	"slices"
)

func (c *checker) regions(b *Body, ns int) {
	r := &b.Regions
	if !c.table("Regions", r) {
		return
	}
	n := len(r.Kind)
	nb := len(b.Blocks.Exit)
	sound := true
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("region %d", i)
		c.enum(w, r.Kind[i])
		c.enum(w, r.Flags[i])
		c.str(w, r.Label[i], ns, true)
		if int(r.Head[i]) >= nb {
			c.failf("%s: head block %d outside %d", w, r.Head[i], nb)
			sound = false
		}
		if r.After[i] != NoBlock && int(r.After[i]) >= nb {
			c.failf("%s: after block %d outside %d", w, r.After[i], nb)
		}
		sound = c.regionShape(b, RegionIx(i), w) && sound
	}
	// the block checks report ragged block columns and out-of-range successors and op runs
	if sound && len(b.Blocks.Try) == nb && c.blocksInRange(b) && c.acyclic(b) {
		c.protection(b)
	}
}

// regionShape checks one region's kind-specific columns and reports whether its block and region references are in
// range (the protection checks rely on them).
func (c *checker) regionShape(b *Body, i RegionIx, w string) bool {
	r := &b.Regions
	k, nb, n := r.Kind[i], len(b.Blocks.Exit), len(r.Kind)
	if k != RegionTry {
		if r.Handler[i] != NoBlock || r.Finally[i] != NoBlock || r.Parent[i] != NoRegion {
			c.failf("%s: only a protected region has a handler, a finaliser or a parent", w)
		}
		return true
	}
	if (r.Handler[i] == NoBlock) == (r.Finally[i] == NoBlock) {
		c.failf("%s: a protected region has exactly one of a handler and a finaliser", w)
	}
	ok := true
	for _, x := range []BlockIx{r.Handler[i], r.Finally[i]} {
		if x != NoBlock && int(x) >= nb {
			c.failf("%s: handler or finaliser block %d outside %d", w, x, nb)
			ok = false
		}
	}
	if p := r.Parent[i]; p != NoRegion && (int(p) >= n || r.Kind[p] != RegionTry) {
		c.failf("%s: parent %d is not a protected region", w, p)
		ok = false
	}
	return ok
}

// acyclic checks that following Parent from any region ends, and that every block's protecting region is a
// RegionTry; it reports whether both hold.
func (c *checker) acyclic(b *Body) bool {
	r := &b.Regions
	n := len(r.Kind)
	ok := true
	for i := 0; i < n; i++ {
		x, steps := RegionIx(i), 0
		for x != NoRegion && steps <= n {
			x, steps = r.Parent[x], steps+1
		}
		if x != NoRegion {
			c.failf("region %d: its parent chain is a cycle", i)
			ok = false
		}
	}
	for bi, t := range b.Blocks.Try {
		if t != NoRegion && (int(t) >= n || r.Kind[t] != RegionTry) {
			c.failf("block %d: protecting region %d is not a protected region", bi, t)
			ok = false
		}
	}
	return ok
}

// blocksInRange reports whether every block's op run and successors are rows of the body (blocks reports them).
func (c *checker) blocksInRange(b *Body) bool {
	bl, nb := &b.Blocks, len(b.Blocks.Exit)
	if len(bl.Ops) != nb || len(bl.Succs) != nb || len(b.Succs.To) != len(b.Succs.Kind) {
		return false
	}
	for i := 0; i < nb; i++ {
		if sp := bl.Ops[i]; uint64(sp.Off)+uint64(sp.N) > uint64(len(b.Ops.Kind)) {
			return false
		}
		sp := bl.Succs[i]
		if uint64(sp.Off)+uint64(sp.N) > uint64(len(b.Succs.To)) {
			return false
		}
		for _, to := range b.Succs.To[sp.Off : sp.Off+sp.N] {
			if int(to) >= nb {
				return false
			}
		}
	}
	return true
}

// chain is the protected regions holding block x, innermost first.
func chain(b *Body, x BlockIx) []RegionIx {
	var out []RegionIx
	for t := b.Blocks.Try[x]; t != NoRegion; t = b.Regions.Parent[t] {
		out = append(out, t)
	}
	return out
}

// protection checks the protected regions against the blocks: a region's head is inside it, its handler and
// finaliser run in its parent's scope and start with OpCatch, OpCatch appears nowhere else, and control enters a
// region only at its head.
func (c *checker) protection(b *Body) {
	r := &b.Regions
	entries := map[BlockIx]bool{}
	for i := range r.Kind {
		if r.Kind[i] != RegionTry {
			continue
		}
		w := fmt.Sprintf("region %d", i)
		if !slices.Contains(chain(b, r.Head[i]), RegionIx(i)) {
			c.failf("%s: its head block %d is not protected by it", w, r.Head[i])
		}
		for _, x := range []BlockIx{r.Handler[i], r.Finally[i]} {
			if x == NoBlock {
				continue
			}
			entries[x] = true
			if b.Blocks.Try[x] != r.Parent[i] {
				c.failf("%s: handler or finaliser block %d is protected by %d, not by the region's parent", w, x, b.Blocks.Try[x])
			}
			if sp := b.Blocks.Ops[x]; sp.N == 0 || b.Ops.Kind[sp.Off] != OpCatch {
				c.failf("%s: handler or finaliser block %d does not start with a Catch", w, x)
			}
		}
	}
	for bi, sp := range b.Blocks.Ops {
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			if b.Ops.Kind[j] == OpCatch && (j != sp.Off || !entries[BlockIx(bi)]) {
				c.failf("op %d (Catch): not the first op of a handler or finaliser block", j)
			}
		}
		from := chain(b, BlockIx(bi))
		ss := b.Blocks.Succs[bi]
		for _, to := range b.Succs.To[ss.Off : ss.Off+ss.N] {
			for _, t := range chain(b, to) {
				if !slices.Contains(from, t) && r.Head[t] != to {
					c.failf("block %d: enters region %d at block %d, not at its head", bi, t, to)
				}
			}
		}
	}
}
