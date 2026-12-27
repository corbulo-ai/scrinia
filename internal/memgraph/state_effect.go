package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Two facts of the repository's declarations, read with their visibility in the declarations' pass (constants.go):
//   - stateEffect: the effect on persistent state a callable's declaration states (StateEffects). A callable with no
//     row states none (its language has no such statement, or it is a modifier): it does not carry the attribute.
//   - abstract: whether a type is declared abstract (DeclAbstract). A type of a file that does not state it
//     (FileHeader.Abstracts) does not carry the attribute: it is not known to be concrete.

func init() {
	registerAttrs(
		&heldAttr{Name: "stateEffect", Carriers: kinds(KindCallable), Vocab: enumVocab(model.StateEffectValues()),
			Valid: func(v uint32) bool { return model.StateEffect(v).Valid() },
			Has:   func(gr *Graph, n uint32) bool { _, ok := gr.stateEffects[n]; return ok },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if v, ok := gr.stateEffects[n]; ok {
					visit(uint32(v))
				}
			}},
		&heldAttr{Name: "abstract", Carriers: kinds(KindDecl), Vocab: yesNo, Valid: yesNoValid,
			Has: func(gr *Graph, n uint32) bool { _, ok := gr.abstractType[n]; return ok },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if v, ok := gr.abstractType[n]; ok {
					visit(yesNoOf(v))
				}
			}})
}

// declEffects reads both facts of the declarations fragment f of repository unit u holds, whose nodes are held by then.
func (gr *Graph) declEffects(u uint32, f *model.FileFragment) {
	d := &f.Decls
	for i, x := range f.Effects.Decl {
		if int(x) >= len(d.Kind) {
			continue // the fragment's own check refuses such a row (model.ValidateFile)
		}
		gr.effectLangs[f.Header.Lang] = true
		gr.effectOf[d.Key[x]] = f.Effects.Effect[i] // a member with no body too: an interface's
		if n, ok := gr.repo[unitKey{u, d.Key[x]}]; ok {
			gr.stateEffects[n] = f.Effects.Effect[i]
		}
	}
	if f.Header.Abstracts != model.DeclaredAbstractsStated {
		return
	}
	for x, k := range d.Kind {
		if k != model.DeclTypeDecl {
			continue
		}
		if n, ok := gr.Decls[DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl}]; ok {
			gr.abstractType[n] = d.Flags[x]&model.DeclAbstract != 0
		}
	}
}
