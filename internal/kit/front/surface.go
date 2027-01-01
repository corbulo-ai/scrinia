package front

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// MethodSets is a language whose trees state their classes' method sets (ctree.Type.MethodSet): the kit publishes
// them as the repository unit's type surface (model.TypeSurface), which link's method sets read. MembersByName
// reports that a member call on a value of no established type names the member only (model.TypeSurface.ByName).
type MethodSets interface {
	MembersByName() bool
}

// methodSets gathers the method sets of the classes of the files whose fragments were written (add), and publishes
// them as one type surface (surface).
type methodSets struct {
	pkg      string
	byName   bool
	types    []classSet
	declared map[string]bool // the classes the written fragments declare, by qualified name
}

// classSet is what the surface reads of a class's tree (a tree is freed once its file is written).
type classSet struct {
	name    string
	methods []ctree.MethodRef
	open    bool
}

// add gathers the classes file t declares (its fragment was written).
func (ms *methodSets) add(t *ctree.File) {
	for _, ty := range t.Types {
		if ty.Kind != model.TypeDeclInvalid && ty.Kind != model.TypeDeclClass {
			continue
		}
		ms.types = append(ms.types, classSet{name: ty.Name, methods: ty.MethodSet, open: ty.MethodSetOpen})
		ms.declared[ty.Name] = true
	}
}

// join gathers what of, the classes of a later file, holds.
func (ms *methodSets) join(of *methodSets) {
	ms.types = append(ms.types, of.types...)
	for name := range of.declared {
		ms.declared[name] = true
	}
}

// surface is the type surface of the classes gathered: per class (in file order) its named type — the type its
// bodies give an instance (lower.TypeOf of the class's name), its declaration's key the class declaration's — a class
// whose methods match by name (a signature states no types to match on: NoType), its own and those it inherits, each
// naming its declaration. A method whose owner's file has no fragment (its translation failed) is not declared: the
// set is then open (SurfaceOpenMethods), as it is where the class's tree states it open. Nil when no class is
// gathered.
func (ms *methodSets) surface() *model.TypeSurface {
	if len(ms.types) == 0 {
		return nil
	}
	s := translate.NewSurface()
	if ms.byName {
		s.SetByName()
	}
	for _, t := range ms.types {
		open := t.open
		var methods []model.SurfaceMethod
		for _, m := range t.methods {
			if !ms.declared[m.Owner] {
				open = true
				continue
			}
			name := s.String(m.Name)
			methods = append(methods, model.SurfaceMethod{Name: name, Pkg: model.NoStr, Match: name, Sig: model.NoType,
				Decl: s.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: ms.pkg, Recv: m.Owner, Name: m.Name, Ord: m.Ord}), Overrides: model.NoSym})
		}
		flags := model.SurfaceClass
		if open {
			flags |= model.SurfaceOpenMethods
		}
		sym := s.Sym(translate.SymSpec{Kind: model.SymType, Pkg: ms.pkg, Name: t.name})
		s.AddNamed(sym, model.StableKey{Package: ms.pkg, Name: t.name}.Hash(), lower.TypeOf(s, ms.pkg, ctree.Named(t.name)), flags, methods, nil)
	}
	return s.Finish()
}
