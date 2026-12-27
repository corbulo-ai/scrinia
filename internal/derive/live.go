package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// Live is where control reaches in a body with stored facts: per op whether it runs (its block is reachable in the
// block graph FlowOf builds and no earlier call of its block never returns), per block whether its exit is reached
// (reachable and not cut), and per op its block. The recovered-return block, which no edge enters, is unreached
// here; derive across makes it live itself.
type Live struct {
	Ops     []bool
	Exits   []bool
	OpBlock []int
}

// LiveOf is body b's Live from its stored facts d and flow, FlowOf(b, d). It charges w one unit per cut row, per
// block and per op.
func LiveOf(b *model.Body, d *model.Derived, flow Flow, w Charge) Live {
	cut := storedCuts(d, w)
	l := Live{Ops: make([]bool, len(b.Ops.Kind)), Exits: make([]bool, len(b.Blocks.Ops)), OpBlock: make([]int, len(b.Ops.Kind))}
	for blk, sp := range b.Blocks.Ops {
		w.Add(1)
		c, isCut := cut[blk]
		l.Exits[blk] = flow.RPONum[blk] >= 0 && !isCut
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			w.Add(1)
			l.OpBlock[i] = blk
			l.Ops[i] = flow.RPONum[blk] >= 0 && (!isCut || int(i) <= c.op)
		}
	}
	return l
}
