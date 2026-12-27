package rust

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// binding binds the type parameters vars to types while matching a pattern against a type.
type binding struct {
	vars    map[string]bool
	set     map[string]*rt
	unknown bool // a type matched was unknown: the match is not certain
}

// The binding owns a copy of vars: a caller adds Self to it, and an impl's vars are shared by every lookup (the
// shapes' impls by every unit's, concurrently).
func newBinding(vars map[string]bool) *binding {
	own := make(map[string]bool, len(vars)+1)
	for k, v := range vars {
		own[k] = v
	}
	return &binding{vars: own, set: map[string]*rt{}}
}

// unify matches pattern p against type t, binding p's parameters; an unknown t matches (unknown is set).
func (b *binding) unify(p, t *rt) bool {
	if p == nil || t == nil {
		return p == t
	}
	if p.kind == model.TypeParam {
		k := paramKey(p.sym.Recv, p.sym.Name)
		if b.vars[k] {
			if prev, ok := b.set[k]; ok {
				return sameType(prev, t)
			}
			b.set[k] = t
			return true
		}
	}
	if t.kind == model.TypeUnresolved {
		b.unknown = true
		return true
	}
	nominal := func(k model.TypeKind) bool { return k == model.TypeNamed || k == model.TypeInstance }
	if p.kind != t.kind && (!nominal(p.kind) || !nominal(t.kind)) {
		return false
	}
	switch p.kind {
	case model.TypeBasic:
		return p.basic == t.basic && p.bits == t.bits && (p.prim == "" || t.prim == "" || p.prim == t.prim)
	case model.TypePointer:
		return p.mut == t.mut && p.raw == t.raw && b.unify(p.elem, t.elem)
	case model.TypeSlice:
		return b.unify(p.elem, t.elem)
	case model.TypeArray:
		return (p.lenParam || p.n == t.n) && b.unify(p.elem, t.elem)
	case model.TypeParam:
		return p.sym.Pkg == t.sym.Pkg && p.sym.Name == t.sym.Name && p.sym.Recv == t.sym.Recv
	case model.TypeNamed, model.TypeInstance:
		pa, ta := p.args(), t.args()
		if p.sym.Pkg != t.sym.Pkg || p.sym.Name != t.sym.Name {
			return false
		}
		for i := range min(len(pa), len(ta)) { // a trailing argument left out is its parameter's default (Vec<T> = Vec<T, Global>)
			if !b.unify(pa[i], ta[i]) {
				return false
			}
		}
		return true
	case model.TypeTuple, model.TypeInterface, model.TypeFunc:
		if len(p.mems) != len(t.mems) {
			return false
		}
		for i := range p.mems {
			if !b.unify(p.mems[i].t, t.mems[i].t) {
				return false
			}
		}
		return true
	case model.TypeChan, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeStruct, model.TypeUnion, model.TypeUnresolved, model.TypeVariant: // every other kind: none
	}
	return false
}

// selfUnknown reports that receiver pattern rp matched type t (unify) only because t is unknown where rp holds the
// impl's self type self: whose method the call names is then not known. Any impl's `self: Pin<&mut Self>` method
// matches a Pin<&mut ?>, and any `&self` method a &?.
func selfUnknown(rp, t, self *rt) bool {
	if rp == nil || t == nil || self == nil {
		return false
	}
	if t.kind == model.TypeUnresolved {
		return rp == self || rp.sym != nil && self.sym != nil && rp.sym.Pkg == self.sym.Pkg && rp.sym.Name == self.sym.Name
	}
	if selfUnknown(rp.elem, t.elem, self) {
		return true
	}
	for i := range min(len(rp.mems), len(t.mems)) {
		if selfUnknown(rp.mems[i].t, t.mems[i].t, self) {
			return true
		}
	}
	return false
}

// sameType reports two types equal (unknown matching anything).
func sameType(a, c *rt) bool {
	return newBinding(nil).unify(a, c)
}

// subst is t with the bound parameters replaced.
func (b *binding) subst(t *rt) *rt {
	if t == nil {
		return nil
	}
	if t.kind == model.TypeParam {
		if v, ok := b.set[paramKey(t.sym.Recv, t.sym.Name)]; ok {
			return v
		}
		return t
	}
	c := *t
	c.elem = b.subst(t.elem)
	c.mems = nil
	for _, m := range t.mems {
		m.t = b.subst(m.t)
		c.mems = append(c.mems, m)
	}
	return &c
}

// visibleParams replaces the type parameters in t that the body cannot name (a callee's own, not bound by the
// call) with unknown: their argument is inferred, which this stage does not do.
func (x *bx) visibleParams(t *rt) *rt {
	if t == nil {
		return nil
	}
	if t.kind == model.TypeParam {
		for _, ps := range x.tc.params {
			if owner, ok := ps[t.sym.Name]; ok && owner == t.sym.Recv {
				return t
			}
		}
		if x.tc.self != nil && t.sym.Name == "Self" {
			return t
		}
		return unresolvedT()
	}
	c := *t
	c.elem = x.visibleParams(t.elem)
	c.mems = nil
	for _, m := range t.mems {
		m.t = x.visibleParams(m.t)
		c.mems = append(c.mems, m)
	}
	return &c
}

// headOf names a type as the owner of a method of another crate (std's): its crate and path, or the language's
// name of a primitive, slice or array; false for a type without one.
func headOf(t *rt) (pkg, name string, ok bool) {
	t = t.deref()
	switch {
	case t == nil:
		return "", "", false
	case t.sym != nil && (t.kind == model.TypeNamed || t.kind == model.TypeInstance):
		return t.sym.Pkg, t.sym.Name, true
	case t.kind == model.TypeBasic:
		if t.prim != "" {
			return "core", t.prim, true // a primitive's inherent methods are core's
		}
		return "core", basicName(t), true
	case t.kind == model.TypeSlice:
		return "core", "slice", true
	case t.kind == model.TypeArray:
		return "core", "array", true
	}
	return "", "", false
}

// basicName is a primitive's name from its class and width (char reads as u32: they share both).
func basicName(t *rt) string {
	switch t.basic {
	case model.BasicBool:
		return "bool"
	case model.BasicString:
		return "str"
	case model.BasicInt, model.BasicUint, model.BasicFloat:
		p := map[model.BasicKind]string{model.BasicInt: "i", model.BasicUint: "u", model.BasicFloat: "f"}[t.basic]
		if t.bits == 0 {
			return p + "size"
		}
		return p + strconv.Itoa(int(t.bits))
	case model.BasicAny, model.BasicBigInt, model.BasicComplex, model.BasicNever, model.BasicObject, model.BasicSymbol, model.BasicUndefined, model.BasicUnknown, model.BasicUnsafePointer, model.BasicUntypedBool, model.BasicUntypedFloat, model.BasicUntypedInt, model.BasicUntypedNil, model.BasicUntypedRune, model.BasicUntypedString, model.BasicVoid: // every other kind: none
	}
	return t.basic.String()
}
