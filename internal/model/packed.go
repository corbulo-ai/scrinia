package model

// A call of a variadic callee that does not spread a slice passes, for its variadic parameter, the slice it packs
// its trailing arguments into: its last argument is an OpConstructCollection of CollectionVariadic whose element
// operands are those arguments (or an implicit nil literal when there are none). The call has exactly one argument
// per parameter. Rows that name the operands of a call by slot (Origins.Operand numbering: 1 the receiver, 3+i
// argument i — AcrossLibrary, EffectOperands, an EdgeKCallback row's Aux) name a packed argument past the call's own
// arguments: for a call of n arguments, slot 3+n+e is element e of the packed slice (PackedSlot).

// PackedSlot is the operand slot naming element e of the slice a call of n arguments packs.
func PackedSlot(n, e uint32) uint32 { return 3 + n + e }

// Packed is the slice call op c packs for its variadic parameter: its last argument when that is an
// OpConstructCollection of CollectionVariadic; ok false otherwise.
func (b *Body) Packed(c OpIx) (OpIx, bool) {
	o := &b.Ops
	if int(c) >= len(o.Kind) || o.Kind[c] != OpCall {
		return 0, false
	}
	args := b.extra(c)
	if len(args) == 0 {
		return 0, false
	}
	last := args[len(args)-1]
	if uint32(last) >= uint32(len(o.Kind)) || o.Kind[last] != OpConstructCollection || CollectionForm(o.Sub[last]) != CollectionVariadic {
		return 0, false
	}
	return OpIx(last), true
}

// PacksNothing reports whether call op c's last argument is the implicit nil literal a call passes for a variadic
// parameter when no argument remains (the empty form of a packed call).
func (b *Body) PacksNothing(c OpIx) bool {
	args := b.extra(c)
	if len(args) == 0 {
		return false
	}
	last, o := args[len(args)-1], &b.Ops
	return uint32(last) < uint32(len(o.Kind)) && o.Kind[last] == OpLiteral && o.Flags[last]&OpImplicit != 0
}

// PackedElems are the element operands of the slice call op c packs (none when it packs none).
func (b *Body) PackedElems(c OpIx) []Operand {
	p, ok := b.Packed(c)
	if !ok {
		return nil
	}
	return b.extra(p)
}

// CallOperand is the value in operand slot s of call op c: 0 the callee, 1 the receiver, 3+i argument i, and past
// the call's n arguments element s-3-n of the slice it packs. ok false when the slot names no value.
func (b *Body) CallOperand(c OpIx, s uint32) (Operand, bool) {
	o := &b.Ops
	v := NoOperand
	args := b.extra(c)
	switch n := uint32(len(args)); {
	case s == 0:
		v = o.A[c]
	case s == 1:
		v = o.B[c]
	case s == 2:
		v = o.C[c]
	case s-3 < n:
		v = args[s-3]
	default:
		if elems := b.PackedElems(c); s-3-n < uint32(len(elems)) {
			v = elems[s-3-n]
		}
	}
	return v, uint32(v) < uint32(len(o.Kind))
}

// CalledType is the package and name of the named function type of the value call op i calls; ok false for a call of a
// declaration or a closure, and where the value's type is no named one.
func (b *Body) CalledType(i OpIx) (pkg, name string, ok bool) {
	o := &b.Ops
	c := o.A[i]
	if o.Kind[i] != OpCall || c == NoOperand || int(c) >= len(o.Kind) || o.Kind[c] == OpFuncRef || o.Kind[c] == OpClosure {
		return "", "", false
	}
	t := o.Type[c]
	if t == NoType || int(t) >= len(b.Types.Kind) || b.Types.Kind[t] != TypeNamed {
		return "", "", false
	}
	s := b.Types.Sym[t]
	if s == NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Pkg[s] == NoStr || b.Syms.Name[s] == NoStr {
		return "", "", false
	}
	return b.Strings.At(b.Syms.Pkg[s]), b.Strings.At(b.Syms.Name[s]), true
}

// VariableRead is the package variable that value v is read from, by its package and name ("net/http.DefaultClient"); "" where v is no such
// read. A conversion between pointer types is the value it converts, and an address of the variable, which is how a call is
// given what was not read of its arguments, is of that variable.
func (b *Body) VariableRead(v Operand) string {
	for uint32(v) < uint32(len(b.Ops.Kind)) && b.Ops.Kind[v] == OpConvert && ConvertKind(b.Ops.Sub[v]) == ConvertTypeOnly && b.Ops.A[v] < v {
		v = b.Ops.A[v]
	}
	if uint32(v) >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[v] != OpGlobalRead && b.Ops.Kind[v] != OpAddrGlobal {
		return ""
	}
	s, syms := SymIx(b.Ops.A[v]), &b.Syms
	if int(s) >= len(syms.Name) || syms.Pkg[s] == NoStr || syms.Name[s] == NoStr {
		return ""
	}
	return b.Strings.At(syms.Pkg[s]) + "." + b.Strings.At(syms.Name[s])
}

// WrittenText reports whether value v is a text written at its place, or a constant that is one.
func (b *Body) WrittenText(v Operand) bool {
	if uint32(v) >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[v] != OpLiteral {
		return false
	}
	l := b.Ops.A[v]
	return int(l) < len(b.Lits.Kind) && b.Lits.Kind[l] == LitString
}
