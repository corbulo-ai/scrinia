package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A disposer (catalog.Callback.Disposer: an effect's cleanup): a library call invokes a function it is handed, and
// invokes later the function that one returns. The stored row is the callback's result row flagged LibDisposer; the
// load joins it:
//   - FamDisposer: the result slot of each callable the call invokes → the call (Aux the invocation's timing): what
//     returns there is invoked by the library — the value-calls query's "invoked" end of a function value returned;
//   - the callables those results' closed sets hold (disposers, as invokedRow does for an operand) are invoked after
//     the call returns: callbackEntries lists each, with the value of the invoked callable making it, so the callers,
//     callback and registration rows name the call.

// FamDisposer is the disposer family (described above).
const FamDisposer graphaccess.Family = 124

func init() {
	Families = append(Families, FamDisposer)
	familyNames[FamDisposer] = "disposer"
	familyDecls[FamDisposer] = famDecl{Fanout: PerSite, Pairs: []pair{{KindSlot, KindValue}}, Slot: true, SlotMeans: "the library call",
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.CallbackWhen(aux).String() }}
}

// disposerRow reports whether library row n of l is a disposer row (LibDisposer).
func disposerRow(l *model.AcrossLibrary, n int) bool {
	return l.End[n] == model.EndCallbackResult && l.Flags[n]&model.LibDisposer != 0
}

// disposerWhen is when the library invokes what a disposer row n of l names: after the call returns, as often as the
// callback it is returned by when that runs later, else once.
func disposerWhen(l *model.AcrossLibrary, n int) model.CallbackWhen {
	if n < len(l.When) && l.When[n] == model.WhenRepeated {
		return model.WhenRepeated
	}
	return model.WhenLater
}

// disposerRows appends the FamDisposer rows of disposer row n of library call op c of f: from result slot Slot of each
// callable the call invokes (invokedRow) to the call's value.
func (gr *Graph) disposerRows(out []row, f *fnInfo, n int) []row {
	l := &f.x.Library
	site := f.value(uint32(l.Call[n]))
	gr.invokedRowCallables(f, n, func(g *fnInfo) {
		if l.Slot[n] < g.n[7] {
			out = append(out, row{from: g.off[7] + l.Slot[n], to: site, fam: FamDisposer, slot: site, aux: uint32(disposerWhen(l, n))})
		}
	})
	return out
}

// disposers visits each repository callable disposer row n of f invokes later — a function value the closed sets of
// result Slot of a callable the call invokes hold (Returns) — with the value of that callable making it.
func (gr *Graph) disposers(f *fnInfo, n int, visit func(h *fnInfo, made uint32)) {
	l := &f.x.Library
	gr.invokedRowCallables(f, n, func(g *fnInfo) {
		y := g.x
		if y == nil {
			return
		}
		seen := map[[2]uint32]bool{}
		for k := range y.Returns.Slot {
			if y.Returns.Slot[k] == l.Slot[n] {
				gr.setCallables(g, y.Returns.Set[k], seen, visit)
			}
		}
	})
}
