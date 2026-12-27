package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The repository's variables and constants outside every callable, with the values their declarations state, a load join of the published files' declaration rows read in the declarations' pass (constants.go):
//   - every such declaration of a repository unit has a declaration node, read or written by code or not: a
//     constant's is a constant node (FlagConstant), a variable's a package variable's (FlagGlobal);
//   - storage: what a declaration node stores — a type's Field, a Variable, a Constant;
//   - declValue: the literal value its declaration states (Decls.Value: a constant's value, a variable's literal
//     initial value), as a literal op's lit shows it; not known (ReasonNotBuilt) on a file whose fragment was written
//     before the model stated values (FileHeader.Values zero), where none is held either;
//   - valueRecorded: no where declValue is not known (the fragment does not record values), yes otherwise;
//   - readOnly: yes where the declaration cannot be written after its initialisation (a constant, DeclReadOnly), no
//     otherwise; on a type's field too.

// storageFacts are the load's facts of storage declarations (Graph embeds them): globals the package variables'
// declaration nodes the declarations' pass interned (each a package variable's node whether code reads or writes it
// or not); declValues the literal value each variable's or constant's declaration states, valuesUnknown why a node's
// value is not known (its fragment does not record values); readOnly the declarations that cannot be written after
// their initialisation.
type storageFacts struct {
	globals       map[uint32]bool
	declValues    map[uint32]string
	valuesUnknown map[uint32]model.Reason
	readOnly      map[uint32]bool
}

// storageKinds are the storage attribute's values.
var storageKinds = map[string]uint32{"Field": 1, "Variable": 2, "Constant": 3}

func init() {
	decl := kinds(KindDecl)
	registerAttrs(
		&heldAttr{Name: "storage", Carriers: decl, Vocab: func() map[string]uint32 { return storageKinds },
			Valid: func(v uint32) bool { return v >= 1 && v <= 3 }, Has: isStorageDecl,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if isStorageDecl(gr, n) {
					visit(gr.storageOf(n))
				}
			}},
		&heldAttr{Name: "declValue", Carriers: decl, EmptyKey: true,
			Has: func(gr *Graph, n uint32) bool {
				_, ok := gr.declValues[n]
				return ok
			},
			Keys: func(gr *Graph, n uint32, visit func(string)) {
				if v, ok := gr.declValues[n]; ok {
					visit(v)
				}
			},
			Unknown: func(gr *Graph, n uint32) model.Reason { return gr.valuesUnknown[n] }},
		&heldAttr{Name: "valueRecorded", Carriers: decl, Vocab: yesNo, Valid: yesNoValid, Has: isStorageDecl,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if isStorageDecl(gr, n) {
					_, unknown := gr.valuesUnknown[n]
					visit(yesNoOf(!unknown))
				}
			}},
		&heldAttr{Name: "readOnly", Carriers: decl, Vocab: yesNo, Valid: yesNoValid, Has: isStorageDecl,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if isStorageDecl(gr, n) {
					visit(yesNoOf(gr.readOnly[n] || gr.Flags[n]&FlagConstant != 0))
				}
			}})
}

// isStorageDecl reports whether declaration node n is a field, a package variable or a constant of the repository
// whose declaration row the load read.
func isStorageDecl(gr *Graph, n uint32) bool {
	p, ok := gr.declPlaces[n]
	return ok && gr.Kinds[n] == KindDecl && (p.kind == model.DeclField || p.kind == model.DeclVariable)
}

// storageOf is the storage value of storage declaration n.
func (gr *Graph) storageOf(n uint32) uint32 {
	switch {
	case gr.Flags[n]&FlagConstant != 0:
		return storageKinds["Constant"]
	case gr.declPlaces[n].kind == model.DeclVariable:
		return storageKinds["Variable"]
	}
	return storageKinds["Field"]
}

// variableRow interns the declaration node of variable or constant x of repository unit u's fragment f (declared
// outside every callable) and holds what its row states: its value (or that the fragment records none) and whether
// it is read-only. A library unit's declarations are named by its own rules: no node is interned for them here.
func (gr *Graph) variableRow(u uint32, f *model.FileFragment, x int) {
	if o := gr.g.Manifest.Units.Origin; int(u) < len(o) && o[u] == model.CodeOriginLibrary {
		return
	}
	d := &f.Decls
	n := gr.intern(DeclKey{Unit: u, Key: d.Key[x], Plane: KindDecl})
	if model.VariableKind(d.Sub[x]) != model.VariableConstant {
		gr.globals[n] = true
	}
	if d.Flags[x]&model.DeclReadOnly != 0 {
		gr.readOnly[n] = true
	}
	if f.Header.Values != model.DeclaredValuesStated {
		gr.valuesUnknown[n] = model.ReasonNotBuilt // written before the model stated values: not recorded
		return
	}
	if l := d.Value[x]; l != model.NoLit && int(l) < len(f.Lits.Kind) {
		if v, ok := litText(&f.Lits, &f.Strings, l); ok {
			gr.declValues[n] = v
		}
	}
}
