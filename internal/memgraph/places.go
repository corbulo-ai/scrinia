package memgraph

import (
	"slices"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// UnplacedObserver is told of every node of a callable's own range (localKinds) an answer places at no source line
// (no file, or line 0) where it shows a place — an end, a break, a frontier — with the question's name: an answer
// showing one at ":0" hides where it is. The e2e suite installs one that fails the run on any it is told of.
type UnplacedObserver func(question string, nd query.Node)

var unplacedObserver atomic.Pointer[UnplacedObserver]

// ObserveUnplaced installs f as the process's UnplacedObserver (nil removes it).
func ObserveUnplaced(f UnplacedObserver) {
	if f == nil {
		unplacedObserver.Store(nil)
		return
	}
	unplacedObserver.Store(&f)
}

// observePlace tells the installed UnplacedObserver of node n of question q, shown as nd, when n belongs to a
// callable and nd has no place.
func (gr *Graph) observePlace(q string, n uint32, nd *query.Node) {
	f := unplacedObserver.Load()
	if f == nil || nd.File != "" && nd.Line != 0 {
		return
	}
	if !slices.Contains(localKinds[:], gr.Kinds[n]) || gr.Owner[n] == model.NoIndex {
		return
	}
	(*f)(q, *nd)
}
