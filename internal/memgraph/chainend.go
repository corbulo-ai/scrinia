package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// chainEnd is where a read's other-code chain ends given each of its cell reads' replacing points (a library call's
// loads read several variables, one cell read each): other code before a point can still reach the read through
// any variable not yet replaced there, so the chain ends only where every one was replaced — the point furthest
// back on the chain, which walking back from each other point reaches. A cell read with no replacing point, or two
// points neither of which the chain from the other reaches (on two branches), leave the read no end: its chain
// runs to the entry.
func chainEnd(x *model.AcrossFacts, oc uint32, points []cellbind.Node) (cellbind.Node, bool) {
	var end cellbind.Node
	for i, p := range points {
		switch {
		case p == (cellbind.Node{}):
			return cellbind.Node{}, false
		case i == 0 || p == end:
			end = p
		case behind(x, oc, end, p):
			end = p
		case !behind(x, oc, p, end):
			return cellbind.Node{}, false
		}
	}
	return end, true
}

// behind reports whether node b is reached walking the other-code chain back from node a through definitions.
func behind(x *model.AcrossFacts, oc uint32, a, b cellbind.Node) bool {
	for a.Kind == model.MemDef {
		pr, ok := cellbind.PrevRow(x, a.Ref, oc)
		if !ok {
			a = cellbind.EntryNode
			break
		}
		a = cellbind.Node{Kind: x.Prev.Kind[pr], Ref: x.Prev.Ref[pr]}
		if a == b {
			return true
		}
	}
	return a == b
}
