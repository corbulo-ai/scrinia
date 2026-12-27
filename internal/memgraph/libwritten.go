package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamLibWritten is what a library call's memory row writes (AcrossLibrary EndMemory: its source, the operand's value
// or the declared cell it loads below it) → the closed set of the objects the row writes into (cellbind.LibBase: the
// row's stored base, else the origin set of the operand it writes through), Slot the call's node. It is the library
// call's form of a place write's "memory part" step (a write's base set): from the set the reach steps to its objects
// and, for an object whose creation's value holds it in place (FlagHeldInPlace: a value aggregate, a C++ temporary),
// to that value, which carries what the library wrote wherever the value goes — an argument passed by value, a
// returned or stored aggregate. Joined at load from the call's stored rule rows and origins (derived.go), never
// decided: an object held in no place is a set member with no step on.
const FamLibWritten graphaccess.Family = 101

func init() {
	Families = append(Families, FamLibWritten)
	familyNames[FamLibWritten] = "lib-written"
	familyDecls[FamLibWritten] = famDecl{Fanout: PerNode, Pairs: []pair{{KindValue, KindSet}, {KindLibPassed, KindSet}}, Slot: true,
		SlotMeans: "the library call"}
}

// libWrittenSets are the closed sets of the objects call op c's memory rows writing through operand slot to write
// into, each once, in row order.
func libWrittenSets(x *model.AcrossFacts, c, to uint32) []model.SetID {
	var out []model.SetID
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		l := &x.Library
		if l.End[n] != model.EndMemory || l.To[n] != to {
			continue
		}
		s, ok := cellbind.LibBase(x, c, n, to)
		if !ok || x.Sets.Reason[s] != model.ReasonInvalid {
			continue
		}
		seen := false
		for _, t := range out {
			seen = seen || t == s
		}
		if !seen {
			out = append(out, s)
		}
	}
	return out
}
