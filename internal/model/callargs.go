package model

// ArgForm is how one argument of a call binds (a CallArgs row). An argument without a row is positional.
type ArgForm uint8

// Argument forms.
const (
	ArgInvalid       ArgForm = iota // zero value; never stored
	ArgSpread                       // a sequence whose elements bind the following positional parameters
	ArgTransferValue                // binds no parameter: the amount of the platform's currency the call transfers to its callee (Solidity {value: v}, send(v), transfer(v))
	ArgGasLimit                     // binds no parameter: the execution budget the call gives its callee (Solidity {gas: g})
	ArgSalt                         // binds no parameter: the salt of a creation whose address is derived from it (Solidity new C{salt: s})
	ArgKeyword                      // binds the parameter its keyword names (Python f(x=v)): Name is the keyword (FileHeader.Signatures stated; NoStr in a body written before)
	// ArgBaseConstructor binds a parameter of the constructor of a base type that the call's callee runs or that runs after it
	// (Solidity constructor(address a) Base(a)): Base and Param name it, whichever constructor the call itself runs
	ArgBaseConstructor
)

// CallArgs is a Body's side table of the arguments of OpCall and OpOpaqueCall ops that are not plain positional
// arguments: one row per such argument, rows sorted by Op then Index. A call has rows only when it needs them; a
// spread of the last argument into a variadic parameter is OpSpread, never a row.
type CallArgs struct {
	Op    []OpIx    // the call
	Index []uint32  // position of the argument in the call's Extra operands
	Form  []ArgForm // how it binds
	Name  []StrIx   // the keyword an ArgKeyword argument names; NoStr for every other form
	Base  []SymIx   // the constructor an ArgBaseConstructor argument is written for (NoSym: the base does not resolve); NoSym for every other form
	Param []uint32  // the position of its parameter there; 0 for every other form
}

// BaseArg is the constructor and the parameter argument index of call op c is written for (ArgBaseConstructor); ok false for an argument of
// another form.
func (b *Body) BaseArg(c OpIx, index uint32) (ctor SymIx, param uint32, ok bool) {
	a := &b.CallArgs
	for r, op := range a.Op {
		if op == c && a.Index[r] == index && a.Form[r] == ArgBaseConstructor {
			return a.Base[r], a.Param[r], true
		}
	}
	return NoSym, 0, false
}

// Keyword is the keyword call args row r names (ArgKeyword), or "" when it names none (another form, or a body
// written before keywords were stored: Name absent).
func (b *Body) Keyword(r int) string {
	a := &b.CallArgs
	if r >= len(a.Name) || a.Name[r] == NoStr {
		return ""
	}
	return b.Strings.At(a.Name[r])
}

// FirstSpread is the position among call op c's arguments (its Extra run) of its first spread argument (an
// ArgSpread row), or -1 when it has none.
func (b *Body) FirstSpread(c OpIx) int { return b.firstForm(c, ArgSpread) }

// FirstKeyword is the position of call c's first keyword argument (ArgKeyword) among its Extra operands; -1 when it
// has none. Keyword arguments follow the positional ones.
func (b *Body) FirstKeyword(c OpIx) int { return b.firstForm(c, ArgKeyword) }

// KeywordArg is the position among call op c's Extra operands of its keyword argument named name (ArgKeyword); ok
// false when the call passes none by that name.
func (b *Body) KeywordArg(c OpIx, name string) (uint32, bool) {
	for r, op := range b.CallArgs.Op {
		if op == c && b.CallArgs.Form[r] == ArgKeyword && b.Keyword(r) == name {
			return b.CallArgs.Index[r], true
		}
	}
	return 0, false
}

func (b *Body) firstForm(c OpIx, form ArgForm) int {
	first := -1
	for r, op := range b.CallArgs.Op {
		if op == c && b.CallArgs.Form[r] == form && (first < 0 || int(b.CallArgs.Index[r]) < first) {
			first = int(b.CallArgs.Index[r])
		}
	}
	return first
}

// ImplicitOperands are the receiver and the arguments of the callable op i runs implicitly (a row marked
// AuxImplicit): the op's first value operand is the receiver (the object whose accessor runs, the value iterated)
// and its further value operands, in slot order, are arguments 0, 1, … (a field write's stored value is its
// setter's argument 0). ok false when the op has no value operand.
func (b *Body) ImplicitOperands(i OpIx) (recv Operand, args []Operand, ok bool) {
	recv = NoOperand
	ValueOperands(b, int(i), func(v OpIx, _ uint32) {
		if recv == NoOperand {
			recv = Operand(v)
			return
		}
		args = append(args, Operand(v))
	})
	return recv, args, recv != NoOperand
}
