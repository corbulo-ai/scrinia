package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The forward follow's lookups of stored rows that do not depend on the fact asking: a function's callers, and one
// variable's node at each of a function's exits. A follow asks them for every written cell at every call it gates
// and at every exit it leaves, so each is read from the stored rows once per run and kept: read per ask, the exits
// of a callee with E exits and P variables cost E·E·P rows for each cell handed past it, and a function's callers
// were found again, by every callee of every call of it, for each cell at each of its exit nodes (on a Go service of
// 11,946 callables: 142 of the reach run's 375 s). They hold what the held graph and the across facts state, never
// the reach record.

// exitNodes are one variable's nodes at a function's exits: per return exit (in Exits order) its node there, the
// exits by node, and the node at the join of the normal returns.
type exitNodes struct {
	blocks bool                    // some exit is a return block's
	node   []cellbind.Node         // per exit row: the variable's node (zero when the set lists none of it)
	has    []bool                  // per exit row: its set lists a node of the variable
	at     map[cellbind.Node][]int // node → the return exits (rows) whose node of the variable it is
	join   cellbind.Node           // the node at the join of the normal returns (cellbind.ExitPair); joined: it has one
	joined bool
}

// callerSite is one call of a function (Graph.callerSites).
type callerSite struct {
	site   uint32
	viaSet bool
	back   uint32 // the operand whose method the function is when a library calls it there (backSlot)
}

// exitsOf are the nodes of variable part at g's exits, made once per (function, variable).
func (r *run) exitsOf(g *fnInfo, part uint32) *exitNodes {
	k := [2]uint32{r.gr.callableOf(g), part}
	if en, ok := r.fw.exits[k]; ok {
		return en
	}
	y := g.x
	en := &exitNodes{node: make([]cellbind.Node, len(y.Exits.Block)), has: make([]bool, len(y.Exits.Block)), at: map[cellbind.Node][]int{}}
	pair := func(s model.SetID) (found cellbind.Node, ok bool) {
		cellbind.ForPairs(y, s, func(p uint32) {
			r.fw.lookups++
			if y.CallPairs.Partition[p] == part {
				found, ok = cellbind.Node{Kind: y.CallPairs.Kind[p], Ref: y.CallPairs.Ref[p]}, true
			}
		})
		return found, ok
	}
	en.join, en.joined = cellbind.ExitPair(y, part)
	r.fw.lookups++
	for e, blk := range y.Exits.Block {
		if blk == model.NoBlock {
			continue
		}
		en.blocks = true
		n, ok := pair(y.Exits.Set[e])
		en.node[e], en.has[e] = n, ok
		en.at[n] = append(en.at[n], e) // a set listing none of the variable states its zero node
	}
	r.fw.exits[k] = en
	r.fw.made += capacity.AllocBytes(capacity.SizeOf[exitNodes]()) + sliceHeld(en.node) + sliceHeld(en.has) + listsHeld(en.at)
	return en
}

// returnsOf are g's return rows by exit block, made once per function.
func (r *run) returnsOf(g *fnInfo) map[model.BlockIx][]int {
	owner := r.gr.callableOf(g)
	if m, ok := r.fw.returns[owner]; ok {
		return m
	}
	m := map[model.BlockIx][]int{}
	for k, blk := range g.x.Returns.Block {
		r.fw.lookups++
		m[blk] = append(m[blk], k)
	}
	r.fw.returns[owner] = m
	r.fw.made += listsHeld(m)
	return m
}

// eachForwardAt is eachForward's steps through call site site alone (a step's Slot), read off the index of fact f's
// steps by site that forwardSteps makes with them: a summary replayed for one incoming call takes only that call's
// steps (subtab.go pops). A function whose exit hands a cell to each of its C callers has C steps there, and each
// replay scanned them all before (C·C per summary: 2.9 billion steps scanned for 112 million replays on a Go service
// of 11,946 callables).
func (r *run) eachForwardAt(dir Adjacency, f fact, fam graphaccess.Family, site uint32, take func(a *Adj, k uint32)) {
	if dir != In || fam != FamCellSegment && fam != FamCellCaller && fam != FamCellCall && fam != FamLibCell {
		return
	}
	r.forwardTables()
	key := forwardKeyOf(f, fam)
	ks, ok := r.fw.bySite[forwardSite{key, site}]
	if !ok {
		if _, made := r.fw.at[key]; made {
			return // the fact's steps are made and indexed: none is through site
		}
		r.forwardSteps(f, fam) // makes and indexes them
		ks = r.fw.bySite[forwardSite{key, site}]
	}
	for _, k := range ks {
		take(&r.fw.adj, k)
	}
}

// forwardSite keys one fact's made forward steps of one family through one call site.
type forwardSite struct {
	forwardKey
	site uint32
}

// sitesCalling are the calls of repository callable g (Graph.callerSites, held once per callable), read-only.
func (r *run) sitesCalling(g uint32) []callerSite {
	cs := r.gr.callers.of(r.gr, g)
	r.fw.lookups += cs.reads
	return cs.sites
}
