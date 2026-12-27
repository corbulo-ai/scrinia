package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// functionNew is new expression n's constructor c taken as the function it names, when c is a function another
// module declares whose declaration states it returns an object (functionNewResult: new express.Router()): the
// function itself runs (ECMA-262 [[Construct]] of an ordinary function, the fresh object as this), and its result
// is new's value, of type rt. A class, or a constructor function whose instances' methods are its prototype's (no
// declared object result: new xmldom.DOMParser()), is not one: new makes its instance (classTarget's constructor).
func (f *fn) functionNew(c classRef, n nid) (classRef, model.TypeIx, bool) {
	if c.sym.Kind != model.SymFunction || c.sym.Pkg == f.m.path {
		return classRef{}, model.NoType, false
	}
	fc := c
	fc.ctor = c.sym
	nargs := 0
	if a := f.s.child(n, "arguments"); a != noNode {
		nargs = len(f.s.children(a))
	}
	rt, ok := f.functionNewResult(fc, nargs)
	return fc, rt, ok
}

// functionNewResult is the type a function of another module run by new returns, when the signature its declaration
// states for nargs arguments returns an object type (a function, an interface, a class or a structural object type):
// that object is then the value of new (ECMA-262 [[Construct]]: a returned Object replaces the fresh one). ok is
// false for a function whose result is not declared and for a result that may be a primitive.
func (f *fn) functionNewResult(c classRef, nargs int) (model.TypeIx, bool) {
	t, fds := f.staticValue(c.sym, c.prov)
	sig, _, _ := f.pickSignature(callSig{calleeT: t, fds: fds}, nargs, func(int) model.TypeIx { return model.NoType }, nil)
	if sig == model.NoType {
		return model.NoType, false
	}
	rt := f.resultType(sig)
	return rt, f.objectType(rt)
}

// objectType reports whether every value of type t is an Object (ECMA-262 Type(v) is Object): a function, array,
// tuple, map or structural object type, or a named interface or class type. A basic, literal or parameter type, a
// union or intersection, an instance, a type member, and a type not established may hold a primitive or are not
// read here: not known to be an Object.
func (f *fn) objectType(t model.TypeIx) bool {
	sp, ok := f.tb.specs[t]
	if !ok {
		return false
	}
	switch sp.Kind {
	case model.TypeFunc, model.TypeInterface, model.TypeStruct, model.TypeSlice, model.TypeArray, model.TypeTuple, model.TypeMap:
		return true
	case model.TypeNamed:
		return f.objectDecl(sp.Sym)
	case model.TypeBasic, model.TypeChan, model.TypeInstance, model.TypeIntersection, model.TypeLiteral, model.TypeMemberType,
		model.TypeMeta, model.TypeParam, model.TypePointer, model.TypeUnion, model.TypeUnresolved, model.TypeVariant,
		model.TypeInvalid:
	}
	return false
}

// objectDecl reports whether the named type sym is declared only as interfaces or classes (and is declared).
func (f *fn) objectDecl(sym model.SymIx) bool {
	if sym == model.NoSym {
		return false
	}
	s := f.tb.syms[sym]
	ds := f.env().decls(s.Pkg, s.Recv, s.Name)
	for _, l := range ds {
		if l.kind() != model.DeclTypeDecl {
			return false
		}
		if k := model.TypeDeclKind(l.sub()); k != model.TypeDeclInterface && k != model.TypeDeclClass {
			return false
		}
	}
	return len(ds) > 0
}
