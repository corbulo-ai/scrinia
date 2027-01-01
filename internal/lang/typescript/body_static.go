package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The static typer (LANG2 note §1.2): the type an expression has, read from its syntax and the declarations in
// reach without translating it. Body translation types the values it emits itself (fn.vt); the static typer types
// what translation has not reached: the initialiser of a binding read before (or outside) the body that defines it,
// and a callback's result where a call infers a type parameter from it (arr.map(x => x.id) instantiates U with
// x.id's type). It never reads into the body of a callable unless asked to (bodies: a callback argument of the
// group being translated), so what it states of a module's declarations rests only on their signatures (what the
// unit's keys hold).

// sctx is one static typing: the parameter types a callback's context gives (binding → type) and whether callable
// bodies may be read. The bindings being typed are the function's (fn.typing), not one typing's: a binding's
// declared type starts a typing of its own (bindingType), and a cycle through it must still be seen.
type sctx struct {
	params map[int]model.TypeIx
	bodies bool
}

// staticType is expression n's type (not established when its syntax and the declarations do not state it), read as
// deep as the expression is written: the typer steps into n's parts and a callback's body (each a part of the
// syntax tree), and to another place only through a binding, whose revisit is a cyclic initialiser (fn.typing).
func (f *fn) staticType(n nid, c *sctx) model.TypeIx {
	s := f.s
	if n == noNode || s.flags[n]&(nError|nMissing) != 0 {
		return f.unknown()
	}
	switch s.k(n) {
	case "parenthesized_expression":
		return f.staticType(lastChild(s, n), c)
	case "number":
		return f.number()
	case "string", "template_string":
		return f.str()
	case "true", "false":
		return f.boolean()
	case "regex":
		return f.named(regExpType)
	case "null":
		return f.basic(model.BasicUntypedNil)
	case "undefined":
		return f.basic(model.BasicUndefined)
	case "identifier":
		return f.staticIdent(n, c)
	case "member_expression":
		if s.optionalLink(n) || s.k(s.child(n, "object")) == "super" {
			return f.unknown()
		}
		if sym, p, ok := f.staticName(s.child(n, "object"), propName(s, n)); ok {
			t, _ := f.staticValue(sym, p)
			return t
		}
		return f.lookup(f.staticType(s.child(n, "object"), c), propName(s, n)).typ
	case "subscript_expression":
		return f.staticIndex(n, c)
	case "call_expression":
		return f.staticCall(n, c)
	case "new_expression":
		if cl, ok := f.classTarget(s.child(n, "constructor")); ok {
			if _, rt, ok := f.functionNew(cl, n); ok {
				return rt // a function run by new that returns an object: new's value is it (newExpr)
			}
			return f.named(cl.sym)
		}
		if t, ok := f.functionClass(s.child(n, "constructor")); ok {
			return t
		}
	case "await_expression":
		t, _ := f.awaited(f.staticType(lastChild(s, n), c))
		return t
	case "as_expression", "satisfies_expression", "type_assertion", "non_null_expression":
		return f.staticClaim(n, c)
	case "arrow_function", "function_expression":
		return f.staticFunc(n, nil, c)
	case "binary_expression":
		return f.staticBinary(n, c)
	case "unary_expression":
		switch f.opText(n) {
		case "!", "delete":
			return f.boolean()
		case "typeof":
			return f.str()
		case "void":
			return f.basic(model.BasicUndefined)
		}
		return f.number()
	case "ternary_expression":
		a, b := f.staticType(s.child(n, "consequence"), c), f.staticType(s.child(n, "alternative"), c)
		return f.unionType(a, b)
	case "array":
		return f.staticArray(n, c)
	case "object":
		return f.staticObject(n, c)
	}
	return f.unknown()
}

// staticIdent is a name's type: a callback parameter's contextual type, the type its body translation established
// for a local defined so far, its declared type, an unannotated never-written binding's initialiser's, an import's
// or an environment global's declared type.
func (f *fn) staticIdent(n nid, c *sctx) model.TypeIx {
	rf, ok := f.refOf(n)
	if !ok || rf.dynamic {
		return f.unknown()
	}
	switch rf.kind {
	case refGlobal:
		if rf.name == "undefined" {
			return f.basic(model.BasicUndefined)
		}
		t, _ := f.valueOf(f.globalValue(rf.name))
		return t
	case refBinding:
	default:
		return f.unknown()
	}
	b := rf.binding
	if t, ok := c.params[b]; ok {
		return t
	}
	pl := f.readPlace(b)
	switch pl.kind {
	case plImport:
		t, _ := f.importValue(pl)
		return t
	case plLocal:
		if l, ok := f.locals[pl.key]; ok && f.established(f.ltype[l]) {
			return f.ltype[l]
		}
	case plGlobal, plCapture, plClass:
	}
	if t := f.bindingType(b); f.established(t) {
		return t
	}
	return f.initType(b, c)
}

// initType is the type of an unannotated variable from its declarator's initialiser (TypeScript's declared type of
// it: a literal's widened). A binding asked for again while its initialiser is being typed is referenced in its own
// initialiser (const o = { m() { return o; } }): TypeScript gives it an implicit any and reports TS7022/TS7023 under
// noImplicitAny, so it is not established, an unresolved type with reason TypeCheckError — the revisit is the stop.
func (f *fn) initType(b int, c *sctx) model.TypeIx {
	s := f.s
	bd := &f.m.b.binds[b]
	p := s.parent[bd.node]
	if t, ok := f.constructedLocal(b, c); ok {
		return t
	}
	if (bd.written && bd.kind == bConst) || s.k(p) != "variable_declarator" || s.child(p, "name") != bd.node ||
		s.child(p, "value") == noNode {
		return f.unknown()
	}
	if f.rebuiltLater(b) {
		return f.unknown()
	}
	if f.typing[b] {
		return f.w.unresolvedType(bd.node, model.ReasonTypeCheckError, model.NoSym)
	}
	if v := s.unwrapParens(s.child(p, "value")); s.k(v) == "object" && bd.kind == bConst && f.m.isGlobal(b) &&
		f.m.b.scopes[bd.scope].kind == scModule {
		// the object a module const holds: its members are declared as the const's (object literal members are
		// named on their owner)
		return f.named(objectOwner(f.m.path, bd.name))
	}
	if f.typing == nil {
		f.typing = map[int]bool{}
	}
	f.typing[b] = true
	defer delete(f.typing, b)
	return f.widen(f.staticType(s.child(p, "value"), c))
}

// objectOwner is the type of the object literal a module const name holds: named by the owner its members are
// declared under.
func objectOwner(pkg, name string) translate.SymSpec {
	return translate.SymSpec{Kind: model.SymType, Pkg: pkg, Name: name}
}

// staticIndex is o[k]: a string key's member, an array's element, a tuple's slot at a literal index.
func (f *fn) staticIndex(n nid, c *sctx) model.TypeIx {
	s := f.s
	if s.optionalLink(n) {
		return f.unknown()
	}
	base := f.staticType(s.child(n, "object"), c)
	idx := s.unwrapParens(s.child(n, "index"))
	if name, ok := s.str(idx); ok {
		return f.lookup(base, name).typ
	}
	return f.indexType(base, idx)
}

// indexType is the element a computed key reads of a value of type base: an array's element, a tuple's slot at a
// literal index (not established for any other).
func (f *fn) indexType(base model.TypeIx, idx nid) model.TypeIx {
	sp, ok := f.tb.specs[base]
	switch {
	case !ok:
	case sp.Kind == model.TypeSlice:
		return sp.Elem
	case sp.Kind != model.TypeTuple:
		if v, ok := f.recordValue(base); ok {
			return v
		}
	case sp.Kind == model.TypeTuple && f.s.k(idx) == "number":
		if k, ok := parseNumber(f.s.text(idx)); ok && k >= 0 && int(k) < len(sp.Members) && float64(int(k)) == k {
			return sp.Members[int(k)].Type
		}
	}
	return f.unknown()
}

// staticClaim is x as T, <T>x (T), x satisfies T (x's own type) and x! (x's type without null and undefined).
func (f *fn) staticClaim(n nid, c *sctx) model.TypeIx {
	s := f.s
	ch := s.children(n)
	if len(ch) == 0 {
		return f.unknown()
	}
	switch s.k(n) {
	case "as_expression":
		if tn := ch[len(ch)-1]; len(ch) > 1 && s.text(tn) != "const" {
			return f.w.typ(tn)
		}
		return f.staticType(ch[0], c)
	case "type_assertion":
		return f.w.typ(ch[0])
	case "non_null_expression":
		return f.nonNull(f.staticType(ch[0], c))
	}
	return f.staticType(ch[0], c)
}

// nonNull is t without its null and undefined terms.
func (f *fn) nonNull(t model.TypeIx) model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeUnion {
		return t
	}
	var keep []model.MemberSpec
	for _, m := range sp.Members {
		if ms := f.tb.specs[m.Type]; ms.Kind == model.TypeBasic && (ms.Basic == model.BasicUntypedNil || ms.Basic == model.BasicUndefined) {
			continue
		}
		keep = append(keep, m)
	}
	switch len(keep) {
	case 0:
		return f.basic(model.BasicNever)
	case 1:
		return keep[0].Type
	}
	out := sp
	out.Members = keep
	return f.tb.Type(out)
}

// logicalType is the type of a && b, a || b or a ?? b with operand types a and b, as TypeScript types them: || and
// ?? drop null and undefined from the left operand's type (the right operand runs for those); an empty array
// literal on the right (never[]) adds nothing to an array type; operands that then agree are that type, and the
// established operands of || and ?? that differ are their union. && is the operands' type only when they agree
// (its value is the left operand's falsy part or the right operand). A lowered short circuit with no right node
// (lower_decorator, lower_enum) is typed the same way, without the literal case.
func (f *fn) logicalType(n nid, op string, a, b model.TypeIx) model.TypeIx {
	if op != "&&" {
		a = f.nonNull(a)
		if r := f.s.child(n, "right"); r != noNode && f.emptyArrayLiteral(r) && f.tb.specs[a].Kind == model.TypeSlice {
			return a
		}
	}
	if a == b {
		return a
	}
	if op != "&&" && f.established(a) && f.established(b) {
		return f.unionType(a, b)
	}
	return f.unknown()
}

// emptyArrayLiteral reports n an array literal with no elements ([], parenthesised or not).
func (f *fn) emptyArrayLiteral(n nid) bool {
	s := f.s
	n = s.unwrapParens(n)
	if s.k(n) != "array" {
		return false
	}
	for c := s.first[n]; c != noNode; c = s.next[c] {
		if s.flags[c]&nNamed != 0 && s.flags[c]&nExtra == 0 {
			return false
		}
	}
	return true
}

// staticBinary is a binary expression's type: comparisons and tests are booleans, arithmetic its left number's or
// bigint's type, + a string when either side is one; && || ?? their logicalType.
func (f *fn) staticBinary(n nid, c *sctx) model.TypeIx {
	s := f.s
	switch op := f.opText(n); op {
	case "==", "!=", "===", "!==", "<", ">", "<=", ">=", "instanceof", "in":
		return f.boolean()
	case "&&", "||", "??":
		return f.logicalType(n, op, f.staticType(s.child(n, "left"), c), f.staticType(s.child(n, "right"), c))
	case "+":
		a, b := f.staticType(s.child(n, "left"), c), f.staticType(s.child(n, "right"), c)
		if f.isBasic(a, model.BasicString) || f.isBasic(b, model.BasicString) {
			return f.str()
		}
		if f.isBasic(a, model.BasicFloat) && f.isBasic(b, model.BasicFloat) {
			return f.number()
		}
		return f.unknown()
	}
	a := f.staticType(s.child(n, "left"), c)
	if f.isBasic(a, model.BasicBigInt) || f.isBasic(a, model.BasicFloat) {
		return a
	}
	return f.unknown()
}

// isBasic reports t the basic type k.
func (f *fn) isBasic(t model.TypeIx, k model.BasicKind) bool {
	sp, ok := f.tb.specs[t]
	return ok && sp.Kind == model.TypeBasic && sp.Basic == k
}
