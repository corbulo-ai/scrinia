package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// bodyTables interns a body's symbols, types and literals for the type and identity mapping the declarations use
// (fragWriter), keeping the spec of every type and symbol so a value's type can be read back (callee naming).
type bodyTables struct {
	b     *translate.Body
	specs map[model.TypeIx]model.TypeSpec
	syms  map[model.SymIx]translate.SymSpec
	strs  map[model.StrIx]string // the strings interned through the tables (type member names)
	lits  map[model.LitIx]plit   // the literals interned through the tables (literal types)
}

func newBodyTables(b *translate.Body) *bodyTables {
	return &bodyTables{b: b, specs: map[model.TypeIx]model.TypeSpec{}, syms: map[model.SymIx]translate.SymSpec{},
		strs: map[model.StrIx]string{}, lits: map[model.LitIx]plit{}}
}

func (t *bodyTables) String(s string) model.StrIx {
	x := t.b.String(s)
	t.strs[x] = s
	return x
}

func (t *bodyTables) OptString(s string) model.StrIx {
	if s == "" {
		return model.NoStr
	}
	return t.String(s)
}

func (t *bodyTables) Sym(s translate.SymSpec) model.SymIx {
	ix := t.b.Sym(s)
	t.syms[ix] = s
	return ix
}

func (t *bodyTables) Type(s model.TypeSpec) model.TypeIx {
	ix := t.b.Type(s)
	t.specs[ix] = s
	return ix
}

func (t *bodyTables) Lit(k model.LitKind, bits uint64, text string) model.LitIx {
	x := t.b.Lit(k, bits, text)
	t.lits[x] = plit{kind: k, bits: bits, text: text}
	return x
}

// AddUnresolved records a type of the body that does not resolve (an as T naming nothing). The writer gives the
// type node's file span; a body's records are anchored relative to the body's origin, as its ops are.
func (t *bodyTables) AddUnresolved(s model.UnresolvedSpec) {
	s.Op = model.NoOp
	s.Site = t.b.Site(int(s.Site.Start), int(s.Site.End))
	t.b.Ops().AddUnresolved(s)
}

// unknown is the type of a value whose type is not established (an unannotated binding, an untyped call).
func (f *fn) unknown() model.TypeIx { return f.w.undeclared() }

func (f *fn) basic(k model.BasicKind) model.TypeIx { return f.w.basic(k) }

func (f *fn) number() model.TypeIx { return f.w.basic(model.BasicFloat) }

func (f *fn) str() model.TypeIx { return f.w.basic(model.BasicString) }

func (f *fn) boolean() model.TypeIx { return f.w.basic(model.BasicBool) }

// named is the type naming symbol s (a class, an interface, a lib type).
func (f *fn) named(s translate.SymSpec) model.TypeIx {
	t := spec(model.TypeNamed)
	t.Sym = f.tb.Sym(s)
	return f.tb.Type(t)
}

// sliceOf is the type of an array of elem.
func (f *fn) sliceOf(elem model.TypeIx) model.TypeIx {
	t := spec(model.TypeSlice)
	t.Elem = elem
	return f.tb.Type(t)
}

// meta is the type of a class value: type[C].
func (f *fn) meta(of model.TypeIx) model.TypeIx {
	t := spec(model.TypeMeta)
	t.Elem = of
	return f.tb.Type(t)
}

// none is the type of a call that yields nothing (a constructor run on its object): the empty tuple.
func (f *fn) none() model.TypeIx { return f.tb.Type(spec(model.TypeTuple)) }

// basicOf reports value v's basic kind when its type is a basic type.
func (f *fn) basicOf(v model.ValIx) (model.BasicKind, bool) {
	sp, ok := f.tb.specs[f.vt[v]]
	if !ok || sp.Kind != model.TypeBasic {
		return model.BasicInvalid, false
	}
	return sp.Basic, true
}

// arith is the type of an arithmetic operator's result: a number when both operands are numbers, a bigint when
// both are bigints (mixing them throws), otherwise not established (an unannotated operand may be either).
func (f *fn) arith(x, y model.ValIx) model.TypeIx {
	a, ok1 := f.basicOf(x)
	if y == model.NoOp {
		if ok1 && (a == model.BasicFloat || a == model.BasicBigInt) {
			return f.basic(a)
		}
		return f.unknown()
	}
	b, ok2 := f.basicOf(y)
	if ok1 && ok2 && a == b && (a == model.BasicFloat || a == model.BasicBigInt) {
		return f.basic(a)
	}
	return f.unknown()
}

// plus is the type of a + b: a string when either operand is one, otherwise as arithmetic.
func (f *fn) plus(x, y model.ValIx) model.TypeIx {
	if a, ok := f.basicOf(x); ok && a == model.BasicString {
		return f.str()
	}
	if b, ok := f.basicOf(y); ok && b == model.BasicString {
		return f.str()
	}
	return f.arith(x, y)
}

// primitive reports a value proven primitive (a literal or a value of a basic type): converting it runs no code of
// the program.
func (f *fn) primitive(v model.ValIx) bool {
	k, ok := f.basicOf(v)
	if !ok {
		return false
	}
	return primitives[k]
}

// provenPrimitive reports a value that is a primitive by how the code makes it, not by a declared type (which the
// run time does not check): a literal of a primitive (a regular expression literal is an object), an operator's
// result, or an implicit coercion's (each yields a primitive). Converting or awaiting such a value runs no code of
// the program.
func (f *fn) provenPrimitive(v model.ValIx) bool {
	k, sub := f.b.Ops().KindOf(v)
	return (k == model.OpLiteral && f.primitive(v)) || k == model.OpOperator ||
		(k == model.OpConvert && model.ConvertKind(sub) == model.ConvertCoerce)
}

// primitives are the basic kinds of JavaScript's primitive values.
var primitives = map[model.BasicKind]bool{model.BasicFloat: true, model.BasicString: true, model.BasicBool: true,
	model.BasicBigInt: true, model.BasicUntypedNil: true, model.BasicUndefined: true}

// nonNullish reports a value proven neither null nor undefined by how it was made (a construction, a closure, a
// function reference, or a literal other than null and undefined) or by an optional link's test.
func (f *fn) nonNullish(v model.ValIx) bool {
	if v == model.NoOp {
		return false
	}
	if f.notNil[v] {
		return true
	}
	k, _ := f.b.Ops().KindOf(v)
	if k == model.OpLiteral {
		b, _ := f.basicOf(v)
		return b != model.BasicUntypedNil && b != model.BasicUndefined
	}
	return k == model.OpConstructObject || k == model.OpConstructCollection || k == model.OpClosure || k == model.OpFuncRef
}

// derefMark is the NilDeref mark of an access to base: a member of null or undefined throws a TypeError.
func (f *fn) derefMark(base model.ValIx) model.MayPanic {
	if f.nonNullish(base) {
		return 0
	}
	return model.PanicNilDeref
}

// mergeType is the type of a merge of two values: theirs when they agree, otherwise not established.
func (f *fn) mergeType(x, y model.ValIx) model.TypeIx {
	if f.vt[x] == f.vt[y] {
		return f.vt[x]
	}
	return f.unknown()
}
