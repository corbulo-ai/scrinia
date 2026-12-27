package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// The codeOrigin held attribute: where a unit's code comes from, Repository or Library (a held library's
// declarations: no library body is in the graph), read from its build unit's row of the manifest's unit table
// (UnitTable.Origin, set when the unit is translated, never inferred). A unit node holds its own; a file node its
// owning unit's (a census file no unit published is the repository's: it is in the checkout).
func init() {
	registerAttrs(&heldAttr{Name: "codeOrigin", Carriers: kinds(KindFile, KindUnit),
		Vocab: enumVocab(model.CodeOriginValues()), Valid: func(v uint32) bool { return model.CodeOrigin(v).Valid() },
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			if o, ok := gr.originOf(n); ok {
				visit(uint32(o))
			}
		}})
}

// originOf is the origin of a unit or file node.
func (gr *Graph) originOf(n uint32) (model.CodeOrigin, bool) {
	units := &gr.g.Manifest.Units
	unit := func(u uint32) (model.CodeOrigin, bool) {
		if u == model.NoIndex || int(u) >= len(units.Origin) {
			return 0, false
		}
		return units.Origin[u], true
	}
	switch gr.Kinds[n] {
	case KindUnit:
		return unit(n - gr.unitBase)
	case KindFile:
		if u := gr.g.Manifest.Files.Unit[n-gr.fileBase]; u != model.NoIndex {
			return unit(u)
		}
		return model.CodeOriginRepository, true
	}
	return 0, false
}

// libraryNode reports whether node n is in library code: a value or callable of a library slice's unit (or a
// callable with no body held).
func (gr *Graph) libraryNode(n uint32) bool {
	owner := n
	if gr.Kinds[n] != KindCallable {
		if gr.Kinds[n] != KindValue {
			return false
		}
		owner = gr.Owner[n]
	}
	if !gr.Fn(owner) || gr.fns[owner] == nil {
		return true
	}
	o, ok := gr.originOf(gr.fns[owner].fileNode)
	return ok && o == model.CodeOriginLibrary
}
