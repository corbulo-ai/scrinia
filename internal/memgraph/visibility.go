package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The declared visibility of the repository's callables, type declarations and type fields, a
// load join of the published files' stored rows (Visibilities), read in the declarations' pass (constants.go):
//   - visibility: the Visibility a declaration's row states, as the model names it (Public, External, Internal,
//     Private, Package, Module); visibleIn: the module a Module visibility names.
//   - a declaration of a file whose fragment states no visibility is not known there: Unknown is
//     ReasonLanguageStatesNone where the file's language declares none (FileHeader.Access None), ReasonNotBuilt
//     where the fragment was written before the model stated it (Access zero) — never "no visibility".
//   - in a file that states them, a declaration without a row has none (a closure, a local declaration, a trait
//     implementation's member): it does not carry the attribute.
//
// Only declarations whose node the load holds by then are read: callables (the call layer's), and the type
// declarations and type fields typeDecls interns; a package variable has no visibility attribute.

func init() {
	carriers := kinds(KindCallable, KindDecl)
	has := func(gr *Graph, n uint32) bool {
		if _, ok := gr.visibility[n]; ok {
			return true
		}
		_, ok := gr.visUnknown[n]
		return ok
	}
	registerAttrs(
		&heldAttr{Name: "visibility", Carriers: carriers, Vocab: enumVocab(model.VisibilityValues()),
			Valid: func(v uint32) bool { return model.Visibility(v).Valid() }, Has: has,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if v, ok := gr.visibility[n]; ok {
					visit(uint32(v))
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason { return gr.visUnknown[n] }},
		&heldAttr{Name: "visibleIn", Carriers: carriers,
			Has: func(gr *Graph, n uint32) bool { _, ok := gr.visScope[n]; return ok },
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if s, ok := gr.visScope[n]; ok {
					visit(s)
				}
			}})
}

// declVisibility reads the visibilities fragment f of repository unit u states, for the declarations whose node is
// held: a callable (the call layer's, by its key) or a declaration node (a type, a type field).
func (gr *Graph) declVisibility(u uint32, f *model.FileFragment) {
	d := &f.Decls
	nodeOf := func(x int) (uint32, bool) {
		switch d.Kind[x] {
		case model.DeclCallable:
			n, ok := gr.repo[unitKey{u, d.Key[x]}]
			return n, ok
		case model.DeclTypeDecl, model.DeclField:
			n, ok := gr.Decls[DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl}]
			return n, ok
		case model.DeclInvalid, model.DeclImport, model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclBase,
			model.DeclNamespace, model.DeclVariable, model.DeclVariant:
			// no node of the load carries a visibility for them: an import, a parameter or result, a type parameter
			// and a base are no declaration code names by an access rule; a namespace, a package variable and an
			// enumeration's variant have no node by this pass
		}
		return 0, false
	}
	var why model.Reason
	switch f.Header.Access {
	case model.DeclaredAccessStated:
		v := &f.Visibility
		for i, x := range v.Decl {
			if int(x) >= len(d.Kind) {
				continue // the fragment's own check refuses such a row (model.ValidateFile)
			}
			n, ok := nodeOf(int(x))
			if !ok {
				continue
			}
			gr.visibility[n] = v.Vis[i]
			if v.Vis[i] == model.VisibilityModule {
				gr.visScope[n] = f.Strings.At(v.Scope[i])
			}
		}
		return
	case model.DeclaredAccessNone:
		why = model.ReasonLanguageStatesNone
	case model.DeclaredAccessInvalid:
		why = model.ReasonNotBuilt // written before the model stated visibility: not recorded in this generation
	}
	for x := range d.Kind {
		if n, ok := nodeOf(x); ok {
			gr.visUnknown[n] = why
		}
	}
}
