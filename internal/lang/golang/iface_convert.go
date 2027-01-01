package golang

import (
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// libraryToRepositoryInterface reports whether a value of type src stored where target is expected turns a library
// interface's value into a repository interface's: both are interfaces, not one type, src declared by a library
// package (a dependency's, the standard library's or a vendored copy's) and target by the repository's. Go converts
// nothing at run time (the dynamic value stays the library's), but the index stores the conversion
// (ConvertToInterface): it is the one place a library type's values enter the repository interface, so link offers
// the library interface's methods as candidates of a call through it (a worker.Worker handed on as the repository's
// own registry interface). Any other interface-to-interface assignment is no conversion.
func (t *unitTrans) libraryToRepositoryInterface(src, target types.Type) bool {
	if src == nil || target == nil || isInvalid(src) || !types.IsInterface(src) || !types.IsInterface(target) ||
		types.Identical(src, target) {
		return false
	}
	sn, ok := types.Unalias(src).(*types.Named)
	if !ok || sn.Obj().Pkg() == nil {
		return false // an anonymous interface, or the predeclared error: no library type named
	}
	tn, ok := types.Unalias(target).(*types.Named)
	if !ok || tn.Obj().Pkg() == nil {
		return false
	}
	repo := t.repoPackages()
	return !repo[sn.Obj().Pkg().Path()] && repo[tn.Obj().Pkg().Path()]
}

// interfaceTurn notes that a value of interface type src is used where interface type target is expected: no conversion op says it, and what stands
// behind the one then stands behind the other (model.InterfaceTurns). A type parameter is no interface here: its values are of the type it is given.
func (f *fn) interfaceTurn(src, target types.Type) {
	if src == nil || target == nil || isInvalid(src) || isInvalid(target) || !types.IsInterface(src) || !types.IsInterface(target) ||
		types.Identical(src, target) {
		return
	}
	for _, t := range []types.Type{src, target} {
		if _, tp := types.Unalias(t).(*types.TypeParam); tp {
			return
		}
	}
	if from, to := f.typ(src), f.typ(target); from != to {
		f.b.Ops().AddInterfaceTurn(from, to)
	}
}

// repoPackages are the import paths of the repository's packages among the unit and the units its type check
// loads, transitively: a unit no library version and no vendored copy provides. A package no unit provides (the
// standard library, a stub's) is no repository package.
func (t *unitTrans) repoPackages() map[string]bool {
	t.repoPkgsOnce.Do(func() {
		t.repoPkgs = map[string]bool{}
		seen := map[*unit]bool{}
		stack := []*unit{t.u}
		for len(stack) > 0 {
			u := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[u] {
				continue
			}
			seen[u] = true
			vendored := len(u.files) > 0 && t.p.files[u.files[0]].Class == model.CodeClassVendored
			if !u.isLibrary() && !vendored {
				t.repoPkgs[u.importPath] = true
			}
			for _, d := range u.deps {
				stack = append(stack, t.p.units[d])
			}
		}
	})
	return t.repoPkgs
}
