package model

// MarkConfined sets LocalConfined on each variable of b whose every op is a write into it (Define, Assign) or its
// address taken as the receiver of calls of its own type's methods that yield nothing: a call whose callee is a
// FuncRef.Method of a method declared on the variable's named type (the method symbol's package and receiver are
// the type symbol's package and name), whose receiver operand is the address, and whose value no op uses (the call
// yields no value). Any other op naming the variable (a read, a parameter or capture cell), an address used in any
// other operand, a captured variable or one of another type kind leaves the flag unset. One pass over the body's
// ops, linear in its size. A language calls it on a finished body when its ops name every read, write and
// address of a variable (Go); the flag is unset, so unknown, in the bodies of the others.
func MarkConfined(b *Body) {
	n := len(b.Locals.Role)
	if n == 0 {
		return
	}
	ok := make([]bool, n)
	for l := range n {
		ok[l] = b.Locals.Role[l] == LocalVar &&
			b.Locals.Flags[l]&(LocalCaptured|LocalCapturedWritten) == 0 && b.namedType(b.Locals.Type[l])
	}
	o := &b.Ops
	addrOf := map[OpIx]LocalIx{} // an AddrLocal value → the variable it is the address of
	for i := range o.Kind {
		s, has := OpSchemaOf(o.Kind[i])
		if !has || s.A.Kind != OperandLocal {
			continue
		}
		l := LocalIx(o.A[i])
		if int(l) >= n {
			continue
		}
		k := o.Kind[i]
		if k == OpAddrLocal {
			addrOf[OpIx(i)] = l
		} else if k != OpDefine && k != OpAssign { // a read, a parameter or capture cell: the storage is not only written
			ok[l] = false
		}
	}
	// every use of each address: the receiver slot of a call of the variable's own type's method yielding nothing
	for i := range o.Kind {
		ValueOperands(b, i, func(v OpIx, slot uint32) {
			l, isAddr := addrOf[v]
			if !isAddr || !ok[l] {
				return
			}
			if !b.ownMethodCall(OpIx(i), slot, l) {
				ok[l] = false
			}
		})
	}
	// an address a block's exit uses (a return, a branch, a yield)
	for _, sp := range b.Blocks.Args {
		for _, v := range b.Operands[sp.Off : sp.Off+sp.N] {
			if l, isAddr := addrOf[OpIx(v)]; isAddr {
				ok[l] = false
			}
		}
	}
	for l := range n {
		if ok[l] {
			b.Locals.Flags[l] |= LocalConfined
		}
	}
}

// namedType reports whether t is a named type of the body's table.
func (b *Body) namedType(t TypeIx) bool {
	return int(t) < len(b.Types.Kind) && b.Types.Kind[t] == TypeNamed && b.Types.Sym[t] != NoSym
}

// ownMethodCall reports whether op i takes the address of variable l in operand slot as the receiver of a call of a
// method of l's named type that yields no value.
func (b *Body) ownMethodCall(i OpIx, slot uint32, l LocalIx) bool {
	if b.Ops.Kind[i] != OpCall || slot != 1 || !b.yieldsNothing(i) {
		return false
	}
	callee := OpIx(b.Ops.A[i])
	if int(callee) >= len(b.Ops.Kind) || b.Ops.Kind[callee] != OpFuncRef || FuncRefForm(b.Ops.Sub[callee]) != FuncRefMethod {
		return false
	}
	m := SymIx(b.Ops.A[callee])
	t := b.Types.Sym[b.Locals.Type[l]]
	sy := &b.Syms
	if int(m) >= len(sy.Kind) || int(t) >= len(sy.Kind) || sy.Recv[m] == NoStr {
		return false
	}
	return b.Strings.At(sy.Pkg[m]) == b.Strings.At(sy.Pkg[t]) && b.Strings.At(sy.Recv[m]) == b.Strings.At(sy.Name[t])
}

// yieldsNothing reports whether op i's value has no type or the type of no result (an empty tuple).
func (b *Body) yieldsNothing(i OpIx) bool {
	t := b.Ops.Type[i]
	if t == NoType {
		return true
	}
	return int(t) < len(b.Types.Kind) && b.Types.Kind[t] == TypeTuple && b.Types.Members[t].N == 0
}
