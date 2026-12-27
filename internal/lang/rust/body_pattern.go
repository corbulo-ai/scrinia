package rust

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// irrefutable binds a pattern rustc proves always matches (let without else, parameters, for): no tests.
func (x *bx) irrefutable(pat treesitter.Node, v model.ValIx) {
	x.matchPat(pat, v, x.typeOf(v), model.NoBlock)
}

// matchPat matches value v (of type vt) against a pattern: each refutable part tests and branches to fail (none
// when fail is NoBlock: the context is irrefutable, or the last match arm), the success path continuing in the
// current block; parts are read (fields, elements, the pointee) and names bound as they are reached. Matching a
// reference reads its pointee's parts by reference (default binding mode: the bindings are references).
func (x *bx) matchPat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	if v == model.NoOp {
		return
	}
	switch k := x.w.kind(p); k {
	case "identifier":
		if x.pathPat(p, v, vt, fail) {
			return
		}
		x.bindValue(p, x.w.text(p), v, vt)
	case "_":
	case "mut_pattern", "ref_pattern":
		for i := range p.NamedChildCount() {
			if c, ok := p.NamedChild(i); ok && x.w.kind(c) != "mutable_specifier" {
				x.matchPat(c, v, vt, fail)
			}
		}
	case "captured_pattern":
		// name @ sub: the sub-pattern may be the wildcard, which is no named node (e @ _): read from the pattern's
		// children, never as a named child (a missing one is the pattern itself, matched again without end)
		cs := x.patChildren(p)
		if len(cs) != 2 {
			x.opaque(p, model.ReasonParseRecovery, x.rowOfNode(p))
			x.unknownTest(p, model.ReasonParseRecovery, fail)
			return
		}
		x.bindValue(cs[0], x.w.text(cs[0]), v, vt)
		x.matchPat(cs[1], v, vt, fail)
	case "tuple_pattern":
		x.tuplePat(p, v, vt, fail)
	case "tuple_struct_pattern", "struct_pattern":
		x.structPat(p, v, vt, fail)
	case "slice_pattern":
		x.slicePat(p, v, vt, fail)
	case "reference_pattern":
		for i := range p.NamedChildCount() {
			if c, ok := p.NamedChild(i); ok && x.w.kind(c) != "mutable_specifier" {
				lv := x.load(p, v)
				x.matchPat(c, lv, x.typeOf(lv), fail)
			}
		}
	case "or_pattern":
		x.orPat(p, v, vt, fail)
	case "scoped_identifier", "generic_pattern":
		if !x.pathPat(p, v, vt, fail) {
			x.unresolvedValue(p, model.ReasonTypeCheckError)
			x.unknownTest(p, model.ReasonTypeCheckError, fail)
		}
	case "range_pattern":
		x.rangePat(p, v, vt, fail)
	case "integer_literal", "float_literal", "string_literal", "raw_string_literal", "char_literal", "boolean_literal", "negative_literal":
		x.literalPat(p, v, vt, fail)
	default:
		x.opaque(p, model.ReasonUnsupportedConstruct, x.rowOfNode(p))
		x.unknownTest(p, model.ReasonUnsupportedConstruct, fail)
	}
}

// unknownTest branches on an open value where a pattern is not known: it may match or not. Without a test the arms
// after it, and what runs where it fails, would have no way in.
func (x *bx) unknownTest(p treesitter.Node, r model.Reason, fail model.BlockIx) {
	if fail != model.NoBlock {
		x.test(p, x.opaqueOf(p, r, x.rowOfNode(p), basicT(model.BasicBool, 0)), fail)
	}
}

// bindValue binds a name to v: a new slot, or in an or-pattern the slot its first alternative bound.
func (x *bx) bindValue(at treesitter.Node, name string, v model.ValIx, vt *rt) {
	key := x.hyg(name, at)
	if x.binds != nil {
		if l, ok := x.binds[key]; ok {
			x.b.Ops().Assign(x.stmt(at, syn), x.semantics(vt), l.ix, v)
			x.scopes[len(x.scopes)-1][key] = l
			return
		}
	}
	l := x.bind(name, vt, model.LocalVar, at)
	if x.binds != nil {
		x.binds[key] = l
	}
	x.b.Ops().Define(x.stmt(at, syn), x.semantics(vt), l.ix, v)
}

// test branches on cond to the rest of the pattern or to fail.
func (x *bx) test(at treesitter.Node, cond model.ValIx, fail model.BlockIx) {
	if fail == model.NoBlock {
		return
	}
	ok := x.b.Block()
	x.b.Ops().Branch(x.site(at), syn, cond, ok, fail)
	x.start(ok)
}

// pathPat matches a path pattern: a unit variant (its test), a const, an associated one too (equality with it), a unit struct (always);
// false when the path names none of them (an identifier is then a binding).
func (x *bx) pathPat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) bool {
	r, ok := x.valuePath(p)
	e, picked := pick(r.entries)
	if ok && len(r.assoc) > 0 { // an associated item named in a pattern is a constant: rustc takes no other there
		x.test(p, x.b.Ops().Operator(x.head(p, basicT(model.BasicBool, 0)), model.OperatorEq, x.derefFor(p, v, vt), x.pathValue(p, vt.deref())), fail)
		return true
	}
	if !ok || !picked {
		return false
	}
	switch e.kind {
	case eVariant:
		x.variantBind(p, e, v, vt, fail)
		return true
	case eConst:
		c := x.pathValue(p, vt.deref())
		cmp := x.b.Ops().Operator(x.head(p, basicT(model.BasicBool, 0)), model.OperatorEq, x.derefFor(p, v, vt), c)
		x.test(p, cmp, fail)
		return true
	case eStruct:
		return x.w.kind(p) != "identifier" || len(x.e.fields[e.path]) == 0
	}
	return false
}

// derefFor is the value a comparison reads: v, or its pointee when v is a reference (default binding mode).
func (x *bx) derefFor(at treesitter.Node, v model.ValIx, vt *rt) model.ValIx {
	if vt != nil && vt.kind == model.TypePointer {
		h := x.head(at, vt.elem)
		h.Flags = model.OpImplicit
		return x.typedV(x.b.Ops().Load(h, v), vt.elem)
	}
	return v
}

// variantBind tests that v holds the variant (AssertTest, when the context is refutable) and yields v as the
// variant (AssertCaseBind), whose payload fields are then read.
func (x *bx) variantBind(p treesitter.Node, e entry, v model.ValIx, vt *rt, fail model.BlockIx) (model.ValIx, owner) {
	o, _ := x.ownerOf(e, vt.deref())
	asserted := intern(o.t, x.b)
	if fail != model.NoBlock {
		bt := basicT(model.BasicBool, 0)
		t := x.typedV(x.b.Ops().TypeAssert(x.headP(p, bt, o.prov), model.AssertTest, v, asserted), bt)
		x.test(p, t, fail)
	}
	bt := o.t
	if vt != nil && vt.kind == model.TypePointer {
		bt = ptrT(o.t)
	}
	return x.typedV(x.b.Ops().TypeAssert(x.headP(p, bt, o.prov), model.AssertCaseBind, v, asserted), bt), o
}

// structPat matches S(p0, p1, ..) and S { f: p, g, .. }: a variant is tested and bound; each field is read and
// matched (by reference when the value is a reference). A path the unit does not resolve (a type of a crate it
// does not read) is an unresolved record; its sub-patterns still bind their names, each to an open value.
func (x *bx) structPat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	path := x.must(p, "type")
	tn := path
	if x.w.kind(tn) == "generic_type" {
		tn, _ = x.child(tn, "type")
	}
	base, o := v, owner{}
	ok := false
	if segs, sok := x.typeSegments(tn); sok {
		if segs[0] == "Self" && len(segs) == 1 {
			o, ok = x.ownerOfType(x.tc.self)
		} else if e, picked := pick(x.resolvePath(x.tc, x.selfPath(segs), nsType|nsValue).entries); picked {
			if e.kind == eVariant {
				base, o = x.variantBind(p, e, v, vt, fail)
				ok = true
			} else {
				o, ok = x.ownerOf(e, vt.deref())
			}
		}
	}
	known := ok
	if !known {
		x.unresolvedValue(tn, model.ReasonTypeCheckError)
		x.unknownTest(p, model.ReasonTypeCheckError, fail)
	}
	byRef := vt != nil && vt.kind == model.TypePointer
	read := func(at treesitter.Node, name string, sub treesitter.Node, shorthand bool) {
		if !known { // the fields of a type the unit does not resolve: the names are bound, their values open
			fv := x.opaque(at, model.ReasonTypeCheckError, x.rowOfNode(tn))
			if shorthand {
				x.bindValue(at, name, fv, nil)
				return
			}
			x.matchPat(sub, fv, nil, fail)
			return
		}
		t := x.fieldTypeOf(o, name, o.t)
		if byRef && t != nil {
			t = ptrT(t)
		}
		h := x.headP(at, t, o.prov)
		var fv model.ValIx
		if byRef {
			fv = x.typedV(x.b.Ops().AddrField(h, base, x.b.Sym(fieldSym(o.crate, o.key, name))), t)
		} else {
			fv = x.typedV(x.b.Ops().FieldRead(h, base, x.b.Sym(fieldSym(o.crate, o.key, name))), t)
		}
		if shorthand {
			x.bindValue(at, name, fv, t)
			return
		}
		x.matchPat(sub, fv, t, fail)
	}
	pos := 0
	for _, c := range x.patChildren(p) {
		if c.Start() == path.Start() && c.End() == path.End() {
			continue
		}
		switch k := x.w.kind(c); k {
		case "field_pattern":
			nm := x.must(c, "name")
			if sub, ok := x.child(c, "pattern"); ok {
				read(c, x.w.text(nm), sub, false)
			} else {
				read(c, x.w.text(nm), c, true)
			}
		case "remaining_field_pattern", "line_comment", "block_comment":
		default:
			if c.IsError() {
				continue // skipped text (syntaxGaps states it), no field
			}
			if x.w.kind(c) != "_" {
				read(c, strconv.Itoa(pos), c, false)
			}
			pos++
		}
	}
}

// tuplePat matches (p0, p1, ..): each element read at its index (elements after .. counted from the end of the
// tuple's known arity).
func (x *bx) tuplePat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	var es []treesitter.Node
	rest := -1
	for _, c := range x.patChildren(p) {
		if x.w.kind(c) == "remaining_field_pattern" {
			rest = len(es)
		}
		es = append(es, c)
	}
	d := vt.deref()
	byRef := vt != nil && vt.kind == model.TypePointer
	for i, c := range es {
		if x.w.kind(c) == "_" || x.w.kind(c) == "remaining_field_pattern" {
			continue
		}
		idx := i
		if rest >= 0 && i > rest {
			if d == nil || d.kind != model.TypeTuple {
				x.opaque(c, model.ReasonMissingType, x.rowOfNode(c))
				continue
			}
			idx = len(d.mems) - (len(es) - i)
		}
		var t *rt
		if d != nil && d.kind == model.TypeTuple && idx < len(d.mems) {
			t = d.mems[idx].t
			if byRef {
				t = ptrT(t)
			}
		}
		var ev model.ValIx
		if byRef {
			ev = x.typedV(x.b.Ops().AddrElem(x.head(c, t), v, x.indexLit(c, idx)), t)
		} else {
			ev = x.typedV(x.b.Ops().ElemRead(x.head(c, t), model.ElemIndex, v, x.indexLit(c, idx)), t)
		}
		x.matchPat(c, ev, t, fail)
	}
}

// slicePat matches [a, b], [first, .., last], [head, rest @ ..]: a slice's length is tested (an array's is
// known); elements before .. are read at their indices, after it from the end (length minus position).
func (x *bx) slicePat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	var es []treesitter.Node
	rest := -1
	for _, c := range x.patChildren(p) {
		if x.w.kind(c) == "remaining_field_pattern" || x.w.kind(c) == "captured_pattern" && x.restCapture(c) {
			rest = len(es)
		}
		es = append(es, c)
	}
	et := x.elemType(vt)
	if vt != nil && vt.kind == model.TypePointer && et != nil {
		et = ptrT(et)
	}
	ut := basicT(model.BasicUint, 0)
	d := vt.deref()
	ln := model.NoOp
	if d == nil || d.kind != model.TypeArray {
		ln = x.typedV(x.b.Ops().Operator(x.head(p, ut), model.OperatorLen, v, model.NoOp), ut)
		want := len(es)
		k := model.OperatorEq
		if rest >= 0 {
			want, k = len(es)-1, model.OperatorGe
		}
		cmp := x.b.Ops().Operator(x.head(p, basicT(model.BasicBool, 0)), k, ln, x.indexLit(p, want))
		x.test(p, cmp, fail)
	}
	for i, c := range es {
		if i == rest || x.w.kind(c) == "_" {
			continue
		}
		var idx model.ValIx
		if rest >= 0 && i > rest {
			if ln == model.NoOp {
				idx = x.indexLit(c, int(d.n)-(len(es)-i))
			} else {
				idx = x.typedV(x.b.Ops().Operator(x.head(c, ut), model.OperatorSub, ln, x.indexLit(c, len(es)-i)), ut)
			}
		} else {
			idx = x.indexLit(c, i)
		}
		var ev model.ValIx
		if vt != nil && vt.kind == model.TypePointer {
			ev = x.typedV(x.b.Ops().AddrElem(x.head(c, et), v, idx), et)
		} else {
			ev = x.typedV(x.b.Ops().ElemRead(x.head(c, et), model.ElemIndex, v, idx), et)
		}
		x.matchPat(c, ev, et, fail)
	}
}

// restCapture reports name @ .. (a binding of the slice's rest).
func (x *bx) restCapture(c treesitter.Node) bool {
	sub, ok := c.NamedChild(1)
	return ok && x.w.kind(sub) == "remaining_field_pattern"
}

// orPat matches p | q | …: each alternative is tried in turn, a failing one going to the next, the last to fail;
// every alternative binds the same slots.
func (x *bx) orPat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	alts := x.patChildren(p)
	if x.binds == nil {
		x.binds = map[string]local{}
	}
	hold := x.holdDrops() // an alternative's block is reached where the ones before did not match
	done := x.b.Block()
	for i, a := range alts {
		next := fail
		if i < len(alts)-1 {
			next = x.b.Block()
		}
		x.matchPat(a, v, vt, next)
		if x.b.Live() {
			x.b.Ops().Jump(x.site(a), syn, model.EdgeCNext, done)
		}
		if i < len(alts)-1 {
			x.start(next)
		}
	}
	x.start(done)
	hold()()
}

// literalPat tests v (its pointee when a reference) equal to the literal.
func (x *bx) literalPat(p treesitter.Node, v model.ValIx, vt *rt, fail model.BlockIx) {
	lv := x.derefFor(p, v, vt)
	lit := x.patLiteral(p, x.typeOf(lv))
	cmp := x.b.Ops().Operator(x.head(p, basicT(model.BasicBool, 0)), model.OperatorEq, lv, lit)
	x.test(p, cmp, fail)
}

// patLiteral is a literal pattern's value (a negative literal: the negation of its literal).
func (x *bx) patLiteral(p treesitter.Node, want *rt) model.ValIx {
	if x.w.kind(p) == "negative_literal" {
		c := x.nth(p, 0)
		v := x.literal(c, want)
		t := x.typeOf(v)
		return x.typedV(x.b.Ops().Operator(x.opHead(p, t, t), model.OperatorNeg, v, model.NoOp), t)
	}
	if k := x.w.kind(p); k == "identifier" || k == "scoped_identifier" {
		return x.pathValue(p, want)
	}
	return x.literal(p, want)
}

// patChildren are a pattern's sub-patterns in order: its named children and the wildcard _ (an anonymous token),
// comments left out.
func (x *bx) patChildren(p treesitter.Node) []treesitter.Node {
	var out []treesitter.Node
	for i := range p.ChildCount() {
		c, ok := p.Child(i)
		if !ok || c.IsExtra() || !c.IsNamed() && x.w.text(c) != "_" {
			continue
		}
		if k := x.w.kind(c); k == "line_comment" || k == "block_comment" {
			continue
		}
		out = append(out, c)
	}
	return out
}
