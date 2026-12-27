package python

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What Python runs with no call written: an operator, a truth test, an iteration, a formatted string and a hashed key
// each run a method of the operand's class when it has one (Language Reference 3.3, "Special method names"). Three cases:
//
//   - a value of a builtin type (plain) runs no code of the repository: the op alone;
//   - a value of a class of the repository whose bases are all known: a call of the class's method, or the op alone
//     when no class of it has one;
//   - any other value may run any: the op is marked (ctree.Expr.Overloadable: model.OpOverloadable) and Open. A truth
//     test and a hash, which are no op of their own, are then an implicit conversion to bool and to int.

// binaryMethods are, per operator node, the methods Python looks for: on the left operand, then on the right one.
var binaryMethods = map[string][2]string{"Add": {"__add__", "__radd__"}, "Sub": {"__sub__", "__rsub__"},
	"Mult": {"__mul__", "__rmul__"}, "Div": {"__truediv__", "__rtruediv__"}, "FloorDiv": {"__floordiv__", "__rfloordiv__"},
	"Mod": {"__mod__", "__rmod__"}, "Pow": {"__pow__", "__rpow__"}, "LShift": {"__lshift__", "__rlshift__"},
	"RShift": {"__rshift__", "__rrshift__"}, "BitOr": {"__or__", "__ror__"}, "BitXor": {"__xor__", "__rxor__"},
	"BitAnd": {"__and__", "__rand__"}, "Eq": {"__eq__", "__eq__"}, "NotEq": {"__ne__", "__ne__"}, "Lt": {"__lt__", "__gt__"},
	"LtE": {"__le__", "__ge__"}, "Gt": {"__gt__", "__lt__"}, "GtE": {"__ge__", "__le__"}}

var unaryMethods = map[string]string{"USub": "__neg__", "UAdd": "__pos__", "Invert": "__invert__"}

// The methods of the other uses, in the order Python looks for them.
var (
	boolMethods     = []string{"__bool__", "__len__"}
	textMethods     = []string{"__format__", "__str__", "__repr__"}
	iterMethods     = []string{"__iter__", "__getitem__"}
	hashMethods     = []string{"__hash__"}
	containsMethods = []string{"__contains__", "__iter__", "__getitem__"}
)

// plainCalls are the builtin functions and classes whose result is a value of a builtin type.
var plainCalls = map[string]bool{"len": true, "int": true, "float": true, "bool": true, "str": true, "repr": true, "ascii": true,
	"bytes": true, "bytearray": true, "complex": true, "ord": true, "chr": true, "hex": true, "oct": true, "bin": true,
	"id": true, "hash": true, "isinstance": true, "issubclass": true, "callable": true, "hasattr": true, "any": true, "all": true,
	"format": true, "input": true, "dir": true, "list": true, "dict": true, "set": true, "frozenset": true, "tuple": true,
	"sorted": true, "range": true, "enumerate": true, "zip": true, "map": true, "filter": true, "slice": true}

// plainMethods are the methods of the builtin containers whose result is a value of a builtin type, whatever they
// hold; every method of a str returns one.
var plainMethods = map[string]bool{"keys": true, "values": true, "items": true, "copy": true, "count": true, "index": true,
	"union": true, "intersection": true, "difference": true, "symmetric_difference": true, "issubset": true,
	"issuperset": true, "isdisjoint": true, "append": true, "extend": true, "insert": true, "update": true, "add": true,
	"clear": true, "sort": true, "reverse": true, "discard": true, "remove": true}

// hashedArgs are the methods of dict and set that hash their first argument.
var hashedArgs = map[string]bool{"get": true, "pop": true, "setdefault": true, "add": true, "discard": true, "remove": true}

// plain reports whether n's value is of a builtin type, whose operators run no code of the repository: by its form (a
// literal, a display, an operator on such values), by its type (typeOf: an annotation counts), or as what a builtin
// returns. Of a builtin container's own operators this holds whatever the container holds.
func (x *fn) plain(n *Node) bool {
	if n == nil {
		return false
	}
	if p, ok := x.plains[n]; ok {
		return p
	}
	p := plainType(x.containerOf(n)) || x.plainForm(n)
	if x.plains == nil {
		x.plains = map[*Node]bool{}
	}
	x.plains[n] = p
	return p
}

// containerOf is typeOf n, and the type of a module variable that is a builtin container changed in place.
func (x *fn) containerOf(n *Node) *ctree.TypeRef {
	if n.C == "Name" && !x.isLocal(n.Str("id")) && !x.captured(n.Str("id")) {
		if b, ok := x.global(n.Str("id")); ok && b.kind == kGlobal && x.u.changedGlobals[b.qn] != nil {
			return x.u.changedGlobals[b.qn]
		}
	}
	return x.typeOf(n)
}

func (x *fn) allPlain(ns ...*Node) bool {
	for _, n := range ns {
		if !x.plain(n) {
			return false
		}
	}
	return true
}

func (x *fn) plainForm(n *Node) bool {
	switch n.C {
	case "Constant", "Lambda", "GeneratorExp":
		return true
	case "BinOp":
		return x.allPlain(n.Node("left"), n.Node("right"))
	case "UnaryOp":
		return n.Node("op").C == "Not" || x.plain(n.Node("operand"))
	case "BoolOp":
		return x.allPlain(n.List("values")...)
	case "IfExp":
		return x.allPlain(n.Node("body"), n.Node("orelse"))
	case "NamedExpr":
		return x.plain(n.Node("value"))
	case "Subscript":
		v := n.Node("value")
		_, cls := libraryClassOf(x.typeOf(v))
		return cls == "str" || n.Node("slice").C == "Slice" && x.plain(v)
	case "Compare":
		for _, op := range n.List("ops") {
			switch op.C {
			case "Is", "IsNot", "In", "NotIn":
			default: // a comparison's result is what the operand's method returns
				return x.plain(n.Node("left")) && x.allPlain(n.List("comparators")...)
			}
		}
		return true
	case "Name":
		if x.isLocal(n.Str("id")) || x.captured(n.Str("id")) {
			return false
		}
		b, ok := x.global(n.Str("id"))
		return ok && (b.kind == kFunction || b.kind == kModule)
	case "Call":
		f := n.Node("func")
		switch f.C {
		case "Name":
			name := f.Str("id")
			return plainCalls[name] && !x.isLocal(name) && !x.captured(name) && x.u.unbound(x.m, x.local, name)
		case "Attribute":
			pkg, cls := libraryClassOf(x.typeOf(f.Node("value")))
			return pkg == builtinsPkg && (cls == "str" || plainMethods[f.Str("attr")])
		}
	}
	return false
}

// plainType reports a builtin type: a scalar, a list, a dict, a function, or a class of the builtins module.
func plainType(t *ctree.TypeRef) bool {
	if t == nil {
		return false
	}
	if t.Kind == ctree.TypeFunc || t.Kind == ctree.TypeBasic {
		return true
	}
	pkg, _ := libraryClassOf(t)
	return pkg == builtinsPkg
}

// implied is what a use of a value runs: nothing, method name of class owner on a value of class cls, or code not
// established (open).
type implied struct {
	open             bool
	cls, owner, name string
}

func (r implied) nothing() bool { return !r.open && r.name == "" }

// runs is what a use of n's value runs that looks for the methods names, in order, on its class. A class another class
// of the repository derives from and gives a method it lacks may run that one: open.
func (x *fn) runs(n *Node, names ...string) implied {
	if x.plain(n) {
		return implied{}
	}
	cls := x.classOf(n)
	if cls == "" {
		return implied{open: true}
	}
	lin, _ := x.u.mro(cls)
	for _, name := range names {
		if slices.ContainsFunc(lin, func(c *class) bool { return x.decoratorGives(c, name) }) {
			return implied{open: true}
		}
		owner, exact := x.u.method(cls, name)
		if !exact {
			return implied{open: true}
		}
		if owner != "" {
			if c := x.u.class(owner); len(c.methods[name].List("decorator_list")) > 0 {
				return implied{open: true} // what the decorator returns runs
			}
			return implied{cls: cls, owner: owner, name: name}
		}
		for _, h := range x.u.heirsOf(cls) {
			if _, ok := h.methods[name]; ok {
				return implied{open: true}
			}
		}
	}
	return implied{}
}

// decoratorGives reports whether a decorator of class c may give it method name, which its body does not define.
func (x *fn) decoratorGives(c *class, name string) bool {
	if _, own := c.methods[name]; own {
		return false
	}
	return c.decorated || c.written[name]
}

// operator is e, operator node op on left and right (right nil: unary), as what it runs: the operator alone, marked
// when it may run code not established, or the call of the operand's method. An operator on operands of a class
// that is known and of a builtin type tries the one method there is; two of one class try the left one's.
func (x *fn) operator(e *ctree.Expr, op string, left, right *Node) *ctree.Expr {
	if right == nil {
		r := x.runs(left, unaryMethods[op])
		if r.name != "" {
			return x.methodOf(r, e, e.X)
		}
		e.Overloadable = r.open
		return e
	}
	l, r := x.runs(left, binaryMethods[op][0]), x.runs(right, binaryMethods[op][1])
	if op == "In" {
		// the members are compared with the left operand, which a dict or a set hashes
		l, r = x.runs(left, "__eq__", "__hash__"), x.runs(right, containsMethods...)
		if l.nothing() && r.name == "__contains__" {
			return x.methodOf(r, e, e.Y, e.X)
		}
		e.Overloadable = !l.nothing() || !r.nothing()
		return e
	}
	switch {
	case l.nothing() && r.nothing():
		if op == "NotEq" { // with no __ne__, != is not ==
			e.Overloadable = !x.runs(left, "__eq__").nothing() || !x.runs(right, "__eq__").nothing()
		}
	case l.name != "" && (r.nothing() || r.cls == l.cls):
		return x.methodOf(l, e, e.X, e.Y)
	case l.nothing() && r.name != "" && evaluatesNothing(e.X):
		return x.methodOf(r, e, e.Y, e.X)
	default:
		e.Overloadable = true
	}
	return e
}

// augmented is e, target op= value, as what it runs (operator): the target's in-place method, else the operator's.
func (x *fn) augmented(e *ctree.Expr, op string, target, value *Node) *ctree.Expr {
	if c := mutableContainer(x.containerOf(target)); c == "list" && op == "Add" || c == "dict" && op == "BitOr" {
		// list.__iadd__ and dict.__ior__ take the value's elements and give the container itself
		e.Type = x.typeOf(target)
		if e.Type == nil || e.Type.Kind == ctree.TypeUnknown {
			// a module variable: its type is the one of its assignment, which any module may rebind. The operator is said
			// to run nothing and the type is not said: a method called on the variable later is no write into this list,
			// as two reads of a module variable are not known to give one object.
			// Not stated: iterating the value may run code (its __iter__). A reader following the list's elements forward
			// loses the break at the next call when such a point stands between two calls.
			e.Type = ctree.Unknown(model.ReasonUncheckedType)
			return e
		}
		e.Y = x.used(value, e.Y, e.Type, iterMethods)
		return e
	}
	m := binaryMethods[op]
	l, r := x.runs(target, "__i"+m[0][2:], m[0]), x.runs(value, m[1])
	if l.name != "" && e.Target.Kind == ctree.ExprLocal && (r.nothing() || r.cls == l.cls) {
		old := *e.Target
		e.Op, e.Y = model.OperatorInvalid, x.methodOf(l, &ctree.Expr{Site: e.Site, Type: unknownType()}, &old, e.Y)
		return e
	}
	e.Overloadable = !l.nothing() || !r.nothing()
	return e
}

// key is subscript n's index or key: hashed where the container is a dict.
func (x *fn) key(n *Node) *ctree.Expr { return x.keyed(n, x.expr(n.Node("slice"))) }

// keyed is k, subscript n's translated index or key, as key gives it.
func (x *fn) keyed(n *Node, k *ctree.Expr) *ctree.Expr {
	if pkg, cls := libraryClassOf(x.typeOf(n.Node("value"))); pkg == builtinsPkg && cls == "dict" {
		return x.hashed(n.Node("slice"), k)
	}
	return k
}

// evaluatesNothing reports an expression whose place in the order of evaluation decides nothing: a literal, a variable.
func evaluatesNothing(e *ctree.Expr) bool {
	return e.Kind == ctree.ExprLit || e.Kind == ctree.ExprLocal
}

// methodOf is the call of method r on recv with args that expression e stands for.
func (x *fn) methodOf(r implied, e, recv *ctree.Expr, args ...*ctree.Expr) *ctree.Expr {
	return x.u.inherited(r.cls, r.owner, &ctree.Expr{Kind: ctree.ExprCall, Site: e.Site, Type: e.Type, Recv: recv,
		Sym: ctree.Sym{Kind: ctree.SymMethod, Name: r.name, Owner: r.owner}, Args: args})
}

// used is e, the value of n, used in a way that looks for the methods names and gives a value of type t (bool: a truth
// test; int: a hash; a container: its elements taken): e itself when that runs nothing.
func (x *fn) used(n *Node, e *ctree.Expr, t *ctree.TypeRef, names []string) *ctree.Expr {
	if e == nil {
		return nil
	}
	r := x.runs(n, names...)
	if r.nothing() {
		return e
	}
	u := &ctree.Expr{Kind: ctree.ExprExt, Site: e.Site, Type: t, X: e, Ext: usedOp{}}
	if r.name != "" {
		c := x.methodOf(r, u, nil)
		u.Sym, u.Ext = c.Sym, usedOp{call: c}
	}
	return u
}

// hashed is e, the value of key n, hashed.
func (x *fn) hashed(n *Node, e *ctree.Expr) *ctree.Expr {
	return x.used(n, e, ctree.Basic(model.BasicInt, 0), hashMethods)
}

// usedOp is a use of value X that no operator writes: X's method called (call), or an implicit conversion marked
// Overloadable. The value is X's own: a test decides on it, a key is stored as it is.
type usedOp struct{ call *ctree.Expr }

// Lower writes the use.
func (u usedOp) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	v := l.Expr(e.X)
	if u.call != nil {
		l.CallMethod(u.call, u.call.Sym, v)
		return v
	}
	h := l.Head(&ctree.Expr{Site: e.Site, Type: e.Type, Overloadable: true})
	h.Flags |= model.OpImplicit
	l.Ops().Convert(h, model.ConvertCoerce, v)
	return v
}

// test is expression n as a condition: each value the condition decides on tested for its truth. A comparison's result
// is not tested again: the comparison is itself marked where what it runs, and so returns, is not known.
func (x *fn) test(n *Node) *ctree.Expr {
	switch {
	case n == nil:
		return nil
	case n.C == "BoolOp":
		return x.boolOp(n, x.test)
	case n.C == "Compare", n.C == "UnaryOp" && n.Node("op").C == "Not":
		return x.expr(n)
	}
	return x.used(n, x.expr(n), ctree.Basic(model.BasicBool, 0), boolMethods)
}

// boolOp is and or or of n's values: each but the last is tested, and the last is what last gives.
func (x *fn) boolOp(n *Node, last func(*Node) *ctree.Expr) *ctree.Expr {
	vs := n.List("values")
	e := last(vs[len(vs)-1])
	for i := len(vs) - 2; i >= 0; i-- {
		e = &ctree.Expr{Kind: ctree.ExprLogical, Site: site(n), Type: unknownType(), And: n.Node("op").C == "And", X: x.test(vs[i]), Y: e}
	}
	return e
}

// iterated is the value a for over n iterates and whether its steps may run code not established: n's own value, or
// what its class's __iter__ returns (a generator's steps run the generator, which the call names).
func (x *fn) iterated(n *Node, async bool) (*ctree.Expr, bool) {
	names := iterMethods
	if async {
		names = []string{"__aiter__"}
	}
	r := x.runs(n, names...)
	e := x.expr(n)
	if r.name != names[0] {
		return e, !r.nothing()
	}
	call := x.methodOf(r, &ctree.Expr{Site: e.Site, Type: unknownType()}, e)
	return call, !lazyCall(x.u.class(r.owner).methods[r.name])
}
