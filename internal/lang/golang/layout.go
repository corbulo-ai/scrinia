package golang

import (
	"bytes"
	"go/types"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// layouts writes the unit's type layouts (model.TypeLayouts): per named struct or array type declared in its owned
// files, per instantiation its code names, and per named type of a package that is no unit of the checkout (the
// standard library, a stub) that one of them holds in place, the types it holds in place. A type of another unit
// of the checkout has its row in that unit's fragment. Keys are the ones bodies give the types: the types are
// mapped through the same type mapping, into tables used only to key them. A row is one type key: types that print
// alike (Box[T] in two generic functions, two local types of one name) are two rows, sorted by spelling and then by
// key, so no map order reaches the stored bytes. It fails when two layouts share a key (a key defect).
func (t *unitTrans) layouts(un *translate.Unit) error {
	owned := map[string]bool{}
	for _, fi := range t.u.owned {
		owned[t.p.files[fi].Path] = true
	}
	units := map[string]bool{} // the import paths other units of the checkout provide
	for _, r := range t.u.imports {
		if r.Kind == importUnit {
			units[r.Path] = true
		}
	}
	keyed := translate.NewSurface()
	type row struct {
		typ    types.Type
		name   string
		why    model.Reason
		inside []types.Type
	}
	var rows []row
	seen := map[*types.Named]bool{}
	var todo []*types.Named
	add := func(n *types.Named) {
		// Seen by the type itself, never by its spelling: Box[T] named in two generic functions is two types that
		// print alike. Identical types reached through two values become one row below, by their key.
		if inPlaceType(n) && !seen[n] {
			seen[n] = true
			todo = append(todo, n)
		}
	}
	scope := t.pkg.Scope()
	for _, name := range scope.Names() {
		if tn, ok := scope.Lookup(name).(*types.TypeName); ok && !tn.IsAlias() && owned[t.fset.Position(tn.Pos()).Filename] {
			if n, ok := tn.Type().(*types.Named); ok {
				add(n)
			}
		}
	}
	for tn := range t.localOwner {
		if n, ok := tn.Type().(*types.Named); ok && !tn.IsAlias() && owned[t.fset.Position(tn.Pos()).Filename] {
			add(n)
		}
	}
	for _, tv := range t.info.Types {
		if n, ok := types.Unalias(tv.Type).(*types.Named); ok && n.TypeArgs().Len() > 0 {
			add(n)
		}
	}
	for len(todo) > 0 {
		n := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		r := row{typ: n, name: t.typeString(n)}
		if n.TypeParams().Len() > 0 && n.TypeArgs().Len() == 0 {
			r.why = model.ReasonMissingType // generic and not instantiated: its members depend on its type arguments
		}
		var hold func(typ types.Type)
		hold = func(typ types.Type) {
			switch x := types.Unalias(typ).(type) {
			case *types.Named:
				if !inPlaceType(x) {
					return
				}
				r.inside = append(r.inside, x)
				if p := x.Obj().Pkg(); p != nil && p != t.pkg && !units[p.Path()] {
					add(x) // a library type: no unit of the checkout states its layout
				}
			case *types.Array:
				r.inside = append(r.inside, x)
				hold(x.Elem())
			case *types.Struct:
				r.inside = append(r.inside, x)
				for i := 0; i < x.NumFields(); i++ {
					hold(x.Field(i).Type())
				}
			case *types.TypeParam:
				r.why = model.ReasonMissingType
			case *types.Basic:
				if x.Kind() == types.Invalid {
					r.why = model.ReasonMissingType
				}
			}
		}
		switch u := n.Underlying().(type) {
		case *types.Struct:
			for i := 0; i < u.NumFields(); i++ {
				hold(u.Field(i).Type())
			}
		case *types.Array:
			hold(u.Elem())
		}
		rows = append(rows, r)
	}
	ix := map[types.Type]model.TypeIx{}
	key := func(typ types.Type) {
		if _, ok := ix[typ]; !ok {
			ix[typ] = t.typeOf(keyed, typ)
		}
	}
	for _, r := range rows {
		key(r.typ)
		for _, m := range r.inside {
			key(m)
		}
	}
	s := keyed.Finish()
	keys := model.NewTypeKeys(&s.Syms, &s.Types, &s.TypeMembers, &s.Strings, &s.Lits)
	type member struct {
		key  model.KeyHash
		name string
	}
	type stored struct {
		key     model.KeyHash
		name    string
		why     model.Reason
		members []member
	}
	memberKeys := func(ms []member) []model.KeyHash { // a layout's members by key, whatever their spelling
		ks := make([]model.KeyHash, len(ms))
		for i, m := range ms {
			ks[i] = m.key
		}
		sort.Slice(ks, func(i, j int) bool { return bytes.Compare(ks[i][:], ks[j][:]) < 0 })
		return ks
	}
	byKey := map[model.KeyHash]*stored{}
	var out []*stored
	for _, r := range rows {
		st := &stored{key: keys.Key(ix[r.typ]), name: r.name, why: r.why}
		held := map[model.KeyHash]bool{}
		for _, m := range r.inside {
			// A held type is one member per type (its key), never per spelling: two types spelled alike are two.
			if k := keys.Key(ix[m]); !held[k] {
				held[k] = true
				st.members = append(st.members, member{key: k, name: t.typeString(m)})
			}
		}
		sort.Slice(st.members, func(i, j int) bool {
			a, b := st.members[i], st.members[j]
			if a.name != b.name {
				return a.name < b.name
			}
			return bytes.Compare(a.key[:], b.key[:]) < 0
		})
		if prev, ok := byKey[st.key]; ok {
			// One key is one type: an identical type reached through another value states the same layout. It may
			// be spelled otherwise (an instance over an alias, TestCfg[any] and TestCfg[interface{}]; lnd's
			// tlv.RecordT[lnwire.PartialSigType, …] and tlv.RecordT[tlv.TlvType6, …]): the same members by key, and
			// the layout keeps the least spelling whichever value reached it first. A different layout under one key
			// is a defect of the key construction.
			if !slices.Equal(memberKeys(prev.members), memberKeys(st.members)) || prev.why != st.why {
				return run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: layouts of %s and %s share type key %x",
					t.u.importPath, prev.name, st.name, st.key[:])
			}
			if st.name < prev.name {
				prev.name, prev.members = st.name, st.members
			}
			continue
		}
		byKey[st.key] = st
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return bytes.Compare(out[i].key[:], out[j].key[:]) < 0
	})
	for _, st := range out {
		members := make([]model.KeyHash, len(st.members))
		names := make([]string, len(st.members))
		for i, m := range st.members {
			members[i], names[i] = m.key, m.name
		}
		un.AddLayout(st.key, st.name, st.why, members, names)
	}
	return nil
}

// inPlaceType reports whether a named type's values hold cells in place: its underlying type is a struct or an
// array.
func inPlaceType(n *types.Named) bool {
	switch n.Underlying().(type) {
	case *types.Struct, *types.Array:
		return true
	}
	return false
}

// typeString spells a type with its packages' import paths.
func (t *unitTrans) typeString(typ types.Type) string {
	return types.TypeString(typ, func(p *types.Package) string { return t.pkgPath(p) })
}
