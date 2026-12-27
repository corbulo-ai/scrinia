package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// famOrder is the rows' indices sorted by family (a counting sort, stable): filling a CSR in this order leaves each
// node's run sorted by family.
func famOrder(rows []row) []uint32 {
	var count [famCount + 1]uint32
	for i := range rows {
		count[rows[i].fam+1]++
	}
	for f := 1; f <= int(famCount); f++ {
		count[f] += count[f-1]
	}
	out := make([]uint32, len(rows))
	for i := range rows {
		f := rows[i].fam
		out[count[f]] = uint32(i)
		count[f]++
	}
	return out
}

// build is the CSR of rows over n nodes, by source (reverse: by target), taking rows in order.
func build(rows []row, order []uint32, n int, reverse bool) Adj {
	a := Adj{Off: make([]uint32, n+1)}
	src := func(r *row) uint32 {
		if reverse {
			return r.to
		}
		return r.from
	}
	for i := range rows {
		a.Off[src(&rows[i])+1]++
	}
	for i := 1; i <= n; i++ {
		a.Off[i] += a.Off[i-1]
	}
	m := len(rows)
	a.To, a.Fam, a.Kind = make([]uint32, m), make([]graphaccess.Family, m), make([]model.EdgeKind, m)
	a.Compl, a.Reason, a.Flag = make([]model.Completeness, m), make([]model.Reason, m), make([]uint8, m)
	a.Slot, a.Aux = make([]uint32, m), make([]uint32, m)
	fill := append([]uint32(nil), a.Off[:n]...)
	for _, i := range order {
		r := &rows[i]
		s := src(r)
		k := fill[s]
		fill[s]++
		a.To[k] = r.to
		if reverse {
			a.To[k] = r.from
		}
		a.Fam[k], a.Kind[k], a.Compl[k], a.Reason[k], a.Flag[k], a.Slot[k], a.Aux[k] = r.fam, r.kind, r.compl, r.reason, r.flag, r.slot, r.aux
	}
	return a
}

// addRows is a with rows added, as build places them over a's nodes after a's own rows: each node's edges in family
// order, a family's edges of a before those of rows.
func addRows(a *Adj, rows []row, reverse bool) Adj {
	return replaceFamilies(a, nil, rows, reverse)
}

// replaceFamilies is a with every edge of the families fams replaced by rows (all of those families), as build places
// them over a's nodes (reverse: by target): each node's edges in family order, a family's edges in the rows' order.
func replaceFamilies(a *Adj, fams map[graphaccess.Family]bool, rows []row, reverse bool) Adj {
	n := len(a.Off) - 1
	nb := build(rows, famOrder(rows), n, reverse)
	out := Adj{Off: make([]uint32, n+1)}
	for v := 0; v < n; v++ {
		kept := uint32(0)
		for k := a.Off[v]; k < a.Off[v+1]; k++ {
			if !fams[a.Fam[k]] {
				kept++
			}
		}
		out.Off[v+1] = out.Off[v] + kept + nb.Off[v+1] - nb.Off[v]
	}
	m := out.Off[n]
	out.To, out.Fam, out.Kind = make([]uint32, m), make([]graphaccess.Family, m), make([]model.EdgeKind, m)
	out.Compl, out.Reason, out.Flag = make([]model.Completeness, m), make([]model.Reason, m), make([]uint8, m)
	out.Slot, out.Aux = make([]uint32, m), make([]uint32, m)
	put := func(at uint32, src *Adj, k uint32) {
		out.To[at], out.Fam[at], out.Kind[at], out.Compl[at] = src.To[k], src.Fam[k], src.Kind[k], src.Compl[k]
		out.Reason[at], out.Flag[at], out.Slot[at], out.Aux[at] = src.Reason[k], src.Flag[k], src.Slot[k], src.Aux[k]
	}
	for v := 0; v < n; v++ {
		at, k, j := out.Off[v], a.Off[v], nb.Off[v]
		for k < a.Off[v+1] || j < nb.Off[v+1] {
			if k < a.Off[v+1] && fams[a.Fam[k]] {
				k++
				continue
			}
			if j < nb.Off[v+1] && (k == a.Off[v+1] || nb.Fam[j] < a.Fam[k]) {
				put(at, &nb, j)
				j++
			} else {
				put(at, a, k)
				k++
			}
			at++
		}
	}
	return out
}

// adj is the graph's adjacency a rule of adjacency a reads: In the reverse one.
func (gr *Graph) adj(a Adjacency) *Adj {
	if a == In {
		return &gr.Rev
	}
	return &gr.Fwd
}
