package memgraph

import (
	"slices"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// placedNodes keeps nodes as answers show them (placeNode), for as long as the graph is held: a node shows the same in every answer,
// and a document asks some dozen small questions about the same operations, as does the next one about the same callers. Each node
// has one slot, and the last one placed there stays, so the table takes no more than its budget.
type placedNodes struct {
	once  sync.Once
	slots []atomic.Pointer[placedNode]
}

type placedNode struct {
	n  uint32
	nd query.Node // its attributes are read by many: get gives a copy
}

// placedShare is which part of the held graph's own bytes the placed nodes may take beside it: enough that on a graph of a million
// operations the functions and calls that questions come to again and again have a slot each.
const placedShare = 8

// placedNodeBytes is what a slot's node takes with its strings, for the number of slots: that of an operation with thirty attributes.
const placedNodeBytes = 1 << 10

func (p *placedNodes) slot(gr *Graph, n uint32) *atomic.Pointer[placedNode] {
	p.once.Do(func() {
		p.slots = make([]atomic.Pointer[placedNode], max(1, gr.ArrayBytes()/placedShare/placedNodeBytes))
		gr.lifeGrew(sliceBytes(p.slots))
	})
	return &p.slots[(uint64(n)*0x9E3779B97F4A7C15>>32)%uint64(len(p.slots))]
}

// get is node n as build makes it: kept, or made and kept now. Its attributes are the caller's own.
func (p *placedNodes) get(gr *Graph, n uint32, build func() (query.Node, error)) (query.Node, error) {
	at := p.slot(gr, n)
	if is := at.Load(); is != nil && is.n == n {
		nd := is.nd
		nd.Attrs = append(make([]query.Attr, 0, len(nd.Attrs)+2), nd.Attrs...) // an end's name and place come to it
		return nd, nil
	}
	nd, err := build()
	if err != nil {
		return nd, err // a failed placing (a cancelled read) is not kept
	}
	own := nd
	own.Attrs = slices.Clone(nd.Attrs)
	grew := placedBytes(&own)
	if was := at.Swap(&placedNode{n, own}); was != nil {
		grew -= placedBytes(&was.nd)
	}
	gr.lifeGrew(grew)
	return nd, nil
}

// drop forgets the nodes: what they show was read from an adjacency that is replaced.
func (p *placedNodes) drop(gr *Graph) {
	for i := range p.slots {
		if was := p.slots[i].Swap(nil); was != nil {
			gr.lifeGrew(-placedBytes(&was.nd))
		}
	}
}

// placedBytes is what a kept node holds: itself and its attributes, with the strings made for it. A value that is a name of
// the model takes nothing of its own; it is counted all the same, for which is which is not told.
func placedBytes(nd *query.Node) int64 {
	n := capacity.AllocBytes(capacity.SizeOf[placedNode]()) + capacity.AllocBytes(int64(cap(nd.Attrs))*capacity.SizeOf[query.Attr]())
	for _, s := range []string{nd.ID, nd.Handle, nd.Name} {
		n += capacity.AllocBytes(int64(len(s)))
	}
	for _, a := range nd.Attrs {
		n += capacity.AllocBytes(int64(len(a.Value)))
	}
	return n
}
