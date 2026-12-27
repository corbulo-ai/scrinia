package rust

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// generics are the type and const parameters of a type_parameters node (lifetimes declare none), with the bounds a
// where clause adds to them.
type generics struct {
	nodes []treesitter.Node // type_parameter and const_parameter nodes, in order
	where []treesitter.Node // where predicates
	names map[string]string // name → owner
}

// genericsOf reads an item's generic parameters (owner: the key text of the declaration owning them).
func (fw *fragWriter) genericsOf(n treesitter.Node, owner string) generics {
	g := generics{names: map[string]string{}}
	if tp, ok := fw.child(n, "type_parameters"); ok {
		for i := range tp.NamedChildCount() {
			c, ok := tp.NamedChild(i)
			if !ok || fw.w.kind(c) != "type_parameter" && fw.w.kind(c) != "const_parameter" {
				continue
			}
			nm := fw.must(c, "name")
			g.nodes = append(g.nodes, c)
			g.names[fw.w.text(nm)] = owner
		}
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == "where_clause" {
			for j := range c.NamedChildCount() {
				if p, ok := c.NamedChild(j); ok && fw.w.kind(p) == "where_predicate" {
					g.where = append(g.where, p)
				}
			}
		}
	}
	return g
}

// typeParams writes generic parameters as TypeParam rows of parent from order on: a type parameter's constraint
// is the interface of its bounds and the where predicates naming it; a const parameter's is its declared type.
func (fw *fragWriter) typeParams(g generics, parent model.DeclIx, ownerKey string, order uint32, tc tctx) uint32 {
	for _, c := range g.nodes {
		nm := fw.must(c, "name")
		name := fw.w.text(nm)
		ds := fw.spec(model.DeclTypeParam, 0, name, "", ownerKey, nil, order, fw.site(c))
		ds.Parent, ds.Order = parent, order
		if fw.w.kind(c) == "const_parameter" {
			ds.Type = fw.fieldType(c, "type", tc)
		} else {
			ds.Type = intern(fw.paramBounds(g, c, name, tc), fw.fb)
		}
		fw.fb.AddDecl(ds)
		order++
	}
	return order
}

// paramBounds records generic parameter c's (named name) bounds in the env, the first time its key is met (an
// impl's parameters are declared on the impl and on each of its methods): its bound list and the where predicates
// naming it, and the where predicates on its associated types (T::SqlType: BoolOrNullableBool) under projKey. The
// result is the interface of its bounds.
func (fw *fragWriter) paramBounds(g generics, c treesitter.Node, name string, tc tctx) *rt {
	var bs []treesitter.Node
	if b, ok := fw.child(c, "bounds"); ok {
		bs = fw.boundNodes(b)
	}
	for _, p := range g.where {
		if l, ok := fw.child(p, "left"); ok && fw.w.text(l) == name {
			if b, ok := fw.child(p, "bounds"); ok {
				bs = append(bs, fw.boundNodes(b)...)
			}
		}
	}
	bt := fw.typer.bounds(bs, tc)
	k := paramKey(g.names[name], name)
	if _, done := fw.env.bounds[k]; done {
		return bt
	}
	if bt != nil {
		for _, m := range bt.mems {
			fw.env.bounds[k] = append(fw.env.bounds[k], m.t)
		}
	}
	for _, p := range g.where {
		l, ok := fw.child(p, "left")
		if !ok {
			continue
		}
		b, ok := fw.child(p, "bounds")
		if !ok {
			continue
		}
		lt := fw.typ(l, tc)
		if lt == nil || lt.kind != model.TypeMemberType || lt.elem == nil || lt.elem.kind != model.TypeParam || lt.elem.sym == nil ||
			lt.elem.sym.Name != name || lt.sym == nil {
			continue
		}
		if pt := fw.typer.bounds(fw.boundNodes(b), tc); pt != nil {
			pk := projKey(k, lt.sym.Name)
			for _, m := range pt.mems {
				fw.env.bounds[pk] = append(fw.env.bounds[pk], m.t)
			}
		}
	}
	return bt
}

// fields writes a struct's, union's or variant's fields: named ones by name, tuple ones by position (0, 1, …),
// each owned by owner (its Recv and key receiver), with its attributes and doc comments.
func (fw *fragWriter) fields(body treesitter.Node, owner string, parent model.DeclIx, flags func(vis) model.DeclFlags,
	acc func(text string) *access, tc tctx, oc *cond) {
	var notes []treesitter.Node
	pending := "" // the next tuple field's visibility modifier
	order := uint32(0)
	fw.env.fields[owner] = []fieldSig{}
	seen := map[string]uint32{} // name and condition → declarations so far
	add := func(name string, typ treesitter.Node, text string, at treesitter.Node) {
		v := visOrPrivate(text)
		// a field's cfg attributes are its condition (time's PrimitiveDateTime declares `date` once per
		// target_endian): in its key, and a field whose condition the generator's target refutes is not declared
		c := fw.itemCond(itemCtx{notes: notes, cond: oc}) // a variant's field is under the variant's condition too
		if fw.p.target != nil && !fw.p.target.holds(c) {
			notes, pending = nil, ""
			order++
			return
		}
		t := fw.typ(typ, tc)
		fw.env.fields[owner] = append(fw.env.fields[owner], fieldSig{name: name, t: t})
		// a field name declared again under the same condition is rustc's E0124 (libc's fuchsia no_align.rs, a
		// configuration rustc never builds, writes `__align` twice): both are declared, the repeat keyed by its
		// ordinal and Open TypeCheckError, so neither is merged with the other nor dropped
		k := name + "\x00" + c.String()
		ord := seen[k]
		seen[k]++
		ds := fw.spec(model.DeclField, uint8(model.FieldNamed), name, owner, owner, c, ord, fw.site(at))
		ds.Parent, ds.Order, ds.Type, ds.Flags = parent, order, intern(t, fw.fb), flags(v)
		if ord > 0 {
			ds.Prov = open(model.ReasonTypeCheckError)
		}
		d := fw.fb.AddDecl(ds)
		fw.stateAccess(d, acc(text))
		fw.notes(d, notes)
		notes, pending = nil, ""
		order++
	}
	ordered := fw.w.kind(body) == "ordered_field_declaration_list"
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok || c.IsError() || c.IsMissing() {
			continue
		}
		switch k := fw.w.kind(c); {
		case k == "attribute_item" || fw.isDoc(c, "outer_doc_comment_marker"):
			notes = append(notes, c)
		case k == "line_comment" || k == "block_comment":
		case k == "visibility_modifier":
			pending = fw.w.text(c) // the next field's

		case k == "field_declaration":
			nm := fw.must(c, "name")
			t := fw.must(c, "type")
			add(fw.w.text(nm), t, fw.w.visText(c), c)
		case ordered:
			add(strconv.Itoa(int(order)), c, pending, c)
		}
	}
}

// structItem writes a struct (a union: a Defined type, the model having no union kind) with its generic parameters
// and fields.
func (fw *fragWriter) structItem(n treesitter.Node, ic itemCtx) {
	q, v := fw.mod(ic, n), fw.w.visibility(n)
	out := fw.vis.items[q]
	sub := model.TypeDeclStruct
	if fw.w.kind(n) == "union_item" {
		sub = model.TypeDeclDefined
	}
	g := fw.genericsOf(n, q)
	fw.env.generics[q] = fw.paramNames(g)
	fw.paramDefaults(g, q, tctx{mod: ic.mod}.with(g.names))
	ds := fw.spec(model.DeclTypeDecl, uint8(sub), q, "", "", fw.itemCond(ic), 0, fw.site(n))
	ds.Flags = pubFlags(v, out) | genericFlag(g)
	d := fw.fb.AddDecl(ds)
	fw.stateAccess(d, fw.itemAccess(n, ic.mod))
	fw.notes(d, ic.notes)
	tc := tctx{mod: ic.mod}.with(g.names)
	fw.typeParams(g, d, q, 0, tc)
	if body, ok := fw.child(n, "body"); ok {
		gen := fw.generatedAccess(n)
		fw.fields(body, q, d, func(fv vis) model.DeclFlags { return pubFlags(fv, out) | gen },
			func(text string) *access { a := accessOf(text, ic.mod); return &a }, tc, fw.itemCond(ic))
	}
}

// generatedAccess is DeclGeneratedAccess for the fields of item n when a derive of it is not expanded into bodies
// (fileExp.generated): the code it generates reads and writes them, and no row states it.
func (fw *fragWriter) generatedAccess(n treesitter.Node) model.DeclFlags {
	if fw.fe != nil && fw.fe.generated[n.Start()] {
		return model.DeclGeneratedAccess
	}
	return 0
}

// enumItem writes an enum, its variants with their discriminants (written integer literals, else one more than
// the previous variant's, the first 0; after a discriminant that is no literal, none: const evaluation is R20) and
// each variant's fields (owner <Enum>.<Variant>), all as visible as the enum.
func (fw *fragWriter) enumItem(n treesitter.Node, ic itemCtx) {
	q, v := fw.mod(ic, n), fw.w.visibility(n)
	out := fw.vis.items[q]
	g := fw.genericsOf(n, q)
	fw.env.generics[q] = fw.paramNames(g)
	fw.paramDefaults(g, q, tctx{mod: ic.mod}.with(g.names))
	ds := fw.spec(model.DeclTypeDecl, uint8(model.TypeDeclEnum), q, "", "", fw.itemCond(ic), 0, fw.site(n))
	ds.Flags = pubFlags(v, out) | genericFlag(g)
	d := fw.fb.AddDecl(ds)
	enumAccess := fw.itemAccess(n, ic.mod)
	fw.stateAccess(d, enumAccess)
	fw.notes(d, ic.notes)
	tc := tctx{mod: ic.mod}.with(g.names)
	fw.typeParams(g, d, q, 0, tc)
	body, ok := fw.child(n, "body")
	if !ok {
		return
	}
	var notes []treesitter.Node
	next, known := int64(0), true
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok || c.IsError() || c.IsMissing() {
			continue
		}
		switch k := fw.w.kind(c); {
		case k == "attribute_item" || fw.isDoc(c, "outer_doc_comment_marker"):
			notes = append(notes, c)
			continue
		case k != "enum_variant":
			continue
		}
		nm := fw.must(c, "name")
		name := fw.w.text(nm)
		vc := fw.itemCond(itemCtx{notes: notes, cond: fw.itemCond(ic)}) // the enum's condition, then the variant's
		if fw.p.target != nil && !fw.p.target.holds(vc) {
			notes = nil // a variant the generator's target refutes is not declared
			continue
		}
		fw.env.variants[q] = append(fw.env.variants[q], name)
		vs := fw.spec(model.DeclVariant, 0, name, q, q, vc, 0, fw.site(c))
		vs.Parent, vs.Flags = d, pubFlags(v, out)
		if val, ok := fw.child(c, "value"); ok {
			fw.inits = append(fw.inits, initSrc{start: val.Start(), end: val.End(), node: val, tc: tc, blocks: fw.blocks})
			next, known = intLiteral(fw.w.text(val))
			known = known && fw.w.kind(val) == "integer_literal"
		}
		if known {
			vs.Value = fw.fb.Lit(model.LitInt, uint64(next), strconv.FormatInt(next, 10))
			next++
		}
		vd := fw.fb.AddDecl(vs)
		fw.notes(vd, notes)
		notes = nil
		if vb, ok := fw.child(c, "body"); ok {
			fw.fields(vb, q+"."+name, vd, func(vis) model.DeclFlags { return pubFlags(v, out) | fw.generatedAccess(n) },
				func(string) *access { return enumAccess }, tc, vc) // a variant's fields are as visible as the enum
		}
	}
}

// aliasItem writes a type alias.
func (fw *fragWriter) aliasItem(n treesitter.Node, ic itemCtx) {
	q, v := fw.mod(ic, n), fw.w.visibility(n)
	g := fw.genericsOf(n, q)
	ds := fw.spec(model.DeclTypeDecl, uint8(model.TypeDeclAlias), q, "", "", fw.itemCond(ic), 0, fw.site(n))
	tc := tctx{mod: ic.mod}.with(g.names)
	at := fw.typer.fieldType(n, "type", tc)
	fw.env.aliases[q] = at
	fw.env.generics[q] = fw.paramNames(g)
	fw.paramDefaults(g, q, tc)
	ds.Flags, ds.Type = pubFlags(v, fw.vis.items[q])|genericFlag(g), intern(at, fw.fb)
	d := fw.fb.AddDecl(ds)
	fw.stateAccess(d, fw.itemAccess(n, ic.mod))
	fw.notes(d, ic.notes)
	fw.typeParams(g, d, q, 0, tc)
}

// varItem writes a const (a constant) or static (a global; read-only unless static mut) with its declared visibility
// (nil: none of its own).
func (fw *fragWriter) varItem(n treesitter.Node, ic itemCtx, name, recv, keyRecv string, parent model.DeclIx, flags model.DeclFlags,
	a *access, tc tctx) {
	sub, kind := model.VariableConstant, model.SymConstant
	readOnly := true
	if fw.w.kind(n) == "static_item" {
		sub, kind = model.VariableGlobal, model.SymGlobal
		readOnly = !fw.hasMut(n)
	}
	t := fw.typer.fieldType(n, "type", tc)
	vs := varSig{t: t, kind: kind}
	if recv != "" {
		old, ok := fw.env.vars[name]
		vs.impl = fw.curImpl
		vs.several = ok && (old.several || old.impl != vs.impl)
	}
	fw.env.vars[name] = vs
	if v, ok := fw.child(n, "value"); ok {
		s := translate.SymSpec{Kind: kind, Pkg: fw.u.id, Name: name}
		fw.inits = append(fw.inits, initSrc{start: v.Start(), end: v.End(), node: v, sym: &s, t: t, tc: tc, blocks: fw.blocks})
	}
	ord := uint32(0)
	if base := name[strings.LastIndex(name, ":")+1:]; base == "_" {
		k := [2]string{"const _", name} // `const _` items are anonymous: each is its own declaration, by order
		ord = fw.ords[k]
		fw.ords[k]++
	} else if recv == "" {
		ord = fw.valueOrd(ic, n, name)
	}
	ds := fw.spec(model.DeclVariable, uint8(sub), name, recv, keyRecv, fw.itemCond(ic), ord, fw.site(n))
	ds.Parent, ds.Type, ds.Flags = parent, intern(t, fw.fb), flags
	if readOnly {
		ds.Flags |= model.DeclReadOnly
	}
	if v, ok := fw.child(n, "value"); ok {
		ds.Value = fw.itemValue(v)
	}
	d := fw.fb.AddDecl(ds)
	fw.stateAccess(d, a)
	fw.notes(d, ic.notes)
}

// itemValue is the value a const or static item's initialiser v states (model.DeclaredValuesStated): a literal, or
// a negated number literal; NoLit for any other expression (constant evaluation is not done).
func (fw *fragWriter) itemValue(v treesitter.Node) model.LitIx {
	for fw.w.kind(v) == "parenthesized_expression" && v.NamedChildCount() == 1 {
		v, _ = v.NamedChild(0)
	}
	neg := false
	if fw.w.kind(v) == "unary_expression" && v.NamedChildCount() == 1 && strings.HasPrefix(strings.TrimSpace(fw.w.text(v)), "-") {
		v, _ = v.NamedChild(0)
		neg = true
	}
	kind := fw.w.kind(v)
	switch kind {
	case "integer_literal", "float_literal":
	case "string_literal", "raw_string_literal", "char_literal", "boolean_literal":
		if neg {
			return model.NoLit
		}
	default:
		return model.NoLit
	}
	lv, err := literalValue(kind, fw.w.text(v))
	if err != nil {
		return model.NoLit // a literal this reading does not parse: no value is stated (the body's literal op fails it)
	}
	if neg {
		switch lv.kind {
		case model.LitInt:
			n, ok := new(big.Int).SetString(lv.text, 10)
			if !ok {
				return model.NoLit // unreachable: an integer's text is its decimal value
			}
			lv = intValue(n.Neg(n))
		case model.LitFloat:
			f := -math.Float64frombits(lv.bits)
			lv.bits, lv.text = math.Float64bits(f), "-"+lv.text
		case model.LitInvalid, model.LitBool, model.LitImaginary, model.LitRune, model.LitString, model.LitNil, model.LitUndefined, model.LitRegex:
			return model.NoLit // only a number is negated (the kinds above admit no other)
		}
	}
	return fw.fb.Lit(lv.kind, lv.bits, lv.text)
}

// moduleVar writes a module-level const or static: pub as written, Outside when nameable or exported by name.
func (fw *fragWriter) moduleVar(n treesitter.Node, ic itemCtx) {
	q := fw.mod(ic, n)
	flags := pubFlags(fw.w.visibility(n), fw.vis.items[q])
	if fw.hasAttr(ic, "no_mangle") || fw.hasAttr(ic, "export_name") {
		flags |= model.DeclOutside
	}
	fw.varItem(n, ic, q, "", "", model.NoDecl, flags, fw.itemAccess(n, ic.mod), tctx{mod: ic.mod})
}

// macroItem writes a macro_rules! definition: no declaration the model holds; a directive of the file naming it,
// and its #[macro_export].
func (fw *fragWriter) macroItem(n treesitter.Node, ic itemCtx) {
	nm := fw.must(n, "name")
	name := fw.w.text(nm)
	fw.directiveText(model.NoDecl, "macro_rules", name, fw.site(n))
	if fw.hasAttr(ic, "macro_export") {
		fw.directiveText(model.NoDecl, "macro_export", name, fw.site(n))
	}
}

// hasMut reports a mutable_specifier child (`mut`).
func (ty *typer) hasMut(n treesitter.Node) bool {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && ty.w.kind(c) == "mutable_specifier" {
			return true
		}
	}
	return false
}

// genericFlag is Generic when there are generic parameters.
func genericFlag(g generics) model.DeclFlags {
	if len(g.nodes) > 0 {
		return model.DeclGeneric
	}
	return 0
}

// paramNames are generic parameters' names in order.
// paramDefaults records the default types of generic parameters g of item q (Reference, "Generic parameters": a type
// parameter's `= Type`), when any has one.
func (fw *fragWriter) paramDefaults(g generics, q string, tc tctx) {
	var ds []*rt
	has := false
	for _, c := range g.nodes {
		var d *rt
		if fw.w.kind(c) == "type_parameter" {
			if _, ok := fw.child(c, "default_type"); ok {
				d, has = fw.typer.fieldType(c, "default_type", tc), true
			}
		}
		ds = append(ds, d)
	}
	if has {
		fw.env.paramDefaults[q] = ds
	}
}

func (fw *fragWriter) paramNames(g generics) []string {
	var out []string
	for _, c := range g.nodes {
		nm := fw.must(c, "name")
		out = append(out, fw.w.text(nm))
	}
	return out
}
