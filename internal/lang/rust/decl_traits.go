package rust

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// traitItem writes a trait: an interface type with its supertraits (bounds and `where Self: …` predicates) as
// Extends bases, its generic parameters, and its items as members (methods with or without a default body,
// associated types and consts), all as visible as the trait. Self in it is its own type parameter.
func (fw *fragWriter) traitItem(n treesitter.Node, ic itemCtx) {
	q, v := fw.mod(ic, n), fw.w.visibility(n)
	flags := pubFlags(v, fw.vis.items[q])
	g := fw.genericsOf(n, q)
	ds := fw.spec(model.DeclTypeDecl, uint8(model.TypeDeclInterface), q, "", "", fw.itemCond(ic), 0, fw.site(n))
	ds.Flags = flags | genericFlag(g) | model.DeclNominal // a type implements a trait only by an impl of it
	d := fw.fb.AddDecl(ds)
	traitAccess := fw.itemAccess(n, ic.mod)
	fw.stateAccess(d, traitAccess)
	fw.notes(d, ic.notes)
	self := translate.SymSpec{Kind: model.SymType, Pkg: fw.u.id, Name: "Self", Recv: q}
	tc := tctx{mod: ic.mod, self: &rt{kind: model.TypeParam, sym: &self}}.with(g.names)
	fw.typeParams(g, d, q, 0, tc)
	var supers []treesitter.Node
	if b, ok := fw.child(n, "bounds"); ok {
		supers = fw.boundNodes(b)
	}
	for _, p := range g.where {
		if l, ok := fw.child(p, "left"); ok && fw.w.text(l) == "Self" {
			if b, ok := fw.child(p, "bounds"); ok {
				supers = append(supers, fw.boundNodes(b)...)
			}
		}
	}
	tr := &traitRec{}
	fw.env.traits[q] = tr
	for k, s := range supers {
		st := fw.typ(s, tc)
		tr.supers = append(tr.supers, st)
		// a supertrait is a bound on implementers (Reference "Supertraits": implementing the trait needs an
		// implementation of each), never inherited members: Requires; link reads it for sealing
		bs := fw.spec(model.DeclBase, uint8(model.BaseRequires), "", "", q, nil, uint32(k), fw.site(s))
		bs.Parent, bs.Type, bs.Order = d, intern(st, fw.fb), uint32(k)
		fw.fb.AddDecl(bs)
	}
	fw.members(n, itemCtx{mod: ic.mod, cond: fw.itemCond(ic)}, memberCtx{owner: q, key: q, parent: d, kind: model.CallableInterfaceMethod,
		flags: func(vis) model.DeclFlags { return flags }, access: func(treesitter.Node) *access { return traitAccess }}, tc)
}

// memberCtx is how the items of a trait or impl are declared: their owner (Recv), key receiver, parent, callable
// kind, flags by written visibility, and the impl's generics.
type memberCtx struct {
	owner, key string
	parent     model.DeclIx
	kind       model.CallableKind
	flags      func(vis) model.DeclFlags
	// access is a member's declared visibility: a trait's items are as visible as the trait, an inherent impl's as
	// written, a trait implementation's none of their own (nil: the trait's, which may be declared elsewhere)
	access     func(member treesitter.Node) *access
	impl       generics
	assocAlias bool // an associated type is an alias (an impl's), else a member type with bounds (a trait's)
}

// members writes the items of a trait's or impl's body.
func (fw *fragWriter) members(n treesitter.Node, ic itemCtx, mc memberCtx, tc tctx) {
	body, ok := fw.child(n, "body")
	if !ok {
		return
	}
	fw.memberItems(body, ic, mc, tc)
}

// memberItems writes the items of a trait or impl body; a macro invocation among them expands into members of the
// same body (R14: std's int_impl! inside `impl u32 { … }`), each declaration DeclExpanded.
func (fw *fragWriter) memberItems(body treesitter.Node, ic itemCtx, mc memberCtx, tc tctx) {
	var notes []treesitter.Node
	fw.w.markGates(body)
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok || c.IsError() || c.IsMissing() {
			continue
		}
		if m, ok := semiMacro(c, fw.w.kind); ok {
			c = m
		}
		k := fw.w.kind(c)
		if k == "macro_invocation" {
			// its members are under its own cfg attributes (serde_json's #[cfg(feature)] deserialize_number!)
			inner := itemCtx{mod: ic.mod, cond: fw.itemCond(itemCtx{mod: ic.mod, cond: ic.cond, notes: notes})}
			notes = nil
			if fw.p.target != nil && !fw.p.target.holds(inner.cond) {
				continue
			}
			if blk, ok := fw.expandIn(c, ic.mod, wrapImpl); ok {
				fw.expanded(func() { fw.memberItems(blk, inner, mc, tc) })
			}
			continue
		}
		if k == "attribute_item" || fw.isDoc(c, "outer_doc_comment_marker") {
			notes = append(notes, c)
			continue
		}
		own := itemCtx{mod: ic.mod, cond: ic.cond, notes: notes}
		notes = nil
		if fw.p.target != nil && !fw.p.target.holds(fw.itemCond(own)) {
			continue // not compiled for the shape generator's target
		}
		nm, named := fw.child(c, "name")
		if !named {
			continue // no item of a trait or impl body without a name holds a declaration (a macro invocation)
		}
		name := fw.w.text(nm)
		flags, acc := mc.flags(fw.w.visibility(c)), mc.access(c)
		switch k {
		case "function_item", "function_signature_item":
			cs := callSpec{kind: mc.kind, name: name, recv: mc.owner, key: mc.key, parent: mc.parent, flags: flags, method: true,
				impl: mc.impl, notes: own.notes, cond: fw.itemCond(own), role: model.RoleNone, access: acc}
			fw.callable(c, cs, tc)
		case "associated_type", "type_item":
			sub, typ := model.TypeDeclDefined, model.NoType
			if mc.assocAlias {
				at := fw.typer.fieldType(c, "type", tc)
				fw.env.assoc[mc.owner+"::"+name] = at
				sub, typ = model.TypeDeclAlias, intern(at, fw.fb)
			} else if b, ok := fw.child(c, "bounds"); ok {
				typ = fw.bounds(fw.boundNodes(b), tc)
			}
			ds := fw.spec(model.DeclTypeDecl, uint8(sub), mc.owner+"::"+name, mc.owner, mc.key, fw.itemCond(own), 0, fw.site(c))
			ds.Parent, ds.Type, ds.Flags = mc.parent, typ, flags
			d := fw.fb.AddDecl(ds)
			fw.stateAccess(d, acc)
			fw.notes(d, own.notes)
		case "const_item":
			fw.varItem(c, own, mc.owner+"::"+name, mc.owner, mc.key, mc.parent, flags, acc, tc)
		}
	}
}

// implItem writes an impl: for a trait impl, an Implements base naming the self type by Recv (wherever the type is
// declared) and the trait as its type, which is the Parent of the impl's items (the implementation they belong to);
// then its items as methods (Static without self), aliases and consts of the self type. The owner is the self type's path in the crate, a nominal type of another crate by crate and path, or
// any other type by its written form; a trait impl's members key with the trait too (two traits' fmt are two
// declarations) and are owned by <Type as Trait>, rustc's qualified form, so an inherent member and a trait's of one
// name never share an owner. A negative impl (impl !Trait for T) declares nothing.
func (fw *fragWriter) implItem(n treesitter.Node, ic itemCtx) {
	for i := range n.ChildCount() {
		if c, ok := n.Child(i); ok && !c.IsNamed() && fw.w.text(c) == "!" {
			return
		}
	}
	selfNode, ok := fw.child(n, "type")
	if !ok {
		return
	}
	key := normalize(fw.w.text(selfNode))
	// the impl's generic parameters are owned by the impl itself (its module, self type, trait and order): two
	// blanket impls `impl<T: A> X for T`, `impl<T: B> Y for T` have distinct T's with their own bounds
	gk := modJoin(ic.mod, "impl "+key)
	if tr, ok := fw.child(n, "trait"); ok {
		gk += " as " + normalize(fw.w.text(tr))
	}
	if k := [2]string{"impl generics", gk}; fw.ords[k] > 0 {
		fw.ords[k]++
		gk += "#" + strconv.Itoa(int(fw.ords[k]-1))
	} else {
		fw.ords[k] = 1
	}
	g := fw.genericsOf(n, gk)
	tc := tctx{mod: ic.mod}.with(g.names)
	tc.self = fw.typ(selfNode, tc)
	owner, ownerOut := fw.owner(selfNode, tc)
	fw.pattern = true
	rec := &implRec{pat: fw.typ(selfNode, tc), owner: owner, crate: fw.u.id, vars: map[string]bool{},
		methods: map[string]*fnSig{}}
	fw.pattern = false
	for name, o := range g.names {
		rec.vars[paramKey(o, name)] = true
	}
	// the impl's own parameters' bounds: an impl with no items (a blanket `impl<T: Expression> ExpressionMethods for
	// T {}`) declares them nowhere else, and without them it would apply to every type
	for _, c := range g.nodes {
		if fw.w.kind(c) == "type_parameter" {
			fw.paramBounds(g, c, fw.w.text(fw.must(c, "name")), tc)
		}
	}
	fw.env.impls = append(fw.env.impls, rec)
	c := fw.itemCond(ic)
	// the members' key receiver names the impl's module too: two types of one name in two modules (regex's
	// string::RegexBuilder and bytes::RegexBuilder) keep their members apart
	if ic.scope != "" {
		// an impl in a body: its type's path (a type of the body is <callable>::Name), never the module's key, which
		// another body's type of the same name would share
		key = owner
	} else {
		key = modJoin(ic.mod, key)
	}
	mc := memberCtx{owner: owner, key: key, parent: model.NoDecl, kind: model.CallableMethod, impl: g, assocAlias: true,
		flags:  func(v vis) model.DeclFlags { return pubFlags(v, ownerOut) },
		access: func(m treesitter.Node) *access { return fw.itemAccess(m, ic.mod) }}
	if trait, ok := fw.child(n, "trait"); ok {
		mc.key = key + " as " + normalize(fw.w.text(trait))
		if k := [2]string{"impl", mc.key}; fw.ords[k] > 0 { // a specialising impl of the same trait for the same type
			mc.key += "#" + strconv.Itoa(int(fw.ords[k]))
			fw.ords[k]++
		} else {
			fw.ords[k] = 1
		}
		bs := fw.spec(model.DeclBase, uint8(model.BaseImplements), "", owner, mc.key, c, 0, fw.site(n))
		tt := fw.typ(trait, tc)
		bs.Type = intern(tt, fw.fb)
		mc.parent = fw.fb.AddDecl(bs) // the impl's items are the implementation's: link finds which impl a member is of
		rec.targs = tt.args()         // From<io::Error>: the trait's arguments select among a type's impls of it
		tName, tID, tPub, tOut := fw.traitOf(trait, tc)
		tName += fw.traitArgsText(trait, tt)
		rec.trait, rec.tid = tName, tID
		// rustc's qualified path of a trait-impl member, <T as Trait<Args>>::m: the trait's written arguments are part
		// of it, so String's From<&str> and From<Box<str>> are two owners a rule can tell apart
		mc.owner = "<" + owner + " as " + tName + ">"
		var f model.DeclFlags
		if tPub {
			f |= model.DeclExported
		}
		// callable from outside: nameable there (both the trait and the type are), or the trait is another crate's,
		// whose generic code calls the impl's items through its bounds for whatever type reaches it (std's
		// ToString calls a Display impl's fmt, serde a Serializer impl's methods) though it cannot name the type
		if tOut && (ownerOut || tID.crate != fw.u.id) {
			f |= model.DeclOutside
		}
		mc.flags = func(vis) model.DeclFlags { return f }
		mc.access = func(treesitter.Node) *access { return nil }
	}
	// an impl in a member's body (alloc's Vec::retain_mut declares `impl Drop for PanicGuard` in its body) is walked
	// while the enclosing impl's members are: the members after that body are the enclosing impl's again
	outer := fw.curImpl
	fw.curImpl = rec
	fw.members(n, itemCtx{mod: ic.mod, cond: c}, mc, tc)
	fw.curImpl = outer
}

// owner names an impl's self type and says whether code outside the crate can name it: a type of this crate by its
// path (nameable when its export surface lists it), another crate's nominal type by crate and path, any other type
// (a reference, an array, a type parameter) by its written form — the last two nameable outside.
func (fw *fragWriter) owner(n treesitter.Node, tc tctx) (string, bool) {
	p := n
	if fw.w.kind(n) == "generic_type" {
		p, _ = fw.child(n, "type")
	}
	segs, ok := fw.typeSegments(p)
	if !ok || len(segs) == 0 {
		return normalize(fw.w.text(n)), true
	}
	if _, local := fw.local(segs[0], tc); local {
		return normalize(fw.w.text(n)), true
	}
	r := fw.resolvePath(tc, segs, nsType) // in a body, its blocks' types first
	e, ok := pick(r.entries)
	switch {
	case !ok:
		return normalize(fw.w.text(p)), true
	case e.crate == fw.u.id:
		return e.path, fw.vis.items[e.path]
	}
	return e.crate + "::" + e.path, true
}

// traitOf names an impl's trait (its path in the crate, crate::path for another crate's, else its written form)
// and says whether it is pub (members of an impl of it are exported with it) and nameable outside the crate (a
// trait of another crate is).
func (fw *fragWriter) traitOf(n treesitter.Node, tc tctx) (name string, id traitID, pub, outside bool) {
	p := n
	if fw.w.kind(n) == "generic_type" {
		p, _ = fw.child(n, "type")
	}
	segs, ok := fw.typeSegments(p)
	if !ok {
		return normalize(fw.w.text(n)), traitID{}, true, true
	}
	e, ok := pick(fw.resolvePath(tc, segs, nsType).entries) // in a body, its blocks' traits first
	switch {
	case !ok:
		return normalize(fw.w.text(p)), traitID{}, true, true
	case e.crate != fw.u.id:
		return e.crate + "::" + e.path, traitID{e.crate, e.path}, true, true
	}
	decl := fw.t.declared(e)
	return e.path, traitID{e.crate, e.path}, decl.vis == visPub, fw.vis.items[e.path]
}

// traitArgsText is an impl's trait's written arguments as the members' owner names them, "<&str>" for From<&str>
// (empty without arguments): each type argument by its type, nominal types by their path in this crate or by crate
// and path (as owners are named); a const argument by its normalized text. Lifetimes are left out: they do not
// select an impl.
func (fw *fragWriter) traitArgsText(n treesitter.Node, tt *rt) string {
	args, ok := fw.child(n, "type_arguments")
	if !ok {
		return ""
	}
	var mems []rmem
	if tt != nil {
		mems = tt.mems
	}
	var out []string
	k := 0
	for i := range args.NamedChildCount() {
		c, ok := args.NamedChild(i)
		if !ok {
			continue
		}
		switch fw.w.kind(c) {
		case "lifetime", "line_comment", "block_comment":
			continue
		case "block", "integer_literal", "string_literal", "boolean_literal", "char_literal", "float_literal", "negative_literal":
			out = append(out, normalize(fw.w.text(c)))
		default:
			for k < len(mems) && mems[k].kind != model.MemberTypeArg {
				k++
			}
			if k >= len(mems) {
				out = append(out, normalize(fw.w.text(c)))
				continue
			}
			m := mems[k]
			txt := rtTextIn(m.t, fw.u.id)
			if !rtKnown(m.t) {
				txt = normalize(fw.w.text(c)) // a part the type rows do not name ([T; N], dyn Trait): as written
			} else if m.name != "" {
				txt = m.name + " = " + txt
			}
			out = append(out, txt)
		}
		k++
	}
	if len(out) == 0 {
		return ""
	}
	return "<" + strings.Join(out, ", ") + ">"
}

// normalize is a type's written form with its white space runs made single spaces.
func normalize(s string) string { return strings.Join(strings.Fields(s), " ") }
