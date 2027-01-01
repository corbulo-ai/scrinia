package typescript

import (
	"math"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// predefined are TypeScript's keyword types.
var predefined = map[string]model.BasicKind{"any": model.BasicAny, "unknown": model.BasicUnknown, "never": model.BasicNever,
	"void": model.BasicVoid, "undefined": model.BasicUndefined, "null": model.BasicUntypedNil, "string": model.BasicString,
	"number": model.BasicFloat, "boolean": model.BasicBool, "symbol": model.BasicSymbol, "unique symbol": model.BasicSymbol,
	"bigint": model.BasicBigInt, "object": model.BasicObject}

func spec(k model.TypeKind) model.TypeSpec {
	return model.TypeSpec{Kind: k, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
}

func (w *fragWriter) basic(b model.BasicKind) model.TypeIx {
	t := spec(model.TypeBasic)
	t.Basic = b
	if b == model.BasicFloat {
		t.Bits = 64
	}
	return w.t.Type(t)
}

// undeclared is the type of a member whose type the source does not declare (an unannotated parameter or result
// in a signature): unresolved, with no record, as inference is not this phase's.
func (w *fragWriter) undeclared() model.TypeIx { return w.t.Type(spec(model.TypeUnresolved)) }

// unresolvedType records a type the index does not evaluate or cannot name, with its reason.
func (w *fragWriter) unresolvedType(n nid, r model.Reason, sym model.SymIx) model.TypeIx {
	t := spec(model.TypeUnresolved)
	t.Sym = sym
	if w.recorded == nil {
		w.recorded = map[nid]bool{}
	}
	if w.recorded[n] {
		return w.t.Type(t)
	}
	w.recorded[n] = true
	w.t.AddUnresolved(model.UnresolvedSpec{Kind: model.UnresolvedType, Name: w.t.String(w.m.s.text(n)), Reason: r,
		Site: w.m.s.site(n), Sym: sym, Op: model.NoOp})
	return w.t.Type(t)
}

func (w *fragWriter) member(k model.MemberKind, name string, t model.TypeIx, f model.MemberFlags) model.MemberSpec {
	return model.MemberSpec{Kind: k, Name: w.t.OptString(name), Type: t, Tag: model.NoStr, Flags: f}
}

// typ maps a type node to a model type (declared types; anything that needs
// evaluation is TypeUnresolved MissingType).
func (w *fragWriter) typ(n nid) model.TypeIx {
	s := w.m.s
	if n == noNode {
		return w.undeclared()
	}
	switch k := s.k(n); k {
	case "predefined_type":
		if b, ok := predefined[s.text(n)]; ok {
			return w.basic(b)
		}
	case "type_annotation", "opting_type_annotation", "parenthesized_type", "optional_type", "rest_type":
		return w.typ(lastChild(s, n))
	case "type_identifier", "nested_type_identifier", "generic_type":
		if b, ok := predefined[s.text(n)]; ok && s.k(n) == "type_identifier" {
			if i, bound := w.m.b.refAt[n]; !bound || w.m.b.refs[i].kind == refGlobal {
				return w.basic(b) // a keyword type the grammar reads as a name (bigint)
			}
		}
		return w.typeName(n)
	case "this_type":
		if c := w.enclosingClass(n); c >= 0 {
			return w.receiver(c)
		}
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	case "union_type", "intersection_type":
		t := spec(model.TypeUnion)
		if k == "intersection_type" {
			t.Kind = model.TypeIntersection
		}
		for _, c := range w.flatten(n, k) {
			t.Members = append(t.Members, w.member(model.MemberTerm, "", w.typ(c), 0))
		}
		return w.t.Type(t)
	case "array_type":
		t := spec(model.TypeSlice)
		t.Elem = w.typ(lastChild(s, n))
		return w.t.Type(t)
	case "readonly_type":
		inner := lastChild(s, n)
		ik := s.k(inner)
		if ik == "array_type" || ik == "tuple_type" {
			t := w.typeSpecOf(inner)
			t.Flags |= model.TypeReadOnly
			return w.t.Type(t)
		}
		return w.typ(inner)
	case "tuple_type":
		return w.t.Type(w.typeSpecOf(n))
	case "function_type":
		return w.funcType(n, false)
	case "constructor_type":
		t := spec(model.TypeInterface)
		t.Members = []model.MemberSpec{w.member(model.MemberConstructSignature, "", w.funcType(n, false), 0)}
		return w.t.Type(t)
	case "object_type":
		return w.objectType(n, noNode)
	case "literal_type":
		return w.literal(n)
	case "lookup_type":
		return w.lookup(n)
	case "type_predicate":
		return w.basic(model.BasicBool)
	case "asserts":
		return w.basic(model.BasicVoid)
	case "member_expression":
		return w.importType(n)
	case "type_query":
		return w.typeQuery(n)
	case "existential_type", "flow_maybe_type":
		return w.unresolvedType(n, model.ReasonUnsupportedConstruct, model.NoSym)
	}
	return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
}

// typeSpecOf is the spec of an array or tuple type (for a read-only one).
func (w *fragWriter) typeSpecOf(n nid) model.TypeSpec {
	s := w.m.s
	if s.k(n) == "array_type" {
		t := spec(model.TypeSlice)
		t.Elem = w.typ(lastChild(s, n))
		return t
	}
	t := spec(model.TypeTuple)
	for _, c := range s.children(n) {
		var f model.MemberFlags
		name := ""
		el := c
		switch s.k(c) {
		case "optional_type":
			f = model.MemberOptional
		case "rest_type":
			t.Flags |= model.TypeVariadic
		case "required_parameter", "optional_parameter":
			if s.k(c) == "optional_parameter" {
				f = model.MemberOptional
			}
			if nm := s.child(c, "name"); nm != noNode {
				if s.k(nm) == "rest_pattern" {
					t.Flags |= model.TypeVariadic
				} else {
					name = s.text(nm)
				}
			}
			el = s.child(c, "type")
		}
		t.Members = append(t.Members, w.member(model.MemberSlot, name, w.typ(el), f))
	}
	return t
}

// flatten lists the terms of nested unions (or intersections) of one kind.
func (w *fragWriter) flatten(n nid, k string) []nid {
	var out []nid
	for _, c := range w.m.s.children(n) {
		if w.m.s.k(c) == k {
			out = append(out, w.flatten(c, k)...)
			continue
		}
		out = append(out, c)
	}
	return out
}

// funcType is the signature of a function-like node: its parameters (a this parameter excluded) and, unless a
// constructor (noResult), its result.
func (w *fragWriter) funcType(n nid, noResult bool) model.TypeIx {
	s := w.m.s
	t := spec(model.TypeFunc)
	if ps := s.child(n, "parameters"); ps != noNode {
		for _, p := range s.children(ps) {
			if pat := s.child(p, "pattern"); pat != noNode && s.k(pat) == "this" {
				continue
			}
			pt := w.undeclared()
			if how, tn := annotated(s, p); how == tyNode {
				pt = w.typ(tn)
			}
			var f model.MemberFlags
			if s.k(p) == "optional_parameter" || s.child(p, "value") != noNode || s.k(p) == "assignment_pattern" {
				f = model.MemberOptional
			}
			if pat := s.child(p, "pattern"); s.k(pat) == "rest_pattern" || s.k(p) == "rest_pattern" {
				t.Flags |= model.TypeVariadic
			}
			t.Members = append(t.Members, w.member(model.MemberParam, "", pt, f))
		}
	} else if p := s.child(n, "parameter"); p != noNode {
		t.Members = append(t.Members, w.member(model.MemberParam, "", w.undeclared(), 0))
	}
	if !noResult {
		t.Members = append(t.Members, w.member(model.MemberResult, "", w.resultType(n), 0))
	}
	return w.t.Type(t)
}

// resultType is a function-like node's declared result: its return type (a type predicate is boolean, an
// assertion void), or undeclared.
func (w *fragWriter) resultType(n nid) model.TypeIx {
	s := w.m.s
	rt := s.child(n, "return_type")
	if rt == noNode {
		if k := s.k(n); k == "construct_signature" || k == "constructor_type" {
			rt = s.child(n, "type")
		} else {
			return w.undeclared()
		}
	}
	switch s.k(rt) {
	case "type_predicate_annotation":
		return w.basic(model.BasicBool)
	case "asserts_annotation":
		return w.basic(model.BasicVoid)
	}
	return w.typ(rt)
}

// literal is a literal type: its value and the type it belongs to (null and undefined are their basic types).
func (w *fragWriter) literal(n nid) model.TypeIx {
	s := w.m.s
	v := lastChild(s, n)
	t := spec(model.TypeLiteral)
	switch s.k(v) {
	case "null":
		return w.basic(model.BasicUntypedNil)
	case "undefined":
		return w.basic(model.BasicUndefined)
	case "true", "false":
		t.Elem = w.basic(model.BasicBool)
		bits := uint64(0)
		if s.k(v) == "true" {
			bits = 1
		}
		t.Lit = w.t.Lit(model.LitBool, bits, "")
	case "string", "template_string":
		str, ok := s.str(v)
		if !ok {
			return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
		}
		t.Elem = w.basic(model.BasicString)
		t.Lit = w.t.Lit(model.LitString, 0, str)
	case "number", "unary_expression":
		f, ok := (&enumEval{s: s, values: map[string]constant{}}).eval(v)
		if !ok || !f.isNum {
			return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
		}
		t.Elem = w.basic(model.BasicFloat)
		t.Lit = w.t.Lit(model.LitFloat, math.Float64bits(f.num), "")
	default:
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	return w.t.Type(t)
}

// lookup is an indexed access T['k']: the member k of the named type T; any other index needs evaluation.
func (w *fragWriter) lookup(n nid) model.TypeIx {
	s := w.m.s
	ch := s.children(n)
	if len(ch) != 2 || s.k(ch[1]) != "literal_type" {
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	key, ok := s.str(lastChild(s, ch[1]))
	owner, named := w.typeSym(ch[0])
	if !named && owner.Kind == model.SymUnknown && owner.Pkg != w.m.path && owner.Pkg != "" {
		named = true // a member of a type imported from a module nothing provides: the import records it
	}
	if !ok || !named {
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	t := spec(model.TypeMemberType)
	t.Elem = w.typ(ch[0])
	t.Sym = w.t.Sym(translate.SymSpec{Kind: model.SymField, Pkg: owner.Pkg, Name: key, Recv: joinRecv(owner.Recv, owner.Name)})
	return w.t.Type(t)
}

// typeQuery is typeof x / typeof a.b in a type position: the declared type of a value, which needs evaluation
// (TypeUnresolved MissingType with its record), naming the value's declaring identity so a reader that evaluates it
// (body typing) can read that value's declared type.
func (w *fragWriter) typeQuery(n nid) model.TypeIx {
	s := w.m.s
	ch := s.children(n)
	if len(ch) != 1 {
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	var parts []nid
	switch e := ch[0]; s.k(e) {
	case "identifier":
		parts = []nid{e}
	case "member_expression":
		for x := e; ; {
			if s.k(x) == "identifier" {
				parts = append([]nid{x}, parts...)
				break
			}
			if s.k(x) != "member_expression" {
				return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
			}
			parts = append([]nid{s.child(x, "property")}, parts...)
			x = s.child(x, "object")
		}
	default:
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	if len(parts) == 1 {
		sym, tp, out := w.refSym(parts[0], spValue)
		if tp != "" || (out != exExact && out != exNamespace) {
			return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
		}
		return w.queryOf(n, sym)
	}
	sym, ok := w.qualified(parts, spValue)
	if !ok {
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	return w.queryOf(n, sym)
}

// queryOf is the type of the value that type query n names as sym: of a class, the class's own side; any other value's is read where its
// declaration is.
func (w *fragWriter) queryOf(n nid, sym translate.SymSpec) model.TypeIx {
	if sym.Kind != model.SymType {
		return w.unresolvedType(n, model.ReasonMissingType, w.t.Sym(sym))
	}
	named, meta := spec(model.TypeNamed), spec(model.TypeMeta)
	named.Sym = w.t.Sym(sym)
	meta.Elem = w.t.Type(named)
	return w.t.Type(meta)
}
