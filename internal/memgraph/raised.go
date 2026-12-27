package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamRaised is what a callable a library call invokes raises → where the call puts it (AcrossLibrary EndCallbackResult
// flagged LibRaised with a To: catalog.Callback.Rejects — a promise's rejection cell finally's callback rejects, a
// query hook result's error its fetcher's rejection): the memory the call writes it into (callbackDefs, as a callback
// result row's), or the nodes taking the call's own result slot. Its sources are each invoked callable's raise set
// (raisesTo, -1), and for an awaited invocation (LibAwaited) what its promise rejects with (rejectsWith: an async
// callable's body's implicit catch). A row whose raise leaves the call (To NoIndex) has no FamRaised row: the catch protecting the call
// receives it (caughtRows), and a recover of a deferring caller (recoverRows). Joined at load (invokeRows), Slot the
// call's node; stepped backward into the callable as a push, forward out of it as a pop. What the callable's callees
// or the runtime raise no row states (the origins query's break where a FamRaised row arrives).
const FamRaised graphaccess.Family = 126

func init() {
	Families = append(Families, FamRaised)
	familyNames[FamRaised] = "raised"
	familyDecls[FamRaised] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindMemory}, {KindValue, KindValue}, {KindMemory, KindMemory}, {KindMemory, KindValue},
		{KindBlock, KindMemory}, {KindBlock, KindValue}},
		Slot: true, SlotMeans: "the call site", Compl: true, Binds: true}
}

// raisedRows appends the FamRaised rows of library row n of f (a LibRaised row of call op c, node site) to the
// destinations dests: from each node of each invoked callable's raise set.
func (gr *Graph) raisedRows(out []row, f *fnInfo, n int, site uint32, dests []uint32) []row {
	if len(dests) == 0 {
		return out
	}
	raises := gr.raisesTo
	if f.x.Library.Flags[n]&model.LibAwaited != 0 {
		raises = func(g *fnInfo, _ int, visit func(uint32)) { gr.rejectsWith(g, visit) } // awaited: its promise's rejection too
	}
	gr.invokedRowCallables(f, n, func(g *fnInfo) {
		raises(g, -1, func(r uint32) {
			for _, d := range dests {
				out = append(out, row{from: r, to: d, fam: FamRaised, slot: site, compl: model.CompletenessClosedSet})
			}
		})
	})
	return out
}
