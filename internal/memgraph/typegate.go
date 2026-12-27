package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// The type gate of value follows. A follow that carries specific values through memory (a reach from function values
// or router objects: the reach run's creations, the wiring run's routers, a question started at such values) takes a
// written cell at a read, or steps to a read of a part, only when the read's declared type (its op's type in the
// reading body, a stored fact) can hold what it follows. The classes are coarse on purpose, so the gate only removes
// steps a type proves impossible: a value of a composite class (a function, a pointer, a slice or array, a map, a
// channel), and any part of one, is no bool, number or string, so a read of a basic type does not take it. Every
// other read type can hold it: a function, pointer or collection type (the value may sit inside), a named type, a
// struct, an interface, any/unknown, a type parameter, an instance, a type not established, TypeScript's unchecked
// types (unknown is can-hold). A follow from a start of another class, or of no known class, is not gated, nor is a
// follow of what its starts hold (Desc.Content: a taint, where the string field of a request carries the request's
// text).

// valueClass is a value's coarse kind for the gate.
type valueClass uint8

const (
	classAny       valueClass = iota // the type rules out no kind of value (or it is not known)
	classBasic                       // a bool, a number, a string, a symbol: no composite value nor part of one
	classComposite                   // a function, a pointer, a slice or array, a map, a channel
)

// valueClass is the class of value node n's op type (classAny: not a value op, or no type stored).
func (gr *Graph) valueClass(n uint32) valueClass {
	if int(n) >= len(gr.Kinds) || gr.Kinds[n] != KindValue {
		return classAny
	}
	f, i, ok := gr.opOf(n)
	if !ok || int(i) >= len(f.b.Ops.Type) {
		return classAny
	}
	t := f.b.Ops.Type[i]
	if int(t) >= len(f.b.Types.Kind) {
		return classAny
	}
	return typeClass(f.b, t)
}

// typeClass is the class of type t of body b.
func typeClass(b *model.Body, t model.TypeIx) valueClass {
	switch b.Types.Kind[t] {
	case model.TypeBasic:
		return basicClass(b.Types.Basic[t])
	case model.TypeFunc, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan:
		return classComposite
	case model.TypeInvalid, model.TypeNamed, model.TypeStruct, model.TypeInterface, model.TypeTuple, model.TypeParam,
		model.TypeInstance, model.TypeUnresolved, model.TypeUnion, model.TypeIntersection, model.TypeLiteral,
		model.TypeMeta, model.TypeMemberType, model.TypeVariant:
		return classAny // a named type, an aggregate, a type set, a type not established: may hold anything
	default:
		return classAny
	}
}

// basicClass is the class of basic kind k.
func basicClass(k model.BasicKind) valueClass {
	switch k {
	case model.BasicBool, model.BasicInt, model.BasicUint, model.BasicFloat, model.BasicComplex, model.BasicString,
		model.BasicUntypedInt, model.BasicUntypedFloat, model.BasicUntypedRune, model.BasicUntypedString,
		model.BasicUntypedBool, model.BasicSymbol, model.BasicBigInt:
		return classBasic
	case model.BasicInvalid, model.BasicUnsafePointer, model.BasicUntypedNil, model.BasicAny, model.BasicUnknown,
		model.BasicNever, model.BasicVoid, model.BasicUndefined, model.BasicObject:
		return classAny // an untyped machine pointer, nil, any/unknown, no value, any object: no kind is ruled out
	default:
		return classAny
	}
}

// composite reports whether every start is a value of the composite class: what a follow from them carries is no
// basic value, so a read of a basic type cannot be it.
func (gr *Graph) composite(starts []uint32) bool {
	for _, s := range starts {
		if gr.valueClass(s) != classComposite {
			return false
		}
	}
	return len(starts) > 0
}

// readHolds reports whether the follow may take a written cell at read node m: always, unless the run follows
// composite values only (run.gateBasic) and m's declared type is a basic one.
func (r *run) readHolds(m uint32) bool {
	return !r.gateBasic || r.gr.valueClass(m) != classBasic
}

// writtenReadHolds is readHolds for a read taking written cell wc: a cell a library row writes with what its source
// points at, or with an element, a key or a part of it (any pass but the source's own value: libRowGated false),
// holds no value of the start's class, so the gate does not apply to it.
func (r *run) writtenReadHolds(wc cellKey, m uint32) bool {
	if wc.lib != 0 && !noCell(wc.lib) {
		row, lx := int(wc.lib-1), r.gr.fns[wc.libFn].x
		if !libRowGated(&lx.Library, row) {
			return true
		}
	}
	return r.readHolds(m)
}

// libRowGated reports whether library row n writes its source's own value (PassValue): the written cell then holds
// a value of the source's class, which the type gate applies to.
func libRowGated(l *model.AcrossLibrary, n int) bool {
	return l.Pass[n] == model.PassValue
}

// partReads are the ops that read a part of their operand A: a field, an element, what it points at, an iteration's
// element or key.
var partReads = []model.OpKind{model.OpFieldRead, model.OpElemRead, model.OpLoad, model.OpIterElem, model.OpIterKey}

// partHolds reports whether a forward follow may step from value node n to node m, a read of a part of n, by a rule
// of family fam: always, unless the run follows composite values only and the part's declared type is a basic one
// (readHolds). A control-flow step (cflow, cflow-call, cflow-ret) carries the path's position, not the value, so the
// gate never applies to it: an op reading an int field of a pointer is still the next op of a path.
func (r *run) partHolds(fam graphaccess.Family, n, m uint32) bool {
	if !r.gateBasic || r.d.Direction != query.Forward || r.gr.Kinds[m] != KindValue || controlFlowFamily(fam) {
		return true
	}
	f, i, ok := r.gr.opOf(m)
	if !ok || !slices.Contains(partReads, f.b.Ops.Kind[i]) || f.value(uint32(f.b.Ops.A[i])) != n {
		return true
	}
	return r.readHolds(m)
}

// controlFlowFamily reports whether fam is one of the op-level path families.
func controlFlowFamily(fam graphaccess.Family) bool {
	return fam == FamCflow || fam == FamCflowCall || fam == FamCflowRet || fam == FamCflowValueCall || fam == FamCflowValueRet
}
