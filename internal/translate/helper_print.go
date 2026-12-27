package translate

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Names prints a body's or fragment's types, constants and symbols in the printers' notation.
type Names struct {
	strs  *model.Strings
	syms  *model.Syms
	types *model.Types
	mems  *model.TypeMembers
	lits  *model.Lits
	vnum  []uint32 // value numbers of a body's ops (PrintBody)
}

// FileNames returns the names of file fragment f's tables (a declaration's type as Type prints it).
func FileNames(f *model.FileFragment) Names {
	return Names{strs: &f.Strings, syms: &f.Syms, types: &f.Types, mems: &f.TypeMembers, lits: &f.Lits}
}

// BodyNames returns the names of body b's tables.
func BodyNames(b *model.Body) Names {
	return Names{strs: &b.Strings, syms: &b.Syms, types: &b.Types, mems: &b.TypeMembers, lits: &b.Lits, vnum: valueNumbers(b)}
}

func (n Names) s(i model.StrIx) string {
	if i == model.NoStr {
		return ""
	}
	return n.strs.At(i)
}

func lastElem(p string) string { return p[strings.LastIndex(p, "/")+1:] }

// sym renders a symbol: package (last path element) and the names that make it unique.
func (n Names) sym(i model.SymIx) string {
	if i == model.NoSym {
		return "-"
	}
	pkg, name, recv := n.s(n.syms.Pkg[i]), n.s(n.syms.Name[i]), n.s(n.syms.Recv[i])
	q := func(parts ...string) string {
		var out []string
		for _, p := range parts {
			if p != "" {
				out = append(out, p)
			}
		}
		return strings.Join(out, ".")
	}
	switch n.syms.Kind[i] {
	case model.SymPackage:
		return pkg
	case model.SymUnknown:
		if pkg == "" {
			return "?." + name
		}
		return "?" + q(pkg, recv, name)
	case model.SymFunction:
		if name == "" {
			return q(lastElem(pkg), recv) + "#closure" + strconv.Itoa(int(n.syms.Ord[i]))
		}
	case model.SymType:
		if pkg == "" && recv == "" {
			return name
		}
	case model.SymInvalid, model.SymMethod, model.SymField, model.SymGlobal, model.SymConstant:
	}
	return q(lastElem(pkg), recv, name)
}

var basicNames = map[model.BasicKind]string{model.BasicBool: "bool", model.BasicInt: "int", model.BasicUint: "uint",
	model.BasicFloat: "float", model.BasicComplex: "complex", model.BasicString: "string",
	model.BasicUnsafePointer: "unsafe.Pointer", model.BasicUntypedNil: "nil", model.BasicUntypedInt: "untyped int",
	model.BasicUntypedFloat: "untyped float", model.BasicUntypedRune: "untyped rune",
	model.BasicUntypedString: "untyped string", model.BasicUntypedBool: "untyped bool", model.BasicAny: "any",
	model.BasicUnknown: "unknown", model.BasicNever: "never", model.BasicVoid: "void", model.BasicUndefined: "undefined",
	model.BasicSymbol: "symbol", model.BasicBigInt: "bigint", model.BasicObject: "object"}

// Type renders a type in Go-like notation, prefixed by its data location when it states one.
func (n Names) Type(i model.TypeIx) string {
	if i == model.NoType {
		return "-"
	}
	return locationPrefix(n.types.Flags[i]) + n.typeBody(i)
}

// locationPrefix names a type's data location ("" for none).
func locationPrefix(f model.TypeFlags) string {
	switch {
	case f&model.TypeLocStorage != 0:
		return "storage "
	case f&model.TypeLocMemory != 0:
		return "memory "
	case f&model.TypeLocCalldata != 0:
		return "calldata "
	}
	return ""
}

func (n Names) typeBody(i model.TypeIx) string {
	t := n.types
	members := func(kinds ...model.MemberKind) []string {
		var out []string
		sp := t.Members[i]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			for _, k := range kinds {
				if n.mems.Kind[j] == k {
					out = append(out, n.member(j))
				}
			}
		}
		return out
	}
	tilde := ""
	if t.Flags[i]&model.TypeTilde != 0 {
		tilde = "~"
	}
	switch t.Kind[i] {
	case model.TypeBasic:
		switch {
		case t.Flags[i]&model.TypeByte != 0:
			return tilde + "byte"
		case t.Flags[i]&model.TypeRune != 0:
			return tilde + "rune"
		}
		s := basicNames[t.Basic[i]]
		if b := t.Bits[i]; b != 0 {
			s += strconv.Itoa(int(b))
		}
		return tilde + s
	case model.TypeNamed:
		return tilde + n.sym(t.Sym[i])
	case model.TypeParam:
		return tilde + n.s(n.syms.Name[t.Sym[i]])
	case model.TypeUnresolved:
		if t.Sym[i] == model.NoSym {
			return "?"
		}
		return "?" + n.sym(t.Sym[i])
	case model.TypePointer:
		return readOnly(t.Flags[i], "*"+n.Type(t.Elem[i]))
	case model.TypeSlice:
		return readOnly(t.Flags[i], "[]"+n.Type(t.Elem[i]))
	case model.TypeArray:
		return fmt.Sprintf("[%d]%s", t.Len[i], n.Type(t.Elem[i]))
	case model.TypeMap:
		return "map[" + n.Type(t.Key[i]) + "]" + n.Type(t.Elem[i])
	case model.TypeChan:
		switch t.Flags[i] & (model.TypeChanSend | model.TypeChanRecv) {
		case model.TypeChanSend:
			return "chan<- " + n.Type(t.Elem[i])
		case model.TypeChanRecv:
			return "<-chan " + n.Type(t.Elem[i])
		}
		return "chan " + n.Type(t.Elem[i])
	case model.TypeFunc:
		params := members(model.MemberParam)
		if t.Flags[i]&model.TypeVariadic != 0 && len(params) > 0 {
			params[len(params)-1] = "..." + strings.TrimPrefix(params[len(params)-1], "[]")
		}
		res := members(model.MemberResult)
		s := "func(" + strings.Join(params, ", ") + ")"
		switch len(res) {
		case 0:
		case 1:
			s += " " + res[0]
		default:
			s += " (" + strings.Join(res, ", ") + ")"
		}
		return s
	case model.TypeStruct:
		return "struct{" + strings.Join(members(model.MemberField, model.MemberEmbedded, model.MemberIndexSignature,
			model.MemberCallSignature, model.MemberConstructSignature), "; ") + "}"
	case model.TypeInterface:
		m := members(model.MemberField, model.MemberMethod, model.MemberEmbedded, model.MemberIndexSignature,
			model.MemberCallSignature, model.MemberConstructSignature)
		if len(m) == 0 {
			return "any"
		}
		return "interface{" + strings.Join(m, "; ") + "}"
	case model.TypeTuple:
		return "(" + strings.Join(members(model.MemberSlot), ", ") + ")"
	case model.TypeInstance:
		return n.sym(t.Sym[i]) + "[" + strings.Join(members(model.MemberTypeArg), ", ") + "]"
	case model.TypeUnion:
		return strings.Join(members(model.MemberTerm), " | ")
	case model.TypeIntersection:
		return strings.Join(members(model.MemberTerm), " & ")
	case model.TypeLiteral:
		return "literal " + n.Lit(t.Lit[i])
	case model.TypeMeta:
		return "type[" + n.Type(t.Elem[i]) + "]"
	case model.TypeMemberType, model.TypeVariant:
		return n.Type(t.Elem[i]) + "::" + n.s(n.syms.Name[t.Sym[i]])
	case model.TypeInvalid:
	}
	return "?"
}

// Lit renders a constant as Go source writes it.
func (n Names) Lit(i model.LitIx) string {
	switch n.lits.Kind[i] {
	case model.LitString:
		return strconv.Quote(n.s(n.lits.Text[i]))
	case model.LitRune:
		return strconv.QuoteRune(rune(n.lits.Bits[i]))
	case model.LitBool:
		return strconv.FormatBool(n.lits.Bits[i] != 0)
	case model.LitNil:
		return "nil"
	case model.LitUndefined:
		return "undefined"
	case model.LitRegex:
		return n.s(n.lits.Text[i])
	case model.LitFloat:
		return strconv.FormatFloat(math.Float64frombits(n.lits.Bits[i]), 'g', -1, 64)
	case model.LitInt, model.LitImaginary:
		return n.s(n.lits.Text[i])
	case model.LitInvalid:
	}
	return "?"
}

// member renders type member j: a named field or method with its name, a signature by its form, with its optional
// and read-only marks.
func (n Names) member(j uint32) string {
	s := n.Type(n.mems.Type[j])
	name := n.s(n.mems.Name[j])
	f := n.mems.Flags[j]
	if f&model.MemberOptional != 0 {
		name += "?"
	}
	switch n.mems.Kind[j] {
	case model.MemberField, model.MemberMethod:
		if name != "" {
			s = name + " " + s
		}
	case model.MemberIndexSignature:
		s = "index " + s
	case model.MemberCallSignature:
		s = "call " + s
	case model.MemberConstructSignature:
		s = "new " + s
	case model.MemberInvalid, model.MemberEmbedded, model.MemberParam, model.MemberResult, model.MemberTypeArg,
		model.MemberSlot, model.MemberTerm:
	}
	if f&model.MemberReadonly != 0 {
		s = "readonly " + s
	}
	return s
}

// readOnly marks a pointer or sequence type that is read-only ("readonly ").
func readOnly(f model.TypeFlags, s string) string {
	if f&model.TypeReadOnly != 0 {
		return "readonly " + s
	}
	return s
}
