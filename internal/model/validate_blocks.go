package model

import (
	"fmt"
	"slices"
	"sort"
)

// jumpKinds are the edge kinds a Jump exit may take.
var jumpKinds = []EdgeKind{EdgeCNext, EdgeCBack, EdgeCBreak, EdgeCContinue, EdgeCGoto, EdgeCFallthrough}

func (c *checker) blocks(b *Body) {
	bl := &b.Blocks
	if !c.table("Blocks", bl) || !c.table("Succs", &b.Succs) {
		return
	}
	n := len(bl.Exit)
	if n == 0 {
		c.failf("body has no entry block")
		return
	}
	c.cover(b)
	for i := 0; i < n; i++ {
		c.block(b, BlockIx(i))
	}
	c.recovered(b)
}

// recovered checks the recovered-return block: at most one, never the entry, a Return whose first op is the cleanup
// op, entered by no successor edge.
func (c *checker) recovered(b *Body) {
	bl := &b.Blocks
	at := NoBlock
	for i, f := range bl.Flags {
		c.enum(fmt.Sprintf("block %d", i), f)
		if f&BlockRecovered == 0 {
			continue
		}
		if at != NoBlock {
			c.failf("blocks %d and %d are both recovered-return blocks", at, i)
		}
		at = BlockIx(i)
		w := fmt.Sprintf("recovered block %d", i)
		if i == 0 {
			c.failf("%s: the entry block", w)
		}
		if bl.Exit[i] != ExitReturn {
			c.failf("%s: exit %v, want a return", w, bl.Exit[i])
		}
		if sp := bl.Ops[i]; sp.N == 0 || int(sp.Off) >= len(b.Ops.Kind) || b.Ops.Kind[sp.Off] != OpCleanup {
			c.failf("%s: does not start with the cleanup op", w)
		}
	}
	if at == NoBlock {
		return
	}
	for _, to := range b.Succs.To {
		if to == at {
			c.failf("recovered block %d has a predecessor", at)
		}
	}
}

// cover checks that the blocks' op runs partition the op table.
func (c *checker) cover(b *Body) {
	spans := append([]Span(nil), b.Blocks.Ops...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].Off < spans[j].Off })
	next := uint32(0)
	for _, sp := range spans {
		if sp.N == 0 {
			continue
		}
		if sp.Off != next {
			c.failf("block op runs leave a gap or overlap at op %d", next)
			return
		}
		next = sp.Off + sp.N
	}
	if int(next) != len(b.Ops.Kind) {
		c.failf("block op runs cover %d of %d ops", next, len(b.Ops.Kind))
	}
}

func (c *checker) block(b *Body, i BlockIx) {
	bl := &b.Blocks
	w := fmt.Sprintf("block %d (%v)", i, bl.Exit[i])
	if !c.span(w+" args", bl.Args[i], len(b.Operands)) || !c.span(w+" succs", bl.Succs[i], len(b.Succs.To)) {
		return
	}
	if !bl.Prov[i].Valid() {
		c.failf("%s: invalid provenance %+v", w, bl.Prov[i])
	}
	args := b.Operands[bl.Args[i].Off : bl.Args[i].Off+bl.Args[i].N]
	for j, a := range args {
		c.operand(b, fmt.Sprintf("%s arg %d", w, j), slot("Value", OperandVal), a)
	}
	sp := bl.Succs[i]
	to := b.Succs.To[sp.Off : sp.Off+sp.N]
	kinds := b.Succs.Kind[sp.Off : sp.Off+sp.N]
	for j := range to {
		if int(to[j]) >= len(bl.Exit) {
			c.failf("%s: successor %d outside %d blocks", w, to[j], len(bl.Exit))
		}
		if kinds[j].Family() != FamilyControl {
			c.failf("%s: successor edge kind %v is not a control kind", w, kinds[j])
		}
	}
	c.exitShape(w, bl.Exit[i], len(args), kinds)
	if bl.Exit[i] == ExitSelect {
		c.selectArms(b, w, to, kinds)
	}
}

// selectArms checks that the first op of every SelectArm successor block is that arm's communication op (a send or
// a receive): which communication an arm waits on is that op, and its channel is the op's operand.
func (c *checker) selectArms(b *Body, w string, to []BlockIx, kinds []EdgeKind) {
	for j, k := range kinds {
		if k != EdgeCSelectArm || int(to[j]) >= len(b.Blocks.Ops) {
			continue
		}
		sp := b.Blocks.Ops[to[j]]
		if sp.N == 0 || int(sp.Off) >= len(b.Ops.Kind) {
			c.failf("%s: select arm %d (block %d) has no communication op", w, j, to[j])
			continue
		}
		if first := b.Ops.Kind[sp.Off]; first != OpChanSend && first != OpChanRecv {
			c.failf("%s: select arm %d (block %d) starts with %v, not its communication op", w, j, to[j], first)
		}
	}
}

// exitShape checks the number of exit values and the successor kinds each exit kind requires.
func (c *checker) exitShape(w string, e ExitKind, nargs int, kinds []EdgeKind) {
	want := func(args int, succ bool) {
		if nargs != args {
			c.failf("%s: %d exit values, want %d", w, nargs, args)
		}
		if !succ {
			c.failf("%s: successor kinds %v do not fit the exit", w, kinds)
		}
	}
	switch e {
	case ExitJump:
		want(0, len(kinds) == 1 && slices.Contains(jumpKinds, kinds[0]))
	case ExitBranch:
		want(1, len(kinds) == 2 && kinds[0] == EdgeCTrue && kinds[1] == EdgeCFalse)
	case ExitReturn:
		if len(kinds) != 0 {
			c.failf("%s: a return has no successors", w)
		}
	case ExitPanic:
		want(1, len(kinds) == 0)
	case ExitSelect:
		ok := true
		for j, k := range kinds {
			last := j == len(kinds)-1
			if k != EdgeCSelectArm && (k != EdgeCDefault || !last) {
				ok = false
			}
		}
		want(0, ok)
	case ExitNoReturn:
		want(0, len(kinds) == 0)
	case ExitInvalid:
		c.failf("%s: block has no exit", w)
	default:
		c.failf("%s: undefined exit kind", w)
	}
}
