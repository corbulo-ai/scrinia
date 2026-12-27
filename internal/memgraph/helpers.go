package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// EntryFlags are the callable flags of the program's entries (a main, an initialiser, a test, a callable code
// outside the repository may call).
const EntryFlags = model.CallableMain | model.CallableInit | model.CallableTest | model.CallableOutside

// Entries are the repository callables (call-layer nodes) the held call layer flags with any of flags, ascending.
func (gr *Graph) Entries(flags uint8) []uint32 {
	var out []uint32
	for c, f := range gr.cl.Nodes.Flags {
		if gr.cl.Nodes.Unit[c] != model.NoIndex && f&flags != 0 {
			out = append(out, uint32(c))
		}
	}
	return out
}
