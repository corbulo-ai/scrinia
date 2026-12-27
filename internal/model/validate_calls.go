package model

import "fmt"

// callArgs checks the CallArgs side table: rows name calls and their argument positions, in (Op, Index) order
// without repeats, and no call mixes them with the OpSpread flag.
func (c *checker) callArgs(b *Body) {
	a := &b.CallArgs
	// Name is a column of every row, or absent: a body written before keywords were stored has none (Body.Keyword)
	if len(a.Name) != 0 && len(a.Name) != len(a.Op) {
		c.failf("CallArgs: column Name has %d rows, want %d (as Op) or none", len(a.Name), len(a.Op))
		return
	}
	// Base and Param are of every row, or absent: a body written before the arguments of base constructors were told apart
	if len(a.Base) != len(a.Param) || len(a.Base) != 0 && len(a.Base) != len(a.Op) {
		c.failf("CallArgs: columns Base and Param have %d and %d rows, want %d (as Op) or none", len(a.Base), len(a.Param), len(a.Op))
		return
	}
	cols := struct {
		Op    []OpIx
		Index []uint32
		Form  []ArgForm
	}{a.Op, a.Index, a.Form}
	if !c.table("CallArgs", &cols) {
		return
	}
	for i, n := range a.Name {
		if n != NoStr && a.Form[i] != ArgKeyword {
			c.failf("call argument %d: a keyword name on a %v argument", i, a.Form[i])
		}
	}
	for i, s := range a.Base {
		if s != NoSym && (a.Form[i] != ArgBaseConstructor || int(s) >= len(b.Syms.Kind)) {
			c.failf("call argument %d: base constructor %d on a %v argument, of %d symbols", i, s, a.Form[i], len(b.Syms.Kind))
		}
	}
	for i := range a.Op {
		w := fmt.Sprintf("call argument %d", i)
		c.enum(w, a.Form[i])
		op := a.Op[i]
		if int(op) >= len(b.Ops.Kind) || (b.Ops.Kind[op] != OpCall && b.Ops.Kind[op] != OpOpaqueCall) {
			c.failf("%s: op %d is not a call", w, op)
			continue
		}
		if sp := b.Ops.Extra[op]; a.Index[i] >= sp.N {
			c.failf("%s: argument %d outside the call's %d arguments", w, a.Index[i], sp.N)
		}
		if b.Ops.Flags[op]&OpSpread != 0 {
			c.failf("%s: op %d also carries the Spread flag", w, op)
		}
		if i > 0 && (a.Op[i] < a.Op[i-1] || a.Op[i] == a.Op[i-1] && a.Index[i] <= a.Index[i-1]) {
			c.failf("%s: rows not in call then argument order", w)
		}
	}
}

// opForms check the operand shapes that depend on an op's sub-kind beyond its schema, per op kind.
var opForms = map[OpKind]func(c *checker, o *Ops, w string, i OpIx){
	OpYield: func(c *checker, o *Ops, w string, i OpIx) {
		if YieldForm(o.Sub[i]) == YieldDelegate && o.A[i] == Operand(NoOp) {
			c.failf("%s: a delegating yield needs the iterable it delegates to", w)
		}
	},
	OpCopyMembers: func(c *checker, o *Ops, w string, i OpIx) {
		if n := o.Extra[i].N; (CopyForm(o.Sub[i]) == CopyExcept) != (n > 0) {
			c.failf("%s: %d excluded members for form %v", w, n, CopyForm(o.Sub[i]))
		}
	},
	OpIterDerived: func(c *checker, o *Ops, w string, i OpIx) {
		if s := IterSource(o.Sub[i]); !derivedIterations[s] {
			c.failf("%s: iteration %v holds its keys and elements in cells (an IterKey or IterElem reads them)", w, s)
		}
	},
	OpIterElem: func(c *checker, o *Ops, w string, i OpIx) {
		if it := o.A[i]; int(it) < len(o.Kind) && o.Kind[it] == OpIterNext && derivedIterations[IterSource(o.Sub[it])] {
			c.failf("%s: the element of iteration %v is computed from the iterated value (an OpIterDerived)", w, IterSource(o.Sub[it]))
		}
	},
}

// derivedIterations are the iterations whose step values the language computes from the iterated value itself
// (OpIterDerived): an object's enumerable member names, a string's code points.
var derivedIterations = map[IterSource]bool{IterKeys: true, IterString: true}

func (c *checker) opForm(b *Body, w string, i OpIx) {
	if f, ok := opForms[b.Ops.Kind[i]]; ok {
		f(c, &b.Ops, w, i)
	}
}
