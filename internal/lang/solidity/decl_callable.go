package solidity

import (
	"crypto/sha256"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// sig is a callable's parameters and results as written: name and type (with its data location).
type sig struct {
	params, results []sigItem
}

type sigItem struct {
	name string
	typ  model.TypeIx // with its data location, when written
	at   treesitter.Node
}

// funcType is a signature's function type (parameters, then results; the receiver is not part of it).
func (dw *declWriter) funcType(s sig) model.TypeIx {
	sp := model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
	for _, p := range s.params {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberParam, Name: model.NoStr, Type: p.typ, Tag: model.NoStr})
	}
	for _, r := range s.results {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberResult, Name: model.NoStr, Type: r.typ, Tag: model.NoStr})
	}
	return dw.fb.Type(sp)
}

// readSig reads a callable's parameters and its return_type's parameters.
func (dw *declWriter) readSig(n treesitter.Node, contract string) sig {
	var s sig
	item := func(p treesitter.Node) sigItem {
		dw.site = site(p)
		it := sigItem{name: dw.nameOf(p), typ: dw.typeAt(p, contract), at: p}
		for j := range p.ChildCount() {
			c, _ := p.Child(j)
			if t := dw.w.kind(c); !c.IsNamed() && locations[t] != 0 {
				it.typ = dw.located(it.typ, t)
			}
		}
		return it
	}
	for i := range n.NamedChildCount() {
		c, _ := n.NamedChild(i)
		if dw.w.kind(c) == "parameter" {
			s.params = append(s.params, item(c))
		}
	}
	if rt, ok := n.Field(dw.w.f.returnType); ok {
		for i := range rt.NamedChildCount() {
			if c, _ := rt.NamedChild(i); dw.w.kind(c) == "parameter" {
				s.results = append(s.results, item(c))
			}
		}
	}
	return s
}

// callable writes a function, modifier, constructor, receive or fallback with its receiver, parameters and results.
// In a contract it is a method of the instance (a function named like its contract is the pre-0.5 constructor; an
// unnamed function the pre-0.6 fallback), in an interface an interface method, in a library or at top level a
// function. Without a written visibility a function of a contract, interface or library is public (solc before 0.5;
// later ones require it). Private is not Exported; external and public functions, receive, fallback and a constructor
// that is not internal are Outside when the contract is deployable, and so are an abstract contract's that a
// deployable contract inherits as its own (inheritedEntries).
func (dw *declWriter) callable(n treesitter.Node, sc scope) {
	kind := dw.w.kind(n)
	name, vis, mut := dw.nameOf(n), dw.visibilityOf(n), ""
	sub := model.CallableMethod
	switch sc.kind {
	case declInterface:
		sub = model.CallableInterfaceMethod
	case declLibrary, 0:
		sub = model.CallableFunction
	case declContract, declAbstract, declStruct, declEnum, declValueType, declError, declEvent, declFunction, declConstant:
	}
	entry := false
	switch kind {
	case "modifier_definition":
		sub = model.CallableModifier
	case "constructor_definition":
		sub, name = model.CallableConstructor, "constructor"
	case "fallback_receive_definition":
		name, sub, entry = "fallback", model.CallableFallback, true
		if dw.w.hasToken(n, "receive") {
			name, sub = "receive", model.CallableReceive
		}
	case "function_definition":
		if name == sc.contract && sc.contract != "" && sc.kind != declLibrary {
			sub, name = model.CallableConstructor, "constructor" // the pre-0.5 constructor: a function named like its contract
		}
	}
	switch {
	case vis != "" || kind == "modifier_definition" || kind == "constructor_definition" || sub == model.CallableConstructor:
	case sc.kind == 0:
		vis = "internal" // a free function: always implicitly internal (any source importing its file may call it)
	default:
		vis = "public"
	}
	for i := range n.ChildCount() {
		c, _ := n.Child(i)
		switch {
		case dw.w.kind(c) == "state_mutability":
			mut = strings.TrimSpace(dw.w.text(c))
		case !c.IsNamed() && dw.w.kind(c) == "payable":
			mut = "payable" // a constructor's payable is a token of its own
		}
	}
	s := dw.readSig(n, sc.contract)
	if kind == "modifier_definition" { // its continuation: the `_` its placeholder statements call
		s.params = append(s.params, sigItem{name: placeholder, typ: dw.funcType(sig{}), at: n})
	}
	dw.site = site(n)
	ds := dw.decl(model.DeclCallable, uint8(sub), name, sc, n)
	ds.Type = dw.funcType(s)
	if vis != "private" {
		ds.Flags |= model.DeclExported
	}
	if _, ok := n.Field(dw.w.f.body); ok {
		ds.Flags |= model.DeclHasBody
	}
	outside := vis == "public" || vis == "external" || entry || sub == model.CallableConstructor && vis != "internal"
	inherited := sc.kind == declAbstract && sub != model.CallableConstructor && dw.inheritedEntry(sc, name, dw.w.line(n.Start()))
	if (sc.deployable || inherited) && outside && kind != "modifier_definition" {
		ds.Flags |= model.DeclOutside
	}
	for i := range n.NamedChildCount() {
		if c, _ := n.NamedChild(i); dw.w.kind(c) == "virtual" {
			ds.Flags |= model.DeclVirtual
		}
	}
	d := dw.fb.AddDecl(ds)
	dw.visibility(d, vis)
	if doc := strings.TrimSpace(docComment(dw.w.t.Source(), n.Start())); doc != "" {
		dw.fb.AddAttribute(d, model.AttributeDoc, model.NoStr, dw.fb.String(doc), site(n))
	}
	dw.upgradeAttributes(d, n, false)
	if kind != "modifier_definition" {
		dw.fb.AddStateEffect(d, effects[mut])
	}
	dw.overrides(d, n)
	dw.signature(d, sc, memberKey(sc, name, ds.Ord), s, n)
	if kind == "function_definition" && (sub == model.CallableMethod || sub == model.CallableInterfaceMethod) &&
		(vis == "public" || vis == "external") && sc.kind != declLibrary {
		dw.sourceHash(d, model.AttributeSelector, name, dw.paramTypes(n, "parameter"), sc.contract, 4, site(n))
	}
	if ds.Flags&model.DeclHasBody != 0 {
		role := model.RoleNone
		if kind == "function_definition" {
			role = dw.testRole(sc, name, dw.w.line(n.Start()))
		}
		task := dw.noteBody(d, n, sc, name, ds.Ord, funcKinds[sub], role)
		if mods, _ := dw.p.invocations(dw.w, dw.f, sc.contract, n); len(mods) > 0 {
			dw.chain(d, n, mods, task, memberKey(sc, name, ds.Ord))
		}
	}
}

// funcKinds are the callable kinds of the declarations with bodies.
var funcKinds = map[model.CallableKind]funcKind{model.CallableFunction: fnFunction, model.CallableMethod: fnFunction,
	model.CallableInterfaceMethod: fnFunction, model.CallableModifier: fnModifier, model.CallableConstructor: fnConstructor,
	model.CallableReceive: fnReceive, model.CallableFallback: fnFallback}

// signature writes a callable's receiver (a member of a contract: its instance), parameters and results.
func (dw *declWriter) signature(d model.DeclIx, sc scope, key string, s sig, n treesitter.Node) {
	if sc.kind == declContract || sc.kind == declAbstract {
		rs := dw.decl(model.DeclParam, uint8(model.ParamReceiver), "this", scope{parent: d, key: key + "(this"}, n)
		rs.Type = dw.namedType(typeRef{file: dw.f, name: sc.contract, kind: sc.kind})
		dw.fb.AddDecl(rs)
	}
	for i, p := range s.params {
		ps := dw.decl(model.DeclParam, uint8(model.ParamPositional), p.name, scope{parent: d, key: key + "("}, p.at)
		ps.Type, ps.Order = p.typ, uint32(i)
		dw.fb.AddDecl(ps)
	}
	for i, r := range s.results {
		sub := model.ResultUnnamed
		if r.name != "" {
			sub = model.ResultNamed
		}
		rs := dw.decl(model.DeclResult, uint8(sub), r.name, scope{parent: d, key: key + ")"}, r.at)
		rs.Type, rs.Order = r.typ, uint32(i)
		dw.fb.AddDecl(rs)
	}
}

// getter writes a public state variable's getter (Solidity documentation, "Getter Functions"): an external view
// method of the variable's name with no body; each mapping level adds its key as a parameter and each array level a
// uint256 index; a struct value returns its members but mappings and arrays, named; any other value one result.
func (dw *declWriter) getter(n treesitter.Node, sc scope, name string) {
	tn, ok := n.Field(dw.w.f.typ)
	if !ok {
		return
	}
	t, err := dw.w.typeOf(tn)
	if err != nil {
		return
	}
	var s sig
	var keys []*typeExpr
	for t.kind == tMapping || t.kind == tArray {
		if t.kind == tMapping {
			s.params = append(s.params, sigItem{typ: dw.modelType(t.key, sc.contract), at: n})
			keys = append(keys, t.key)
		} else {
			s.params = append(s.params, sigItem{typ: dw.elementary("uint256"), at: n})
			keys = append(keys, &typeExpr{kind: tElementary, name: "uint256"})
		}
		t = t.elem
	}
	s.results = []sigItem{{typ: dw.modelType(t, sc.contract), at: n}}
	if t.kind == tUser {
		if ref, why := dw.p.lookupType(dw.f, sc.contract, t.name); why == model.ReasonInvalid && ref.kind == declStruct {
			s.results = nil
			for _, f := range dw.p.typeOfName(ref.file, ref.owner, ref.name).Fields {
				ft, err := parseType(f.Type)
				if err != nil || ft.kind == tMapping || ft.kind == tArray {
					continue
				}
				s.results = append(s.results, sigItem{name: f.Name, typ: dw.foreignType(ft, ref), at: n})
			}
		}
	}
	ds := dw.decl(model.DeclCallable, uint8(model.CallableImplicitGetter), name, sc, n)
	ds.Type, ds.Flags = dw.funcType(s), model.DeclExported|model.DeclHasBody
	if sc.deployable || sc.kind == declAbstract && dw.inheritedEntry(sc, name, getterLine) {
		ds.Flags |= model.DeclOutside
	}
	d := dw.fb.AddDecl(ds)
	dw.fb.AddVisibility(d, model.VisibilityExternal)
	dw.fb.AddStateEffect(d, model.StateEffectView)
	dw.signature(d, sc, memberKey(sc, name, ds.Ord), s, n)
	if sc.kind != declLibrary {
		dw.sourceHash(d, model.AttributeSelector, name, keys, sc.contract, 4, site(n))
	}
	// The compiler writes the getter's body; the index synthesizes it (body_getter.go) from the declaration.
	h := sha256.Sum256(dw.w.t.Text(n))
	row := uint32(len(dw.fb.Fragment().Callables.Decl))
	dw.fb.AddCallable(d, n.Start(), h, h, model.RoleNone, 0)
	dw.tasks = append(dw.tasks, bodyTask{row: row, name: taskName(sc.recv, name, ds.Ord), line: dw.w.line(n.Start()), kind: taskGetter,
		start: n.Start(), end: n.End(), origin: n.Start(), contract: sc.contract, ckind: sc.kind, fn: fnFunction, parent: -1,
		getter: name})
}

// foreignType maps the type of a member of a struct, resolved in the struct's own scope (its file and contract).
func (dw *declWriter) foreignType(t *typeExpr, owner typeRef) model.TypeIx {
	if owner.file == dw.f {
		return dw.modelType(t, owner.owner)
	}
	other := &declWriter{p: dw.p, f: owner.file, fb: dw.fb, w: dw.w, path: dw.path, ords: dw.ords, site: dw.site}
	return other.modelType(t, owner.owner)
}
