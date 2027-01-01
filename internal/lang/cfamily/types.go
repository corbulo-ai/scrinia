package cfamily

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Type is a clang type as the kit's type term: builtins (an enum as its underlying integer), records by qualified
// name held by value (ctree.TypeRef.Value: a record's value is the object, never nil), pointers and references (a
// reference is its referent's address), arrays and functions. Any other class (a member pointer, a vector, a
// dependent type of a template) is not established, with the reason it is not modelled.
func (c *Ctx) Type(t *Type) *ctree.TypeRef {
	if t == nil {
		return nil
	}
	switch {
	case t.Guess:
		return ctree.Unknown(model.ReasonMissingType)
	case t.Class == "Pointer" || t.Class == "LValueReference" || t.Class == "RValueReference":
		return ctree.PointerTo(c.Type(t.Elem))
	case t.Class == "ConstantArray" || t.Class == "IncompleteArray" || t.Class == "VariableArray":
		n := int64(-1)
		if t.Len != nil {
			n = *t.Len
		}
		return ctree.ArrayOf(c.Type(t.Elem), n)
	case t.Class == "FunctionProto" || t.Class == "FunctionNoProto":
		ps := make([]*ctree.TypeRef, 0, len(t.Params))
		for _, p := range t.Params {
			ps = append(ps, c.Type(p))
		}
		return ctree.FuncOf(ps, c.Type(t.Result))
	case t.Lambda:
		ps := make([]*ctree.TypeRef, 0, len(t.Params))
		for _, p := range t.Params {
			ps = append(ps, c.Type(p))
		}
		return ctree.FuncOf(ps, c.Type(t.Result))
	case t.Record != "" && t.System:
		return ctree.Record(c.lib, t.Record, true)
	case t.Record != "":
		return ctree.Record("", c.RecordName(t.Record), true)
	case t.Enum != "" && t.Builtin == "":
		// an enum the unit names and never defines (its header is absent): its underlying integer is not known
		return ctree.Unknown(model.ReasonMissingType)
	case t.Builtin != "":
		if b, ok := builtins[t.Builtin]; ok {
			return ctree.Basic(b.Basic, b.Bits)
		}
	}
	return ctree.Unknown(model.ReasonUnsupportedConstruct)
}

// declared is the type a declaration states: t, or not established when clang found the declaration invalid (its
// type is then clang's own stand-in for one it could not read, an int for an unknown type name).
func (c *Ctx) declared(t *Type, invalid bool) *ctree.TypeRef {
	if invalid {
		return ctree.Unknown(model.ReasonMissingType)
	}
	return c.Type(t)
}

// builtins are clang's builtin type spellings (LP64 widths).
var builtins = map[string]struct {
	Basic model.BasicKind
	Bits  uint16
}{
	"void": {model.BasicVoid, 0}, "bool": {model.BasicBool, 0}, "_Bool": {model.BasicBool, 0},
	"char": {model.BasicInt, 8}, "signed char": {model.BasicInt, 8}, "unsigned char": {model.BasicUint, 8},
	"short": {model.BasicInt, 16}, "unsigned short": {model.BasicUint, 16}, "int": {model.BasicInt, 32},
	"unsigned int": {model.BasicUint, 32}, "long": {model.BasicInt, 64}, "unsigned long": {model.BasicUint, 64},
	"long long": {model.BasicInt, 64}, "unsigned long long": {model.BasicUint, 64}, "float": {model.BasicFloat, 32},
	"double": {model.BasicFloat, 64}, "long double": {model.BasicFloat, 128}, "wchar_t": {model.BasicInt, 32},
	"char16_t": {model.BasicUint, 16}, "char32_t": {model.BasicUint, 32}, "char8_t": {model.BasicUint, 8},
	"__int128": {model.BasicInt, 128}, "unsigned __int128": {model.BasicUint, 128}, "std::nullptr_t": {model.BasicUntypedNil, 0},
}
