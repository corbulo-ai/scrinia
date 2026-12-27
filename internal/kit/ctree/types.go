package ctree

import "github.com/corbulo-ai/scrinia/internal/model"

// TypeKind is the form of a type reference.
type TypeKind uint8

// Type reference forms.
const (
	TypeUnknown TypeKind = iota // not established: Unknown says why
	TypeBasic                   // a builtin: Basic, Bits
	TypeNamed                   // a declared type, by its qualified Name
	TypePointer                 // a pointer or reference to Elem
	TypeArray                   // Len elements of Elem (Len -1: the length is not part of the type)
	TypeSlice                   // a growable sequence of Elem (a list)
	TypeMap                     // a map from Key to Elem
	TypeFunc                    // a function of Params returning Result (nil: nothing)
	TypeChan                    // a channel of Elem, both sending and receiving
)

// TypeRef is a value's type: one term every language on the kit states its types in.
type TypeRef struct {
	Kind  TypeKind
	Basic model.BasicKind
	Bits  uint16
	Named string
	Pkg   string // TypeNamed: the library package declaring it ("": the unit's own)
	// Value: TypeNamed, a value of the type, never a reference to an object (model.TypeNoNil): a C or C++ class held
	// by value, whose value is the object itself (a place holding one is its storage; a pointer or a reference is a
	// type of its own)
	Value   bool
	Elem    *TypeRef
	Key     *TypeRef
	Len     int64
	Params  []*TypeRef
	Result  *TypeRef
	Unknown model.Reason
}

// Basic is builtin k of the given width (0: the language's default).
func Basic(k model.BasicKind, bits uint16) *TypeRef {
	return &TypeRef{Kind: TypeBasic, Basic: k, Bits: bits}
}

// Named is the declared type of qualified name n.
func Named(n string) *TypeRef { return &TypeRef{Kind: TypeNamed, Named: n} }

// LibraryNamed is the type of qualified name n a library package pkg declares.
func LibraryNamed(pkg, n string) *TypeRef { return &TypeRef{Kind: TypeNamed, Named: n, Pkg: pkg} }

// Record is the declared type of qualified name n a library package pkg declares ("": the unit's own), held by
// value when value is set (Value).
func Record(pkg, n string, value bool) *TypeRef {
	return &TypeRef{Kind: TypeNamed, Named: n, Pkg: pkg, Value: value}
}

// PointerTo is a pointer or reference to t.
func PointerTo(t *TypeRef) *TypeRef { return &TypeRef{Kind: TypePointer, Elem: t} }

// ArrayOf is an array of n elements of t (-1: unknown length).
func ArrayOf(t *TypeRef, n int64) *TypeRef { return &TypeRef{Kind: TypeArray, Elem: t, Len: n} }

// SliceOf is a growable sequence of t.
func SliceOf(t *TypeRef) *TypeRef { return &TypeRef{Kind: TypeSlice, Elem: t} }

// ChanOf is a channel of t's values.
func ChanOf(t *TypeRef) *TypeRef { return &TypeRef{Kind: TypeChan, Elem: t} }

// MapOf is a map from k to v.
func MapOf(k, v *TypeRef) *TypeRef { return &TypeRef{Kind: TypeMap, Key: k, Elem: v} }

// FuncOf is a function of params returning result (nil: nothing).
func FuncOf(params []*TypeRef, result *TypeRef) *TypeRef {
	return &TypeRef{Kind: TypeFunc, Params: params, Result: result}
}

// Unknown is a type the language did not establish, for reason why.
func Unknown(why model.Reason) *TypeRef { return &TypeRef{Kind: TypeUnknown, Unknown: why} }

// Void is the type of a callable that returns nothing.
func Void() *TypeRef { return Basic(model.BasicVoid, 0) }

// IsVoid reports the type of no value.
func (t *TypeRef) IsVoid() bool { return t != nil && t.Kind == TypeBasic && t.Basic == model.BasicVoid }

// NamedOf is the declared type t is or points to ("" when none): the receiver's class of a member call.
func (t *TypeRef) NamedOf() string {
	for t != nil && t.Kind == TypePointer {
		t = t.Elem
	}
	if t != nil && t.Kind == TypeNamed {
		return t.Named
	}
	return ""
}
