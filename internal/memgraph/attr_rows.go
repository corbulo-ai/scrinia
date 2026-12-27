package memgraph

import (
	"math/bits"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// blockTab names the stored table a block's held-row entry is a row of.
type blockTab uint8

const (
	tabReturn blockTab = iota // Derived.Returns, by its Exit block
	tabLoop                   // Derived.Loops, by its Head block
	tabRegion                 // Body.Regions, by its Head block
	tabPred                   // Derived.Preds, the rows of the block's predicate tree, root first
)

// blockEnt is one row of a stored table naming a block.
type blockEnt struct {
	row uint32
	tab blockTab
}

// attrRows are a callable's stored rows by the block or op they name, built once per callable on its first held
// attribute read (Graph.attrRows): a block's returnOrigin, induction, region, regionFlags and pred attributes, and an
// op's noReturn, read the rows of their own block or op here instead of scanning the table per node. Its size
// is one offset per block and one entry per row of the tables it indexes (a pred row once per block whose tree holds
// it): at most the bytes of those tables' own key columns, which the held generation already holds.
type attrRows struct {
	off []uint32   // per block its entries' start in ent; len blocks+1
	ent []blockEnt // per block, by table in blockTab order, rows ascending (a predicate's rows in tree order)
	// cutOp and cutRow are the Cuts rows by their op, ascending (a stable order: rows of one op ascending)
	cutOp, cutRow []uint32
}

// attrRows is f's stored rows by block and op, made on first use; questions asked concurrently share them.
func (gr *Graph) attrRows(f *fnInfo) *attrRows {
	f.rowsOnce.Do(func() { f.rows = buildAttrRows(f, gr.rowWork) })
	return f.rows
}

// buildHeldRows places each row of f's Returns, Loops, Regions, Preds and Cuts tables once: a counting sort by block
// (op for Cuts), linear in the tables' rows, the callable's blocks and ops. work, when set, is told the rows placed.
func buildAttrRows(f *fnInfo, work func(n int)) *attrRows {
	nb := uint32(len(f.b.Blocks.Exit))
	rt, lt, rg, pt, ct := &f.d.Returns, &f.d.Loops, &f.b.Regions, &f.d.Preds, &f.d.Cuts
	// the rows of each block's predicate tree in the order predRows visits them (root, then each child's tree in
	// order, a row once per block); stamp marks a row seen in the current block's tree
	placed := 0
	var predBlk, predRow []uint32
	stamp := make([]uint32, len(pt.Kind))
	var stack []uint32
	for blk := uint32(0); blk < nb && blk < uint32(len(pt.Root)); blk++ {
		if pt.Root[blk] == model.NoIndex {
			continue
		}
		stack = append(stack[:0], pt.Root[blk])
		for len(stack) > 0 {
			r := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			placed++
			if r >= uint32(len(pt.Kind)) || stamp[r] == blk+1 {
				continue
			}
			stamp[r] = blk + 1
			predBlk, predRow = append(predBlk, blk), append(predRow, r)
			sp := pt.Children[r]
			for k := sp.Off + sp.N; k > sp.Off; k-- {
				stack = append(stack, pt.Child[k-1])
			}
		}
	}
	tables := [...]struct {
		tab  blockTab
		rows int
		blk  func(r int) uint32
	}{
		{tabReturn, len(rt.Exit), func(r int) uint32 { return uint32(rt.Exit[r]) }},
		{tabLoop, len(lt.Head), func(r int) uint32 { return uint32(lt.Head[r]) }},
		{tabRegion, len(rg.Head), func(r int) uint32 { return uint32(rg.Head[r]) }},
		{tabPred, len(predBlk), func(r int) uint32 { return predBlk[r] }},
	}
	h := &attrRows{off: make([]uint32, nb+1)}
	for _, t := range tables {
		for r := range t.rows {
			if b := t.blk(r); b < nb {
				h.off[b+1]++
			}
		}
	}
	for b := range nb {
		h.off[b+1] += h.off[b]
	}
	h.ent = make([]blockEnt, h.off[nb])
	next := slices.Clone(h.off[:nb])
	for _, t := range tables {
		for r := range t.rows {
			b := t.blk(r)
			if b >= nb {
				continue
			}
			row := uint32(r)
			if t.tab == tabPred {
				row = predRow[r]
			}
			h.ent[next[b]] = blockEnt{row: row, tab: t.tab}
			next[b]++
		}
		placed += t.rows
	}
	// Cuts by op: a counting sort over the callable's ops (an op past them names no value node, so no read asks it)
	nops := uint32(len(f.b.Ops.Kind))
	cnt := make([]uint32, nops+1)
	for _, op := range ct.Op {
		if uint32(op) < nops {
			cnt[op+1]++
		}
	}
	for i := range nops {
		cnt[i+1] += cnt[i]
	}
	n := cnt[nops]
	h.cutOp, h.cutRow = make([]uint32, n), make([]uint32, n)
	for r, op := range ct.Op {
		if uint32(op) < nops {
			h.cutOp[cnt[op]], h.cutRow[cnt[op]] = uint32(op), uint32(r)
			cnt[op]++
		}
	}
	placed += len(ct.Op)
	if work != nil {
		work(placed)
	}
	return h
}

// blockRows visits the rows of table tab naming block blk, in the order attrRows holds them.
func (gr *Graph) blockRows(f *fnInfo, blk model.BlockIx, tab blockTab, visit func(r uint32)) {
	h := gr.attrRows(f)
	if uint32(blk)+1 >= uint32(len(h.off)) {
		return
	}
	span := h.ent[h.off[blk]:h.off[blk+1]]
	if gr.rowWork != nil {
		gr.rowWork(len(span))
	}
	for _, e := range span {
		if e.tab == tab {
			visit(e.row)
		}
	}
}

// cutRows visits the Cuts rows naming op i, ascending.
func (gr *Graph) cutRows(f *fnInfo, i uint32, visit func(r uint32)) {
	h := gr.attrRows(f)
	k, _ := slices.BinarySearch(h.cutOp, i)
	if gr.rowWork != nil {
		gr.rowWork(bits.Len(uint(len(h.cutOp)))) // the search's steps
	}
	for ; k < len(h.cutOp) && h.cutOp[k] == i; k++ {
		visit(h.cutRow[k])
	}
}
