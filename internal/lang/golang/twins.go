package golang

import (
	"go/types"
	"strings"
)

// findTwins finds the struct types whose every field a package importing this one can write without naming one: it can
// name the type and another struct type of this package with the same fields, so it converts a value of the one to the
// other (T(u), (*T)(p)). Only types with an unexported field are of interest, whose fields no other package's type
// has; any other's are written by name.
func (t *unitTrans) findTwins() {
	t.twins = map[*types.TypeName]bool{}
	alike := map[string][]*types.Named{} // by their fields' names
	for _, a := range t.outsideStructs() {
		st := a.Underlying().(*types.Struct)
		var names strings.Builder
		hidden := false
		for i := range st.NumFields() {
			f := st.Field(i)
			hidden = hidden || !f.Exported()
			names.WriteString(f.Name())
			names.WriteByte(' ')
		}
		if !hidden {
			continue
		}
		for _, b := range alike[names.String()] {
			if sameFields(a, b) {
				t.twins[a.Obj()], t.twins[b.Obj()] = true, true
			}
		}
		alike[names.String()] = append(alike[names.String()], a)
	}
}

// outsideStructs are the struct types of the package an importer can name: an exported one, and one an exported alias
// names, in name order.
func (t *unitTrans) outsideStructs() []*types.Named {
	var out []*types.Named
	seen := map[*types.Named]bool{}
	scope := t.pkg.Scope()
	for _, name := range scope.Names() {
		tn, ok := scope.Lookup(name).(*types.TypeName)
		if !ok || !tn.Exported() {
			continue
		}
		n, ok := types.Unalias(tn.Type()).(*types.Named)
		if !ok || n.Obj().Pkg() != t.pkg {
			continue
		}
		if n = n.Origin(); !seen[n] {
			if _, ok := n.Underlying().(*types.Struct); ok {
				seen[n] = true
				out = append(out, n)
			}
		}
	}
	return out
}

// sameFields reports whether a value of struct type a, whose fields have the names of b's, converts to b: the fields'
// types are the same, tags aside. With type parameters some instance of one may have the fields of the other's: the
// names alone decide.
func sameFields(a, b *types.Named) bool {
	if a.TypeParams().Len() > 0 || b.TypeParams().Len() > 0 {
		return true
	}
	return types.IdenticalIgnoreTags(a.Underlying(), b.Underlying())
}
