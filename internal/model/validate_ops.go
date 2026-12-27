package model

import "fmt"

func (c *checker) ops(b *Body) {
	o := &b.Ops
	if !c.table("Ops", o) {
		return
	}
	n := len(o.Kind)
	for i := 0; i < n; i++ {
		c.op(b, OpIx(i))
	}
}

func (c *checker) op(b *Body, i OpIx) {
	o := &b.Ops
	k := o.Kind[i]
	w := fmt.Sprintf("op %d (%v)", i, k)
	s, ok := OpSchemaOf(k)
	if !ok {
		c.failf("%s: undefined op kind", w)
		return
	}
	if subValidator == nil {
		c.failf("%s: generated sub-kind validator missing (regenerate the model package)", w)
	} else if !subValidator(s.Sub, o.Sub[i]) {
		c.failf("%s: sub-kind %d is not a defined value of its enum", w, o.Sub[i])
	}
	if o.Flags[i]&^(s.Flags|OpExpanded) != 0 { // any op may come from an expansion
		c.failf("%s: flags %v not allowed for this kind", w, o.Flags[i])
	}
	if o.Panics[i]&^s.Panics != 0 {
		c.failf("%s: panic marks %v not allowed for this kind", w, o.Panics[i])
	}
	if !o.Prov[i].Valid() {
		c.failf("%s: invalid provenance %+v", w, o.Prov[i])
	}
	if (k == OpFuncRef || k == OpClosure) && !o.Prov[i].Explained() && o.Prov[i].Basis != BasisDerived {
		// A call through an Open reference is Open for the reason the reference states: one that states none
		// would give the call row no reason, in every body (BodyBuilder.AllowOpenWithoutReason does not cover it).
		c.failf("%s: an Open callee reference states its reason (set Provenance.Why)", w)
	}
	if s.Result != (o.Type[i] != NoType) {
		c.failf("%s: type %d inconsistent with result=%v", w, o.Type[i], s.Result)
	} else if s.Result && int(o.Type[i]) >= len(b.Types.Kind) {
		c.failf("%s: type %d outside %d", w, o.Type[i], len(b.Types.Kind))
	}
	if o.Site[i].Start > o.Site[i].End {
		c.failf("%s: site %+v ends before it starts", w, o.Site[i])
	}
	c.operand(b, w+" A", s.A, o.A[i])
	c.operand(b, w+" B", s.B, o.B[i])
	c.operand(b, w+" C", s.C, o.C[i])
	c.extra(b, w, k, s, o.Sub[i], o.Extra[i])
	c.opForm(b, w, i)
}

func (c *checker) extra(b *Body, w string, k OpKind, s OpSchema, sub uint8, sp Span) {
	if !c.span(w+" extra", sp, len(b.Operands)) {
		return
	}
	vals := b.Operands[sp.Off : sp.Off+sp.N]
	if s.Extra.Kind == OperandNone {
		if sp.N != 0 {
			c.failf("%s: %d extra operands, kind takes none", w, sp.N)
		}
		return
	}
	if s.Extra.Kind == OperandIncoming {
		if sp.N%2 != 0 {
			c.failf("%s: odd incoming operand count %d", w, sp.N)
			return
		}
		for j := 0; j < len(vals); j += 2 {
			if int(vals[j]) >= len(b.Blocks.Exit) {
				c.failf("%s: incoming block %d outside %d", w, vals[j], len(b.Blocks.Exit))
			}
			c.operand(b, w+" incoming", slot("Value", OperandVal), vals[j+1])
		}
		return
	}
	if k == OpSlice {
		want := map[SliceForm]uint32{SliceSimple: 0, SliceFull: 1, SliceClampedStep: 1}[SliceForm(sub)]
		if sp.N != want {
			c.failf("%s: %d capacity or step bounds, want %d for its form", w, sp.N, want)
		}
	}
	if k == OpConstructCollection && sp.N > 0 && CollectionForm(sub) != CollectionVariadic {
		c.failf("%s: %d element operands, only a variadic call's packed slice has them", w, sp.N)
	}
	for j, v := range vals {
		c.operand(b, fmt.Sprintf("%s extra %d", w, j), s.Extra, v)
	}
}

func (c *checker) operand(b *Body, w string, s OperandSlot, v Operand) {
	var limit int
	switch s.Kind {
	case OperandNone:
		if v != NoOperand {
			c.failf("%s: unused slot holds %d", w, v)
		}
		return
	case OperandIndex:
		return
	case OperandOptVal:
		if v == Operand(NoOp) {
			return
		}
		limit = len(b.Ops.Kind)
	case OperandVal:
		limit = len(b.Ops.Kind)
	case OperandLocal:
		limit = len(b.Locals.Role)
	case OperandSym:
		limit = len(b.Syms.Kind)
	case OperandOptSym:
		if v == Operand(NoSym) {
			return
		}
		limit = len(b.Syms.Kind)
	case OperandType:
		limit = len(b.Types.Kind)
	case OperandLit:
		limit = len(b.Lits.Kind)
	case OperandOpaque:
		limit = len(b.Opaques.Kind)
	case OperandIncoming, OperandInvalid:
		c.failf("%s: slot kind %v cannot hold an inline operand", w, s.Kind)
		return
	}
	if int(v) >= limit {
		c.failf("%s: %d outside %d rows", w, v, limit)
		return
	}
	if s.Kind == OperandVal || s.Kind == OperandOptVal {
		if rs, ok := OpSchemaOf(b.Ops.Kind[v]); ok && !rs.Result {
			c.failf("%s: op %d (%v) yields no value", w, v, b.Ops.Kind[v])
		}
	}
}
