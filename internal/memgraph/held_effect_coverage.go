package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The held attribute languageEffects, on file and unit nodes: the effect labels the catalogue of the node's language
// states at all (store.LanguageTable.Effects). A label it does not hold is never seen in that language's code: an
// operation of it without the label is "not seen", not "absent". A generation written before the coverage was
// recorded holds none (languageEffectsRecorded no); a file no language claims has neither.
func init() {
	registerAttrs(&heldAttr{Name: "languageEffects", Carriers: kinds(KindFile, KindUnit), Vocab: enumVocab(model.LabelKindValues()),
		Valid: func(v uint32) bool { return model.LabelKind(v).Valid() },
		Has: func(gr *Graph, n uint32) bool {
			_, ok := gr.languageOf(n)
			return ok && (gr.Kinds[n] == KindFile || gr.Kinds[n] == KindUnit)
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if gr.Kinds[n] != KindFile && gr.Kinds[n] != KindUnit {
				return
			}
			l, ok := gr.languageOf(n)
			if !ok || gr.langEffects == nil {
				return
			}
			bits := gr.langEffects[l]
			for _, k := range model.LabelKindValues() {
				if bits&(1<<k) != 0 {
					visit(uint32(k))
				}
			}
		}},
		// languageHoldsCode: whether any file of the language holds a function in the generation (no: a data format, a
		// SQL migration, a YAML file): one holding none has no operations to look at for an effect or an event
		&heldAttr{Name: "languageHoldsCode", Carriers: kinds(KindFile, KindUnit), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] != KindFile && gr.Kinds[n] != KindUnit {
					return
				}
				if l, ok := gr.languageOf(n); ok {
					visit(yesNoOf(gr.codeLanguages()[l]))
				}
			}},
		// languageEffectsRecorded: whether the generation recorded its languages' effect coverage (no: written before)
		&heldAttr{Name: "languageEffectsRecorded", Carriers: kinds(KindFile, KindUnit), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if gr.Kinds[n] != KindFile && gr.Kinds[n] != KindUnit {
				return
			}
			if _, ok := gr.languageOf(n); !ok {
				return
			}
			if gr.langEffects == nil {
				visit("no")
				return
			}
			visit("yes")
		}})
}

// codeLanguages are the languages a function of the generation is written in, computed once.
func (gr *Graph) codeLanguages() map[model.LanguageID]bool {
	gr.codeLangsOnce.Do(func() {
		gr.codeLangs = map[model.LanguageID]bool{}
		for c, f := range gr.fns {
			if f == nil {
				continue
			}
			if l, ok := gr.languageOf(uint32(c)); ok {
				gr.codeLangs[l] = true
			}
		}
	})
	return gr.codeLangs
}
