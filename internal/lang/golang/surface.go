package golang

import (
	"fmt"
	"go/types"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// surface is the unit's type surface for link (model.TypeSurface): the method sets, from go/types, of the named
// types declared in its owned files or given a method by one (declaresMethodIn), and of the standard-library named
// types its code mentions. Method sets are computed here because promotion through embedding and pointer-receiver
// rules are Go's; link only compares the signature rows by a canonical hash.
func (t *unitTrans) surface() (*model.TypeSurface, error) {
	s := translate.NewSurface()
	owned := map[string]bool{}
	for _, fi := range t.u.owned {
		owned[t.p.files[fi].Path] = true
	}
	std := map[string]bool{}
	for _, r := range t.u.imports {
		if r.Kind == importStd {
			std[r.Path] = true
		}
	}
	seen := map[*types.TypeName]bool{}
	var named []*types.TypeName
	add := func(tn *types.TypeName) {
		if tn == nil || seen[tn] || tn.IsAlias() || tn.Pkg() == nil {
			return
		}
		if _, ok := tn.Type().(*types.Named); !ok {
			return
		}
		seen[tn] = true
		named = append(named, tn)
	}
	scope := t.pkg.Scope()
	for _, n := range scope.Names() {
		if tn, ok := scope.Lookup(n).(*types.TypeName); ok && (owned[t.fset.Position(tn.Pos()).Filename] || declaresMethodIn(tn, t, owned)) {
			add(tn)
		}
	}
	for tn := range t.localOwner {
		if owned[t.fset.Position(tn.Pos()).Filename] {
			add(tn)
		}
	}
	for _, obj := range t.info.Uses {
		if tn, ok := obj.(*types.TypeName); ok && tn.Pkg() != nil && std[tn.Pkg().Path()] {
			add(tn)
		}
	}
	for _, sel := range t.info.Selections {
		recv := sel.Recv()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		if n, ok := types.Unalias(recv).(*types.Named); ok && n.Obj().Pkg() != nil && std[n.Obj().Pkg().Path()] {
			add(n.Obj())
		}
	}
	if t.internal() {
		s.SetInternal()
	}
	sort.Slice(named, func(i, j int) bool {
		a, b := named[i], named[j]
		ka := [4]string{a.Pkg().Path(), t.localOwner[a], a.Name(), strconv.Itoa(int(t.typeOrd[a]))}
		kb := [4]string{b.Pkg().Path(), t.localOwner[b], b.Name(), strconv.Itoa(int(t.typeOrd[b]))}
		return slices.Compare(ka[:], kb[:]) < 0
	})
	embeddable := t.embeddable()
	for _, tn := range named {
		typ := tn.Type().(*types.Named)
		var flags model.SurfaceFlags
		iface := types.IsInterface(typ)
		if iface {
			flags |= model.SurfaceInterface | model.SurfaceStructural // Go: satisfied by method set alone
			if t.sealed(typ, embeddable) {
				flags |= model.SurfaceSealed
			}
			if t.methodsSealed(typ) {
				flags |= model.SurfaceMethodsSealed
			}
		}
		if tn.Pkg() != t.pkg && std[tn.Pkg().Path()] {
			flags |= model.SurfaceForeign
		}
		if moduleInternal(tn.Pkg()) || tn.Pkg() == t.pkg && t.internal() {
			flags |= model.SurfaceInternal
		}
		if !iface && embedsUnknown(typ, map[*types.Named]bool{}) {
			flags |= model.SurfaceOpenMethods
		}
		value := t.methodSet(s, typ)
		var pointer []model.SurfaceMethod
		if !iface {
			pointer = t.methodSet(s, types.NewPointer(typ))
		}
		var key model.KeyHash
		if tn.Pkg() == t.pkg {
			k, ok, err := t.typeDeclKey(tn)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, fmt.Errorf("%s: type %s is declared in no file of the unit", t.u.importPath, tn.Name())
			}
			key = k
		}
		s.AddNamed(s.Sym(t.typeSym(tn)), key, t.typeOf(s, typ), flags, value, pointer)
	}
	return s.Finish(), nil
}

// declaresMethodIn reports whether an owned file declares a method of named type tn: a type declared in a file
// another configuration's unit owns, given a method by a file only this configuration builds (t_windows.go's
// func (T) b() on p.go's T). Link posts a type's methods from the surfaces that list it (link.methodPostings), so
// without this row the method is no candidate of an interface call: a sealed interface's node, closed, would miss
// it (link.sealCands keeps another configuration's declaration). The declaring unit writes the type's own rows
// (link.hierarchy skips it here).
func declaresMethodIn(tn *types.TypeName, t *unitTrans, owned map[string]bool) bool {
	n, ok := tn.Type().(*types.Named)
	if !ok {
		return false
	}
	for i := 0; i < n.NumMethods(); i++ {
		if owned[t.fset.Position(n.Method(i).Pos()).Filename] {
			return true
		}
	}
	return false
}

// embedsUnknown reports whether struct type typ embeds, directly or through the embedded fields of the named types it
// embeds, a field whose type the checker could not establish (an unresolved import): go/types lists none of that
// type's methods, so typ's method set may hold methods it does not list (model.SurfaceOpenMethods).
func embedsUnknown(typ types.Type, seen map[*types.Named]bool) bool {
	st, ok := typ.Underlying().(*types.Struct)
	if !ok {
		return false
	}
	for i := 0; i < st.NumFields(); i++ {
		f := st.Field(i)
		if !f.Embedded() {
			continue
		}
		if unknown(f.Type()) {
			return true
		}
		ft := types.Unalias(f.Type())
		if p, ok := ft.(*types.Pointer); ok {
			ft = types.Unalias(p.Elem())
		}
		if n, ok := ft.(*types.Named); ok && !seen[n] {
			seen[n] = true
			if embedsUnknown(n, seen) {
				return true
			}
		}
	}
	return false
}

// moduleInternal reports whether no outside module can import p: a main package or one under an internal
// directory.
func moduleInternal(p *types.Package) bool {
	if p.Name() == "main" {
		return true
	}
	for _, seg := range strings.Split(p.Path(), "/") {
		if seg == "internal" {
			return true
		}
	}
	return false
}

// sealed reports whether no code outside the repository can implement interface typ (SurfaceSealed):
// its method set has an unexported method of the unit's package that no type outside code can name has in its
// method set (embeddable). Outside code cannot declare a method of that name; it gains one only by embedding a type
// it can name that has it (the interface itself, an exported type declaring or promoting it, an exported alias), and
// then declares the other methods itself. An unexported method of another package (an embedded library interface)
// is decided by that package's types, which the unit does not list: it seals nothing here.
func (t *unitTrans) sealed(typ types.Type, embeddable map[string]bool) bool {
	ms := types.NewMethodSet(typ)
	for i := 0; i < ms.Len(); i++ {
		if m := ms.At(i).Obj(); !m.Exported() && m.Pkg() == t.pkg && !embeddable[m.Name()] {
			return true
		}
	}
	return false
}

// methodsSealed reports whether every method of interface typ's (non-empty) method set is an unexported method of
// the unit's package (SurfaceMethodsSealed): only the package declares a method of such a name. A type of other code
// has one only by embedding a type it can name that has it (sealed), and the method it so gains is that type's: a
// declaration of the package, or a call through an embedded interface value, which runs one. So outside code may
// implement typ, but every method a call through typ runs is the package's.
func (t *unitTrans) methodsSealed(typ types.Type) bool {
	ms := types.NewMethodSet(typ)
	for i := 0; i < ms.Len(); i++ {
		if m := ms.At(i).Obj(); m.Exported() || m.Pkg() != t.pkg {
			return false
		}
	}
	return ms.Len() > 0
}

// embeddable is the set of the unit package's unexported method names that a type outside code can name has in its
// value or pointer method set: an exported package-level type or alias of a package other code can import (not a
// main package). An exported name of an internal package counts: another package of the repository may export a
// type embedding it.
func (t *unitTrans) embeddable() map[string]bool {
	out := map[string]bool{}
	if t.pkg.Name() == "main" {
		return out
	}
	scope := t.pkg.Scope()
	for _, n := range scope.Names() {
		tn, ok := scope.Lookup(n).(*types.TypeName)
		if !ok || !tn.Exported() {
			continue
		}
		sets := []types.Type{tn.Type()}
		if !types.IsInterface(tn.Type()) {
			sets = append(sets, types.NewPointer(tn.Type()))
		}
		for _, typ := range sets {
			ms := types.NewMethodSet(typ)
			for i := 0; i < ms.Len(); i++ {
				if m := ms.At(i).Obj(); !m.Exported() && m.Pkg() == t.pkg {
					out[m.Name()] = true
				}
			}
		}
	}
	return out
}

// methodSet lists the methods of typ's method set.
func (t *unitTrans) methodSet(s *translate.Surface, typ types.Type) []model.SurfaceMethod {
	ms := types.NewMethodSet(typ)
	out := make([]model.SurfaceMethod, 0, ms.Len())
	for i := 0; i < ms.Len(); i++ {
		fn, ok := ms.At(i).Obj().(*types.Func)
		if !ok {
			continue
		}
		pkg, match := model.NoStr, s.String(fn.Name())
		if !fn.Exported() {
			pkg, match = s.String(t.pkgPath(fn.Pkg())), s.String(t.pkgPath(fn.Pkg())+"."+fn.Name())
		}
		sig := fn.Signature()
		bare := types.NewSignatureType(nil, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
		out = append(out, model.SurfaceMethod{Name: s.String(fn.Name()), Pkg: pkg, Match: match, Sig: t.typeOf(s, bare), Decl: s.Sym(t.objSym(fn)),
			Overrides: model.NoSym}) // Go promotes, never overrides
	}
	return out
}
