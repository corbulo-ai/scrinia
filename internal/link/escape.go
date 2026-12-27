package link

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// escapeReasons are the conversions that let code outside the repository's field accesses reach a value's fields:
// boxing into an interface (reflection can read every field of the boxed value) and an unsafe pointer conversion
// (raw memory can be read and written).
var escapeReasons = map[model.ConvertKind]model.Reason{model.ConvertToInterface: model.ReasonReflection,
	model.ConvertReinterpret: model.ReasonUnsafeAccess}

// ownerEscape writes the owner-escape rows of conversion op i of body f: one per
// repository named type the converted value is, or points to, routed to that type's unit like field rows. Every
// boxing counts, not only one passed to a library callee: a repository function may hand the interface value on to
// one, and no conversion is seen there. An unsafe conversion counts in both directions (from or to a pointer).
func (l *linker) ownerEscape(f *fn, i int) {
	o := &f.body.Ops
	reason, ok := escapeReasons[model.ConvertKind(o.Sub[i])]
	if !ok {
		return
	}
	types := []model.TypeIx{o.Type[i]}
	if v := uint32(o.A[i]); v < uint32(len(o.Kind)) {
		types = append(types, o.Type[v])
	}
	if reason == model.ReasonReflection {
		types = types[1:] // the result is the interface
	}
	ty := &f.body.Types
	for _, t := range types {
		aux := uint32(0)
		if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
			t = ty.Elem[t]
			if reason == model.ReasonReflection {
				aux = model.AuxThroughPointer // reflection can set the pointee's writable fields
			}
		}
		for _, tg := range l.namedTargets(f, t) {
			if !tg.repo {
				continue
			}
			l.counts.Add(run.CountOwnerEscapes, reason.String(), 1)
			l.add(edge{kind: model.EdgeTOwnerEscape, src: self(f, uint32(i)), dst: l.ref(tg, 0), aux: aux, prov: open, reason: reason})
		}
	}
}

// typeArgEscape writes the owner-escape rows of function reference op i when it instantiates a generic function
// (its type is an instance): the generic body may box a value of its type parameter into an interface, where no
// conversion of the argument's own type is seen and a type parameter names no declaration (ownerEscape), so each
// repository named type argument, or one it points to, counts as boxed (Reflection) — at the instantiation, as at a
// conversion. A library callee whose complete rules state what it does, and that it does not reflect (every rule
// of it: one rule that reflects may box the argument), boxes nothing the rules do not state.
func (l *linker) typeArgEscape(f *fn, i int) {
	o, ty := &f.body.Ops, &f.body.Types
	t := o.Type[i]
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeInstance {
		return
	}
	if s := f.tab.sym(ty.Sym[t]); !l.lk.repo[s.pkg] {
		if boxesNothing(l.rules(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.name}).Entries) {
			return
		}
	}
	sp := ty.Members[t]
	for m := sp.Off; m < sp.Off+sp.N && int(m) < len(f.body.TypeMembers.Kind); m++ {
		if f.body.TypeMembers.Kind[m] != model.MemberTypeArg {
			continue
		}
		a, aux := f.body.TypeMembers.Type[m], uint32(0)
		if a != model.NoType && int(a) < len(ty.Kind) && ty.Kind[a] == model.TypePointer {
			a, aux = ty.Elem[a], model.AuxThroughPointer // reflection can set the pointee's writable fields
		}
		for _, tg := range l.namedTargets(f, a) {
			if !tg.repo {
				continue
			}
			l.counts.Add(run.CountOwnerEscapes, model.ReasonReflection.String(), 1)
			l.add(edge{kind: model.EdgeTOwnerEscape, src: self(f, uint32(i)), dst: l.ref(tg, 0), aux: aux, prov: open, reason: model.ReasonReflection})
		}
	}
}

// boxesNothing reports whether a library callee's rules state everything it does and that it does not reflect:
// some rule states its summary, and every summary that applies (an unversioned rule's and the required version's
// set's, catalog.LookupAt) is complete and does not reflect. A label-only rule states nothing of what it boxes.
func boxesNothing(es []*catalog.Entry) bool {
	stated := false
	for _, e := range es {
		if e.Summary == nil {
			continue
		}
		if !e.Summary.Complete || e.Summary.Reflects {
			return false
		}
		stated = true
	}
	return stated
}

// namedTargets are the declarations of type t of body f when t is a named type (or an instance of one); none for
// any other type.
func (l *linker) namedTargets(f *fn, t model.TypeIx) []target {
	ty := &f.body.Types
	if t == model.NoType || int(t) >= len(ty.Kind) || (ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance) {
		return nil
	}
	return l.lk.resolve(nil, f.tab.sym(ty.Sym[t]))
}

// copyMembers writes the declaration-wide rows of member copy op i of body f: the copy writes every
// member of its destination object and reads every member of its source object with no field op per member, so one
// row each way, marked AuxEveryMember, stands for them: a field write row from the op to the destination's named type
// declaration and a field read row from the source's named type declaration to the op; link's accessor sets count
// such a row on every field of that type. A side whose value is of no named type (an object literal's anonymous type,
// an untyped value) has its row at the opaque node, Open ReasonMissingType: no declaration names its members.
func (l *linker) copyMembers(f *fn, i int) {
	o := &f.body.Ops
	for _, side := range []struct {
		v     model.Operand
		write bool
	}{{o.A[i], true}, {o.B[i], false}} {
		var ts []target
		if v := uint32(side.v); v < uint32(len(o.Kind)) {
			ts = l.namedTargets(f, o.Type[v])
		}
		ends := make([]model.FullRef, 0, len(ts))
		for _, t := range ts {
			ends = append(ends, l.ref(t, 0))
		}
		prov, reason := exact, model.ReasonInvalid
		if len(ends) == 0 {
			ends = []model.FullRef{{Unit: l.unitRow(unitID{kind: model.LinkUnitOpaque})}}
			prov, reason = open, model.ReasonMissingType
		}
		for _, end := range ends {
			if side.write {
				l.add(edge{kind: model.EdgeVFieldWrite, src: self(f, uint32(i)), dst: end, aux: model.AuxEveryMember, prov: prov, reason: reason})
			} else {
				l.add(edge{kind: model.EdgeVFieldRead, src: end, dst: self(f, uint32(i)), aux: model.AuxEveryMember, prov: prov, reason: reason})
			}
		}
	}
}

// containment writes an owner-escape row (AuxContained) from each named type the unit declares to every repository
// named type its fields (a defined type: its underlying type) hold by value, pointer or element (through pointers,
// slices, arrays, maps, channels, anonymous structs and type arguments; not through interfaces or functions, whose
// dynamic values were boxed where they were stored): whatever reaches a container's fields by reflection or unsafe
// access reaches those too, and a whole value of the container moves the members it holds in place (whole.go). The
// accessor unit of the contained type's unit reads them; a row's target in another unit is routed there.
func (l *linker) containment(parts []*partView) {
	for k, pv := range parts {
		files := make([]uint32, 0, len(pv.files))
		for fo := range pv.files {
			files = append(files, fo)
		}
		sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
		for _, fo := range files {
			fr := pv.files[fo]
			l.part = uint32(k)
			l.fileContainment(fo, fr)
		}
	}
}

func (l *linker) fileContainment(fo uint32, fr *model.FileFragment) {
	d := &fr.Decls
	tab := fileTables(fr)
	path := l.lk.unitID(l.self).path
	owners := map[model.DeclIx][]target{}
	ownerOf := func(x model.DeclIx) []target {
		if ts, ok := owners[x]; ok {
			return ts
		}
		name := tab.str(d.Name[x])
		recv := ""
		if p := d.Parent[x]; p != model.NoDecl && int(p) < len(d.Kind) && d.Kind[p] == model.DeclCallable {
			// A type declared in a function: its symbol's owner is the enclosing callable's name.
			f, ok := l.fns[[2]uint32{fo, uint32(p)}]
			if !ok {
				owners[x] = nil
				return nil
			}
			recv = f.name
		}
		ts := l.lk.resolve(nil, sym{kind: model.SymType, pkg: path, name: name, recv: recv})
		owners[x] = ts
		return ts
	}
	for fi := range d.Kind {
		// a field holds what its type holds for its owner type; a defined type (not a struct, an interface or an
		// alias: TypeDeclDefined) holds what its underlying type (Decls.Type) holds for itself
		ti := model.DeclIx(fi)
		switch {
		case d.Kind[fi] == model.DeclField:
			ti = d.Parent[fi]
		case d.Kind[fi] == model.DeclTypeDecl && model.TypeDeclKind(d.Sub[fi]) == model.TypeDeclDefined:
		default:
			continue
		}
		if ti == model.NoDecl || int(ti) >= len(d.Kind) || d.Kind[ti] != model.DeclTypeDecl || d.Name[ti] == model.NoStr {
			continue
		}
		// reflection sets nothing below a field it cannot set itself, unless the field is embedded (Go's reflect: an
		// unexported field's read-only mark sticks to every value reached through it; an embedded one's does not
		// reach the promoted fields)
		readOnly := d.Kind[fi] == model.DeclField && d.Flags[fi]&model.DeclReflectWritable == 0 &&
			model.FieldKind(d.Sub[fi]) != model.FieldEmbedded
		for _, held := range heldTypes(&fr.Types, &fr.TypeMembers, tab, d.Type[fi]) {
			aux := model.AuxContained
			if held.indirect {
				aux |= model.AuxThroughPointer
			}
			if held.arg {
				aux |= model.AuxTypeArg
			}
			if readOnly {
				aux |= model.AuxReflectReadOnly
			}
			for _, dst := range l.lk.resolve(nil, held.s) {
				if !dst.repo {
					continue
				}
				for _, src := range ownerOf(ti) {
					if src.repo && (src.unit != dst.unit || src.key != dst.key) {
						l.add(edge{kind: model.EdgeTOwnerEscape, src: l.ref(src, 0), dst: l.ref(dst, 0), aux: aux,
							prov: open, reason: model.ReasonReflection})
					}
				}
			}
		}
	}
}

// holdsInPlace reports whether a value of type t holds a value of a named type in place (heldTypes, not indirect).
func holdsInPlace(fr *model.FileFragment, tab *tables, t model.TypeIx) bool {
	for _, h := range heldTypes(&fr.Types, &fr.TypeMembers, tab, t) {
		if !h.indirect {
			return true
		}
	}
	return false
}

// heldType is a named type a value holds, and whether it is held through a pointer, slice, map or channel element
// (reflection reaching the holder by value still reaches it through a pointer: such an element is settable).
type heldType struct {
	s        sym
	indirect bool
	arg      bool // held as a type argument of a generic type (RefCell[T], a Box[T]), which may hold it behind an indirection of its own
}

// heldTypes are the named types a value of type t holds by value, pointer or element.
func heldTypes(ty *model.Types, m *model.TypeMembers, tab *tables, t model.TypeIx) []heldType {
	var out []heldType
	type item struct {
		t        model.TypeIx
		indirect bool
		arg      bool
	}
	seen := map[item]bool{}
	stack := []item{{t: t}}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		t := it.t
		if t == model.NoType || int(t) >= len(ty.Kind) || seen[it] {
			continue
		}
		seen[it] = true
		switch ty.Kind[t] {
		case model.TypeNamed:
			out = append(out, heldType{s: tab.sym(ty.Sym[t]), indirect: it.indirect, arg: it.arg})
		case model.TypeInstance:
			out = append(out, heldType{s: tab.sym(ty.Sym[t]), indirect: it.indirect, arg: it.arg})
			sp := ty.Members[t]
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				stack = append(stack, item{m.Type[i], it.indirect, true})
			}
		case model.TypePointer, model.TypeSlice, model.TypeChan:
			stack = append(stack, item{ty.Elem[t], true, it.arg})
		case model.TypeArray:
			stack = append(stack, item{ty.Elem[t], it.indirect, it.arg})
		case model.TypeMap:
			stack = append(stack, item{ty.Key[t], true, it.arg}, item{ty.Elem[t], true, it.arg})
		case model.TypeStruct:
			sp := ty.Members[t]
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				stack = append(stack, item{m.Type[i], it.indirect, it.arg})
			}
		case model.TypeIntersection: // a value of every term
			sp := ty.Members[t]
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				stack = append(stack, item{m.Type[i], it.indirect, it.arg})
			}
		case model.TypeMeta, model.TypeMemberType, model.TypeVariant: // the type object, member type or variant of Elem
			stack = append(stack, item{ty.Elem[t], true, it.arg})
		case model.TypeInvalid, model.TypeBasic, model.TypeFunc, model.TypeInterface, model.TypeTuple, model.TypeParam,
			model.TypeUnresolved, model.TypeUnion, model.TypeLiteral:
		}
	}
	return out
}
