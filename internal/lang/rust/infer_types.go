package rust

import "github.com/corbulo-ai/scrinia/internal/model"

// complete reports a type with no unknown part.
func complete(t *rt) bool {
	if t == nil || t.kind == model.TypeUnresolved {
		return false
	}
	if t.kind == model.TypeArray && t.lenParam {
		return false
	}
	if t.elem != nil && !complete(t.elem) {
		return false
	}
	for _, m := range t.mems {
		if !complete(m.t) {
			return false
		}
	}
	return true
}

// exactTarget reports an expected type the value must have exactly: complete, and with no part a coercion
// reaches (a reference or pointer: deref and unsizing coercions; dyn and slices: unsizing; functions: closures and
// fn items coerce to fn pointers).
func exactTarget(t *rt) bool {
	if !complete(t) {
		return false
	}
	var ok func(t *rt) bool
	ok = func(t *rt) bool {
		if k := t.kind; k == model.TypePointer || k == model.TypeInterface || k == model.TypeSlice || k == model.TypeFunc {
			return false
		}
		if t.elem != nil && !ok(t.elem) {
			return false
		}
		for _, m := range t.mems {
			if !ok(m.t) {
				return false
			}
		}
		return true
	}
	return ok(t)
}

// fill is base with its unknown parts taken from s, when s agrees with base's known parts; a base with no type
// is s.
func fill(base, s *rt) (*rt, bool) {
	if base == nil || base.kind == model.TypeUnresolved {
		return s, s != nil
	}
	if s == nil || s.kind == model.TypeUnresolved {
		return base, true
	}
	nominal := func(k model.TypeKind) bool { return k == model.TypeNamed || k == model.TypeInstance }
	if base.kind != s.kind && (!nominal(base.kind) || !nominal(s.kind)) {
		return nil, false
	}
	if !sameHead(base, s) {
		return nil, false
	}
	c := *base
	if base.elem != nil {
		e, ok := fill(base.elem, s.elem)
		if !ok {
			return nil, false
		}
		c.elem = e
	}
	c.mems = nil
	sm := s.mems
	for i, m := range base.mems {
		if i < len(sm) {
			t, ok := fill(m.t, sm[i].t)
			if !ok {
				return nil, false
			}
			m.t = t
		}
		c.mems = append(c.mems, m)
	}
	return &c, true
}

// sameHead reports two types of one constructor (the same primitive, pointer form, nominal type or arity).
func sameHead(a, b *rt) bool {
	k := a.kind
	if k == model.TypeBasic {
		return a.basic == b.basic && a.bits == b.bits && (a.prim == "" || b.prim == "" || a.prim == b.prim)
	}
	if k == model.TypePointer {
		return a.mut == b.mut && a.raw == b.raw
	}
	if k == model.TypeArray {
		return a.n == b.n || a.lenParam || b.lenParam
	}
	if k == model.TypeNamed || k == model.TypeInstance || k == model.TypeParam {
		return a.sym != nil && b.sym != nil && a.sym.Pkg == b.sym.Pkg && a.sym.Name == b.sym.Name && a.sym.Recv == b.sym.Recv
	}
	if k == model.TypeTuple || k == model.TypeFunc || k == model.TypeInterface {
		return len(a.mems) == len(b.mems)
	}
	return true
}

// equalType reports two complete types equal.
func equalType(a, b *rt) bool {
	t, ok := fill(a, b)
	return ok && complete(t) && sameShape(t, a) && sameShape(t, b)
}

// sameShape reports a and b identical in every part.
func sameShape(a, b *rt) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.kind != b.kind || !sameHead(a, b) || len(a.mems) != len(b.mems) {
		return false
	}
	if !sameShape(a.elem, b.elem) {
		return false
	}
	for i := range a.mems {
		if !sameShape(a.mems[i].t, b.mems[i].t) {
			return false
		}
	}
	return true
}

// names reports a type naming one of the parameters vars (an impl's parameter the call did not bind).
func names(t *rt, vars map[string]bool) bool {
	if t == nil {
		return false
	}
	if t.kind == model.TypeParam && vars[paramKey(t.sym.Recv, t.sym.Name)] {
		return true
	}
	if names(t.elem, vars) {
		return true
	}
	for _, m := range t.mems {
		if names(m.t, vars) {
			return true
		}
	}
	return false
}
