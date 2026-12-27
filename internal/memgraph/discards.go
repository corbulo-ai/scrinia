package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// discarded is whether the program discards a value by name, read from the stored rows of its body: yes where the
// value has its Discards row (Go: assigned to the blank identifier, `_ = f()`, the `_` of `v, _ := f()`), no where
// the fragment states its discards (model.DeclaredDiscardsStated) and the value has no row, and none where the
// fragment states nothing of them (written before the model stated discards, or a language with no discarding
// name): there whether a value left unused was discarded on purpose is not known.
func init() {
	registerAttrs(&heldAttr{Name: "discarded", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid,
		Has: func(gr *Graph, n uint32) bool {
			f, _, ok := gr.opOf(n)
			return ok && gr.discardsStated[f.fileNode-gr.fileBase]
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if f, i, ok := gr.opOf(n); ok && gr.discardsStated[f.fileNode-gr.fileBase] {
				visit(yesNoOf(f.b.Discarded(model.OpIx(i))))
			}
		}})
}
