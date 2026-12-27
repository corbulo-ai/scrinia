package model

// IndirectCall reports whether op i is an indirect call: a call whose callee value is no function
// reference or closure, or a range over a function whose ranged value is no closure or plain function reference.
// Its callee is the value in operand A; link gives it a fallback row and derive across resolves it by the value's
// origins.
func (o *Ops) IndirectCall(i int) bool {
	c := uint32(o.A[i])
	if c >= uint32(len(o.Kind)) {
		return false
	}
	if o.Kind[i] == OpCall {
		return o.Kind[c] != OpFuncRef && o.Kind[c] != OpClosure
	}
	static := o.Kind[c] == OpClosure || o.Kind[c] == OpFuncRef && FuncRefForm(o.Sub[c]) == FuncRefFunction
	return o.Kind[i] == OpIterNext && IterSource(o.Sub[i]) == IterFunction && !static
}

// IteratesFunction is whether op i is the iteration of a range over a function: its operand A is the callee of the
// call the range statement makes (spec 5 row 25).
func (o *Ops) IteratesFunction(i int) bool {
	return o.Kind[i] == OpIterNext && IterSource(o.Sub[i]) == IterFunction
}

// UsedAsValue are the ops of body b whose value is used other than as a call's callee operand: an operand of any
// other slot of an op, or a value a block exit uses (a returned value, a panic value). A function reference or
// closure among them is a function value its holders may call (spec 1 row 33): link gives it a creation row, and
// derive across names a function object made in the body by such an op.
func (b *Body) UsedAsValue() map[uint32]bool {
	out := map[uint32]bool{}
	for i := range b.Ops.Kind {
		b.valueOperands(i, func(v uint32, callee bool) {
			if !callee {
				out[v] = true
			}
		})
	}
	for _, sp := range b.Blocks.Args {
		for _, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			out[uint32(a)] = true
		}
	}
	return out
}

// valueOperands calls visit for every value operand of op i (inline and Extra), with whether it is a call's
// callee slot.
func (b *Body) valueOperands(i int, visit func(v uint32, callee bool)) {
	o := &b.Ops
	s, ok := OpSchemaOf(o.Kind[i])
	if !ok {
		return
	}
	isVal := func(k OperandKind) bool { return k == OperandVal || k == OperandOptVal }
	nops := uint32(len(o.Kind))
	for slot, k := range []OperandKind{s.A.Kind, s.B.Kind, s.C.Kind} {
		v := [3]Operand{o.A[i], o.B[i], o.C[i]}[slot]
		if isVal(k) && uint32(v) < nops {
			visit(uint32(v), slot == 0 && (o.Kind[i] == OpCall || o.IteratesFunction(i) && !o.IndirectCall(i)))
		}
	}
	if isVal(s.Extra.Kind) {
		sp := o.Extra[i]
		for _, v := range b.Operands[sp.Off : sp.Off+sp.N] {
			if uint32(v) < nops {
				visit(uint32(v), false)
			}
		}
	}
	if s.Extra.Kind == OperandIncoming {
		sp := o.Extra[i]
		ops := b.Operands[sp.Off : sp.Off+sp.N]
		for k := 1; k < len(ops); k += 2 {
			if uint32(ops[k]) < nops {
				visit(uint32(ops[k]), false)
			}
		}
	}
}
