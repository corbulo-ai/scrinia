package rust

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// tctx is what a type is read in: the module its paths start from, the generic parameters in scope (innermost last:
// name → the declaration owning it) and Self.
type tctx struct {
	mod    string
	params []map[string]string
	self   *rt
}

// with is tc with one more generic parameter scope.
func (tc tctx) with(ps map[string]string) tctx {
	out := tc
	out.params = append(append([]map[string]string(nil), tc.params...), ps)
	return out
}

// typer reads types from syntax: one implementation for declarations and bodies; note records what does not
// resolve (in the fragment or in the body).
type typer struct {
	w       *walker
	fld     map[string]treesitter.Field
	t       *crateTable
	unitID  string
	note    func(k model.UnresolvedKind, name string, r model.Reason, s *translate.SymSpec, at treesitter.Node)
	missing error       // the first required child found missing
	pattern bool        // typing an impl's self-type pattern: a const-parameter array length matches any length
	blocks  *blockScope // in a body, the innermost enclosing block's item and use names (nil outside blocks)
	// itemScope is, while a body is read, the name of the callable whose body it is: the items its blocks declare
	// are at itemScope::name (bodyItemPath)
	itemScope string
	itemsAt   map[uint32]string // the items of that body the index declares (fileExp.items)
}

// child is n's child in the named field.
func (ty *typer) child(n treesitter.Node, field string) (treesitter.Node, bool) {
	return n.Field(ty.fld[field])
}

// basics are the primitive types (Reference, "Primitive types"): widths in bits, 0 for the platform's (isize,
// usize); char is a 32-bit Unicode scalar value.
var basics = map[string]struct {
	k model.BasicKind
	b uint16
}{"i8": {model.BasicInt, 8}, "i16": {model.BasicInt, 16}, "i32": {model.BasicInt, 32}, "i64": {model.BasicInt, 64},
	"i128": {model.BasicInt, 128}, "isize": {model.BasicInt, 0}, "u8": {model.BasicUint, 8}, "u16": {model.BasicUint, 16},
	"u32": {model.BasicUint, 32}, "u64": {model.BasicUint, 64}, "u128": {model.BasicUint, 128}, "usize": {model.BasicUint, 0},
	"f32": {model.BasicFloat, 32}, "f64": {model.BasicFloat, 64}, "bool": {model.BasicBool, 0}, "char": {model.BasicUint, 32},
	"str": {model.BasicString, 0}}

// typ reads a type node.
func (ty *typer) typ(n treesitter.Node, tc tctx) *rt {
	switch ty.w.kind(n) {
	case "primitive_type":
		b := basics[ty.w.text(n)]
		t := basicT(b.k, b.b)
		t.prim = ty.w.text(n)
		return t
	case "unit_type":
		return tupleT()
	case "never_type":
		return basicT(model.BasicNever, 0)
	case "reference_type":
		p := ptrT(ty.fieldType(n, "type", tc))
		p.mut = ty.hasMut(n)
		p.shared = !p.mut
		return p
	case "pointer_type":
		p := ptrT(ty.fieldType(n, "type", tc))
		p.raw, p.mut = true, ty.hasToken(n, "mut")
		return p
	case "array_type":
		return ty.array(n, tc)
	case "tuple_type":
		var es []*rt
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				es = append(es, ty.typ(c, tc))
			}
		}
		return tupleT(es...)
	case "function_type":
		return ty.fnType(n, tc)
	case "dynamic_type", "abstract_type", "bounded_type":
		return ty.bounds(ty.boundNodes(n), tc)
	case "generic_type":
		path := ty.must(n, "type")
		return ty.pathType(path, ty.typeArgs(n, tc), tc)
	case "type_identifier", "scoped_type_identifier":
		return ty.pathType(n, nil, tc)
	case "higher_ranked_trait_bound", "removed_trait_bound":
		return ty.fieldType(n, "type", tc)
	case "macro_invocation", "metavariable":
		return ty.noType(n, model.ReasonUnexpandedMacro)
	}
	return ty.noType(n, model.ReasonUnsupportedConstruct)
}

// fieldType reads the type in a node's field (nil when the field is absent).
func (ty *typer) fieldType(n treesitter.Node, field string, tc tctx) *rt {
	c, ok := ty.child(n, field)
	if !ok {
		return nil
	}
	return ty.typ(c, tc)
}

// noType is an unresolved type with its record (the type as written, the reason).
func (ty *typer) noType(n treesitter.Node, r model.Reason) *rt {
	ty.note(model.UnresolvedType, ty.w.text(n), r, nil, n)
	return unresolvedT()
}

// array is [T; N] (a literal N: an array of that length; any other N needs const evaluation, R20: unresolved
// NotBuilt) or [T] (a slice).
func (ty *typer) array(n treesitter.Node, tc tctx) *rt {
	l, ok := ty.child(n, "length")
	if !ok {
		return &rt{kind: model.TypeSlice, elem: ty.fieldType(n, "element", tc)}
	}
	v, lit := intLiteral(ty.w.text(l))
	if ty.pattern && (ty.w.kind(l) == "identifier" || ty.w.kind(l) == "type_identifier") {
		if p, ok := ty.local(ty.w.text(l), tc); ok && p.kind == model.TypeParam {
			return &rt{kind: model.TypeArray, elem: ty.fieldType(n, "element", tc), n: -1, lenParam: true}
		}
	}
	if ty.w.kind(l) != "integer_literal" || !lit {
		return ty.noType(n, model.ReasonNotBuilt)
	}
	return &rt{kind: model.TypeArray, elem: ty.fieldType(n, "element", tc), n: v}
}

// fnType is a function pointer type, or the parenthesised form of an Fn trait (Fn(A) -> B: the trait applied to
// the function type).
func (ty *typer) fnType(n treesitter.Node, tc tctx) *rt {
	f := &rt{kind: model.TypeFunc}
	if ps, ok := ty.child(n, "parameters"); ok {
		for i := range ps.NamedChildCount() {
			c, ok := ps.NamedChild(i)
			if !ok || ty.w.kind(c) == "attribute_item" {
				continue
			}
			if ty.w.kind(c) == "parameter" {
				c, _ = ty.child(c, "type")
			}
			f.mems = append(f.mems, rmem{kind: model.MemberParam, t: ty.typ(c, tc)})
		}
	}
	if r, ok := ty.child(n, "return_type"); ok {
		f.mems = append(f.mems, rmem{kind: model.MemberResult, t: ty.typ(r, tc)})
	}
	if tr, ok := ty.child(n, "trait"); ok {
		return ty.pathType(tr, []rmem{{kind: model.MemberTypeArg, t: f}}, tc)
	}
	return f
}

// boundNodes are the trait bounds of a dyn, impl or bounded type, lifetimes and ?Sized left out (they constrain
// nothing a value flows through).
func (ty *typer) boundNodes(n treesitter.Node) []treesitter.Node {
	switch ty.w.kind(n) {
	case "dynamic_type", "abstract_type":
		if t, ok := ty.child(n, "trait"); ok {
			return ty.boundNodes(t)
		}
		return nil
	case "bounded_type", "trait_bounds":
		var out []treesitter.Node
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				out = append(out, ty.boundNodes(c)...)
			}
		}
		return out
	case "lifetime", "removed_trait_bound", "use_bounds", "line_comment", "block_comment":
		return nil
	}
	return []treesitter.Node{n}
}

// bounds is the interface of trait bounds: each embedded (nil for none).
func (ty *typer) bounds(ns []treesitter.Node, tc tctx) *rt {
	if len(ns) == 0 {
		return nil
	}
	t := &rt{kind: model.TypeInterface}
	for _, b := range ns {
		t.mems = append(t.mems, rmem{kind: model.MemberEmbedded, t: ty.typ(b, tc)})
	}
	return t
}

// typeArgs are a generic type's arguments: types, and associated type bindings (Item = T) by name; a const
// argument needs const evaluation (R20: unresolved NotBuilt); lifetimes are left out.
func (ty *typer) typeArgs(n treesitter.Node, tc tctx) []rmem {
	args, ok := ty.child(n, "type_arguments")
	if !ok {
		return nil
	}
	var out []rmem
	for i := range args.NamedChildCount() {
		c, ok := args.NamedChild(i)
		if !ok {
			continue
		}
		m := rmem{kind: model.MemberTypeArg}
		switch ty.w.kind(c) {
		case "lifetime", "line_comment", "block_comment":
			continue
		case "type_binding":
			nm := ty.must(c, "name")
			m.name, m.t = ty.w.text(nm), ty.fieldType(c, "type", tc)
		case "trait_bounds":
			m.t = ty.bounds(ty.boundNodes(c), tc)
		case "block", "integer_literal", "string_literal", "boolean_literal", "char_literal", "float_literal", "negative_literal":
			m.t = ty.noType(c, model.ReasonNotBuilt)
		default:
			m.t = ty.typ(c, tc)
		}
		out = append(out, m)
	}
	return out
}

// typeSegments are a type or value path's segments (false for a path through a generic or qualified type).
func (ty *typer) typeSegments(n treesitter.Node) ([]string, bool) {
	switch ty.w.kind(n) {
	case "scoped_type_identifier", "scoped_identifier":
		var out []string
		if p, ok := ty.child(n, "path"); ok {
			s, ok := ty.typeSegments(p)
			if !ok {
				return nil, false
			}
			out = s
		} else {
			out = []string{""}
		}
		nm := ty.must(n, "name")
		return append(out, ty.w.text(nm)), true
	case "type_identifier", "identifier", "crate", "self", "super", "metavariable":
		return []string{ty.w.text(n)}, true
	}
	return nil, false
}

// pathType resolves a type path: a generic parameter in scope, Self, or a path of the crate, a workspace crate or
// a crate outside it (named by crate and path, Open MissingDependency), applied to args when given; the segments
// after a type are its associated type (Type::Item). A path through a qualified type (<T as Tr>::X) is read as
// the associated type of T.
func (ty *typer) pathType(n treesitter.Node, args []rmem, tc tctx) *rt {
	if ty.w.kind(n) == "scoped_type_identifier" {
		if p, ok := ty.child(n, "path"); ok && ty.w.kind(p) == "bracketed_type" {
			return ty.qualified(n, p, tc)
		}
	}
	segs, ok := ty.typeSegments(n)
	if !ok {
		return ty.noType(n, model.ReasonUnsupportedConstruct)
	}
	if base, ok := ty.local(segs[0], tc); ok {
		if len(segs) == 1 {
			return base
		}
		return memberT(base, translate.SymSpec{Kind: model.SymType, Pkg: ty.unitID, Name: strings.Join(segs[1:], "::")})
	}
	r := ty.resolvePath(tc, segs, nsType)
	e, ok := pick(r.entries)
	if !ok || !e.external && e.kind != eStruct && e.kind != eEnum && e.kind != eUnion && e.kind != eTrait && e.kind != eAlias &&
		e.kind != eForeignType {
		reason := r.reason
		if reason == model.ReasonInvalid || reason == model.ReasonMissingDependency {
			reason = model.ReasonTypeCheckError
		}
		return ty.noType(n, reason)
	}
	sym := translate.SymSpec{Kind: model.SymType, Pkg: e.crate, Name: e.path}
	t := entryT(e)
	if e.external {
		ty.note(model.UnresolvedType, ty.w.text(n), model.ReasonMissingDependency, &sym, n)
	}
	if len(args) > 0 {
		t.kind, t.mems = model.TypeInstance, args
	}
	if len(r.assoc) > 0 {
		return memberT(t, translate.SymSpec{Kind: model.SymType, Pkg: e.crate, Name: strings.Join(r.assoc, "::"), Recv: e.path})
	}
	return t
}

// local is a generic parameter in scope or Self.
func (ty *typer) local(name string, tc tctx) (*rt, bool) {
	if name == "Self" && tc.self != nil {
		return tc.self, true
	}
	for i := len(tc.params) - 1; i >= 0; i-- {
		if owner, ok := tc.params[i][name]; ok {
			s := translate.SymSpec{Kind: model.SymType, Pkg: ty.unitID, Name: name, Recv: owner}
			return &rt{kind: model.TypeParam, sym: &s}, true
		}
	}
	return nil, false
}

// memberT is the associated type s selected on base.
func memberT(base *rt, s translate.SymSpec) *rt {
	return &rt{kind: model.TypeMemberType, elem: base, sym: &s}
}

// qualified is <T as Tr>::Name: the associated type Name of T, declared by the trait Tr.
func (ty *typer) qualified(n, br treesitter.Node, tc tctx) *rt {
	var base *rt
	trait := ""
	for i := range br.NamedChildCount() {
		c, ok := br.NamedChild(i)
		if !ok {
			continue
		}
		if ty.w.kind(c) == "qualified_type" {
			base = ty.fieldType(c, "type", tc)
			if a, ok := ty.child(c, "alias"); ok {
				trait = ty.w.text(a)
			}
			continue
		}
		base = ty.typ(c, tc)
	}
	nm := ty.must(n, "name")
	if base == nil {
		return ty.noType(n, model.ReasonUnsupportedConstruct)
	}
	return memberT(base, translate.SymSpec{Kind: model.SymType, Pkg: ty.unitID, Name: ty.w.text(nm), Recv: trait})
}

// must is a child the grammar requires: when it is missing (a syntax gap in its place), the translation fails
// loudly (missing is set) and n itself stands in, so nothing reads a node that does not exist.
func (ty *typer) must(n treesitter.Node, field string) treesitter.Node {
	if c, ok := ty.child(n, field); ok {
		return c
	}
	ty.miss(n, field)
	return n
}

// nth is the i-th named child the grammar requires (as must).
func (ty *typer) nth(n treesitter.Node, i int) treesitter.Node {
	if c, ok := n.NamedChild(i); ok {
		return c
	}
	ty.miss(n, "child "+strconv.Itoa(i))
	return n
}

func (ty *typer) miss(n treesitter.Node, what string) {
	if ty.missing == nil {
		ty.missing = fmt.Errorf("%s at offset %d has no %s", ty.w.kind(n), n.Start(), what)
	}
}
