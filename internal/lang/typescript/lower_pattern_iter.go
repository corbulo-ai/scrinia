package typescript

// Array patterns and spread through the iterator protocol (3b patterns and spread).

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// patternElem is one position of an array pattern: an element (node), a hole (noNode), or the rest element.
type patternElem struct {
	node nid
	rest bool
}

// patternElems are an array pattern's positions in order: elements, holes (an elision between commas) and the
// rest element.
func (f *fn) patternElems(pat nid) []patternElem {
	s := f.s
	var out []patternElem
	expect := true
	for c := s.first[pat]; c != noNode; c = s.next[c] {
		switch {
		case s.flags[c]&nExtra != 0:
		case s.flags[c]&nNamed == 0 && s.text(c) == ",":
			if expect {
				out = append(out, patternElem{node: noNode})
			}
			expect = true
		case s.flags[c]&nNamed != 0:
			out = append(out, patternElem{node: c, rest: s.k(c) == "rest_pattern"})
			expect = false
		}
	}
	return out
}

// arrayPattern destructures v by position. On a value of array or tuple type each element is read by index and
// the rest is the slice from its position (clamped, never failing); the choice rests on the type, which TypeScript
// does not check (Typed, Open, UncheckedType), unless the code constructs the array. Any other value is iterated
// (iterate).
func (f *fn) arrayPattern(pat nid, v model.ValIx, mode bindMode) {
	f.kindRow(pat)
	elems := f.patternElems(pat)
	if f.elemOf(v) != elemIndex {
		f.iterate(pat, v, elems, mode)
		return
	}
	p := typedOpen
	if f.builtValue(v) {
		p = syntaxExact
	}
	sp := f.tb.specs[f.vt[v]]
	for i, e := range elems {
		if e.node == noNode {
			continue
		}
		if e.rest {
			f.kindRow(e.node)
			l := f.lref(lastChild(f.s, e.node), mode)
			t := f.sliceOf(f.unknown())
			if sp.Kind == model.TypeSlice {
				t = f.vt[v]
			}
			h := f.headMarks(e.node, t, p, f.derefMark(v))
			low, step := f.numLit(e.node, float64(i)), f.numLit(e.node, 1)
			f.store(l, f.typed(f.b.Ops().Slice(h, model.SliceClampedStep, v, low, model.NoOp, step), t), mode)
			continue
		}
		l := f.lref(e.node, mode)
		t := f.unknown()
		switch {
		case sp.Kind == model.TypeSlice:
			t = sp.Elem
		case sp.Kind == model.TypeTuple && sp.Flags&model.TypeVariadic == 0 && i < len(sp.Members):
			t = sp.Members[i].Type
		}
		idx := f.numLit(e.node, float64(i))
		x := f.typed(f.b.Ops().ElemRead(f.headMarks(e.node, t, p, f.derefMark(v)), model.ElemIndex, v, idx), t)
		f.store(l, x, mode)
	}
}

// iteration is how a value is iterated: a string by code point (resting on its type: Open UncheckedType), any
// other value by the iterator protocol, whose [Symbol.iterator] and next run code chosen by the value
// (Overloadable).
func (f *fn) iteration(v model.ValIx) (model.IterSource, model.Provenance, model.OpFlags, model.TypeIx) {
	if b, ok := f.basicOf(v); ok && b == model.BasicString {
		return model.IterString, typedOpen, 0, f.str()
	}
	return model.IterProtocol, syntaxExact, model.OpOverloadable, f.unknown()
}

// iterate destructures v through the iterator protocol (ECMA-262 IteratorBindingInitialization): each element
// and hole steps the iterator once while it is not done; a step is guarded by whether the last one yielded an
// element (no next once done) and an element of a done iterator is undefined. A rest element collects the
// remaining elements (drain). Closing an iterator the pattern leaves before it is done (its return method) is
// part of the protocol the iteration names; no op stands for it.
func (f *fn) iterate(pat nid, v model.ValIx, elems []patternElem, mode bindMode) {
	avail := model.NoOp
	for i, e := range elems {
		if e.rest {
			f.kindRow(e.node)
			l := f.lref(lastChild(f.s, e.node), mode)
			t := f.sliceOf(f.unknown())
			arr := f.typed(f.b.Ops().ConstructCollection(f.head(e.node, t, syntaxExact), model.CollectionSliceLiteral, model.NoOp, model.NoOp), t)
			f.drain(e.node, arr, v, avail)
			f.store(l, arr, mode)
			return
		}
		at := pat
		var l lhs
		if e.node != noNode {
			at = e.node
			l = f.lref(e.node, mode)
		}
		x, next := f.step(at, v, avail, e.node != noNode, i < len(elems)-1)
		avail = next
		if e.node != noNode {
			f.store(l, x, mode)
		}
	}
}

// step advances the iteration over v once unless avail (the last step's result; NoOp: the first step) says it is
// done. It returns the element (undefined once done; NoOp when not wanted) and, when wanted, whether the step
// yielded one.
func (f *fn) step(n nid, v, avail model.ValIx, wantElem, wantAvail bool) (elem, ok model.ValIx) {
	src, p, flags, et := f.iteration(v)
	s, e := model.NoBlock, model.NoBlock
	if avail != model.NoOp {
		s = f.block()
	}
	if wantElem {
		e = f.block()
	}
	u, j := f.block(), f.block()
	if avail != model.NoOp {
		f.branch(n, avail, s, u)
		f.b.Start(s)
	}
	h := f.headMarks(n, f.boolean(), p, f.derefMark(v))
	h.Flags = flags
	it := f.typed(f.b.Ops().IterNext(h, src, v), f.boolean())
	from := f.b.Current()
	if wantElem {
		f.branch(n, it, e, u)
		f.b.Start(e)
		elem = f.iterElement(f.head(n, et, syntaxExact), src, it, v)
		from = f.b.Current()
		f.jump(n, model.EdgeCNext, j)
	} else {
		f.branch(n, it, j, u)
	}
	f.b.Start(u)
	var undef, no model.ValIx
	if wantElem {
		undef = f.undefined(n)
	}
	if wantAvail {
		no = f.boolLit(n, false)
	}
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	if wantElem {
		t := f.mergeType(elem, undef)
		elem = f.typed(f.b.Ops().Merge(f.head(n, t, syntaxExact), model.MergeShortCircuit, model.Incoming{From: from, Value: elem},
			model.Incoming{From: u, Value: undef}), t)
	}
	ok = model.NoOp
	if wantAvail {
		ok = f.typed(f.b.Ops().Merge(f.head(n, f.boolean(), syntaxExact), model.MergeShortCircuit, model.Incoming{From: from, Value: it},
			model.Incoming{From: u, Value: no}), f.boolean())
	}
	return elem, ok
}

// drain appends every element the iteration over src still yields to the fresh array arr, each at arr's length
// (ECMA-262 IteratorBindingInitialization of a rest element, ArrayAccumulation of a spread): a loop that steps
// until the iterator is done, entered only when avail (the last step's result; NoOp: none) says it is not.
func (f *fn) drain(n nid, arr, src, avail model.ValIx) {
	kind, p, flags, et := f.iteration(src)
	head, body, after := f.block(), f.block(), f.block()
	if avail != model.NoOp {
		f.branch(n, avail, head, after)
	} else {
		f.jump(n, model.EdgeCNext, head)
	}
	f.b.Start(head)
	h := f.headMarks(n, f.boolean(), p, f.derefMark(src))
	h.Flags = flags
	it := f.typed(f.b.Ops().IterNext(h, kind, src), f.boolean())
	f.branch(n, it, body, after)
	f.b.Start(body)
	e := f.iterElement(f.head(n, et, syntaxExact), kind, it, src)
	f.b.Ops().ElemWrite(f.stmtHead(n, syntaxExact), model.StoreIndex, arr, f.arrayLength(n, arr), e)
	f.jump(n, model.EdgeCBack, head)
	f.region(model.RegionRangeLoop, head, after, "", 0, n)
	f.b.Start(after)
}

// arrayLength reads the length of arr, an array the code constructs (Array's own length: a data member).
func (f *fn) arrayLength(n nid, arr model.ValIx) model.ValIx {
	sym := f.tb.Sym(translate.SymSpec{Kind: model.SymField, Pkg: "globalThis", Recv: "Array", Name: "length"})
	t := f.number()
	return f.typed(f.b.Ops().FieldRead(f.head(n, t, syntaxExact), arr, sym), t)
}

// boolLit is the boolean literal b.
func (f *fn) boolLit(n nid, b bool) model.ValIx {
	bits := uint64(0)
	if b {
		bits = 1
	}
	t := f.boolean()
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitBool, bits, ""), model.NoSym), t)
}
