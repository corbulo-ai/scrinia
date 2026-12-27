package solidity

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// stKind is the constructor of a body's type.
type stKind uint8

const (
	kElem  stKind = iota + 1 // an elementary type
	kUser                    // a struct, enum, user-defined value type, contract, interface or library
	kMap                     // mapping(key => elem)
	kArray                   // elem[n] or elem[]
	kFunc                    // a function type
	kTuple                   // the type of a tuple expression or of a call with several results
	kUnres                   // a type that does not resolve (its unresolved record is written where it is named)
)

// st is a type in a body: a written type resolved in its scope, with its data location (Solidity documentation,
// "Types", "Data location").
type st struct {
	k     stKind
	name  string  // kElem: canonical name; kUnres: the name as written
	ref   typeRef // kUser: the declaration
	key   *st     // kMap
	elem  *st     // kMap: the value type; kArray: the element type
	n     int64   // kArray: the length; -1 dynamic
	mems  []*st   // kTuple: the components (nil: an omitted component); kFunc: parameters then results
	nres  int     // kFunc: how many of mems are results
	loc   string  // "storage", "memory", "calldata" or "" (a value type, or no location stated)
	why   model.Reason
	unres string // kUnres: the unit it was imported from, if known
	inst  bool   // kUser, a contract: a reference to the contract's one storage instance (this), not a value of it
}

func elemT(name string) *st { return &st{k: kElem, name: name} }

var (
	tBool    = elemT("bool")
	tUint256 = elemT("uint256")
	tAddress = elemT("address")
	tString  = elemT("string")
	tVoid    = &st{k: kTuple}
)

// withLoc is t with data location loc (value types have none).
func (t *st) withLoc(loc string) *st {
	if t == nil || !t.isRef() || t.loc == loc {
		return t
	}
	c := *t
	c.loc = loc
	return &c
}

// isRef reports a reference type: a struct, an array (bytes and string included), a mapping (Solidity documentation,
// "Reference Types").
func (t *st) isRef() bool {
	if t == nil {
		return false
	}
	switch t.k {
	case kMap, kArray:
		return true
	case kElem:
		return t.name == "bytes" || t.name == "string"
	case kUser:
		return t.ref.kind == declStruct
	case kFunc, kTuple, kUnres:
	}
	return false
}

// isInt reports an integer type (intN, uintN), and whether it is signed.
func (t *st) isInt() (signed, ok bool) {
	if t == nil || t.k != kElem {
		return false, false
	}
	s, ok := elementaryBits(t.name)
	if !ok || (s.family != "uint" && s.family != "int") {
		return false, false
	}
	return s.family == "int", true
}

// is reports the elementary type name.
func (t *st) is(name string) bool { return t != nil && t.k == kElem && t.name == name }

// isAddress reports address or address payable.
func (t *st) isAddress() bool { return t.is("address") || t.is("address payable") }

// stOf resolves a written type in file inside contract ("" at top level), with location loc; a name that does not
// resolve is kUnres with its reason.
func (p *plan) stOf(t *typeExpr, file int, contract, loc string) *st {
	var out *st
	switch t.kind {
	case tElementary:
		out = elemT(t.name)
	case tMapping:
		out = &st{k: kMap, key: p.stOf(t.key, file, contract, ""), elem: p.stOf(t.elem, file, contract, "")}
		loc = "storage" // a mapping lives in storage only
	case tArray:
		n := int64(-1)
		if t.length != "" {
			v, err := strconv.ParseInt(t.length, 10, 64)
			if err != nil {
				return &st{k: kUnres, name: t.canonical(), why: model.ReasonNotBuilt}
			}
			n = v
		}
		out = &st{k: kArray, elem: p.stOf(t.elem, file, contract, ""), n: n}
	case tFunc:
		out = &st{k: kFunc, nres: len(t.results)}
		for _, x := range append(append([]*typeExpr{}, t.params...), t.results...) {
			out.mems = append(out.mems, p.stOf(x, file, contract, ""))
		}
	case tUser:
		ref, why := p.lookupType(file, contract, t.name)
		if why != model.ReasonInvalid {
			return &st{k: kUnres, name: t.name, why: why, unres: ref.pkg}
		}
		if ref.kind == 0 || ref.kind == declError || ref.kind == declEvent || ref.kind == declFunction || ref.kind == declConstant {
			return &st{k: kUnres, name: t.name, why: model.ReasonTypeCheckError}
		}
		out = &st{k: kUser, ref: ref}
	}
	return out.withLoc(loc)
}

// stText resolves a canonical type text (a header fact) in file inside contract.
func (p *plan) stText(text string, file int, contract, loc string) *st {
	if text == "" {
		return &st{k: kUnres, name: "?", why: model.ReasonParseRecovery}
	}
	t, err := parseType(text)
	if err != nil {
		return &st{k: kUnres, name: text, why: model.ReasonParseRecovery}
	}
	return p.stOf(t, file, contract, loc)
}

// fieldsOf are a struct's members, typed in the struct's scope (the location of the struct value they are read
// through).
func (p *plan) fieldsOf(s *st) ([]string, []*st) {
	tf := p.typeOfName(s.ref.file, s.ref.owner, s.ref.name)
	if tf == nil {
		return nil, nil
	}
	var names []string
	var ts []*st
	for _, f := range tf.Fields {
		names = append(names, f.Name)
		ts = append(ts, p.stText(f.Type, s.ref.file, s.ref.owner, s.loc))
	}
	return names, ts
}

// symOf is the symbol of a resolved user type.
func (p *plan) symOf(ref typeRef) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymType, Pkg: p.pkg(ref.file), Recv: ref.owner, Name: ref.name}
}

// recvOf is the receiver text a member of the type declaration ref keys under (its owner and its name).
func recvOf(ref typeRef) string {
	if ref.owner == "" {
		return ref.name
	}
	return ref.owner + "." + ref.name
}

// intern maps a body type into the body's tables: the forms of the declaration fragments (decl_types.go), the
// data location as a type flag, a tuple as TypeTuple, an unresolved type as TypeUnresolved.
func (p *plan) intern(t *st, b *translate.Body) model.TypeIx {
	if t == nil {
		t = &st{k: kUnres, name: "?", why: model.ReasonMissingType}
	}
	var sp model.TypeSpec
	switch t.k {
	case kElem:
		sp = elementarySpec(b, t.name)
	case kMap:
		sp = model.TypeSpec{Kind: model.TypeMap, Key: p.intern(t.key, b), Elem: p.intern(t.elem, b), Sym: model.NoSym, Len: -1,
			Lit: model.NoLit}
	case kArray:
		sp = model.TypeSpec{Kind: model.TypeSlice, Elem: p.intern(t.elem, b), Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
		if t.n >= 0 {
			sp.Kind, sp.Len, sp.Flags = model.TypeArray, t.n, model.TypeNoNil
		}
	case kFunc, kTuple:
		sp = model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
		if t.k == kTuple {
			sp.Kind = model.TypeTuple
		}
		for i, m := range t.mems {
			kind := model.MemberSlot
			if t.k == kFunc {
				kind = model.MemberParam
				if i >= len(t.mems)-t.nres {
					kind = model.MemberResult
				}
			}
			sp.Members = append(sp.Members, model.MemberSpec{Kind: kind, Name: model.NoStr, Type: p.intern(m, b), Tag: model.NoStr})
		}
	case kUser:
		if t.inst { // this refers to the instance: entering a member writes nothing of its storage
			return b.Type(model.TypeSpec{Kind: model.TypePointer, Elem: p.intern(&st{k: kUser, ref: t.ref}, b), Key: model.NoType,
				Sym: model.NoSym, Len: -1, Lit: model.NoLit})
		}
		sp = model.TypeSpec{Kind: model.TypeNamed, Sym: b.Sym(p.symOf(t.ref)), Elem: model.NoType, Key: model.NoType, Len: -1, Lit: model.NoLit}
		sp.Flags = userFlags(t.ref.kind)
	case kUnres:
		sym := b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: t.unres, Name: t.name})
		return b.Type(model.TypeSpec{Kind: model.TypeUnresolved, Sym: sym, Elem: model.NoType, Key: model.NoType, Len: -1, Lit: model.NoLit})
	}
	if f, ok := locations[t.loc]; ok {
		sp.Flags |= f
	}
	return b.Type(sp)
}
