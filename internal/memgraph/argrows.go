package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The argument rows. A stored argument row (EdgeVArgParam) names its argument by position in its
// low bits (model.ArgIndexMask) and carries two flags above them: AuxRestElement (the argument is an element of the
// parameter's fresh collection, a rest parameter — never its value) and AuxFromSpread (the parameter's value is one
// of the call's arguments at that position or later, or an element of a spread one, or undefined: a candidate).
// Positions count the arguments link binds (link's values): a call's Extra operands, after a method expression's
// receiver; an op the language runs a callable for (a call row marked model.AuxImplicit: an accessor's getter or
// setter, an iteration's protocol method) passes model.Body.ImplicitOperands — never its call slots.
//
// Every reader of a row goes through argRowBindings (stored rows) or positionalBindings (a dispatch
// candidate, a function value's invocation: binding by position), so the flags and the positions are read once.
// An element binding is a FamArg row marked AuxArgRestElement or AuxArgSpreadElement: no question steps it as
// parameter ← argument (the parameter's value is not the argument); origins and reach state it as a not_modelled
// break naming the argument (element flow into or out of a collection a call makes is not held). A row whose op
// or position the reader cannot place fails the load (argRowsCheck), never dropped.

// FamArg row aux flags: an element binding, never a step of the value (above every other FamArg aux).
const (
	// AuxArgRestElement marks a FamArg row whose argument is an element of the parameter's fresh collection (a rest
	// parameter): the parameter's value is the collection, not the argument.
	AuxArgRestElement uint32 = 1 << 20
	// AuxArgSpreadElement marks a FamArg row whose argument is spread: the parameter's value is one of its elements
	// (or undefined when it holds too few), never the spread collection itself.
	AuxArgSpreadElement uint32 = 1 << 21
)

// noSlot is a callShape receiver that is no operand of the op.
const noSlot = ^uint32(0)

// callShape is how op i passes values to the callable a call row of it names: the operand slot of the receiver and
// of each argument position link numbers, and which positions are spread.
type callShape struct {
	recv    uint32          // operand slot of the receiver; noSlot when it is no operand of the op
	recvOp  model.Operand   // the receiver operand when it is another op's (a method value's bound receiver)
	args    []uint32        // operand slot of argument position j
	spread  map[uint32]bool // argument positions that are spread (model.ArgSpread)
	first   uint32          // the first spread position; len(args) when none
	keyword uint32          // the first keyword argument's position (model.ArgKeyword); len(args) when none
	back    bool            // a library calls a method of recv: its results are the library's (rowShape)
	bases   bool            // its arguments are written for the constructors of base types: none binds a callee by position
	yield   bool            // a Go iteration over a function: its one argument row is the yield row (model.AuxYield)
	invalid string          // why the op passes no argument rows the reader can place; "" when it does
}

// implicitCall reports whether value node v (an op) has a call row marked model.AuxImplicit: the language runs a
// callable for the op.
func (gr *Graph) implicitCall(v uint32) bool {
	found := false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		found = found || callKinds[gr.Fwd.Kind[k]] && gr.Fwd.Aux[k]&model.AuxImplicit != 0
	})
	return found
}

// shapeOf is op i's call shape (b its body; implicit: it has an AuxImplicit call row), as link's values numbers it.
func shapeOf(b *model.Body, i uint32, implicit bool) callShape {
	o := &b.Ops
	sh := callShape{recv: noSlot, recvOp: model.NoOperand, keyword: noSlot}
	nops := uint32(len(o.Kind))
	switch k := o.Kind[i]; {
	case implicit:
		first := true
		model.ValueOperands(b, int(i), func(_ model.OpIx, slot uint32) {
			if first {
				sh.recv, first = slot, false
				return
			}
			sh.args = append(sh.args, slot)
		})
		if first {
			sh.invalid = "an implicit call op with no value operand"
		}
	case k == model.OpCall || k == model.OpOpaqueCall:
		if o.B[i] != model.NoOperand {
			sh.recv = 1
		}
		shift := uint32(0)
		if c := uint32(o.A[i]); c < nops && o.Kind[c] == model.OpFuncRef {
			switch model.FuncRefForm(o.Sub[c]) {
			case model.FuncRefMethodExpr:
				if o.Extra[i].N > 0 {
					sh.recv, shift = 3, 1 // link's values: the first argument is the receiver
				}
			case model.FuncRefMethodValue:
				if o.B[c] != model.NoOperand {
					sh.recv, sh.recvOp = noSlot, o.B[c]
				}
			case model.FuncRefInvalid, model.FuncRefFunction, model.FuncRefMethod, model.FuncRefSuper, model.FuncRefUnbound:
			}
		}
		for j := shift; j < o.Extra[i].N; j++ {
			sh.args = append(sh.args, 3+j)
		}
		ca := &b.CallArgs
		for r, op := range ca.Op {
			sh.bases = sh.bases || uint32(op) == i && ca.Form[r] == model.ArgBaseConstructor
			if uint32(op) == i && ca.Form[r] == model.ArgKeyword && ca.Index[r] >= shift {
				sh.keyword = min(sh.keyword, ca.Index[r]-shift)
			}
			if uint32(op) != i || ca.Form[r] != model.ArgSpread {
				continue
			}
			if ca.Index[r] < shift {
				sh.invalid = fmt.Sprintf("a spread row at the method expression's receiver (Extra %d)", ca.Index[r])
				continue
			}
			if sh.spread == nil {
				sh.spread = map[uint32]bool{}
			}
			sh.spread[ca.Index[r]-shift] = true
		}
	case k == model.OpFuncRef:
		sh.recv = 1 // a method value's bound receiver row (model.AuxBound), sited at the reference
	case k == model.OpIterNext:
		sh.yield = true
	default:
		sh.invalid = "an op of kind " + k.String() + " that is no call and has no implicit call row"
	}
	sh.first = uint32(len(sh.args))
	for p := range sh.spread {
		sh.first = min(sh.first, p)
	}
	sh.keyword = min(sh.keyword, uint32(len(sh.args)))
	return sh
}

// argRowError is why the argument or receiver row (kind, aux) of an op of shape sh cannot be placed, or nil: an op
// that is no call and has no implicit call row, a receiver row with no receiver, a position past the arguments, an
// argument row at a range over a function that is no yield row. argRowsCheck fails the load on it.
func argRowError(sh *callShape, kind model.EdgeKind, aux uint32) error {
	if sh.invalid != "" {
		return fmt.Errorf("%s", sh.invalid)
	}
	if kind == model.EdgeVReceiverParam && sh.recv == noSlot && sh.recvOp == model.NoOperand {
		return fmt.Errorf("a receiver row at an op with no receiver operand")
	}
	if kind != model.EdgeVArgParam {
		return nil
	}
	if sh.yield {
		if aux != model.AuxYield {
			return fmt.Errorf("an argument row at a range over a function that is no yield row (aux %#x)", aux)
		}
		return nil
	}
	if pos := aux & model.ArgIndexMask; pos >= uint32(len(sh.args)) {
		return fmt.Errorf("an argument row at position %d of %d arguments", pos, len(sh.args))
	}
	return nil
}

// argRowBindings visits each operand slot of op i (shape sh) that the argument or receiver row (kind, aux) binds its
// parameter from, with the FamArg aux of the binding (0, AuxArgRestElement, AuxArgSpreadElement) and whether it is
// one candidate of several (AuxFromSpread). A receiver bound from another op's operand visits noSlot (sh.recvOp). A
// yield row binds nothing here (control.go's FamYield). A row argRowError names visits nothing: argRowsCheck fails
// the load on it, so no such row is ever dropped silently.
func argRowBindings(sh *callShape, kind model.EdgeKind, aux uint32, visit func(slot, elem uint32, candidate bool)) {
	if argRowError(sh, kind, aux) != nil {
		return
	}
	if kind == model.EdgeVReceiverParam {
		visit(sh.recv, 0, false)
		return
	}
	if kind != model.EdgeVArgParam || sh.yield {
		return
	}
	pos := aux & model.ArgIndexMask
	rest := aux&model.AuxRestElement != 0
	if aux&model.AuxFromSpread == 0 {
		visit(sh.args[pos], restAux(rest), false)
		return
	}
	for j := pos; j < uint32(len(sh.args)); j++ {
		elem := restAux(rest)
		if sh.spread[j] {
			elem = AuxArgSpreadElement
		}
		visit(sh.args[j], elem, true)
	}
}

func restAux(rest bool) uint32 {
	if rest {
		return AuxArgRestElement
	}
	return 0
}

// positionalBindings visits each parameter position of callee tf the arguments of op i (shape sh) bind by position
// — as link's values would bind them for a direct row: an argument before the first spread to its own position,
// or as an element of the rest parameter at or after its position; a keyword argument (before the first spread) to
// every parameter past the positional arguments (candidates: its name is not stored); from the first spread on, every
// argument to every parameter at or after it (candidates). shift skips leading arguments (a method expression's
// receiver argument).
func positionalBindings(sh *callShape, tf *fnInfo, shift uint32, visit func(pos, slot, elem uint32, candidate bool)) {
	if sh.invalid != "" || sh.yield || sh.bases || shift > uint32(len(sh.args)) {
		return
	}
	args := sh.args[shift:]
	first := uint32(len(args))
	if sh.first >= shift {
		first = min(first, sh.first-shift)
	}
	kw := first
	if sh.keyword >= shift {
		kw = min(kw, sh.keyword-shift)
	}
	for j := uint32(0); j < kw; j++ {
		switch {
		case tf.rest != model.NoIndex && j >= tf.rest:
			visit(tf.rest, args[j], AuxArgRestElement, false)
		default:
			if _, ok := tf.params[j]; ok {
				visit(j, args[j], 0, false)
			}
		}
	}
	for j := kw; j < first; j++ {
		for _, p := range tf.positions {
			if p >= kw {
				visit(p, args[j], 0, true)
			}
		}
	}
	if first == uint32(len(args)) {
		return
	}
	from := first
	if tf.rest != model.NoIndex {
		from = min(from, tf.rest)
	}
	for _, p := range tf.positions {
		if p < from {
			continue
		}
		for j := first; j < uint32(len(args)); j++ {
			elem := uint32(0)
			switch {
			case sh.spread[j+shift]:
				elem = AuxArgSpreadElement
			case p == tf.rest:
				elem = AuxArgRestElement
			}
			visit(p, args[j], elem, true)
		}
	}
}

// argRowsCheck fails the load at an argument or receiver row the reader cannot place (shapeOf, argRowError): such a
// row would otherwise bind nothing, silently.
func (gr *Graph) argRowsCheck() error {
	for v := range gr.Kinds {
		if gr.Kinds[v] != KindValue || gr.fns[gr.Owner[v]] == nil || gr.fns[gr.Owner[v]].absent {
			continue
		}
		var err error
		var sh *callShape
		gr.Fwd.Edges(uint32(v), graphaccess.FamLink, func(k uint32) {
			kind := gr.Fwd.Kind[k]
			if err != nil || kind != model.EdgeVArgParam && kind != model.EdgeVReceiverParam {
				return
			}
			if sh == nil {
				s := shapeOf(gr.fns[gr.Owner[v]].b, gr.Local(uint32(v)), gr.implicitCall(uint32(v)))
				sh = &s
			}
			if e := argRowError(sh, kind, gr.Fwd.Aux[k]); e != nil {
				err = fmt.Errorf("memgraph: %s (op %d): %s row aux %#x: %w", gr.NodeID(uint32(v)), gr.Local(uint32(v)), kind, gr.Fwd.Aux[k], e)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// candidateCompl is a binding's completeness: a candidate binding (one of several arguments) is never exact.
func candidateCompl(c model.Completeness, candidate bool) model.Completeness {
	if candidate && c == model.CompletenessExact {
		return model.CompletenessClosedSet
	}
	return c
}

// paramFor is f's OpParam op taking the argument at position pos, with the binding's element aux: the parameter at
// pos, or, at or after a rest parameter's position, the rest parameter as an element of its collection.
func (f *fnInfo) paramFor(pos uint32) (param, elem uint32, ok bool) {
	if f.rest != model.NoIndex && pos >= f.rest {
		return f.params[f.rest], AuxArgRestElement, true
	}
	p, ok := f.params[pos]
	return p, 0, ok
}

// librarySources visits the operand slots a library row of call op c of body b reads its source from (Origins.Operand
// numbering): the row's From alone, or — a row passing from a position (model.PassFromPosition, a call with a
// spread argument at From) — every argument from that position on, each a candidate (the spread one standing for its
// elements, as a PassElement row's operand does), as argRowBindings reads a from-spread argument row.
func librarySources(b *model.Body, c, from uint32, pass model.PassKind, visit func(slot uint32, candidate bool)) {
	if pass != model.PassFromPosition {
		visit(from, false)
		return
	}
	for s := from; s < 3+b.Ops.Extra[c].N; s++ {
		visit(s, true)
	}
}
