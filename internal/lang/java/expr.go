package java

import (
	"bytes"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// binaryOps are Java's binary operators (JLS 15.17–15.22) by tree kind; && and || are ExprLogical.
var binaryOps = map[string]model.OperatorKind{
	"PLUS": model.OperatorAdd, "MINUS": model.OperatorSub, "MULTIPLY": model.OperatorMul, "DIVIDE": model.OperatorQuo,
	"REMAINDER": model.OperatorRem, "LEFT_SHIFT": model.OperatorShl, "RIGHT_SHIFT": model.OperatorShr,
	"UNSIGNED_RIGHT_SHIFT": model.OperatorUShr, "LESS_THAN": model.OperatorLt, "GREATER_THAN": model.OperatorGt,
	"LESS_THAN_EQUAL": model.OperatorLe, "GREATER_THAN_EQUAL": model.OperatorGe, "EQUAL_TO": model.OperatorEq,
	"NOT_EQUAL_TO": model.OperatorNe, "AND": model.OperatorAnd, "XOR": model.OperatorXor, "OR": model.OperatorOr,
}

// compoundOps are the compound assignment operators by tree kind (JLS 15.26.2).
var compoundOps = map[string]model.OperatorKind{
	"PLUS_ASSIGNMENT": model.OperatorAdd, "MINUS_ASSIGNMENT": model.OperatorSub, "MULTIPLY_ASSIGNMENT": model.OperatorMul,
	"DIVIDE_ASSIGNMENT": model.OperatorQuo, "REMAINDER_ASSIGNMENT": model.OperatorRem,
	"LEFT_SHIFT_ASSIGNMENT": model.OperatorShl, "RIGHT_SHIFT_ASSIGNMENT": model.OperatorShr,
	"UNSIGNED_RIGHT_SHIFT_ASSIGNMENT": model.OperatorUShr, "AND_ASSIGNMENT": model.OperatorAnd,
	"XOR_ASSIGNMENT": model.OperatorXor, "OR_ASSIGNMENT": model.OperatorOr,
}

// unaryOps are the unary operators that compute a value (JLS 15.15).
var unaryOps = map[string]model.OperatorKind{
	"UNARY_PLUS": model.OperatorPlus, "UNARY_MINUS": model.OperatorNeg, "BITWISE_COMPLEMENT": model.OperatorBitNot,
	"LOGICAL_COMPLEMENT": model.OperatorNot,
}

// classKinds are the declaration kinds a name naming a type (or a package) resolves to: no value.
var classKinds = map[string]bool{"CLASS": true, "INTERFACE": true, "ENUM": true, "RECORD": true,
	"ANNOTATION_TYPE": true, "PACKAGE": true, "TYPE_PARAMETER": true}

// typeTrees are the kinds of a tree that is a type as written (int[], List<String>): no value.
var typeTrees = map[string]bool{"ARRAY_TYPE": true, "PARAMETERIZED_TYPE": true, "PRIMITIVE_TYPE": true, "ANNOTATED_TYPE": true}

// isTypeName reports a name, qualified name or type tree that names a type or a package (the qualifier of a static
// member, of a method reference).
func (fn *fnTr) isTypeName(n *Node) bool {
	if n != nil && typeTrees[n.K] {
		return true
	}
	if n == nil || (n.K != "IDENTIFIER" && n.K != "MEMBER_SELECT") {
		return false
	}
	r := fn.ft.d.ref(n.Ref)
	return r != nil && classKinds[r.Kind]
}

// nonNull reports an expression whose value is never null: the receiver, a new object or array, a literal.
func nonNull(n *Node) bool {
	switch n.K {
	case "NEW_CLASS", "NEW_ARRAY", "STRING_LITERAL", "TEXT_BLOCK", "LAMBDA_EXPRESSION", "MEMBER_REFERENCE":
		return true
	case "IDENTIFIER", "MEMBER_SELECT":
		return n.Name == "this" || n.Name == "super"
	case "PARENTHESIZED":
		return nonNull(n.X)
	}
	return len(n.CV) > 0
}

// deref is the may-fail mark of reaching through a value of node n: a null reference throws.
func deref(n *Node) model.MayPanic {
	if nonNull(n) {
		return 0
	}
	return model.PanicNilDeref
}

// effects are the kinds whose value is never only a constant, whatever their type says: their effects run.
var effects = map[string]bool{"ASSIGNMENT": true, "METHOD_INVOCATION": true, "POSTFIX_INCREMENT": true,
	"POSTFIX_DECREMENT": true, "PREFIX_INCREMENT": true, "PREFIX_DECREMENT": true}

func (fn *fnTr) expr(n *Node) *ctree.Expr {
	if n == nil {
		return nil
	}
	site, row := nodeSite(n), tableRow(n.K)
	ft := fn.ft
	if n.CV != nil && !effects[n.K] && compoundOps[n.K] == model.OperatorInvalid {
		// a constant expression: javac computed its value (JLS 15.29), and every read of a constant variable is it
		e := ft.constant(n.CV, n.T, site)
		e.Row = row
		return e
	}
	e := &ctree.Expr{Site: site, Row: row, Type: ft.typeRef(n.T)}
	switch n.K {
	case "NULL_LITERAL":
		// the null type (JLS 4.1), which javac states only where it attributed the literal
		e.Kind, e.Lit, e.Type = ctree.ExprLit, model.LitNil, primitives["null"]
	case "STRING_LITERAL", "INT_LITERAL", "LONG_LITERAL", "FLOAT_LITERAL", "DOUBLE_LITERAL", "CHAR_LITERAL", "BOOLEAN_LITERAL":
		// an attributed literal has a constant value (above); this one was not attributed
		e = ft.literal(n, site)
		e.Row = row
	case "PARENTHESIZED":
		return fn.expr(n.X)
	case "IDENTIFIER":
		return fn.name(n)
	case "MEMBER_SELECT":
		return fn.selectExpr(n)
	case "ASSIGNMENT":
		e.Kind, e.Target, e.Y = ctree.ExprAssign, fn.target(n.LHS), fn.coerce(fn.expr(n.RHS), n.RHS.T, n.LHS.T)
		e.Target.Panics |= fn.accessPanics(n.LHS)
	case "POSTFIX_INCREMENT", "POSTFIX_DECREMENT", "PREFIX_INCREMENT", "PREFIX_DECREMENT":
		e.Kind, e.Target = ctree.ExprAssign, fn.target(n.X)
		e.Target.Panics |= fn.accessPanics(n.X)
		e.Op, e.Y = model.OperatorAdd, fn.intLit(1, site)
		if n.K == "POSTFIX_DECREMENT" || n.K == "PREFIX_DECREMENT" {
			e.Op = model.OperatorSub
		}
		e.Post = n.K == "POSTFIX_INCREMENT" || n.K == "POSTFIX_DECREMENT"
	case "CONDITIONAL_AND", "CONDITIONAL_OR":
		e.Kind, e.And, e.X, e.Y = ctree.ExprLogical, n.K == "CONDITIONAL_AND", fn.cond(n.X), fn.cond(n.Y)
	case "CONDITIONAL_EXPRESSION":
		e.Kind, e.X = ctree.ExprCond, fn.cond(n.Cond)
		e.Then, e.Else = fn.coerce(fn.expr(n.Then), n.Then.T, n.T), fn.coerce(fn.expr(n.Else), n.Else.T, n.T)
	case "METHOD_INVOCATION":
		return fn.call(n)
	case "NEW_CLASS":
		return fn.newClass(n)
	case "NEW_ARRAY":
		return fn.newArray(n)
	case "ARRAY_ACCESS":
		e.Kind, e.X, e.Y = ctree.ExprIndex, fn.expr(n.X), fn.coerce(fn.expr(n.Index), n.Index.T, ft.primitiveRow(n.Index.T))
		e.Panics = model.PanicIndexRange | deref(n.X)
	case "TYPE_CAST":
		return fn.cast(n)
	case "INSTANCE_OF":
		return fn.instanceOf(n)
	case "LAMBDA_EXPRESSION":
		return fn.lambda(n)
	case "MEMBER_REFERENCE":
		return fn.memberRef(n)
	case "SWITCH_EXPRESSION":
		return fn.switchExpr(n)
	case "ERRONEOUS":
		return fn.opaque(n, row, model.ReasonParseRecovery, false, nil)
	default:
		if op, ok := binaryOps[n.K]; ok {
			return fn.binary(n, op)
		}
		if op, ok := compoundOps[n.K]; ok {
			e.Kind, e.Op, e.Target = ctree.ExprAssign, op, fn.target(n.LHS)
			e.Target.Panics |= fn.accessPanics(n.LHS)
			e.Y = fn.expr(n.RHS)
			if r := ft.d.ref(n.Op); r != nil && len(r.Params) == 2 {
				e.Y = fn.operand(e.Y, n.RHS.T, r.Params[1], ft.isString(n.LHS.T))
			}
			if (op == model.OperatorQuo || op == model.OperatorRem) && integral(ft.d.primitiveOf(ft.primitiveRow(n.LHS.T))) {
				e.Panics = model.PanicDivideByZero
			}
			return e
		}
		if op, ok := unaryOps[n.K]; ok {
			e.Kind, e.Op, e.X = ctree.ExprOperator, op, fn.coerce(fn.expr(n.X), n.X.T, ft.primitiveRow(n.X.T))
			return e
		}
		if why, ok := notModeled[n.K]; ok {
			return fn.opaque(n, row, why, false, nil)
		}
		ft.fail("expression of kind %s at %d", n.K, n.S)
		return fn.opaque(n, row, model.ReasonInternalFailure, false, nil)
	}
	return e
}

// accessPanics are the may-fail marks of storing into place n: an element's index and array, a field's object.
func (fn *fnTr) accessPanics(n *Node) model.MayPanic {
	switch n.K {
	case "ARRAY_ACCESS":
		return model.PanicIndexRange | deref(n.X)
	case "MEMBER_SELECT":
		if r := fn.ft.d.ref(n.Ref); r != nil && !r.Static {
			return deref(n.X)
		}
	case "PARENTHESIZED":
		return fn.accessPanics(n.X)
	}
	return 0
}

// target is an assignment's target: a variable, a field, an element (never a constant's value).
func (fn *fnTr) target(n *Node) *ctree.Expr {
	switch n.K {
	case "PARENTHESIZED":
		return fn.target(n.X)
	case "IDENTIFIER":
		return fn.name(n)
	case "MEMBER_SELECT":
		return fn.selectExpr(n)
	case "ARRAY_ACCESS":
		return &ctree.Expr{Kind: ctree.ExprIndex, Site: nodeSite(n), Row: tableRow(n.K), Type: fn.ft.typeRef(n.T),
			X: fn.expr(n.X), Y: fn.coerce(fn.expr(n.Index), n.Index.T, fn.ft.primitiveRow(n.Index.T))}
	}
	fn.ft.fail("assignment to a %s at %d", n.K, n.S)
	return fn.opaque(n, tableRow(n.K), model.ReasonInternalFailure, false, nil)
}

func (ft *fileTr) isString(t int) bool {
	r := ft.d.classOf(t)
	return r != nil && r.Bin == "java.lang.String"
}

// operand is an operator's operand of type row from, promoted to the operator's parameter type row to; an operand
// of string concatenation that is no String is converted by its toString (or String.valueOf).
func (fn *fnTr) operand(e *ctree.Expr, from, to int, concat bool) *ctree.Expr {
	if concat && !fn.ft.isString(from) && fn.ft.d.primitiveOf(from) != "null" {
		return &ctree.Expr{Kind: ctree.ExprConvert, Site: e.Site, Type: ctree.Basic(model.BasicString, 0), Convert: model.ConvertCoerce, X: e}
	}
	return fn.coerce(e, from, to)
}

// binary is a binary operator over its operands promoted to the types javac resolved it for.
func (fn *fnTr) binary(n *Node, op model.OperatorKind) *ctree.Expr {
	ft := fn.ft
	e := &ctree.Expr{Kind: ctree.ExprOperator, Site: nodeSite(n), Row: tableRow(n.K), Type: ft.typeRef(n.T), Op: op,
		X: fn.expr(n.X), Y: fn.expr(n.Y)}
	concat := op == model.OperatorAdd && ft.isString(n.T)
	if r := ft.d.ref(n.Op); r != nil && len(r.Params) == 2 {
		e.X = fn.operand(e.X, n.X.T, r.Params[0], concat)
		e.Y = fn.operand(e.Y, n.Y.T, r.Params[1], concat)
	}
	if (op == model.OperatorQuo || op == model.OperatorRem) && integral(ft.d.primitiveOf(n.T)) {
		e.Panics = model.PanicDivideByZero // integer division or remainder by zero throws ArithmeticException
	}
	return e
}

// name is a simple name: a variable, a field (of the receiver, or of an enclosing instance), this or super.
func (fn *fnTr) name(n *Node) *ctree.Expr {
	site := nodeSite(n)
	if n.Name == "this" || n.Name == "super" {
		return fn.this(site)
	}
	if n.L != 0 {
		if p := fn.place(n.L, site); p != nil {
			p.Row = tableRow(n.K)
			return p
		}
		return fn.opaque(n, tableRow(n.K), model.ReasonUnsupportedConstruct, false, nil)
	}
	r := fn.ft.d.ref(n.Ref)
	if n.Unresolved || r == nil {
		return fn.opaque(n, fn.unresolvedRow(nil), fn.unresolvedWhy(nil), false, nil)
	}
	switch r.Kind {
	case "FIELD", "ENUM_CONSTANT":
		var recv *ctree.Expr
		if !r.Static {
			recv = fn.outerThis(fn.ownerBin(r), site)
		}
		return fn.field(n, r, recv)
	}
	fn.ft.fail("name %s of kind %s at %d", n.Name, r.Kind, n.S)
	return fn.opaque(n, tableRow(n.K), model.ReasonInternalFailure, false, nil)
}

// ownerBin is the binary name of the class declaring member r ("" when javac gave none).
func (fn *fnTr) ownerBin(r *Ref) string {
	if o := fn.ft.d.ref(r.Owner); o != nil {
		return o.Bin
	}
	return ""
}

// field is the field r of recv (nil for a static field: a global of its class).
func (fn *fnTr) field(n *Node, r *Ref, recv *ctree.Expr) *ctree.Expr {
	site := nodeSite(n)
	o := fn.ft.d.ref(r.Owner)
	e := &ctree.Expr{Site: site, Row: tableRow(n.K), Type: fn.ft.typeRef(n.T)}
	if o == nil {
		return fn.opaque(n, rowUnresolved, model.ReasonMissingDependency, false, recv)
	}
	if r.Static {
		e.Kind = ctree.ExprGlobal
		if o.Origin == "source" {
			e.Sym = ctree.Sym{Kind: ctree.SymGlobal, Name: o.Bin + "." + r.Name}
		} else {
			e.Sym = ctree.Sym{Kind: ctree.SymGlobal, Pkg: libPkg(o.Pkg), Name: libOwner(o) + "." + r.Name}
		}
		return e
	}
	e.Kind, e.X = ctree.ExprField, recv
	if o.Origin == "source" {
		e.Sym = ctree.Sym{Kind: ctree.SymField, Owner: o.Bin, Name: r.Name}
	} else {
		e.Sym = ctree.Sym{Kind: ctree.SymField, Pkg: libPkg(o.Pkg), Owner: libOwner(o), Name: r.Name}
	}
	return e
}

// selectExpr is a qualified name x.name in value position: a field of x, a static field, an array's length, an
// enclosing instance (C.this), a class literal (C.class).
func (fn *fnTr) selectExpr(n *Node) *ctree.Expr {
	site := nodeSite(n)
	switch n.Name {
	case "this", "super":
		if n.X == nil {
			return fn.this(site)
		}
		if r := fn.ft.d.classOf(n.X.T); r != nil && n.Name == "this" {
			return fn.outerThis(r.Bin, site)
		}
		return fn.this(site) // I.super: the receiver, its interface's member called without dispatch
	case "class":
		// a class literal: the Class object, which no source declares
		return fn.opaque(n, rowClassLiteral, model.ReasonUnsupportedConstruct, false, nil)
	}
	r := fn.ft.d.ref(n.Ref)
	if n.Unresolved || r == nil {
		var x *ctree.Expr
		if n.X != nil && !fn.isTypeName(n.X) && !n.X.Unresolved {
			x = fn.expr(n.X)
		}
		e := fn.opaque(n, rowUnresolved, model.ReasonMissingDependency, false, x)
		e.Sym.Name = n.Name
		return e
	}
	if r.Origin == "array" && n.Name == "length" {
		return &ctree.Expr{Kind: ctree.ExprOperator, Site: site, Row: tableRow(n.K), Type: fn.ft.typeRef(n.T), Op: model.OperatorLen,
			X: fn.expr(n.X), Panics: deref(n.X)}
	}
	switch r.Kind {
	case "FIELD", "ENUM_CONSTANT":
		if r.Static {
			g := fn.field(n, r, nil)
			if n.X != nil && !fn.isTypeName(n.X) {
				// a static field read through an expression: the expression is evaluated, its value unused
				return &ctree.Expr{Kind: ctree.ExprSeq, Site: site, Type: g.Type, X: fn.expr(n.X), Y: g}
			}
			return g
		}
		f := fn.field(n, r, fn.expr(n.X))
		f.Panics = deref(n.X)
		return f
	}
	fn.ft.fail("qualified name %s of kind %s at %d", n.Name, r.Kind, n.S)
	return fn.opaque(n, tableRow(n.K), model.ReasonInternalFailure, false, nil)
}

// methodSym is the method or constructor r names: the unit's declaration (by its overload when its class declares
// the name more than once), or the library class's member by name.
func (fn *fnTr) methodSym(r *Ref) ctree.Sym {
	o := fn.ft.d.ref(r.Owner)
	switch {
	case o == nil:
		return ctree.Sym{}
	case r.Origin == "array" || o.Origin == "array":
		return ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg("java.lang"), Owner: "Object", Name: r.Name + r.Sig} // an array's clone
	case o.Origin == "source":
		ov, ord := fn.ft.u.ordinal(o.Bin, r.Name, r.Sig)
		return ctree.Sym{Kind: ctree.SymMethod, Owner: o.Bin, Name: r.Name, Overload: ov, Ord: ord}
	}
	s := ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg(o.Pkg), Owner: libOwner(o), Name: r.Name + r.Sig}
	if r.Match != "" && !r.Final && !o.Final && !r.Static && r.Access != "private" {
		s.Match = r.Match // a library method a repository's subtype may override
	}
	return s
}

// args are a call's arguments converted to its parameter types, the variable arity ones gathered in an array.
func (fn *fnTr) args(ns []*Node, ptypes []int, varargs int, site ctree.Site) []*ctree.Expr {
	out := make([]*ctree.Expr, 0, len(ns))
	fixed := len(ns)
	if varargs != 0 && len(ptypes) > 0 {
		fixed = len(ptypes) - 1
	}
	for i, a := range ns {
		if i >= fixed {
			break
		}
		x := fn.expr(a)
		if i < len(ptypes) {
			x = fn.coerce(x, a.T, ptypes[i])
		}
		out = append(out, x)
	}
	if fixed < len(ns) || varargs != 0 {
		arr := &ctree.Expr{Kind: ctree.ExprCollection, Site: site, Type: ctree.SliceOf(fn.ft.typeRef(varargs))}
		for _, a := range ns[min(fixed, len(ns)):] {
			arr.Args = append(arr.Args, fn.coerce(fn.expr(a), a.T, varargs))
		}
		out = append(out, arr)
	}
	return out
}

// generatedIn reports whether a name javac could not find is looked up in a class whose members an annotation
// processor declares (classInfo.generated): the class of receiver recv (a value's or a type name's), or with none
// the code's own class and the classes enclosing it; each with its superclasses in the unit.
func (fn *fnTr) generatedIn(recv *Node) bool {
	var starts []string
	switch {
	case recv == nil:
		for c := fn.owner; c != ""; {
			starts = append(starts, c)
			info := fn.ft.u.classes[c]
			if info == nil {
				break
			}
			c = info.outer
		}
	case recv.Unresolved:
		return false
	default:
		if r := fn.ft.d.classOf(recv.T); r != nil && r.Origin == "source" {
			starts = append(starts, r.Bin)
		}
	}
	for _, c := range starts {
		for seen := map[string]bool{}; c != "" && !seen[c]; {
			seen[c] = true
			info := fn.ft.u.classes[c]
			if info == nil {
				break
			}
			if info.generated {
				return true
			}
			c = info.super
		}
	}
	return false
}

// unresolvedRow and unresolvedWhy are the construct row and the reason of a name javac could not find, looked up in
// recv's class (nil: the code's own): a member an annotation processor would declare (rowGenerated), else a
// declaration of a dependency the checkout does not hold.
func (fn *fnTr) unresolvedRow(recv *Node) uint16 {
	if fn.generatedIn(recv) {
		return rowGenerated
	}
	return rowUnresolved
}

func (fn *fnTr) unresolvedWhy(recv *Node) model.Reason {
	if fn.generatedIn(recv) {
		return model.ReasonUnsupportedConstruct
	}
	return model.ReasonMissingDependency
}

// call is a method invocation: of a static method, of an instance method on its receiver (dispatched, or not for
// super.m()), of another constructor of the class (this(...), super(...)).
func (fn *fnTr) call(n *Node) *ctree.Expr {
	site, row := nodeSite(n), tableRow(n.K)
	r := fn.ft.d.ref(n.Ref)
	if n.Unresolved || r == nil || (r.Kind != "METHOD" && r.Kind != "CONSTRUCTOR") || fn.ft.d.ref(r.Owner) == nil {
		if e := fn.importedCall(n); e != nil {
			return e
		}
		if e := fn.inheritedCall(n); e != nil {
			return e
		}
		var recv *ctree.Expr
		if n.Recv != nil && !fn.isTypeName(n.Recv) {
			recv = fn.expr(n.Recv)
		}
		var args []*ctree.Expr
		for _, a := range n.Args {
			args = append(args, fn.expr(a))
		}
		return fn.opaque(n, fn.unresolvedRow(n.Recv), fn.unresolvedWhy(n.Recv), true, recv, args...)
	}
	e := &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: row, Type: fn.ft.typeRef(n.T), Sym: fn.methodSym(r),
		Args: fn.args(n.Args, n.PTypes, n.VarargsT, site)}
	if r.Kind == "CONSTRUCTOR" {
		if o := fn.ft.d.ref(r.Owner); o != nil && noConstructorRun[o.Bin] {
			return nil
		}
		e.Static, e.Recv, e.Type = true, fn.this(site), ctree.Void()
		return e
	}
	var effect *ctree.Expr // a static method called through an expression: the expression evaluated first
	switch {
	case r.Static:
		e.Static = true
		if n.Recv != nil && !fn.isTypeName(n.Recv) {
			effect = fn.expr(n.Recv)
		}
	case n.Recv == nil:
		if owner := fn.ownerBin(r); fn.parent != nil || !fn.ft.u.subclassOf(fn.owner, owner) {
			e.Recv = fn.outerThis(owner, site)
		}
	case n.Recv.Name == "super" && (n.Recv.K == "IDENTIFIER" || n.Recv.K == "MEMBER_SELECT"):
		e.Static, e.Recv = true, fn.this(site) // super.m(), I.super.m(): that declaration, never an override
	default:
		e.Recv = fn.expr(n.Recv)
		e.Panics = deref(n.Recv)
		fn.worksOn(e, n, fn.ft.d.ref(r.Owner).Q)
	}
	if effect != nil {
		return &ctree.Expr{Kind: ctree.ExprSeq, Site: site, Type: e.Type, X: effect, Y: e}
	}
	return e
}

// newClass is a class instance creation: an anonymous class declared first, then the object made.
func (fn *fnTr) newClass(n *Node) *ctree.Expr {
	site := nodeSite(n)
	r := fn.ft.d.ref(n.Ref)
	if n.Class != nil {
		fn.ft.class(n.Class, fn)
	}
	if n.Unresolved || r == nil || r.Kind != "CONSTRUCTOR" || fn.ft.d.ref(r.Owner) == nil {
		var args []*ctree.Expr
		for _, a := range n.Args {
			args = append(args, fn.expr(a))
		}
		e := fn.opaque(n, rowUnresolved, model.ReasonMissingDependency, true, nil, args...)
		e.Sym.Name = "<init>"
		return e
	}
	var outer *ctree.Expr
	if n.Outer != nil {
		outer = fn.expr(n.Outer)
	}
	return fn.newObject(r, fn.args(n.Args, n.PTypes, n.VarargsT, site), outer, n.T, site, tableRow(n.K))
}

// newObject is a new object of constructor r's class (type row t) built by it with args: an inner class's object
// holds its enclosing instance (outer, or the one the code reaches) and a local class's object its copies of the
// enclosing callables' variables, set before the constructor runs.
func (fn *fnTr) newObject(r *Ref, args []*ctree.Expr, outer *ctree.Expr, t int, site ctree.Site, row uint16) *ctree.Expr {
	o := fn.ft.d.ref(r.Owner)
	typ := fn.ft.typeRef(t)
	sym := fn.methodSym(r)
	var info *classInfo
	if o != nil && o.Origin == "source" {
		info = fn.ft.u.classes[o.Bin]
	}
	if info == nil || !info.inner && len(fn.ft.copies[info.bin]) == 0 {
		return &ctree.Expr{Kind: ctree.ExprConstruct, Site: site, Row: row, Type: typ, Heap: true, Sym: sym, Args: args}
	}
	alloc := &ctree.Expr{Kind: ctree.ExprConstruct, Site: site, Row: row, Type: typ, Heap: true}
	decl, id := fn.temp(t, alloc, site)
	obj := func() *ctree.Expr { return fn.use(id, t, site) }
	set := func(name string, v *ctree.Expr) *ctree.Stmt {
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: row, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: site, Row: row, Type: v.Type,
			Target: &ctree.Expr{Kind: ctree.ExprField, Site: site, Type: v.Type, X: obj(), Sym: ctree.Sym{Kind: ctree.SymField, Owner: info.bin, Name: name}},
			Y:      v}}
	}
	list := []*ctree.Stmt{decl}
	if info.inner {
		if outer == nil {
			outer = fn.outerThis(info.outer, site)
		}
		list = append(list, set(outerField, outer))
	}
	for _, l := range fn.ft.copies[info.bin] {
		v := fn.place(l, site)
		if v == nil {
			fn.ft.fail("class %s copies variable %d its creation at %d cannot name", info.bin, l, site.Start)
			continue
		}
		list = append(list, set(capturedField(fn.ft.vars[l].Name), v))
	}
	list = append(list, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: row, X: &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: row,
		Type: ctree.Void(), Static: true, Recv: obj(), Sym: sym, Args: args}})
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: site, Row: row, Type: typ, X: obj(),
		Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, Group: true, List: list}}
}

// newArray is an array creation: of its listed elements, or of the lengths its dimensions give (a negative length
// throws).
func (fn *fnTr) newArray(n *Node) *ctree.Expr {
	site := nodeSite(n)
	e := &ctree.Expr{Kind: ctree.ExprCollection, Site: site, Row: tableRow(n.K), Type: fn.ft.typeRef(n.T)}
	elem := 0
	if t := fn.ft.d.typ(n.T); t != nil {
		elem = t.Arr
	}
	for _, x := range n.Elems {
		e.Args = append(e.Args, fn.coerce(fn.expr(x), x.T, elem))
	}
	if len(n.Dims) == 0 {
		return e
	}
	// every length is computed before the first array is made (JLS 15.10.2); with several, a temporary holds each
	list := make([]*ctree.Stmt, len(n.Dims))
	lengths := make([]*ctree.Expr, len(n.Dims))
	for i, d := range n.Dims {
		if lengths[i] = fn.coerce(fn.expr(d), d.T, fn.ft.primitiveRow(d.T)); len(n.Dims) > 1 {
			var id ctree.LocalID
			list[i], id = fn.temp(d.T, lengths[i], nodeSite(d))
			lengths[i] = fn.use(id, d.T, nodeSite(d))
		}
	}
	e.Panics, e.Length = sizePanics(n.Dims[0]), lengths[0]
	if len(n.Dims) == 1 {
		return e
	}
	in := e
	for i, l := range lengths[1:] { // the arrays an array of arrays is made with, one standing for all, each at its length
		in.Args = []*ctree.Expr{{Kind: ctree.ExprCollection, Site: l.Site, Type: fn.ft.typeRef(elem), Panics: sizePanics(n.Dims[i+1]), Length: l}}
		in = in.Args[0]
		if t := fn.ft.d.typ(elem); t != nil {
			elem = t.Arr
		}
	}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: site, Type: e.Type, X: e,
		Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Group: true, List: list}}
}

// sizePanics is the failure of an array creation of length d: none where the length is known as it is compiled, and is not negative
// (javac takes new int[-1], which always throws).
func sizePanics(d *Node) model.MayPanic {
	if d.CV != nil && !bytes.Contains(d.CV, []byte("-")) {
		return 0
	}
	return model.PanicMakeSize
}

// cast is a cast: a primitive conversion, a boxing or unboxing, or a reference cast, checked at run time when the
// value's type is not a subtype of the target (a ClassCastException when it fails).
func (fn *fnTr) cast(n *Node) *ctree.Expr {
	site := nodeSite(n)
	x := fn.expr(n.X)
	if n.Narrow {
		t := fn.ft.typeRef(n.To)
		return &ctree.Expr{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(n.K), Type: t, Assert: model.AssertPanic, X: x,
			Asserted: t, Panics: model.PanicFailedAssertion}
	}
	return fn.coerce(x, n.X.T, n.To)
}

// instanceOf is a type test, or a pattern match binding the pattern's variables.
func (fn *fnTr) instanceOf(n *Node) *ctree.Expr {
	site := nodeSite(n)
	if n.Pat == nil {
		return &ctree.Expr{Kind: ctree.ExprTypeAssert, Site: site, Row: tableRow(n.K), Type: boolType(), Assert: model.AssertTest,
			X: fn.expr(n.X), Asserted: fn.ft.typeRef(n.Test)}
	}
	decl, id := fn.temp(n.X.T, fn.expr(n.X), nodeSite(n.X))
	decls := []*ctree.Stmt{decl}
	m := fn.match(n.Pat, fn.use(id, n.X.T, nodeSite(n.X)), n.X.T, &decls, false)
	// the declarations belong to the enclosing block: a binding is in scope where the test is known true after it
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: site, Row: tableRow(n.K), Type: boolType(), X: m,
		Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: tableRow(n.K), Group: true, List: decls}}
}

// lambda is a lambda expression: a closure implementing its functional interface's method, capturing the enclosing
// callable's variables it names (by value: they are effectively final) and its receiver when it names it.
func (fn *fnTr) lambda(n *Node) *ctree.Expr {
	site := nodeSite(n)
	sam := fn.ft.d.ref(n.SAM)
	result := 0
	var ptypes []int
	if sam != nil {
		result, ptypes = sam.Result, sam.Params
	}
	f := &ctree.Func{Kind: model.CallableClosure, Site: site, Result: ctree.Unknown(model.ReasonMissingType)}
	fn.implements(f, n.Target, sam)
	if result != 0 {
		f.Result = fn.ft.typeRef(result)
	}
	c := fn.child(f, result)
	for i, p := range n.Params {
		t := p.T
		if t == 0 && i < len(ptypes) {
			t = ptypes[i]
		}
		f.Params = append(f.Params, &ctree.Param{Name: p.Name, Local: c.declare(p), Type: fn.ft.typeRef(t), Site: ctree.Site{Start: p.S, End: p.E}})
	}
	switch {
	case !n.Expr:
		f.Body = c.stmt(n.Body)
	case fn.ft.d.primitiveOf(result) == "void" || result == 0:
		f.Body = &ctree.Stmt{Kind: ctree.StmtExpr, Site: nodeSite(n.Body), Row: tableRow(n.K), X: c.expr(n.Body)}
	default:
		f.Body = &ctree.Stmt{Kind: ctree.StmtReturn, Site: nodeSite(n.Body), Row: tableRow(n.K), X: c.coerce(c.expr(n.Body), n.Body.T, result)}
	}
	if f.Body.Kind != ctree.StmtBlock {
		f.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: f.Body.Site, Row: tableRow(n.K), List: []*ctree.Stmt{f.Body}}
	}
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: site, Row: tableRow(n.K), Type: fn.ft.typeRef(n.Target), Func: f}
}

// implements states closure f an instance of functional interface target (a type row), its one member filling the
// slots of the interface's method sam: a call through the interface's method dispatches to it (ctree.Func.Bases).
// With the interface or its method not established, f is a function value alone.
func (fn *fnTr) implements(f *ctree.Func, target int, sam *Ref) {
	if sam == nil || sam.Match == "" {
		return
	}
	if b := fn.ft.base(target); b != nil {
		f.Bases, f.Match = []*ctree.Base{b}, sam.Match
	}
}

// memberRef is a method reference: the closure javac makes of it (an instance of its functional interface, whose
// method calls the method referenced), its parameters the functional interface method's.
func (fn *fnTr) memberRef(n *Node) *ctree.Expr {
	site, row := nodeSite(n), tableRow(n.K)
	r := fn.ft.d.ref(n.Ref)
	if n.Unresolved || (r == nil || fn.ft.d.ref(r.Owner) == nil) && n.RefKind != "ARRAY_CTOR" {
		var x *ctree.Expr
		if n.X != nil && !fn.isTypeName(n.X) {
			x = fn.expr(n.X)
		}
		return fn.opaque(n, rowUnresolved, model.ReasonMissingDependency, false, x)
	}
	typ := fn.ft.typeRef(n.Target)
	sam := fn.ft.d.ref(n.SAM)
	if sam == nil {
		// the functional interface javac converts it to is not established (a type of a dependency the checkout does
		// not hold): its method, and so the closure's parameters, are not known
		var x *ctree.Expr
		if n.X != nil && !fn.isTypeName(n.X) {
			x = fn.expr(n.X)
		}
		return fn.opaque(n, rowUnresolved, model.ReasonMissingDependency, false, x)
	}
	f := &ctree.Func{Kind: model.CallableClosure, Site: site, Result: fn.ft.typeRef(sam.Result)}
	fn.implements(f, n.Target, sam)
	c := fn.child(f, sam.Result)
	var params []*ctree.Expr
	for _, t := range sam.Params {
		id := c.newID()
		f.Params = append(f.Params, &ctree.Param{Name: "", Local: id, Type: fn.ft.typeRef(t), Site: site})
		params = append(params, c.use(id, t, site))
	}
	// a bound receiver is evaluated once, where the reference is: the closure captures it
	var bound *ctree.Expr
	var pre []*ctree.Stmt
	if n.RefKind == "BOUND" {
		decl, id := fn.temp(n.X.T, fn.expr(n.X), nodeSite(n.X))
		pre = append(pre, decl)
		inner := c.newID()
		f.Captures = append(f.Captures, ctree.Capture{Outer: id, Inner: inner, Type: fn.ft.typeRef(n.X.T), Site: nodeSite(n.X)})
		bound = c.use(inner, n.X.T, site)
	}
	var body *ctree.Expr
	ptypes := []int(nil)
	if r != nil {
		ptypes = r.Params
	}
	switch {
	case n.Mode == "NEW" && n.RefKind == "ARRAY_CTOR":
		body = &ctree.Expr{Kind: ctree.ExprCollection, Site: site, Row: row, Type: fn.ft.typeRef(sam.Result), Panics: model.PanicMakeSize}
		if len(params) > 0 {
			body.Length = params[0]
		}
	case n.Mode == "NEW":
		body = c.newObject(r, c.refArgs(params, sam.Params, ptypes, n.VarargsT, site), nil, n.X.T, site, row)
	default:
		call := &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: row, Type: fn.ft.typeRef(r.Result), Sym: fn.methodSym(r)}
		args := params
		switch n.RefKind {
		case "STATIC":
			call.Static = true
		case "SUPER":
			call.Static, call.Recv = true, c.this(site)
		case "BOUND":
			call.Recv = bound
		case "UNBOUND":
			if len(params) == 0 {
				fn.ft.fail("unbound method reference at %d with no receiver parameter", n.S)
				return fn.opaque(n, row, model.ReasonInternalFailure, false, nil)
			}
			call.Recv, call.Panics, args = params[0], model.PanicNilDeref, params[1:]
			sam = &Ref{Params: sam.Params[1:], Result: sam.Result}
		default:
			fn.ft.fail("method reference of kind %s at %d", n.RefKind, n.S)
			return fn.opaque(n, row, model.ReasonInternalFailure, false, nil)
		}
		call.Args = c.refArgs(args, sam.Params, ptypes, n.VarargsT, site)
		body = call
	}
	ret := &ctree.Stmt{Kind: ctree.StmtReturn, Site: site, Row: row, X: body}
	if fn.ft.d.primitiveOf(sam.Result) == "void" {
		ret = &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: row, X: body}
	}
	f.Body = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, List: []*ctree.Stmt{ret}}
	clo := &ctree.Expr{Kind: ctree.ExprClosure, Site: site, Row: row, Type: typ, Func: f}
	if len(pre) == 0 {
		return clo
	}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: site, Row: row, Type: typ, X: clo,
		Stmt: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: row, Group: true, List: pre}}
}

// refArgs are a method reference's closure parameters (of type rows from) passed to the method's parameters (type
// rows to), the variable arity ones gathered in an array.
func (fn *fnTr) refArgs(ps []*ctree.Expr, from, to []int, varargs int, site ctree.Site) []*ctree.Expr {
	fixed := len(ps)
	if varargs != 0 && len(to) > 0 {
		fixed = len(to) - 1
	}
	var out []*ctree.Expr
	for i, p := range ps {
		if i >= fixed {
			break
		}
		if i < len(from) && i < len(to) {
			p = fn.coerce(p, from[i], to[i])
		}
		out = append(out, p)
	}
	if varargs != 0 {
		arr := &ctree.Expr{Kind: ctree.ExprCollection, Site: site, Type: ctree.SliceOf(fn.ft.typeRef(varargs))}
		arr.Args = append(arr.Args, ps[min(fixed, len(ps)):]...)
		out = append(out, arr)
	}
	return out
}
