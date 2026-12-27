package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held attribute languageEvents, on file and unit nodes: the concurrency event kinds the catalogue of the node's
// language and its own constructs state at all (store.LanguageTable.Events). A language with none models no
// synchronisation: its code is not looked at for it ("not seen", never "no concurrency"). A generation written before
// the coverage was recorded holds none (languageEventsRecorded no); a file no language claims has neither.
func init() {
	registerAttrs(&heldAttr{Name: "languageEvents", Carriers: kinds(KindFile, KindUnit), Vocab: enumVocab(model.EventKindValues()),
		Valid: func(v uint32) bool { return model.EventKind(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindFile && gr.Kinds[n] != KindUnit {
				return
			}
			l, ok := gr.languageOf(n)
			if !ok || gr.langEvents == nil {
				return
			}
			bits := gr.langEvents[l]
			for _, k := range model.EventKindValues() {
				if bits&(1<<k) != 0 {
					visit(uint32(k))
				}
			}
		}},
		// languageEventsRecorded: whether the generation recorded its languages' event coverage (no: written before)
		&heldAttr{Name: "languageEventsRecorded", Carriers: kinds(KindFile, KindUnit), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] != KindFile && gr.Kinds[n] != KindUnit {
				return
			}
			if _, ok := gr.languageOf(n); !ok {
				return
			}
			if gr.langEvents == nil {
				visit("no")
				return
			}
			visit("yes")
		}})
}
