package solidity

import (
	"math/big"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// declWriter writes one file's declarations in source order: imports and pragmas where they stand, then every
// declaration with its members after it.
type declWriter struct {
	p      *plan
	f      int
	fb     *translate.File
	w      *walker
	path   string
	ords   map[[2]string]uint32 // (receiver key, name) → declarations so far: the ordinal of the next
	site   model.Site           // the declaration being written: the anchor of its unresolved records
	tasks  []bodyTask           // the callables with bodies, in Callables row order
	consts []initSrc            // the constants with values, in source order (the file's initialiser)
}

// scope is where a member is declared: its owner declaration, the owner's key text (members key by it), the
// owner's contract name for type resolution, and what the owner is.
type scope struct {
	parent     model.DeclIx
	key        string // receiver key of the owner's members ("" at top level)
	recv       string // Recv the members print
	contract   string // the enclosing contract ("" at top level)
	kind       declKind
	deployable bool // a non-abstract contract: its entries are callable from outside
}

func site(n treesitter.Node) model.Site { return model.Site{Start: n.Start(), End: n.End()} }

// decl adds a declaration keyed by its file, owner key, name and ordinal among same-named members of the owner.
func (dw *declWriter) decl(kind model.DeclKind, sub uint8, name string, sc scope, n treesitter.Node) model.DeclSpec {
	return dw.declAt(kind, sub, name, sc, site(n))
}

// declAt is decl anchored at a site (a declaration read from no syntax tree: an ABI file's).
func (dw *declWriter) declAt(kind model.DeclKind, sub uint8, name string, sc scope, at model.Site) model.DeclSpec {
	k := [2]string{sc.key, name}
	ord := dw.ords[k]
	dw.ords[k]++
	return model.DeclSpec{Kind: kind, Sub: sub, Parent: sc.parent, Name: dw.fb.OptString(name), Recv: dw.fb.OptString(sc.recv),
		Ord: ord, Type: model.NoType, Site: at, Cond: model.NoCond, Value: model.NoLit, Target: model.NoSym,
		Prov: model.Prov(model.BasisSyntax, model.CompletenessExact),
		Key:  model.StableKey{Package: dw.path, Name: name, Receiver: sc.key, Ordinal: ord}.Hash()}
}

// memberKey is the receiver key of a declaration's own members: the owner key, the name, and the ordinal when it
// is not the first of its name (overloaded events, functions).
func memberKey(sc scope, name string, ord uint32) string {
	k := name
	if sc.key != "" {
		k = sc.key + "." + name
	}
	if ord > 0 {
		k += "#" + big.NewInt(int64(ord)).String()
	}
	return k
}

// typeAt maps the type in a node's "type" field.
func (dw *declWriter) typeAt(n treesitter.Node, contract string) model.TypeIx {
	tn, ok := n.Field(dw.w.f.typ)
	if !ok {
		return model.NoType // a syntax gap stands in its place
	}
	t, err := dw.w.typeOf(tn)
	if err != nil {
		return model.NoType
	}
	return dw.modelType(t, contract)
}

// topLevel writes one element of the source unit.
func (dw *declWriter) topLevel(n treesitter.Node) {
	top := scope{parent: model.NoDecl}
	switch dw.w.kind(n) {
	case "contract_declaration", "interface_declaration", "library_declaration":
		dw.contract(n)
	case "using_directive":
		dw.using(n, model.NoDecl, "")
	default:
		dw.member(n, top)
	}
}

// member writes a declaration that may appear at top level or in a contract.
func (dw *declWriter) member(n treesitter.Node, sc scope) {
	switch dw.w.kind(n) {
	case "struct_declaration":
		dw.structDecl(n, sc)
	case "enum_declaration":
		dw.enumDecl(n, sc)
	case "event_definition":
		dw.recordDecl(n, sc, model.TypeDeclEvent)
	case "error_declaration":
		dw.recordDecl(n, sc, model.TypeDeclError)
	case "user_defined_type_definition":
		dw.valueType(n, sc)
	case "constant_variable_declaration":
		dw.constant(n, sc, "")
	case "state_variable_declaration":
		dw.stateVar(n, sc)
	case "function_definition", "modifier_definition", "constructor_definition", "fallback_receive_definition":
		dw.callable(n, sc)
	case "using_directive":
		dw.using(n, sc.parent, sc.contract)
	}
}

// nameOf is a declaration's name ("" when a gap stands in its place).
func (dw *declWriter) nameOf(n treesitter.Node) string {
	if nm, ok := n.Field(dw.w.f.name); ok {
		return dw.w.text(nm)
	}
	return ""
}

// typeScope is the scope of a type declaration's members.
func (dw *declWriter) typeScope(sc scope, d model.DeclIx, name string, ord uint32) scope {
	recv := name
	if sc.recv != "" {
		recv = sc.recv + "." + name
	}
	return scope{parent: d, key: memberKey(sc, name, ord), recv: recv, contract: sc.contract, kind: sc.kind}
}

// structDecl writes a struct and its members as fields.
func (dw *declWriter) structDecl(n treesitter.Node, sc scope) {
	name := dw.nameOf(n)
	ds := dw.decl(model.DeclTypeDecl, uint8(model.TypeDeclStruct), name, sc, n)
	ds.Flags = model.DeclExported
	d := dw.fb.AddDecl(ds)
	inner := dw.typeScope(sc, d, name, ds.Ord)
	body, ok := n.Field(dw.w.f.body)
	if !ok {
		return
	}
	var order uint32
	for i := range body.NamedChildCount() {
		m, _ := body.NamedChild(i)
		if dw.w.kind(m) != "struct_member" {
			continue
		}
		dw.site = site(m)
		name := positionalName(int(order))
		if _, named := m.Field(dw.w.f.name); named {
			name = dw.nameOf(m)
		}
		fs := dw.decl(model.DeclField, uint8(model.FieldNamed), name, inner, m)
		fs.Type, fs.Order, fs.Flags = dw.typeAt(m, sc.contract), order, model.DeclExported
		dw.fb.AddDecl(fs)
		order++
	}
}

// enumDecl writes an enum and its members as variants valued by ordinal.
func (dw *declWriter) enumDecl(n treesitter.Node, sc scope) {
	name := dw.nameOf(n)
	ds := dw.decl(model.DeclTypeDecl, uint8(model.TypeDeclEnum), name, sc, n)
	ds.Flags = model.DeclExported
	d := dw.fb.AddDecl(ds)
	inner := dw.typeScope(sc, d, name, ds.Ord)
	body, ok := n.Field(dw.w.f.body)
	if !ok {
		return
	}
	var ord uint64
	for i := range body.NamedChildCount() {
		m, _ := body.NamedChild(i)
		if dw.w.kind(m) != "enum_value" {
			continue
		}
		vs := dw.decl(model.DeclVariant, 0, dw.w.text(m), inner, m)
		vs.Value, vs.Flags = dw.fb.Lit(model.LitInt, ord, big.NewInt(int64(ord)).String()), model.DeclExported
		dw.fb.AddDecl(vs)
		ord++
	}
}

// recordDecl writes an event or an error: a record type (TypeDecl.Event, TypeDecl.Error) whose fields are its
// parameters; an anonymous event and indexed fields are flagged.
func (dw *declWriter) recordDecl(n treesitter.Node, sc scope, kind model.TypeDeclKind) {
	name := dw.nameOf(n)
	ds := dw.decl(model.DeclTypeDecl, uint8(kind), name, sc, n)
	ds.Flags = model.DeclExported
	if dw.w.hasToken(n, "anonymous") {
		ds.Flags |= model.DeclAnonymous
	}
	d := dw.fb.AddDecl(ds)
	inner := dw.typeScope(sc, d, name, ds.Ord)
	var order uint32
	for i := range n.NamedChildCount() {
		m, _ := n.NamedChild(i)
		if k := dw.w.kind(m); k != "event_parameter" && k != "error_parameter" {
			continue
		}
		dw.site = site(m)
		fs := dw.decl(model.DeclField, uint8(model.FieldNamed), dw.nameOf(m), inner, m)
		fs.Type, fs.Order, fs.Flags = dw.typeAt(m, sc.contract), order, model.DeclExported
		if dw.w.hasToken(m, "indexed") {
			fs.Flags |= model.DeclIndexed
		}
		dw.fb.AddDecl(fs)
		order++
	}
	ts := dw.paramTypes(n, "event_parameter", "error_parameter")
	switch {
	case kind == model.TypeDeclError:
		dw.sourceHash(d, model.AttributeSelector, name, ts, sc.contract, 4, site(n))
	case ds.Flags&model.DeclAnonymous == 0:
		dw.sourceHash(d, model.AttributeEventTopic, name, ts, sc.contract, 32, site(n))
	}
}

// valueType writes a user-defined value type over its underlying elementary type.
func (dw *declWriter) valueType(n treesitter.Node, sc scope) {
	ds := dw.decl(model.DeclTypeDecl, uint8(model.TypeDeclDefined), dw.nameOf(n), sc, n)
	ds.Flags = model.DeclExported
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && dw.w.kind(c) == "primitive_type" {
			ds.Type = dw.elementary(elementaryName(dw.w.text(c)))
		}
	}
	dw.fb.AddDecl(ds)
}
