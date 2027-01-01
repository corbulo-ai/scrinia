package golang

import (
	"go/types"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

var basicKinds = map[types.BasicKind]struct {
	k    model.BasicKind
	bits uint8
}{
	types.Bool: {model.BasicBool, 0}, types.Int: {model.BasicInt, 0}, types.Int8: {model.BasicInt, 8},
	types.Int16: {model.BasicInt, 16}, types.Int32: {model.BasicInt, 32}, types.Int64: {model.BasicInt, 64},
	types.Uint: {model.BasicUint, 0}, types.Uint8: {model.BasicUint, 8}, types.Uint16: {model.BasicUint, 16},
	types.Uint32: {model.BasicUint, 32}, types.Uint64: {model.BasicUint, 64}, types.Uintptr: {model.BasicUint, 0},
	types.Float32: {model.BasicFloat, 32}, types.Float64: {model.BasicFloat, 64},
	types.Complex64: {model.BasicComplex, 64}, types.Complex128: {model.BasicComplex, 128},
	types.String: {model.BasicString, 0}, types.UnsafePointer: {model.BasicUnsafePointer, 0},
	types.UntypedBool: {model.BasicUntypedBool, 0}, types.UntypedInt: {model.BasicUntypedInt, 0},
	types.UntypedRune: {model.BasicUntypedRune, 0}, types.UntypedFloat: {model.BasicUntypedFloat, 0},
	types.UntypedString: {model.BasicUntypedString, 0}, types.UntypedNil: {model.BasicUntypedNil, 0},
	types.UntypedComplex: {model.BasicComplex, 0},
}

// typeOf maps a go/types type to a model type in the fragment's tables (the language's type mapping, G3). Named
// types are referenced through their symbol; a named function type also carries its underlying signature in Elem
// (a call of a value of it meets the function values of that signature #9), mapped without
// expanding the named types inside it, so recursion ends.
func (u *unitTrans) typeOf(t translate.Tables, typ types.Type) model.TypeIx {
	return u.mapType(t, true, typ)
}

// noNil is TypeNoNil for a type whose values are never nil: by its underlying type, a struct, an array or a basic
// type other than unsafe.Pointer and untyped nil.
func noNil(typ types.Type) model.TypeFlags {
	switch x := typ.Underlying().(type) {
	case *types.Struct, *types.Array:
		return model.TypeNoNil
	case *types.Basic:
		if x.Kind() != types.UnsafePointer && x.Kind() != types.UntypedNil && x.Kind() != types.Invalid {
			return model.TypeNoNil
		}
	}
	return 0
}

// noMembers is TypeNoMembers for a named type or an instance whose underlying type is a number, a string or a
// boolean (one whose values may be nil holds no cells in place either: it has no TypeNoNil).
func noMembers(x *types.Named) model.TypeFlags {
	if b, ok := x.Underlying().(*types.Basic); ok && b.Kind() != types.Invalid {
		return model.TypeNoMembers
	}
	return 0
}

// noMethods is TypeNoMethods for a named type that is no interface, whose method sets, of the type and of a pointer
// to it, are empty (types.NewMethodSet: promoted methods included), and below which no value may have one: every
// field, element, key and pointee type, at any depth, is a basic type or a composite of them, or a named type of
// the same kind (fmt and encoding/json call the methods of the values below what they are handed).
func (m *methodSets) noMethods(x *types.Named) model.TypeFlags {
	if none, ok := m.none.Load(x); ok {
		return none.(model.TypeFlags)
	}
	none := model.TypeFlags(0)
	if methodsProbe != nil {
		methodsProbe(x)
	}
	if methodless(x, map[types.Type]bool{}) {
		none = model.TypeNoMethods
	}
	m.none.Store(x, none)
	return none
}

// methodsProbe, when set (tests only), is called with every type noMethods looks through.
var methodsProbe func(x *types.Named)

// methodSets keeps what noMethods found of a unit's named types: a body names a type once per value of it, and a
// method set takes as long to make as the type has methods (an application type with thousands of them, named in each).
// Bodies translate concurrently.
type methodSets struct {
	none sync.Map // *types.Named → its model.TypeFlags (noMethods)
}

// methodless reports whether no value of typ, nor any value below it, may have a method (seen: the types on the
// current path, whose answer is the one being decided).
func methodless(typ types.Type, seen map[types.Type]bool) bool {
	if seen[typ] {
		return true
	}
	seen[typ] = true
	switch x := types.Unalias(typ).(type) {
	case *types.Basic:
		return true
	case *types.Named:
		if types.IsInterface(x) || x.TypeArgs().Len() > 0 || types.NewMethodSet(x).Len() > 0 || types.NewMethodSet(types.NewPointer(x)).Len() > 0 {
			return false
		}
		return methodless(x.Underlying(), seen)
	case *types.Pointer:
		return methodless(x.Elem(), seen)
	case *types.Slice:
		return methodless(x.Elem(), seen)
	case *types.Array:
		return methodless(x.Elem(), seen)
	case *types.Map:
		return methodless(x.Key(), seen) && methodless(x.Elem(), seen)
	case *types.Struct:
		for i := 0; i < x.NumFields(); i++ {
			if !methodless(x.Field(i).Type(), seen) {
				return false
			}
		}
		return true
	}
	return false // an interface, a function, a channel, a type parameter: may hold or be what has methods
}

func (u *unitTrans) mapType(t translate.Tables, expand bool, typ types.Type) model.TypeIx {
	none := model.TypeSpec{Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1}
	spec := none
	if typ == nil {
		spec.Kind = model.TypeUnresolved
		return t.Type(spec)
	}
	switch x := typ.(type) {
	case *types.Alias:
		return u.mapType(t, expand, types.Unalias(x))
	case *types.Basic:
		if x.Kind() == types.Invalid {
			spec.Kind = model.TypeUnresolved
			return t.Type(spec)
		}
		b, ok := basicKinds[x.Kind()]
		if !ok {
			spec.Kind = model.TypeUnresolved
			return t.Type(spec)
		}
		spec.Kind, spec.Basic, spec.Bits = model.TypeBasic, b.k, uint16(b.bits)
		spec.Flags |= noNil(x)
		switch x.Name() {
		case "byte":
			spec.Flags |= model.TypeByte
		case "rune":
			spec.Flags |= model.TypeRune
		}
	case *types.Named:
		if args := x.TypeArgs(); args.Len() > 0 {
			spec.Kind, spec.Sym = model.TypeInstance, t.Sym(u.typeSym(x.Origin().Obj()))
			for i := 0; i < args.Len(); i++ {
				spec.Members = append(spec.Members, model.MemberSpec{Kind: model.MemberTypeArg, Name: model.NoStr,
					Type: u.mapType(t, expand, args.At(i)), Tag: model.NoStr})
			}
			spec.Flags |= noNil(x) | noMembers(x)
			return t.Type(spec)
		}
		spec.Kind, spec.Sym = model.TypeNamed, t.Sym(u.typeSym(x.Obj()))
		spec.Flags |= noNil(x) | noMembers(x) | u.methods.noMethods(x)
		if x.Obj().Pkg() == nil && x.Obj().Name() == "error" {
			spec.Flags |= model.TypeError
		}
		if sig, ok := x.Underlying().(*types.Signature); ok && expand {
			spec.Elem = u.mapType(t, false, sig)
		}
	case *types.TypeParam:
		spec.Kind = model.TypeParam
		spec.Sym = t.Sym(translate.SymSpec{Kind: model.SymType, Pkg: u.pkgPath(x.Obj().Pkg()), Name: x.Obj().Name(), Ord: uint32(x.Index())})
		if c, ok := x.Constraint().Underlying().(*types.Interface); ok && c.Empty() {
			spec.Flags |= model.TypeUnconstrained // any: every type is a type argument
		}
	case *types.Pointer:
		spec.Kind, spec.Elem = model.TypePointer, u.mapType(t, expand, x.Elem())
	case *types.Slice:
		spec.Kind, spec.Elem = model.TypeSlice, u.mapType(t, expand, x.Elem())
	case *types.Array:
		spec.Kind, spec.Elem, spec.Len = model.TypeArray, u.mapType(t, expand, x.Elem()), x.Len()
		spec.Flags |= model.TypeNoNil
	case *types.Map:
		spec.Kind, spec.Key, spec.Elem = model.TypeMap, u.mapType(t, expand, x.Key()), u.mapType(t, expand, x.Elem())
	case *types.Chan:
		spec.Kind, spec.Elem = model.TypeChan, u.mapType(t, expand, x.Elem())
		switch x.Dir() {
		case types.SendOnly:
			spec.Flags = model.TypeChanSend
		case types.RecvOnly:
			spec.Flags = model.TypeChanRecv
		case types.SendRecv:
			spec.Flags = model.TypeChanSend | model.TypeChanRecv
		}
	case *types.Signature:
		spec.Kind = model.TypeFunc
		if x.Variadic() {
			spec.Flags |= model.TypeVariadic
		}
		spec.Members = append(u.members(t, expand, x.Params(), model.MemberParam), u.members(t, expand, x.Results(), model.MemberResult)...)
	case *types.Struct:
		spec.Kind, spec.Flags = model.TypeStruct, model.TypeNoNil
		for i := 0; i < x.NumFields(); i++ {
			f := x.Field(i)
			k, name := model.MemberField, t.String(f.Name())
			if f.Embedded() {
				k = model.MemberEmbedded
			}
			tag := model.NoStr
			if x.Tag(i) != "" {
				tag = t.String(x.Tag(i))
			}
			spec.Members = append(spec.Members, model.MemberSpec{Kind: k, Name: name, Type: u.mapType(t, expand, f.Type()), Tag: tag})
		}
	case *types.Interface:
		spec.Kind = model.TypeInterface
		for i := 0; i < x.NumExplicitMethods(); i++ {
			m := x.ExplicitMethod(i)
			spec.Members = append(spec.Members, model.MemberSpec{Kind: model.MemberMethod, Name: t.String(m.Name()),
				Type: u.mapType(t, expand, m.Type()), Tag: model.NoStr})
		}
		for i := 0; i < x.NumEmbeddeds(); i++ {
			spec.Members = append(spec.Members, model.MemberSpec{Kind: model.MemberEmbedded, Name: model.NoStr,
				Type: u.mapType(t, expand, x.EmbeddedType(i)), Tag: model.NoStr})
		}
	case *types.Union:
		spec.Kind = model.TypeUnion
		for i := 0; i < x.Len(); i++ {
			term := x.Term(i)
			tt := u.mapType(t, expand, term.Type())
			if term.Tilde() {
				tt = u.tilde(t, term.Type())
			}
			spec.Members = append(spec.Members, model.MemberSpec{Kind: model.MemberTerm, Name: model.NoStr, Type: tt, Tag: model.NoStr})
		}
	case *types.Tuple:
		spec.Kind = model.TypeTuple
		spec.Members = u.members(t, expand, x, model.MemberSlot)
	default:
		spec.Kind = model.TypeUnresolved
	}
	return t.Type(spec)
}

// tilde is the type row of a union term ~T: T's row with the Tilde flag.
func (u *unitTrans) tilde(t translate.Tables, typ types.Type) model.TypeIx {
	expand := true
	b, ok := types.Unalias(typ).(*types.Basic)
	if !ok || b.Kind() == types.Invalid {
		return u.mapType(t, expand, typ)
	}
	k := basicKinds[b.Kind()]
	return t.Type(model.TypeSpec{Kind: model.TypeBasic, Basic: k.k, Bits: uint16(k.bits), Flags: model.TypeTilde,
		Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
}

func (u *unitTrans) members(t translate.Tables, expand bool, tup *types.Tuple, k model.MemberKind) []model.MemberSpec {
	var out []model.MemberSpec
	for i := 0; i < tup.Len(); i++ {
		v := tup.At(i)
		name := model.NoStr
		if v.Name() != "" {
			name = t.String(v.Name())
		}
		out = append(out, model.MemberSpec{Kind: k, Name: name, Type: u.mapType(t, expand, v.Type()), Tag: model.NoStr})
	}
	return out
}

// unresolvedType is an unresolved type named from its spelling (pkg.Name), when the syntax gives one.
func unresolvedType(t translate.Tables, pkg, name string) model.TypeIx {
	spec := model.TypeSpec{Kind: model.TypeUnresolved, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1}
	if name != "" {
		spec.Sym = t.Sym(translate.SymSpec{Kind: model.SymType, Pkg: pkg, Name: name})
	}
	return t.Type(spec)
}

// unknown reports whether t is not established, directly or as what a pointer points to (&y.T{} of an
// unresolved y.T): a member of such a value is unknown.
func unknown(t types.Type) bool {
	if isInvalid(t) {
		return true
	}
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		return isInvalid(p.Elem())
	}
	return false
}

// isInvalid reports whether a type could not be established.
func isInvalid(t types.Type) bool {
	if t == nil {
		return true
	}
	b, ok := t.(*types.Basic)
	return ok && b.Kind() == types.Invalid
}

// shares reports whether a value of type t refers to shared storage (AssignReference) rather than being copied.
func shares(t types.Type) (share, known bool) {
	if t == nil {
		return false, false
	}
	t = types.Unalias(t)
	if _, ok := t.(*types.TypeParam); ok {
		return false, false
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer, *types.Slice, *types.Map, *types.Chan, *types.Signature, *types.Interface:
		return true, true
	case *types.Basic:
		if u.Kind() == types.Invalid {
			return false, false
		}
		return u.Kind() == types.UnsafePointer || u.Kind() == types.UntypedNil, true
	}
	return false, true
}

// under is the underlying type of t, or nil when t is (a type the checker did not record).
func under(t types.Type) types.Type {
	if t == nil {
		return nil
	}
	return types.Unalias(t).Underlying()
}

// signatureOf is the signature of a value of type t that can be called, or nil. A value of a type parameter can be where every type that its
// constraint allows is a function of one signature (the constraint's core type): f in func use[F func(int) error](f F) { f(1) }.
func signatureOf(t types.Type) *types.Signature {
	if t == nil {
		return nil
	}
	p, ok := types.Unalias(t).(*types.TypeParam)
	if !ok {
		s, _ := under(t).(*types.Signature)
		return s
	}
	return signatureIn(p.Constraint(), map[types.Type]bool{})
}

// signatureIn is the one signature of the types that constraint t allows, or nil.
func signatureIn(t types.Type, seen map[types.Type]bool) *types.Signature {
	if seen[t] {
		return nil
	}
	seen[t] = true
	i, ok := under(t).(*types.Interface)
	if !ok {
		s, _ := under(t).(*types.Signature)
		return s
	}
	var one *types.Signature
	for e := range i.EmbeddedTypes() {
		of := e
		if u, ok := types.Unalias(of).(*types.Union); ok {
			for k := range u.Len() {
				s := signatureIn(u.Term(k).Type(), seen)
				if s == nil || one != nil && !types.Identical(one, s) {
					return nil
				}
				one = s
			}
			continue
		}
		if s := signatureIn(of, seen); s != nil { // another part of the constraint narrows it: comparable, methods
			if one != nil && !types.Identical(one, s) {
				return nil
			}
			one = s
		}
	}
	return one
}
