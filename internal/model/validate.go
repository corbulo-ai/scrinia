package model

import (
	"errors"
	"fmt"
	"reflect"
)

// validEnum reports whether v is a defined value of its enum. The Valid methods are generated (zz_enums.go); going
// through the interface keeps this hand-written file compilable without them, so the generator can always run.
func validEnum(v any) bool {
	e, ok := v.(interface{ Valid() bool })
	return ok && e.Valid()
}

// subValidator checks a Sub column value against its enum; it is installed by the generated code.
var subValidator func(SubEnum, uint8) bool

// Valid reports whether p is a well-formed provenance: a defined Basis and Completeness, and Weakest set exactly
// when Basis is BasisDerived (to a non-derived basis).
func (p Provenance) Valid() bool {
	if !validEnum(p.Basis) || !validEnum(p.Compl) {
		return false
	}
	if p.Why != ReasonInvalid && (!validEnum(p.Why) || p.Compl != CompletenessOpen) {
		return false
	}
	if p.Basis == BasisDerived {
		return validEnum(p.Weakest) && p.Weakest != BasisDerived
	}
	return p.Weakest == BasisInvalid
}

type checker struct {
	errs []error
}

func (c *checker) failf(format string, args ...any) {
	c.errs = append(c.errs, fmt.Errorf(format, args...))
}

// table checks that every column of a table (a struct whose fields are all slices) has as many rows as its first
// column, and reports whether they do.
func (c *checker) table(name string, t any) bool {
	v := reflect.ValueOf(t).Elem()
	n := v.Field(0).Len()
	ok := true
	for i := 1; i < v.NumField(); i++ {
		if l := v.Field(i).Len(); l != n {
			c.failf("%s: column %s has %d rows, want %d (as %s)", name, v.Type().Field(i).Name, l, n, v.Type().Field(0).Name)
			ok = false
		}
	}
	return ok
}

func (c *checker) span(what string, sp Span, n int) bool {
	if uint64(sp.Off)+uint64(sp.N) > uint64(n) {
		c.failf("%s: span [%d,+%d) outside %d rows", what, sp.Off, sp.N, n)
		return false
	}
	return true
}

func (c *checker) enum(what string, v any) {
	if !validEnum(v) {
		c.failf("%s: %v is not a defined %T", what, v, v)
	}
}

func (c *checker) str(what string, s StrIx, n int, optional bool) {
	if s == NoStr && optional {
		return
	}
	if int(s) >= n {
		c.failf("%s: string %d outside %d", what, s, n)
	}
}

// Validate checks every invariant of b that its types cannot express: column lengths, enum values, index ranges,
// operand kinds against the op schema, and the shape of every block exit. It reports every violation found.
func Validate(b *Body) error {
	var c checker
	c.strings(&b.Strings)
	ns := b.Strings.Len()
	c.locals(b, ns)
	c.syms(&b.Syms, ns)
	c.types(&b.Types, &b.TypeMembers, len(b.Syms.Kind), len(b.Lits.Kind), ns)
	c.lits(&b.Lits, ns)
	c.opaques(&b.Opaques, len(b.Syms.Kind), len(b.Ops.Kind))
	c.unresolveds(&b.Unresolveds, ns, len(b.Syms.Kind), len(b.Ops.Kind))
	c.ops(b)
	c.blocks(b)
	c.regions(b, ns)
	c.callArgs(b)
	c.expansions(b, ns)
	c.discards(b)
	c.interfaceTurns(b)
	c.prints(b)
	if err := errors.Join(c.errs...); err != nil {
		return fmt.Errorf("invalid body: %w", err)
	}
	return nil
}

func (c *checker) strings(s *Strings) {
	for i, sp := range s.Spans {
		c.span(fmt.Sprintf("string %d", i), sp, len(s.Bytes))
	}
}

func (c *checker) locals(b *Body, ns int) {
	l := &b.Locals
	if !c.table("Locals", l) {
		return
	}
	n := len(l.Name)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("local %d", i)
		c.enum(w, l.Role[i])
		c.enum(w, l.Flags[i])
		c.str(w, l.Name[i], ns, true)
		if int(l.Type[i]) >= len(b.Types.Kind) {
			c.failf("%s: type %d outside %d", w, l.Type[i], len(b.Types.Kind))
		}
	}
}

func (c *checker) syms(s *Syms, ns int) {
	if !c.table("Syms", s) {
		return
	}
	n := len(s.Kind)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("sym %d", i)
		c.enum(w, s.Kind[i])
		c.str(w, s.Pkg[i], ns, false)
		c.str(w, s.Name[i], ns, true)
		c.str(w, s.Recv[i], ns, true)
		c.str(w, s.Match[i], ns, true)
		c.str(w, s.Seal[i], ns, true)
		c.str(w, s.Overload[i], ns, true)
		c.enum(w, s.Flags[i])
	}
}

func (c *checker) types(t *Types, m *TypeMembers, nsym, nlit, ns int) {
	if !c.table("Types", t) || !c.table("TypeMembers", m) {
		return
	}
	n, nm := len(t.Kind), len(m.Kind)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("type %d", i)
		c.enum(w, t.Kind[i])
		c.enum(w, t.Flags[i])
		if loc := t.Flags[i] & (TypeLocStorage | TypeLocMemory | TypeLocCalldata); loc&(loc-1) != 0 {
			c.failf("%s: more than one data location", w)
		}
		if (t.Kind[i] == TypeBasic) != (t.Basic[i] != BasicInvalid) {
			c.failf("%s: basic kind %v does not match type kind %v", w, t.Basic[i], t.Kind[i])
		} else if t.Kind[i] == TypeBasic {
			c.enum(w, t.Basic[i])
		}
		for _, x := range []TypeIx{t.Elem[i], t.Key[i]} {
			if x != NoType && int(x) >= n {
				c.failf("%s: type %d outside %d", w, x, n)
			}
		}
		if t.Sym[i] != NoSym && int(t.Sym[i]) >= nsym {
			c.failf("%s: sym %d outside %d", w, t.Sym[i], nsym)
		}
		c.span(w+" members", t.Members[i], nm)
		c.typeFields(w, t, i, nlit)
	}
	for i := 0; i < nm; i++ {
		w := fmt.Sprintf("type member %d", i)
		c.enum(w, m.Kind[i])
		c.str(w, m.Name[i], ns, true)
		c.str(w, m.Tag[i], ns, true)
		c.enum(w, m.Flags[i])
		if int(m.Type[i]) >= n {
			c.failf("%s: type %d outside %d", w, m.Type[i], n)
		}
	}
}

func (c *checker) lits(l *Lits, ns int) {
	if !c.table("Lits", l) {
		return
	}
	n := len(l.Kind)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("lit %d", i)
		c.enum(w, l.Kind[i])
		c.str(w, l.Text[i], ns, true)
	}
}

func (c *checker) opaques(o *Opaques, nsym, nops int) {
	if !c.table("Opaques", o) {
		return
	}
	n := len(o.Kind)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("opaque %d", i)
		c.enum(w, o.Kind[i])
		c.enum(w, o.Reason[i])
		c.enum(w, o.Open[i])
		c.optIndex(w+" sym", uint32(o.Sym[i]), nsym)
		c.optIndex(w+" op", uint32(o.Op[i]), nops)
	}
}

// index checks an index that must name a row.
func (c *checker) index(w string, v uint32, n int) {
	if int(v) >= n {
		c.failf("%s: %d outside %d rows", w, v, n)
	}
}

// optIndex checks an index that may be its type's sentinel (every sentinel is the all-ones value).
func (c *checker) optIndex(w string, v uint32, n int) {
	if v != ^uint32(0) && int(v) >= n {
		c.failf("%s: %d outside %d rows", w, v, n)
	}
}

func (c *checker) unresolveds(u *Unresolveds, ns, nsym, nops int) {
	if !c.table("Unresolveds", u) {
		return
	}
	n := len(u.Kind)
	for i := 0; i < n; i++ {
		w := fmt.Sprintf("unresolved %d", i)
		c.enum(w, u.Kind[i])
		c.enum(w, u.Reason[i])
		c.str(w, u.Name[i], ns, false)
		c.optIndex(w+" sym", uint32(u.Sym[i]), nsym)
		c.optIndex(w+" op", uint32(u.Op[i]), nops)
		c.str(w+" sought", u.Sought[i], ns, true)
	}
}

// typeFields checks the columns the newer type kinds require: a literal type's value, and the element and
// declaration of meta, member and variant types.
func (c *checker) typeFields(w string, t *Types, i, nlit int) {
	k := t.Kind[i]
	if k == TypeLiteral {
		if int(t.Lit[i]) >= nlit {
			c.failf("%s: literal type value %d outside %d", w, t.Lit[i], nlit)
		}
	} else if t.Lit[i] != NoLit {
		c.failf("%s: a %v type has a literal value", w, k)
	}
	needElem := k == TypeLiteral || k == TypeMeta || k == TypeMemberType || k == TypeVariant
	if needElem && t.Elem[i] == NoType {
		c.failf("%s: a %v type needs its element type", w, k)
	}
	if (k == TypeMemberType || k == TypeVariant) && t.Sym[i] == NoSym {
		c.failf("%s: a %v type needs its declaration", w, k)
	}
}
