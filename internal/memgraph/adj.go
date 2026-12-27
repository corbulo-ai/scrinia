package memgraph

import (
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Adj is one direction of the graph: per node its edges, a run sorted by family, with the attributes in parallel.
type Adj struct {
	Off    []uint32 // per node its first edge; one more entry, the edge count
	To     []uint32
	Fam    []graphaccess.Family
	Kind   []model.EdgeKind // FamLink, FamCall: the row's edge kind
	Compl  []model.Completeness
	Reason []model.Reason
	Flag   []uint8  // FamHops: Definite; FamPrev: Strong
	Slot   []uint32 // the operand, input or result position the row names
	Aux    []uint32 // family-specific (FamOperand: the operand's role)
	rev    bool     // a view's table (eachEdge) of rows taken from gr.Rev
}

// size is the bytes a value of type T takes, as an element of a column.
func size[T any]() uintptr { return reflect.TypeFor[T]().Size() }

// edgeBytes is the bytes one edge takes in one direction, each edge column its element's size: To, Fam, Kind, Compl,
// Reason, Flag, Slot and Aux.
var edgeBytes = int(size[uint32]() + size[graphaccess.Family]() + size[model.EdgeKind]() +
	size[model.Completeness]() + size[model.Reason]() + size[uint8]() +
	size[uint32]() + size[uint32]())

// Edges calls visit for each edge of family f at node n in direction a (gr.Fwd or gr.Rev), with its row index.
func (a *Adj) Edges(n uint32, f graphaccess.Family, visit func(k uint32)) {
	lo, hi := a.Off[n], a.Off[n+1]
	for k := lo; k < hi; k++ {
		if a.Fam[k] == f {
			visit(k)
		} else if a.Fam[k] > f {
			return
		}
	}
}

// candidate reports whether edge k is one of a stored candidate set, not proven taken (its row's completeness is
// a closed set or open).
func (a *Adj) candidate(k uint32) bool {
	return a.Compl[k] == model.CompletenessClosedSet || a.Compl[k] == model.CompletenessOpen
}
