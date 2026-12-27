package rust

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// indexLit is the literal index i at n (implicit: no syntax of its own).
func (x *bx) indexLit(n treesitter.Node, i int) model.ValIx {
	t := basicT(model.BasicUint, 0)
	h := x.head(n, t)
	h.Flags = model.OpImplicit
	return x.typedV(x.b.Ops().Literal(h, x.b.Lit(model.LitInt, uint64(i), strconv.Itoa(i)), model.NoSym), t)
}

// unitOperand is the value of operand n that translated to none while control still reaches here: a unit-typed
// expression (`()`, a block, if, match or loop without a value, an assignment), which the walk gives no value
// (unit_expression is no op). Where the operand is an operator's or a format argument's, the unit is the empty
// tuple, constructed where it is written as any tuple is. An operand that diverged (return, break, a call that
// never returns) leaves control nowhere and keeps none.
func (x *bx) unitOperand(n treesitter.Node, v model.ValIx) model.ValIx {
	if v != model.NoOp || !x.b.Live() {
		return v
	}
	t := tupleT()
	return x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
}

// tuple is a tuple value: a fresh collection of its type whose slots are written at their indices.
func (x *bx) tuple(n treesitter.Node, want *rt) model.ValIx {
	var es []treesitter.Node
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && x.w.kind(c) != "attribute_item" {
			es = append(es, c)
		}
	}
	var wants []*rt
	if want != nil && want.kind == model.TypeTuple && len(want.mems) == len(es) {
		for _, m := range want.mems {
			wants = append(wants, m.t)
		}
	}
	vals := make([]model.ValIx, len(es))
	ts := make([]*rt, len(es))
	known := true
	for i, c := range es {
		var w *rt
		if wants != nil {
			w = wants[i]
		}
		vals[i] = x.exprWant(c, w)
		ts[i] = x.typeOf(vals[i])
		known = known && ts[i] != nil
	}
	if x.diverged() {
		return model.NoOp
	}
	var t *rt
	if known {
		t = tupleT(ts...)
	}
	v := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
	for i, c := range es {
		if vals[i] != model.NoOp {
			x.b.Ops().ElemWrite(x.stmt(c, syn), model.StoreIndex, v, x.indexLit(c, i), vals[i])
		}
	}
	return v
}

// array is [a, b, …] (a fresh array whose elements are written at their indices) or [v; n] (a fresh array of length
// n holding v).
func (x *bx) array(n treesitter.Node, want *rt) model.ValIx {
	var elemWant *rt
	if want != nil && (want.kind == model.TypeArray || want.kind == model.TypeSlice) {
		elemWant = want.elem
	}
	if l, ok := x.child(n, "length"); ok {
		c := x.nth(n, 0)
		v := x.exprWant(c, elemWant)
		ln := x.exprWant(l, basicT(model.BasicUint, 0))
		if x.diverged() {
			return model.NoOp
		}
		var t *rt
		et := x.typeOf(v)
		if et == nil && x.literalClass(c) != model.BasicInvalid {
			et = unresolvedT() // the element type follows from the array's uses (inferVar.elem)
		}
		if et != nil {
			if k, lit := intLiteral(x.w.text(l)); lit && x.w.kind(l) == "integer_literal" {
				t = &rt{kind: model.TypeArray, elem: et, n: k}
			}
		}
		arr := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, ln, model.NoOp), t)
		x.repeatInto(n, arr, v)
		return arr
	}
	var es []treesitter.Node
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && x.w.kind(c) != "attribute_item" {
			es = append(es, c)
		}
	}
	vals := make([]model.ValIx, len(es))
	var et *rt
	for i, c := range es {
		vals[i] = x.exprWant(c, elemWant)
		if et == nil {
			et = x.typeOf(vals[i])
		}
	}
	if x.diverged() {
		return model.NoOp
	}
	if et == nil {
		et = elemWant
	}
	if et == nil && len(es) > 0 && x.literalClass(es[0]) != model.BasicInvalid {
		et = unresolvedT()
	}
	var t *rt
	if et != nil {
		t = &rt{kind: model.TypeArray, elem: et, n: int64(len(es))}
	}
	v := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionArrayLiteral, model.NoOp, model.NoOp), t)
	for i, c := range es {
		if vals[i] != model.NoOp {
			x.b.Ops().ElemWrite(x.stmt(c, syn), model.StoreIndex, v, x.indexLit(c, i), vals[i])
		}
	}
	return v
}

// owner is the field owner and the type of a struct, enum variant or alias of one the entry names: a struct's
// path, <Enum>.<Variant> for a variant (std Option and Result variants included).
type owner struct {
	key   string // the fields' owner in env (and the field symbols' Recv)
	crate string
	t     *rt // the object's type: the struct, or the variant of its enum
	prov  model.Provenance
}

// unownedFields evaluates the field values and base of a struct literal whose type does not resolve (another
// crate's, not read): their calls, moves and closures are the body's whatever the object is.
func (x *bx) unownedFields(body treesitter.Node) {
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok {
			continue
		}
		switch x.w.kind(c) {
		case "field_initializer":
			x.exprWant(x.must(c, "value"), nil)
		case "shorthand_field_initializer":
			x.pathValue(x.nth(c, 0), nil)
		case "base_field_initializer":
			x.exprWant(x.nth(c, 0), nil)
		}
	}
}

// ownerOf is the owner an entry names; ok is false for an entry that holds no fields of its own.
func (x *bx) ownerOf(e entry, want *rt) (owner, bool) {
	switch e.kind {
	case eStruct:
		if e.external {
			return owner{key: e.path, crate: e.crate, t: namedT(translate.SymSpec{Kind: model.SymType, Pkg: e.crate, Name: e.path}),
				prov: open(model.ReasonMissingDependency)}, true
		}
		return owner{key: e.path, crate: e.crate, t: entryT(e), prov: typed}, true
	case eVariant:
		want = x.expand(want)
		i := strings.LastIndex(e.path, "::")
		if i < 0 {
			return owner{}, false
		}
		enum, v := e.path[:i], e.path[i+2:]
		et := namedT(translate.SymSpec{Kind: model.SymType, Pkg: e.crate, Name: enum})
		if want != nil && want.kind == model.TypeInstance && want.sym != nil && want.sym.Name == enum && want.sym.Pkg == e.crate {
			et = want
		}
		p := typed
		if e.external {
			p = open(model.ReasonMissingDependency)
		}
		return owner{key: enum + "." + v, crate: e.crate, t: variantT(et, e.crate, enum, v), prov: p}, true
	}
	return owner{}, false
}

// variantT is the type of the values variant v of enum builds.
func variantT(enum *rt, crate, enumPath, v string) *rt {
	s := translate.SymSpec{Kind: model.SymUnknown, Pkg: crate, Recv: enumPath, Name: v}
	return &rt{kind: model.TypeVariant, elem: enum, sym: &s}
}

// fieldSym is a field's symbol: owner's field name.
func fieldSym(crate, owner, name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymField, Pkg: crate, Recv: owner, Name: name}
}

// fieldType is an owner's field type, its generic parameters substituted from the object's type arguments.
func (x *bx) fieldTypeOf(o owner, name string, obj *rt) *rt {
	e := x.envOf(o.crate)
	if e == nil {
		return nil
	}
	f, ok := e.field(o.key, name)
	if !ok {
		return nil
	}
	return x.visibleParams(x.subst(o.crate, f.t, ownerPath(o.key), obj)) // an argument not known: unknown
}

// ownerPath is the declaring type's path of an owner (a variant owner's enum).
func ownerPath(key string) string {
	if i := strings.LastIndex(key, "."); i >= 0 {
		return key[:i]
	}
	return key
}

// subst replaces the generic parameters of the type declared at path in t by the type arguments of obj.
func (x *bx) subst(crate string, t *rt, path string, obj *rt) *rt {
	for obj != nil && obj.kind == model.TypeVariant {
		obj = obj.elem
	}
	obj = obj.deref()
	e := x.envOf(crate)
	if e == nil {
		return t
	}
	names := e.generics[path]
	args := obj.args()
	if ds := e.paramDefaults[path]; len(args) < len(names) && len(ds) == len(names) {
		// the arguments left out take their parameters' defaults (type Result<T, E = Error>: Result<T>)
		full := append([]*rt(nil), args...)
		for _, d := range ds[len(args):] {
			if d == nil {
				break
			}
			full = append(full, d)
		}
		args = full
	}
	if t == nil || len(names) == 0 || len(args) != len(names) {
		return t
	}
	var walk func(t *rt) *rt
	walk = func(t *rt) *rt {
		if t == nil {
			return nil
		}
		if t.kind == model.TypeParam && t.sym != nil && t.sym.Recv == path {
			for i, nm := range names {
				if nm == t.sym.Name {
					return args[i]
				}
			}
		}
		c := *t
		c.elem = walk(t.elem)
		c.mems = nil
		for _, m := range t.mems {
			c.mems = append(c.mems, rmem{kind: m.kind, name: m.name, t: walk(m.t)})
		}
		return &c
	}
	return walk(t)
}

// construct builds a struct or variant value from a constructor call or path: a fresh object whose fields are the
// positional arguments of a tuple struct or tuple variant; no arguments: a unit struct or unit variant.
func (x *bx) construct(n treesitter.Node, e entry, args []treesitter.Node, want *rt) model.ValIx {
	o, ok := x.ownerOf(e, want)
	if !ok {
		return x.unresolvedValue(n, model.ReasonTypeCheckError)
	}
	return x.constructOf(n, o, args)
}

// selfConstructor is the struct the path p constructs when p is `Self` (Reference, "Paths", "Self": in an impl of a
// tuple or unit struct it is the struct's constructor too).
func (x *bx) selfConstructor(p treesitter.Node) (owner, bool) {
	if x.tc.self == nil || x.w.text(p) != "Self" {
		return owner{}, false
	}
	return x.ownerOfType(x.tc.self)
}

// constructOf builds a value of o whose fields are the positional arguments args.
func (x *bx) constructOf(n treesitter.Node, o owner, args []treesitter.Node) model.ValIx {
	var vals []model.ValIx
	for i, a := range args {
		vals = append(vals, x.fieldInit(a, x.fieldTypeOf(o, strconv.Itoa(i), o.t)))
	}
	if x.diverged() {
		return model.NoOp
	}
	h := x.headP(n, o.t, o.prov)
	if len(args) == len(x.e.fields[o.key]) && o.crate == x.unitID {
		h.Flags = model.OpAllSet
	}
	v := x.typedV(x.b.Ops().ConstructObject(h, model.ObjectValue), o.t)
	for i, a := range args {
		if vals[i] != model.NoOp {
			x.b.Ops().FieldWrite(x.stmt(a, o.prov), x.semantics(x.typeOf(vals[i])), v, x.b.Sym(fieldSym(o.crate, o.key, strconv.Itoa(i))), vals[i])
		}
	}
	return v
}

// fieldInit is the initialiser v of a field of type t, which its value must have (Reference, "Coercion sites": as an
// argument's), so a call whose result names the type it runs for (`b: Default::default()`) is resolved by it.
func (x *bx) fieldInit(v treesitter.Node, t *rt) model.ValIx {
	x.expectAt(v, t)
	return x.exprWant(v, t)
}

// structLit is S { a: e, b, ..base }: a fresh object, each initialiser a field write, and the base's other fields
// copied (CopyMembers, all but the fields written).
func (x *bx) structLit(n treesitter.Node) model.ValIx {
	name := x.must(n, "name")
	p := name
	if x.w.kind(name) == "generic_type_with_turbofish" {
		p, _ = x.child(name, "type")
	}
	var o owner
	ok := false
	if segs, sok := x.typeSegments(p); sok {
		if segs[0] == "Self" && x.tc.self != nil && len(segs) == 1 {
			if s := x.tc.self.symOfT(); s != nil {
				o, ok = owner{key: s.Name, crate: s.Pkg, t: x.tc.self, prov: typed}, true
			}
		} else if e, picked := pick(x.resolvePath(x.tc, x.selfPath(segs), nsType|nsValue).entries); picked {
			o, ok = x.ownerOf(e, nil)
		}
	}
	body := x.must(n, "body")
	if !ok {
		x.unownedFields(body) // the fields' values still run, in source order, before the unresolved object
		return x.unresolvedValue(n, model.ReasonTypeCheckError)
	}
	type init struct {
		name string
		at   treesitter.Node
		v    model.ValIx
	}
	var inits []init
	var base treesitter.Node
	hasBase := false
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok {
			continue
		}
		switch x.w.kind(c) {
		case "field_initializer":
			f := x.must(c, "field")
			val := x.must(c, "value")
			fn := x.w.text(f)
			inits = append(inits, init{fn, c, x.fieldInit(val, x.fieldTypeOf(o, fn, o.t))})
		case "shorthand_field_initializer":
			id := x.nth(c, 0)
			inits = append(inits, init{x.w.text(id), c, x.pathValue(id, nil)})
		case "base_field_initializer":
			base, hasBase = c, true
		}
	}
	if x.diverged() {
		return model.NoOp
	}
	h := x.headP(n, o.t, o.prov)
	if !hasBase && len(inits) == len(x.e.fields[o.key]) && o.crate == x.unitID {
		h.Flags = model.OpAllSet
	}
	v := x.typedV(x.b.Ops().ConstructObject(h, model.ObjectValue), o.t)
	var written []model.SymIx
	for _, in := range inits {
		s := x.b.Sym(fieldSym(o.crate, o.key, in.name))
		written = append(written, s)
		if in.v != model.NoOp {
			x.b.Ops().FieldWrite(x.stmt(in.at, o.prov), x.semantics(x.typeOf(in.v)), v, s, in.v)
		}
	}
	if hasBase {
		c := x.nth(base, 0)
		bv := x.exprWant(c, o.t)
		if x.diverged() {
			return model.NoOp
		}
		form := model.CopyExcept
		if len(written) == 0 { // S { ..base }: no field written, every field is base's
			form = model.CopyAll
		}
		x.b.Ops().CopyMembers(x.stmt(base, o.prov), form, v, bv, written...)
	}
	return v
}
