package memgraph

import "github.com/corbulo-ai/scrinia/internal/graphaccess"

// The engine's lookups by call site: a Pop under an entry leaves only through the sites that entered it, so
// the work of matching an edge to its entering sites, and an entering site to its edges, is the matching pairs, never
// every edge times every site.

// incomingIndex is one entry's incoming sites by site: the positions in run.inc[e] of each site's arrivals, in order,
// for the first n of them.
type incomingIndex struct {
	n      int
	bySite map[uint32][]int
}

// incomingAt calls visit with every arrival of entry e through call site site, in the order they entered.
func (r *run) incomingAt(e entryKey, site uint32, visit func(ent incoming)) {
	inc := r.inc[e]
	if r.incSite == nil {
		r.incSite = map[entryKey]*incomingIndex{}
	}
	ix := r.incSite[e]
	if ix == nil {
		ix = &incomingIndex{bySite: map[uint32][]int{}}
		r.incSite[e] = ix
	}
	for ; ix.n < len(inc); ix.n++ { // the arrivals since the last lookup
		s := inc[ix.n].site
		ix.bySite[s] = append(ix.bySite[s], ix.n)
	}
	for _, i := range ix.bySite[site] {
		r.res.Scanned++
		visit(inc[i])
	}
}

// slotKey names one node's edges of one family in one direction (or view), as gr.eachEdge visits them.
type slotKey struct {
	a   *Adj
	n   uint32
	fam graphaccess.Family
}

// slotEdge is one edge eachEdge visits: its table (a view's own, or a, eachEdge) and its row.
type slotEdge struct {
	a *Adj
	k uint32
}

// edgesAtSlot calls visit with each edge of family fam at node n in direction a whose slot is site, in the order
// gr.eachEdge visits them: the node's edges of the family are grouped by slot once per run.
func (r *run) edgesAtSlot(a *Adj, n uint32, fam graphaccess.Family, site uint32, visit func(a *Adj, k uint32)) {
	if r.slotEdges == nil {
		r.slotEdges = map[slotKey]map[uint32][]slotEdge{}
	}
	key := slotKey{a: a, n: n, fam: fam}
	by, ok := r.slotEdges[key]
	if !ok {
		by = map[uint32][]slotEdge{}
		r.gr.eachEdge(a, n, fam, func(b *Adj, k uint32) {
			r.res.Scanned++
			by[b.Slot[k]] = append(by[b.Slot[k]], slotEdge{a: b, k: k})
		})
		r.slotEdges[key] = by
	}
	for _, e := range by[site] {
		visit(e.a, e.k)
	}
}
