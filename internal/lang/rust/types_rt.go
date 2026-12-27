package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// rt is a type as the language reads it, before it is interned into a fragment's or a body's type table: the same
// shape as a Types row (kind, basic class and width, symbol, element, members, length, flags).
type rt struct {
	kind  model.TypeKind
	basic model.BasicKind
	bits  uint16
	sym   *translate.SymSpec
	elem  *rt
	mems  []rmem
	n     int64 // array length
	flags model.TypeFlags
	raw   bool // a raw pointer (*const T, *mut T): reads and writes through it are unsafe accesses
	mut   bool // a mutable reference or pointer (&mut T, *mut T): method lookup tells &T from &mut T
	// shared is a reference written &T, or made by & or by a &self method's call: nothing is written through it
	// (what a Cell in it holds is the library's cell, no field's). Unset where the reference may be a &mut.
	shared bool
	prim   string // a primitive type's name as written (char and u32 share a basic class)
	// lenParam is an array length that is a const generic parameter: set only on an impl's self-type pattern,
	// where it matches any length (the stored type keeps such an array unresolved, R20).
	lenParam bool
}

// rmem is one member of a type (a tuple slot, a type argument, a parameter or result, an embedded bound).
type rmem struct {
	kind model.MemberKind
	name string
	t    *rt
}

// typeTables are the tables a type is interned into (translate.File, translate.Body).
type typeTables interface {
	Sym(translate.SymSpec) model.SymIx
	Type(model.TypeSpec) model.TypeIx
	String(string) model.StrIx
}

// intern writes t into tb (NoType for nil).
func intern(t *rt, tb typeTables) model.TypeIx {
	if t == nil {
		return model.NoType
	}
	s := spec(t.kind)
	s.Basic, s.Bits, s.Flags, s.Len = t.basic, t.bits, t.flags, -1
	if t.shared {
		s.Flags |= model.TypeReadOnly
	}
	if t.kind == model.TypeArray {
		s.Len = t.n
	}
	if t.sym != nil {
		s.Sym = tb.Sym(*t.sym)
	}
	s.Elem = intern(t.elem, tb)
	for _, m := range t.mems {
		name := model.NoStr
		if m.name != "" {
			name = tb.String(m.name)
		}
		s.Members = append(s.Members, model.MemberSpec{Kind: m.kind, Name: name, Type: intern(m.t, tb), Tag: model.NoStr})
	}
	return tb.Type(s)
}

func spec(k model.TypeKind) model.TypeSpec {
	return model.TypeSpec{Kind: k, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
}

// Type constructors.
func basicT(k model.BasicKind, bits uint16) *rt {
	return &rt{kind: model.TypeBasic, basic: k, bits: bits}
}
func ptrT(e *rt) *rt                 { return &rt{kind: model.TypePointer, elem: e} }
func namedT(s translate.SymSpec) *rt { return &rt{kind: model.TypeNamed, sym: &s} }
func unresolvedT() *rt               { return &rt{kind: model.TypeUnresolved} }

// pointerStructs are the std structs whose values point at what they hold (the language's Box, the counted Rc and
// Arc): a value of one names its pointee's object, as a reference does.
var pointerStructs = map[[2]string]bool{{"alloc", "boxed::Box"}: true, {"alloc", "rc::Rc"}: true, {"alloc", "sync::Arc"}: true}

// entryT is the type entry e names. A struct, enum or union of a crate the index reads is a value type
// (TypeNoNil): a local of one holds the value in its own storage, &x takes that storage's address, and a move or a
// copy copies the value; Box, Rc and Arc are pointers. Each is exact (TypeExact: Rust has no subtyping of nominal
// types, so its trait impls are the ones its value has). A trait, an alias or an external entry states nothing.
func entryT(e entry) *rt {
	t := namedT(translate.SymSpec{Kind: model.SymType, Pkg: e.crate, Name: e.path})
	if !e.external && (e.kind == eStruct || e.kind == eEnum || e.kind == eUnion) {
		t.flags |= model.TypeExact
		if !pointerStructs[[2]string{e.crate, e.path}] {
			t.flags |= model.TypeNoNil
		}
	}
	return t
}

// tupleT is a tuple of the element types (the unit type when empty).
func tupleT(es ...*rt) *rt {
	t := &rt{kind: model.TypeTuple}
	for _, e := range es {
		t.mems = append(t.mems, rmem{kind: model.MemberSlot, t: e})
	}
	return t
}

// isBasic reports a primitive type of the class.
func (t *rt) isBasic(k model.BasicKind) bool {
	return t != nil && t.kind == model.TypeBasic && t.basic == k
}

// args are an instance's type arguments.
func (t *rt) args() []*rt {
	if t == nil || t.kind != model.TypeInstance {
		return nil
	}
	var out []*rt
	for _, m := range t.mems {
		if m.kind == model.MemberTypeArg && m.name == "" {
			out = append(out, m.t)
		}
	}
	return out
}

// symOfT is the declaration a named, instance or variant type names (nil for any other).
func (t *rt) symOfT() *translate.SymSpec {
	if t == nil || t.kind != model.TypeNamed && t.kind != model.TypeInstance {
		return nil
	}
	return t.sym
}

// deref is the type a pointer points to; a non-pointer is itself.
func (t *rt) deref() *rt {
	for t != nil && t.kind == model.TypePointer {
		t = t.elem
	}
	return t
}

// ptrOf is a reference to t (nil when t is unknown).
func ptrOf(t *rt) *rt {
	if t == nil {
		return nil
	}
	return ptrT(t)
}
