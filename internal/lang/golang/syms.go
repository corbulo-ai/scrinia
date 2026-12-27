package golang

import (
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// pkgPath is the identity symbols name package p with (unit.packageID): the unit a shared package was loaded from
// tells its directory, and every other package is its import path.
func (u *unitTrans) pkgPath(p *types.Package) string {
	if p == nil {
		return ""
	}
	return u.u.packageID(p.Path())
}

// typeSym is the symbol of a named type: package, name, and for a type declared in a function its owner and its
// ordinal among the owner's types of that name (typeOrd), so two local types of one name are two symbols, as their
// declarations are two keys.
func (u *unitTrans) typeSym(obj *types.TypeName) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymType, Pkg: u.pkgPath(obj.Pkg()), Name: obj.Name(), Recv: u.localOwner[obj],
		Ord: u.typeOrd[obj]}
}

// ownerName is the name a member's owning type is spelled with in symbols ("T", or "f.pair" for a local type).
func (u *unitTrans) ownerName(t types.Type) string {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	if n, ok := types.Unalias(t).(*types.Named); ok {
		if o := u.localOwner[n.Obj()]; o != "" {
			return o + "." + n.Obj().Name()
		}
		return n.Obj().Name()
	}
	return ""
}

// objSym is the symbol of a package-level function, method, variable, constant or type.
func (u *unitTrans) objSym(obj types.Object) translate.SymSpec {
	s := translate.SymSpec{Pkg: u.pkgPath(obj.Pkg()), Name: obj.Name()}
	switch o := obj.(type) {
	case *types.Func:
		s.Kind = model.SymFunction
		if recv := o.Signature().Recv(); recv != nil {
			s.Kind, s.Recv = model.SymMethod, u.ownerName(recv.Type())
			if s.Recv == "" {
				s.Match, s.Seal, s.Flags = u.literalMatch(o)
				s.Recv = literalAlias(o)
			}
		}
	case *types.Var:
		s.Kind = model.SymGlobal
	case *types.Const:
		s.Kind = model.SymConstant
	case *types.TypeName:
		return u.typeSym(o)
	case *types.PkgName:
		return translate.SymSpec{Kind: model.SymPackage, Pkg: u.pkgPath(o.Imported())}
	}
	return s
}

// literalAlias is the name of the one package-level alias of method m's package whose type is m's interface literal
// itself (go/types gives a literal's method the literal as receiver, the very type the alias names), so a catalogue
// key can name the method (`type KVStore = interface{...}`: KVStore#Set); "" when no alias or more than one (an
// alias of the alias) names it: one of two names would be a guess. The method keeps its match key.
func literalAlias(m *types.Func) string {
	lit, ok := m.Signature().Recv().Type().(*types.Interface)
	if !ok || m.Pkg() == nil {
		return ""
	}
	name := ""
	scope := m.Pkg().Scope()
	for _, n := range scope.Names() {
		tn, ok := scope.Lookup(n).(*types.TypeName)
		if !ok || !tn.IsAlias() {
			continue
		}
		if types.Unalias(tn.Type()) != types.Type(lit) {
			continue
		}
		if name != "" {
			return ""
		}
		name = tn.Name()
	}
	return name
}

// literalMatch is the match key of method m of an anonymous interface (the key the declared methods carry: the name,
// or package.name for an unexported one, as methodSet computes it), and, when it is sealed, its sealing package: an
// unexported method of the translated package can be declared only by that package (a type of another package has
// it only by embedding one of that package's types, whose declaration it reaches), so every concrete method
// matching it is indexed code of that package. An unexported method of another package (an alias of a library's
// interface literal) is not sealed here.
func (u *unitTrans) literalMatch(m *types.Func) (match, seal string, flags model.SymFlags) {
	if m.Exported() {
		return m.Name(), "", 0
	}
	match = u.pkgPath(m.Pkg()) + "." + m.Name()
	if m.Pkg() == u.pkg {
		return match, u.pkgPath(m.Pkg()), model.SymSealed
	}
	return match, "", 0
}

// fieldSym is the symbol of field f of the struct type owner.
func (u *unitTrans) fieldSym(f *types.Var, owner types.Type) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymField, Pkg: u.pkgPath(f.Pkg()), Name: f.Name(), Recv: u.ownerName(owner)}
}
