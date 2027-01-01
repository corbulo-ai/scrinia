package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// bindingType is a binding's declared type: its annotation; a function or class
// declaration's own type; an unannotated parameter's contextual one; an unannotated variable's initialiser's static type (body_static.go). Otherwise not
// established.
func (f *fn) bindingType(b int) model.TypeIx {
	s := f.s
	bd := &f.m.b.binds[b]
	id := bd.node
	p := s.parent[id]
	switch k := s.k(p); {
	case (k == "function_declaration" || k == "generator_function_declaration") && s.child(p, "name") == id:
		return f.w.funcType(p, false)
	case (k == "class_declaration" || k == "abstract_class_declaration" || k == "class") && s.child(p, "name") == id:
		if d, ok := f.m.index().declAt[p]; ok {
			return f.meta(f.named(symOf(f.m.path, &f.m.decls[d])))
		}
	case k == "variable_declarator" && s.child(p, "name") == id:
		if how, tn := annotated(s, p); how == tyNode {
			return f.w.typ(tn)
		}
		if bd.kind == bConst || bd.kind == bLet || bd.kind == bVar {
			// a binding of a function reads callback bodies of its own group (its key holds their source); a
			// module's only signatures (what other groups' keys hold of it)
			return f.initType(b, &sctx{bodies: !f.m.isGlobal(b)})
		}
	case k == "required_parameter" || k == "optional_parameter":
		if how, tn := annotated(s, p); how == tyNode {
			return f.w.typ(tn)
		}
		if s.child(p, "pattern") == id && s.child(p, "value") == noNode {
			return f.paramContext(p) // what the code around its callback gives it, for a closure inside that reads it too
		}
	default:
		return f.patternBinding(b)
	}
	return f.unknown()
}

// patternBinding is the type of binding b bound by a pattern: the part of the destructured value it receives. A
// binding asked for again while its pattern's value is being typed is referenced in its own initialiser (const
// { a } = make({ done: () => use(a) })): as for a plain variable (initType), TypeScript gives it an implicit any
// and reports TS7022, so it is an unresolved type with reason TypeCheckError — the revisit is the stop (each
// binding's typing starts a context of its own, so no depth bounds the cycle).
func (f *fn) patternBinding(b int) model.TypeIx {
	if f.typing[b] {
		return f.w.unresolvedType(f.m.b.binds[b].node, model.ReasonTypeCheckError, model.NoSym)
	}
	if f.typing == nil {
		f.typing = map[int]bool{}
	}
	f.typing[b] = true
	defer delete(f.typing, b)
	return f.patternType(f.m.b.binds[b].node, &sctx{bodies: !f.m.isGlobal(b)})
}

// unwrapParens skips parentheses around an expression (a type assertion is a claim, not a construction).
func (s *syntax) unwrapParens(n nid) nid {
	for n != noNode && s.k(n) == "parenthesized_expression" {
		ch := s.children(n)
		if len(ch) == 0 {
			return n
		}
		n = ch[0]
	}
	return n
}
