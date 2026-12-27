package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// spreadArg is a spread argument ...xs of a call: its operand, kept in place among the arguments, whose elements
// bind the following positional parameters wherever it stands (ECMA-262 ArgumentListEvaluation; a CallArgs Spread
// row, callArgRows).
func (f *fn) spreadArg(a nid) model.ValIx {
	f.kindRow(a)
	return f.expr(lastChild(f.s, a))
}

// callArgRows records call op's spread arguments as CallArgs Spread rows (never with the OpSpread flag, whose
// Go meaning is a slice passed as the variadic parameter itself).
func (f *fn) callArgRows(op model.OpIx, a callArgs) {
	for _, i := range a.spreads {
		f.b.Ops().AddCallArg(op, i, model.ArgSpread)
	}
}

// spreadElements writes an array literal's elements from spread element from on (ECMA-262 ArrayAccumulation): a
// spread of an array appends its elements (CopyElems; resting on the declared array type unless the code
// constructs it), a spread of any other value appends what its iteration yields (drain); every later element is
// written at the length the array then has, a hole adding one.
func (f *fn) spreadElements(arr model.ValIx, from nid) {
	s := f.s
	holes := 0
	expect := false
	for c := from; c != noNode; c = s.next[c] {
		switch {
		case s.flags[c]&nExtra != 0:
		case s.flags[c]&nNamed == 0 && s.text(c) == ",":
			if expect {
				holes++
			}
			expect = true
		case s.flags[c]&nNamed != 0 && s.k(c) == "spread_element":
			f.kindRow(c)
			f.spreadInto(c, arr, f.expr(lastChild(s, c)))
			holes, expect = 0, false
		case s.flags[c]&nNamed != 0:
			v := f.expr(c)
			at := f.arrayLength(c, arr)
			if holes > 0 {
				at = f.operator(c, model.OperatorAdd, at, f.numLit(c, float64(holes)))
			}
			f.b.Ops().ElemWrite(f.stmtHead(c, syntaxExact), model.StoreIndex, arr, at, v)
			holes, expect = 0, false
		}
	}
}

// spreadInto appends the elements of src to the fresh array arr.
func (f *fn) spreadInto(n nid, arr, src model.ValIx) {
	if f.elemOf(src) != elemIndex {
		f.drain(n, arr, src, model.NoOp)
		return
	}
	p := typedOpen
	if k, _ := f.b.Ops().KindOf(src); k == model.OpConstructCollection {
		p = syntaxExact
	}
	t := f.number()
	f.typed(f.b.Ops().CopyElems(f.head(n, t, p), arr, src), t)
}
