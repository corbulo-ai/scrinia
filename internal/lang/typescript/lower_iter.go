package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Generators and iteration. A generator's call runs nothing (the callable's
// Generator flag): its body runs as the generator object's next() calls it, so the body is translated as it reads,
// each yield a suspension point (OpYield) whose value is what the next next() call passes (not established). An
// async generator awaits the value it yields. for…of iterates by the iterator protocol (IterProtocol: the implicit
// [Symbol.iterator]() and next() calls are Overloadable, joined by link through the iterated type's protocols:
// strings, Map and Set by contract in the catalogue, a user iterable by its own members); for await…of by the
// asynchronous protocol (IterAsyncProtocol: each step awaited, a suspension point); for…of over an array or a tuple
// reads its elements as a range over a slice does (IterSlice: the element memory of the array); for…in over the enumerable
// member names (IterKeys), each computed from the object itself (an OpIterDerived, held in no cell of it).

// yield is yield e / yield* e. A delegating yield runs the operand's iterator to its end, yielding each value; its
// value is the delegate's return value.
func (f *fn) yield(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	form := model.YieldValue
	if s.token(n, "*") {
		f.row(rYieldDelegate)
		form = model.YieldDelegate
	}
	v := model.NoOp
	if ch := s.children(n); len(ch) > 0 {
		v = f.expr(ch[0])
		if form == model.YieldValue && f.asyncGenerator() {
			v = f.awaitValue(n, v) // AsyncGeneratorYield awaits the value
		}
	}
	return f.typed(f.b.Ops().Yield(f.head(n, f.unknown(), syntaxExact), form, v), f.unknown())
}

// asyncGenerator reports an async generator.
func (f *fn) asyncGenerator() bool {
	fl := f.m.decls[f.decl].flags
	return fl&model.DeclAsync != 0 && fl&model.DeclGenerator != 0
}

// forIn is for (… in o), for (… of xs) and for await (… of xs): the source evaluated once, then each step tests
// for a next element (IterNext), binds the left side to it (a declaration's per-iteration binding, a pattern's
// names, or an assignment target) and runs the body.
func (f *fn) forIn(n nid, label string) {
	s := f.s
	f.kindRow(n)
	sub, elemType := model.IterKeys, f.str()
	switch {
	case s.token(n, "in"):
		f.row(rForIn)
	case s.token(n, "await"):
		f.row(rForAwait)
		sub = model.IterAsyncProtocol
	default:
		f.row(rForOf)
		sub = model.IterProtocol
	}
	src := f.expr(s.child(n, "right"))
	p, flags := syntaxExact, model.OpFlags(0)
	if sub != model.IterKeys {
		var ok bool
		elemType, ok = f.iterElem(f.vt[src], sub == model.IterAsyncProtocol)
		p, flags = f.iterProv(src, ok), model.OpOverloadable
		if sub == model.IterProtocol && f.arrayLike(f.vt[src]) {
			sub, flags = model.IterSlice, 0 // the array's own elements, as a range over a slice: no iterator code runs
		}
	}
	head, body, after := f.block(), f.block(), f.block()
	f.jump(n, model.EdgeCNext, head)
	f.b.Start(head)
	h := f.head(n, f.boolean(), p)
	h.Flags = flags
	it := f.typed(f.b.Ops().IterNext(h, sub, src), f.boolean())
	f.branch(n, it, body, after)
	f.push(frame{kind: frLoop, label: label, brk: after, cont: head, broken: true})
	f.b.Start(body)
	elem := f.iterElement(f.head(n, elemType, p), sub, it, src)
	left, kind := s.child(n, "left"), s.child(n, "kind")
	declares := kind != noNode && s.text(kind) != "var"
	switch b, ok := f.m.b.bindAt[left]; {
	case ok && s.k(left) == "identifier":
		if kind != noNode {
			f.inferLocal(b, elem, left)
		}
		f.writeBinding(b, elem, left, declares)
	case kind != noNode:
		mode := bindAssign
		if declares {
			mode = bindDefine
		}
		f.bindPattern(left, elem, mode)
	default:
		f.writeTarget(f.targetOf(left), elem)
	}
	f.stmt(s.child(n, "body"), "")
	if f.b.Live() {
		f.jump(n, model.EdgeCBack, head)
	}
	f.pop()
	f.region(model.RegionRangeLoop, head, after, label, 0, n)
	f.b.Start(after)
}

// arrayLike reports whether a value of type t is an array or a tuple: for…of reads its elements (the language's
// array iterator hands out each element in order). Any other value iterates by its iterator protocol.
func (f *fn) arrayLike(t model.TypeIx) bool {
	sp, ok := f.tb.specs[t]
	return ok && (sp.Kind == model.TypeSlice || sp.Kind == model.TypeTuple)
}

// iterElement is the current element of iteration it (an OpIterNext of kind sub over src): a member name of a
// for…in or a string's code point is computed from src itself and held in no cell of it (OpIterDerived); any other
// element is the step's (OpIterElem).
func (f *fn) iterElement(h model.OpHead, sub model.IterSource, it, src model.ValIx) model.ValIx {
	if sub == model.IterKeys || sub == model.IterString {
		return f.typed(f.b.Ops().IterDerived(h, sub, src), h.Type)
	}
	return f.typed(f.b.Ops().IterElem(h, it, noPosition), h.Type)
}

// iterProv is how an iteration of src by the protocol is established: by the syntax when src is a primitive or a
// construction (what it iterates is known), resting on its declared type when only that names the iterated type
// (Typed, Open, UncheckedType), and Open MissingType when the element type is not established.
func (f *fn) iterProv(src model.ValIx, typed bool) model.Provenance {
	k, _ := f.b.Ops().KindOf(src)
	switch {
	case f.provenPrimitive(src), k == model.OpConstructCollection:
		return syntaxExact
	case typed:
		return typedOpen
	}
	return syntaxOpen(model.ReasonMissingType)
}

// iterables are the global iterable types whose first type argument is the element type.
var iterables = map[string]bool{"Set": true, "ReadonlySet": true, "Iterable": true, "IterableIterator": true,
	"Iterator": true, "Generator": true, "ArrayIterator": true, "SetIterator": true, "MapIterator": true}

// asyncIterables are the global asynchronous iterable types whose first type argument is the element type.
var asyncIterables = map[string]bool{"AsyncIterable": true, "AsyncIterableIterator": true, "AsyncIterator": true,
	"AsyncGenerator": true}

// iterElem is the element type the protocol yields for a value of type t: an array's element, a string's
// characters, a Map's entries (key and value), a Set's or an iterable's type argument; for await, an async
// iterable's type argument or a sync iterable's element awaited. ok is false when it is not established.
func (f *fn) iterElem(t model.TypeIx, async bool) (model.TypeIx, bool) {
	sp, ok := f.tb.specs[t]
	if !ok {
		return f.unknown(), false
	}
	elem, found := f.unknown(), false
	switch sp.Kind {
	case model.TypeSlice:
		elem, found = sp.Elem, true
	case model.TypeBasic:
		if sp.Basic == model.BasicString {
			elem, found = f.str(), true
		}
	case model.TypeInstance:
		s := f.tb.syms[sp.Sym]
		if s.Pkg != "globalThis" || s.Recv != "" || len(sp.Members) == 0 {
			break
		}
		switch {
		case (s.Name == "Map" || s.Name == "ReadonlyMap") && len(sp.Members) == 2:
			tu := spec(model.TypeTuple)
			tu.Members = []model.MemberSpec{f.w.member(model.MemberSlot, "", sp.Members[0].Type, 0),
				f.w.member(model.MemberSlot, "", sp.Members[1].Type, 0)}
			elem, found = f.tb.Type(tu), true
		case iterables[s.Name]:
			elem, found = sp.Members[0].Type, true
		case async && asyncIterables[s.Name]:
			return sp.Members[0].Type, true
		}
	case model.TypeInvalid, model.TypePointer, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc,
		model.TypeStruct, model.TypeInterface, model.TypeParam, model.TypeTuple, model.TypeUnion, model.TypeUnresolved,
		model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType, model.TypeVariant, model.TypeNamed:
	}
	if !found {
		return elem, false
	}
	if async {
		return f.awaited(elem)
	}
	return elem, true
}

// noPosition is an iteration element's position operand: TypeScript has no range over a function, whose yield
// parameters alone have positions (model OpIterElem B).
const noPosition = uint32(model.NoOperand)
