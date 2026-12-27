package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The recovered-return block (spec 6 row 45): where a function
// with a defer statement returns after a deferred call recovered a panic. No edge enters it: the panic can come
// after any op, so at its start every variable's node is a memory merge over all of that variable's definitions in
// the rest of the body and the entry (each definition is an input of one merge: the rows are linear in the writes).
// Its ops are the cleanup op (the deferred calls run there: an other-code op), a read of each named result (a read
// of a cell when the result's storage is one) or the zero value of an unnamed one, and the return; its exit set is
// part of the exit join, and its returned values are Returns rows.

// recoveredBlock is the body's recovered-return block when it is reachable: derive gave it its return row
// (EdgeCReturn from it), which it does exactly when a deferred call may recover; -1 otherwise.
func recoveredBlock(b *model.Body, d *model.Derived, w *work) int {
	e := &d.Edges
	for n, k := range e.Kind {
		w.Add(1)
		if blk := e.From[n]; k == model.EdgeCReturn && blk < uint32(len(b.Blocks.Flags)) && b.Blocks.Flags[blk]&model.BlockRecovered != 0 {
			return int(blk)
		}
	}
	return -1
}

// recoveredVars are the variables some live op outside the recovered-return block defines, in variable order: the
// variables merged at its start.
func (a *fn) recoveredVars(plans []opPlan) []int {
	defined := map[int]bool{}
	for i := range plans {
		a.w.Add(1)
		if !a.live[i] || a.opBlock[i] == a.recovered {
			continue
		}
		for _, v := range plans[i].defs {
			a.w.Add(1)
			defined[v] = true
		}
	}
	out := make([]int, 0, len(defined))
	for v := range defined {
		a.w.Add(1)
		out = append(out, v)
	}
	sort.Ints(out)
	return out
}

// recoveredMemory places the recovered-return block's memory after placement: per variable some op outside it
// defines, a merge at its start whose inputs are the entry (from the entry block) and every definition of the
// variable (from the definition's block), in op order; the block's other-code node at its start is that merge of
// the other-code variable; then its ops' uses and definitions in order, each use reached by the block's own
// definition before it, else by the variable's merge, else by the entry.
func (a *fn) recoveredMemory(m *memory, plans []opPlan, oc int) {
	rb := a.recovered
	if rb < 0 {
		return
	}
	defsOf := map[int][]int{}
	for _, d := range m.defs {
		a.w.Add(1)
		defsOf[d.v] = append(defsOf[d.v], d.op)
	}
	cur := map[int]uint32{} // variable → the value reaching the next op of the block
	for _, v := range a.recoveredVars(plans) {
		a.w.Add(1)
		ops := defsOf[v]
		sort.Ints(ops)
		in, from := []uint32{model.NoIndex}, []int{0}
		for _, op := range ops {
			a.w.Add(1)
			in, from = append(in, uint32(op)), append(from, a.opBlock[op])
		}
		r := len(m.pl.Block)
		m.pl.Block, m.pl.Var, m.pl.In, m.pl.From = append(m.pl.Block, rb), append(m.pl.Var, v), append(m.pl.In, in), append(m.pl.From, from)
		cur[v] = m.base + uint32(r)
	}
	reached := func(v int) uint32 {
		if n, ok := cur[v]; ok {
			return n
		}
		return model.NoIndex
	}
	m.blockOther[rb] = len(m.uses)
	m.uses, m.reach = append(m.uses, oc), append(m.reach, reached(oc))
	sp := a.b.Blocks.Ops[rb]
	for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
		a.w.Add(1)
		m.pos[i] = -1
		pl := &plans[i]
		m.ops[i].off = uint32(len(m.uses))
		at := map[int]int{}
		use := func(v int) int {
			if u, ok := at[v]; ok {
				return u
			}
			u := len(m.uses)
			at[v] = u
			m.uses, m.reach = append(m.uses, v), append(m.reach, reached(v))
			return u
		}
		for _, v := range pl.uses {
			a.w.Add(1)
			if u := use(v); v == oc && pl.writes {
				m.pos[i] = u
			}
		}
		m.ops[i].nRead = uint32(pl.nRead)
		for n, v := range pl.defs {
			a.w.Add(1)
			u := use(v)
			if !m.defines(i, v) {
				m.defAt[[2]int{i, v}] = len(m.defs)
				m.defs = append(m.defs, opDef{op: i, v: v, use: u, acc: pl.defAcc[n], cover: pl.cover[n]})
			}
		}
		for _, v := range pl.defs {
			a.w.Add(1)
			cur[v] = uint32(i)
		}
		m.ops[i].n = uint32(len(m.uses)) - m.ops[i].off
	}
}

// recoveredSets runs the call-set pass over the recovered-return block (callSets): at its start every variable of
// recoveredVars maps to its merge there and every shared one is pending (written since the other-code node before
// it on some path); then its ops in order. It sets the block's other-code ops' maps and pending sets and its end
// map.
func (cf *callFlow) recoveredSets(plans []opPlan, oc int, cur, pend, outCur []trieID, vt *tries) {
	a := cf.a
	rb := a.recovered
	if rb < 0 {
		return
	}
	t := cf.ps.t
	c, p := trieID(0), trieID(0)
	for _, v := range a.recoveredVars(plans) {
		a.w.Add(1)
		c = t.merge(c, t.leaf(pairKey(v, cf.nops+uint32(rb))), a.w)
		if v != oc && a.pt.rows[v].owner == 0 {
			p = vt.merge(p, vt.leaf(uint64(v)), a.w)
		}
	}
	sp := a.b.Blocks.Ops[rb]
	for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
		a.w.Add(1)
		if plans[i].other {
			cur[i], pend[i] = c, p
			p = 0
		}
		for _, v := range plans[i].defs {
			a.w.Add(1)
			c = t.merge(t.removeHigh(c, uint64(v), a.w), t.leaf(pairKey(v, uint32(i))), a.w)
			if v != oc && a.pt.rows[v].owner == 0 {
				p = vt.merge(p, vt.leaf(uint64(v)), a.w)
			}
		}
	}
	outCur[rb] = c
}
