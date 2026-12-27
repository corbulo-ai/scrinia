package solidity

import (
	"math/big"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// contract writes a contract (TypeDecl.Class, abstract marked), an interface (TypeDecl.Interface) or a library (a
// Namespace: no instances, no state, never a base), its bases as Extends rows in precedence order, its members, and
// its layout. Its linearisation is not stored: a reader computes it by C3 over the Extends rows.
func (dw *declWriter) contract(n treesitter.Node) {
	name := dw.nameOf(n)
	top := scope{parent: model.NoDecl}
	var ds model.DeclSpec
	kind := declContract
	switch dw.w.kind(n) {
	case "interface_declaration":
		kind = declInterface
		ds = dw.decl(model.DeclTypeDecl, uint8(model.TypeDeclInterface), name, top, n)
	case "library_declaration":
		kind = declLibrary
		ds = dw.decl(model.DeclNamespace, 0, name, top, n)
	default:
		if dw.w.hasToken(n, "abstract") {
			kind = declAbstract
		}
		ds = dw.decl(model.DeclTypeDecl, uint8(model.TypeDeclClass), name, top, n)
	}
	ds.Flags = model.DeclExported
	if kind != declLibrary {
		// its subtypes are the contracts naming it as a base; members resolve by C3. Solidity has no visibility for
		// contracts or interfaces: any source importing this file may derive from it or implement it, and an
		// external call runs whatever code the address holds, so code outside the repository can always name it
		// (Outside) and no set of its overriders or implementers is ever all of them
		ds.Flags |= model.DeclNominal | model.DeclOutside
	}
	if kind == declContract || kind == declAbstract {
		// its state variables are its storage: only its own and its derived contracts' code reads and writes them, by
		// name; another contract reaches them through its functions (a public variable's getter), never by shape
		ds.Flags |= model.DeclNominalMembers
	}
	if kind == declAbstract {
		ds.Flags |= model.DeclAbstract
	}
	d := dw.fb.AddDecl(ds)
	dw.upgradeAttributes(d, n, kind == declContract || kind == declAbstract)
	sc := scope{parent: d, key: memberKey(top, name, ds.Ord), recv: name, contract: name, kind: kind, deployable: kind == declContract}
	var bases []treesitter.Node
	for i := range n.NamedChildCount() {
		x, _ := n.NamedChild(i)
		switch dw.w.kind(x) {
		case "layout_specifier":
			dw.storageBase(d, ckey{dw.f, name})
		case "inheritance_specifier":
			bases = append(bases, x)
		}
	}
	// Extends rows in precedence order, most specific first (model BaseExtends): solc reads `is A, B` from the right,
	// B the more specific, so the rows are the written bases reversed and C3 over them in Order is solc's.
	for order := range bases {
		x := bases[len(bases)-1-order]
		a, ok := x.Field(dw.w.f.ancestor)
		if !ok {
			continue
		}
		dw.site = site(x)
		bs := dw.decl(model.DeclBase, uint8(model.BaseExtends), "", scope{parent: d, key: sc.key + "^"}, x)
		if t, err := dw.w.typeOf(a); err == nil {
			bs.Type = dw.baseType(t.name)
		}
		bs.Order = uint32(order)
		bs.Recv = model.NoStr
		dw.fb.AddDecl(bs)
	}
	dw.implements(d, sc, name, site(n))
	if kind == declContract {
		dw.unseen(ckey{dw.f, name}, site(n))
	}
	first := len(dw.tasks)
	body, ok := n.Field(dw.w.f.body)
	if ok {
		for i := range body.NamedChildCount() {
			m, _ := body.NamedChild(i)
			dw.member(m, sc)
		}
	}
	if kind == declContract || kind == declAbstract {
		dw.prologue(n, sc, first)
		dw.slots(d, ckey{dw.f, name})
	}
}

// baseType is a base's type, resolved in the file's scope.
func (dw *declWriter) baseType(path string) model.TypeIx {
	ref, why := dw.p.globalType(dw.f, strings.Split(path, "."))
	if why != model.ReasonInvalid {
		return dw.unresolvedType(path, ref.pkg, why)
	}
	return dw.namedType(ref)
}

// visibilityOf is a declaration's written visibility ("" when none is written).
func (dw *declWriter) visibilityOf(n treesitter.Node) string {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && dw.w.kind(c) == "visibility" {
			return strings.TrimSpace(dw.w.text(c))
		}
	}
	return ""
}

// immutable reports whether state variable declaration n is immutable.
func (dw *declWriter) immutable(n treesitter.Node) bool {
	for i := range n.NamedChildCount() {
		if c, _ := n.NamedChild(i); dw.w.kind(c) == "immutable" {
			return true
		}
	}
	return false
}

// stateVar writes a state variable: a field of the instance (immutable ReadOnly; its place is in the slots of every
// contract holding it), or a constant; a public one has its getter.
func (dw *declWriter) stateVar(n treesitter.Node, sc scope) {
	if dw.w.hasToken(n, "constant") {
		dw.constant(n, sc, dw.visibilityOf(n))
		return
	}
	name, vis := dw.nameOf(n), dw.visibilityOf(n)
	if vis == "" {
		vis = "internal"
	}
	dw.site = site(n)
	fs := dw.decl(model.DeclField, uint8(model.FieldNamed), name, sc, n)
	fs.Type, fs.Order = dw.typeAt(n, sc.contract), dw.fieldOrder(sc)
	if vis != "private" {
		fs.Flags |= model.DeclExported
	}
	if dw.immutable(n) {
		fs.Flags |= model.DeclReadOnly
	}
	d := dw.fb.AddDecl(fs)
	dw.visibility(d, vis)
	dw.overrides(d, n)
	dw.upgradeAttributes(d, n, false)
	dw.storageGap(d, n, name)

	if vis == "public" {
		dw.getter(n, sc, name)
	}
}

// fieldOrder is the next field's position among its contract's fields.
func (dw *declWriter) fieldOrder(sc scope) uint32 {
	k := [2]string{sc.key, "\x00fields"}
	o := dw.ords[k]
	dw.ords[k]++
	return o
}

// constant writes a constant (file level or a contract's): ReadOnly, with its value when it is a literal; a public
// one has its getter.
func (dw *declWriter) constant(n treesitter.Node, sc scope, vis string) {
	name := dw.nameOf(n)
	dw.site = site(n)
	vs := dw.decl(model.DeclVariable, uint8(model.VariableConstant), name, sc, n)
	vs.Type, vs.Flags = dw.typeAt(n, sc.contract), model.DeclReadOnly
	if vis != "private" {
		vs.Flags |= model.DeclExported
	}
	if v, ok := n.Field(dw.w.f.value); ok {
		vs.Value = dw.literal(v)
		dw.consts = append(dw.consts, initSrc{start: n.Start(), end: n.End(), name: name, owner: sc.contract, constant: true})
	}
	d := dw.fb.AddDecl(vs)
	dw.visibility(d, vis)
	if vis == "public" {
		dw.getter(n, sc, name)
	}
}

// literal is a constant's value when the expression is a literal (an integer without a unit, a boolean, a string), or the
// keccak256 of a text written there; other values are constant evaluation (S13).
func (dw *declWriter) literal(e treesitter.Node) model.LitIx {
	if text, ok := dw.w.hashedText(e); ok {
		return dw.fb.Lit(model.LitInt, 0, new(big.Int).SetBytes(keccak256(text)).String())
	}
	e = dw.w.operand(e)
	switch dw.w.kind(e) {
	case "boolean_literal":
		if strings.TrimSpace(dw.w.text(e)) == "true" {
			return dw.fb.Lit(model.LitBool, 1, "true")
		}
		return dw.fb.Lit(model.LitBool, 0, "false")
	case "string_literal":
		return dw.fb.Lit(model.LitString, 0, dw.w.stringText(e))
	case "number_literal":
		if e.NamedChildCount() > 0 {
			return model.NoLit // a unit: S13
		}
		v, ok := integerLiteral(dw.w.text(e))
		if !ok {
			return model.NoLit
		}
		var bits uint64
		if v.IsUint64() {
			bits = v.Uint64() // the value when it fits 64 bits (a literal is never negative)
		}
		return dw.fb.Lit(model.LitInt, bits, v.String())
	}
	return model.NoLit
}

// integerLiteral reads a decimal, hexadecimal or scientific integer literal (underscores allowed).
func integerLiteral(text string) (*big.Int, bool) {
	t := strings.ReplaceAll(strings.TrimSpace(text), "_", "")
	if v, ok := new(big.Int).SetString(t, 0); ok {
		return v, true
	}
	m, e, ok := strings.Cut(strings.ToLower(t), "e")
	if !ok {
		return nil, false
	}
	mv, ok1 := new(big.Int).SetString(m, 10)
	ev, ok2 := new(big.Int).SetString(e, 10)
	if !ok1 || !ok2 || ev.Sign() < 0 || !ev.IsInt64() {
		return nil, false
	}
	return mv.Mul(mv, new(big.Int).Exp(big.NewInt(10), ev, nil)), true
}
