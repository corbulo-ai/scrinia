package solidity

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Model forms of the elementary types: bool and string are basic; intN and uintN are
// basic integers of their width in bits (8 to 256); bytesN is an array of N bytes and bytes a sequence of bytes; address, address payable
// and the fixed-point types are builtin named types (a symbol of no package) the catalogue's builtin tier describes.

// modelType maps a type expression written in file inside contract to a type of the fragment; a user-defined name
// that does not resolve is an unresolved type with an unresolved record, as is an array length that is not a
// literal (constant evaluation is S13).
func (dw *declWriter) modelType(t *typeExpr, contract string) model.TypeIx {
	fb := dw.fb
	switch t.kind {
	case tMapping:
		return fb.Type(model.TypeSpec{Kind: model.TypeMap, Key: dw.modelType(t.key, contract), Elem: dw.modelType(t.elem, contract),
			Sym: model.NoSym, Len: -1, Lit: model.NoLit})
	case tArray:
		el := dw.modelType(t.elem, contract)
		if t.length == "" {
			return fb.Type(model.TypeSpec{Kind: model.TypeSlice, Elem: el, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit})
		}
		n, err := strconv.ParseInt(t.length, 10, 64)
		if err != nil {
			return dw.unresolvedType(t.canonical(), "", model.ReasonNotBuilt)
		}
		return fb.Type(model.TypeSpec{Kind: model.TypeArray, Elem: el, Key: model.NoType, Sym: model.NoSym, Len: n, Lit: model.NoLit,
			Flags: model.TypeNoNil})
	case tFunc:
		sp := model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
		for _, x := range t.params {
			sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberParam, Name: model.NoStr, Type: dw.modelType(x, contract), Tag: model.NoStr})
		}
		for _, x := range t.results {
			sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberResult, Name: model.NoStr, Type: dw.modelType(x, contract), Tag: model.NoStr})
		}
		return fb.Type(sp)
	case tElementary:
		return dw.elementary(t.name)
	case tUser:
	}
	ref, why := dw.p.lookupType(dw.f, contract, t.name)
	if why != model.ReasonInvalid {
		return dw.unresolvedType(t.name, ref.pkg, why)
	}
	if ref.kind == 0 || ref.kind == declLibrary || ref.kind == declError || ref.kind == declEvent || ref.kind == declFunction ||
		ref.kind == declConstant {
		return dw.unresolvedType(t.name, "", model.ReasonTypeCheckError) // no type: solc refuses it
	}
	return dw.namedType(ref)
}

// namedType is the named type of a resolved declaration.
func (dw *declWriter) namedType(ref typeRef) model.TypeIx {
	sym := dw.fb.Sym(translate.SymSpec{Kind: model.SymType, Pkg: dw.p.pkg(ref.file), Recv: ref.owner, Name: ref.name})
	sp := model.TypeSpec{Kind: model.TypeNamed, Sym: sym, Elem: model.NoType, Key: model.NoType, Len: -1, Lit: model.NoLit}
	sp.Flags = userFlags(ref.kind)
	return dw.fb.Type(sp)
}

// userFlags are the type flags of a declared type of kind k: a struct is a reference; an enum's and a user-defined
// value type's values are one number (TypeNoMembers); a contract's own state lies behind its address.
func userFlags(k declKind) model.TypeFlags {
	switch k {
	case declStruct:
		return 0
	case declEnum, declValueType:
		return model.TypeNoNil | model.TypeNoMembers
	case declContract, declAbstract, declInterface, declLibrary, declError, declEvent, declFunction, declConstant:
	}
	return model.TypeNoNil
}

// unresolvedType records a type name that does not resolve and returns its unresolved type.
func (dw *declWriter) unresolvedType(written, pkg string, why model.Reason) model.TypeIx {
	sym := dw.fb.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: pkg, Name: written})
	dw.fb.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedType, Name: dw.fb.String(written), Reason: why,
		Site: dw.site, Sym: sym, Op: model.NoOp})
	return dw.fb.Type(model.TypeSpec{Kind: model.TypeUnresolved, Sym: sym, Elem: model.NoType, Key: model.NoType, Len: -1, Lit: model.NoLit})
}

// elementary is an elementary type's model form.
func (dw *declWriter) elementary(name string) model.TypeIx { return elementaryType(dw.fb, name) }

// typeTables are the type and symbol tables a type is interned in: a file fragment's or a body's.
type typeTables interface {
	Type(model.TypeSpec) model.TypeIx
	Sym(translate.SymSpec) model.SymIx
}

// elementaryType is an elementary type's model form in tables tb.
func elementaryType(tb typeTables, name string) model.TypeIx {
	return tb.Type(elementarySpec(tb, name))
}

// elementarySpec is an elementary type's model form (decl_types.go).
func elementarySpec(tb typeTables, name string) model.TypeSpec {
	basic := func(k model.BasicKind, bits int, flags model.TypeFlags) model.TypeSpec {
		return model.TypeSpec{Kind: model.TypeBasic, Basic: k, Bits: uint16(bits), Flags: flags, Elem: model.NoType,
			Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
	}
	byteType := func() model.TypeIx {
		return tb.Type(basic(model.BasicUint, minIntBits, model.TypeByte|model.TypeNoNil))
	}
	switch name {
	case "bool":
		return basic(model.BasicBool, 0, model.TypeNoNil)
	case "string":
		return basic(model.BasicString, 0, model.TypeNoNil)
	case "bytes":
		return model.TypeSpec{Kind: model.TypeSlice, Elem: byteType(), Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
	}
	if s, ok := elementaryBits(name); ok {
		switch s.family {
		case "uint":
			return basic(model.BasicUint, s.bits, model.TypeNoNil)
		case "int":
			return basic(model.BasicInt, s.bits, model.TypeNoNil)
		case "bytes":
			return model.TypeSpec{Kind: model.TypeArray, Elem: byteType(), Key: model.NoType, Sym: model.NoSym,
				Len: int64(s.bits / minIntBits), Lit: model.NoLit, Flags: model.TypeNoNil}
		}
	}
	sym := tb.Sym(translate.SymSpec{Kind: model.SymType, Name: name})
	return model.TypeSpec{Kind: model.TypeNamed, Sym: sym, Flags: model.TypeNoNil, Elem: model.NoType, Key: model.NoType,
		Len: -1, Lit: model.NoLit}
}
