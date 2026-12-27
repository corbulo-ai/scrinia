package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// valueOf is the declared type of value sym declared outside the module (an environment global, an import's
// declaring identity) and its declarations: a variable's declared type (a type literal's members are named on
// typeof sym), a function's signature (its first overload: a call chooses among all),
// a class's value (type[C]), a namespace's (named by the namespace: its members are its declarations; a function
// merged with a namespace is the function's, which a call of the value calls). Not established when no declaration
// in reach describes it.
func (f *fn) valueOf(sym translate.SymSpec) (model.TypeIx, []tloc) {
	if sym.Pkg == f.m.path || f.reading[sym] {
		return f.unknown(), nil // a value whose declared type is a query of itself is not established
	}
	if f.reading == nil {
		f.reading = map[translate.SymSpec]bool{}
	}
	f.reading[sym] = true
	defer delete(f.reading, sym)
	ls := f.env().decls(sym.Pkg, sym.Recv, sym.Name)
	var fns []tloc
	namespace := false
	for _, l := range ls {
		switch l.kind() {
		case model.DeclVariable:
			if l.typ() == model.NoType && f.env().owns(sym.Pkg, joinRecv(sym.Recv, sym.Name)) {
				return f.named(objectOwner(sym.Pkg, joinRecv(sym.Recv, sym.Name))), nil
			}
			t := f.ftype(l.fr, l.typ(), nil)
			if sp := f.tb.specs[t]; sp.Kind == model.TypeInterface {
				return f.named(translate.SymSpec{Kind: model.SymType, Pkg: sym.Pkg, Recv: sym.Recv, Name: "typeof " + sym.Name}), nil
			}
			if !f.established(t) {
				continue // a declaration of another lib whose type needs evaluation (@types/node's conditional web globals)
			}
			return t, nil
		case model.DeclCallable:
			fns = append(fns, l)
		case model.DeclTypeDecl:
			if model.TypeDeclKind(l.sub()) == model.TypeDeclClass || model.TypeDeclKind(l.sub()) == model.TypeDeclEnum {
				return f.meta(f.named(translate.SymSpec{Kind: model.SymType, Pkg: sym.Pkg, Recv: sym.Recv, Name: sym.Name})), nil
			}
		case model.DeclNamespace:
			namespace = true // a function merged with it is the value called (express's `export = e`)
		case model.DeclField: // an export that is a member of the module's value (processModule)
			return f.ftype(l.fr, l.typ(), nil), nil
		case model.DeclBase, model.DeclImport, model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclVariant, model.DeclInvalid:
		}
	}
	if len(fns) > 0 {
		return f.ftype(fns[0].fr, fns[0].typ(), nil), fns
	}
	if namespace {
		return f.named(translate.SymSpec{Kind: model.SymType, Pkg: sym.Pkg, Recv: sym.Recv, Name: sym.Name}), nil
	}
	return f.unknown(), nil
}

// importValue is the declared type of an import's value and its declarations (none for an import that does not
// resolve exactly, or a module namespace).
func (f *fn) importValue(pl place) (model.TypeIx, []tloc) {
	if !typedBy(pl.sym, pl.prov) || pl.sym.Kind == model.SymPackage {
		return f.unknown(), nil
	}
	if pl.typed != (translate.SymSpec{}) {
		return f.valueOf(pl.typed)
	}
	return f.valueOf(pl.sym)
}

// staticValue is the declared type and declarations of a namespace member resolved to sym (none unless it
// resolved exactly; a namespace of the module is the module's own declaration: 3a's types).
func (f *fn) staticValue(sym translate.SymSpec, p model.Provenance) (model.TypeIx, []tloc) {
	if !typedBy(sym, p) || sym.Kind == model.SymPackage {
		return f.unknown(), nil
	}
	return f.valueOf(sym)
}

// env is the group's typing environment.
func (f *fn) env() *tenv { return f.g.env }
