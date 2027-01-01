package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// call is a call whose callee the source fixes (a module function, a class, a method of a value of fixed class);
// every other call keeps its operands and is open.
func (x *fn) call(n *Node) *ctree.Expr {
	at, f, args := site(n), n.Node("func"), n.List("args")
	for _, a := range args {
		if !x.u.l.isExpr[a.C] {
			a.fail("a call argument of class %s, which is no expression class of the table", a.C)
		}
	}
	if f.C == "Attribute" && f.Str("attr") == "update" {
		if obj, ok := x.instanceDict(f.Node("value")); ok {
			if e, ok := x.dictUpdate(n, obj); ok {
				return e // obj.__dict__.update(...): the attributes the argument's keys name, set
			}
		}
	}
	pos, kws := x.callArgs(n)
	if f.C == "Attribute" && hashedArgs[f.Str("attr")] && len(args) > 0 && args[0].C != "Starred" {
		if pkg, cls := libraryClassOf(x.typeOf(f.Node("value"))); pkg == builtinsPkg && (cls == "dict" || cls == "set") {
			pos[0] = x.hashed(args[0], pos[0])
		}
	}
	if f.C == "Attribute" && f.Str("attr") == "update" && len(kws) > 0 && len(pos) <= 1 {
		if pkg, cls := libraryClassOf(x.typeOf(f.Node("value"))); pkg == builtinsPkg && cls == "dict" {
			pos, kws = []*ctree.Expr{mergedDict(at, pos, kws)}, nil
		}
	}
	dynamic := func() *ctree.Expr { // an open call that still evaluates its callee and its arguments
		e := x.opaque(n, rowDynamicCall, model.ReasonOutsideCode, []*Node{f})
		if m := e.Args[0]; untypedMember(m) {
			return memberCall(e, m, pos, kws)
		}
		e.Args, e.Keywords = append(e.Args, pos...), kws
		return e
	}
	callee := func(b binding) *ctree.Expr {
		switch b.kind {
		case kFunction:
			return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: x.resultType(n), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.qn}, Args: pos, Keywords: kws}
		case kLibrary:
			return x.libraryCall(n, b.qn, pos, kws)
		case kFailed:
			return x.failedRef(n, pos, kws)
		case kGlobal:
			// a function value held by a module variable (a decorated def's name: what its decorators return):
			// called by what reaches the variable, as a local's
			return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: unknownType(), X: x.expr(f), Args: pos, Keywords: kws}
		case kClass:
			return x.classCall(n, b.qn, pos, kws, dynamic)
		}
		return dynamic()
	}
	switch f.C {
	case "Name":
		name := f.Str("id")
		if name == x.self && x.self != "" {
			return dynamic()
		}
		if x.captured(name) || x.isLocal(name) || x.top && x.caughtNames[name] > 0 {
			// a function value held by a variable: called by what reaches it (link follows the value)
			return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: unknownType(), X: x.expr(f), Args: pos, Keywords: kws}
		}
		b, ok := x.global(name)
		if !ok {
			if name == "getattr" && len(args) == 2 && len(kws) == 0 && args[1].C == "Constant" && args[1].K == "str" {
				return x.attributeOf(n, args[0], args[1].Value()) // getattr(v, "name") reads attribute name of v
			}
			if name == "setattr" && len(args) == 3 && len(kws) == 0 && args[1].C == "Constant" && args[1].K == "str" {
				if e := x.setAttribute(n, args[0], args[1].Value(), args[2]); e != nil {
					return e // setattr(v, "name", value) stores attribute name of v
				}
			}
			if isBuiltinName(name) {
				return x.libraryCall(n, name, pos, kws) // a builtin function, class or exception: the builtins module's
			}
			return x.opaque(n, rowBuiltin, model.ReasonUnsupportedConstruct, args)
		}
		return callee(b)
	case "Attribute":
		v, attr := f.Node("value"), f.Str("attr")
		if e, fixed := x.methodCall(at, v, attr, x.resultType(n), pos, kws); fixed {
			if e == nil {
				return dynamic()
			}
			return e
		}
		if e := x.classAttrCall(n, v, attr, pos, kws); e != nil {
			return e
		}
		if e := x.libraryClassAttrCall(n, v, attr, pos, kws); e != nil {
			return e
		}
		if v.C != "Name" || !x.isLocal(v.Str("id")) {
			switch b := x.u.dotted(x.m, x.local, v); b.kind {
			case kModule:
				return callee(x.u.member(b.qn, attr))
			case kLibrary:
				if m, ok := x.u.libMember(b.qn, attr); ok {
					return callee(m)
				}
				return x.libraryCall(n, b.qn+"."+attr, pos, kws)
			case kFailed:
				return x.failedRef(n, pos, kws)
			case kClass:
				// a member no class that is read defines: the class it is called on and its name are all the source states
				e := dynamic()
				e.Recv, e.Sym = x.classRef(v, b.qn), ctree.Sym{Kind: ctree.SymMethod, Name: attr}
				return e
			}
		}
	case "Subscript", "Call", "Lambda", "IfExp", "BoolOp", "NamedExpr":
		// a function value an expression computes called: an element of a collection (handlers[name](x)), what a
		// call returns (table.get(name)(x), make()(x)), a lambda, a choice between values — called by what reaches
		// it, as a variable's (link follows the value: through a collection's elements, out of a call's result)
		return &ctree.Expr{Kind: ctree.ExprCallValue, Site: at, Type: unknownType(), X: x.expr(f), Args: pos, Keywords: kws}
	}
	return dynamic()
}

// classCall is call n of class qn with the arguments pos and kws: a new object and the __init__ that runs on it. dynamic makes
// the call where what it makes is open.
func (x *fn) classCall(n *Node, qn string, pos, kws []*ctree.Expr, dynamic func() *ctree.Expr) *ctree.Expr {
	at := site(n)
	owner, exact := x.u.method(qn, "__init__")
	if !exact && x.u.exceptionClass(qn) {
		// a builtin exception's __new__ makes an instance of the class called, and its __init__ (the
		// builtin's, BaseException_init: it stores the arguments) runs no code of the program
		return &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: ctree.PointerTo(ctree.Named(qn)), Heap: true, Args: pos, Keywords: kws}
	}
	if !exact {
		if e := x.dataConstruct(n, qn, pos, kws); e != nil {
			return e
		}
		return x.inheritedInit(n, qn, pos, kws, dynamic)
	}
	e := &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: ctree.PointerTo(ctree.Named(qn)), Heap: true, Args: pos, Keywords: kws}
	if owner != "" {
		e.Sym = ctree.Sym{Kind: ctree.SymMethod, Name: "__init__", Owner: owner}
	}
	return x.started(n, qn, x.u.inherited(qn, owner, e))
}

// setAttribute is setattr(v, "attr", value), written at n with a constant name: the store v.attr = value makes
// (attributeTargetOf), or the setter of v's property attr run with the value; then None, what setattr returns. nil
// when the store names nothing the translation stores into (a module's missing variable): the builtin's call.
func (x *fn) setAttribute(n, v *Node, attr string, value *Node) *ctree.Expr {
	at := site(n)
	none := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Unknown(model.ReasonMissingType), Lit: model.LitNil, Text: "None"}
	if cls := x.classOf(v); cls != "" && x.u.isProperty(cls, attr) {
		call, ok := x.accessorCall(at, v, cls, attr, accessorSetter, x.expr(value))
		if !ok {
			return nil
		}
		return &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: none.Type, X: call, Y: none}
	}
	t := x.attributeTargetOf(at, v, attr)
	if t == nil {
		return nil
	}
	store := &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknownType(), Target: t, Y: x.expr(value)}
	return &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: none.Type, X: store, Y: none}
}

// untypedMember reports whether m reads a member of a value of no established class (rowUntypedAttr: v.close).
func untypedMember(m *ctree.Expr) bool { return m.Kind == ctree.ExprOpaque && m.Row == rowUntypedAttr }

// memberCall makes open call e (rowDynamicCall) the call of member m reads (untypedMember) with the arguments pos and
// kws: the member's value is the call's receiver and its name the callee (v.close()), so link resolves the method by
// the receiver's origins; the arguments are only the call's own, receiver excluded.
func memberCall(e, m *ctree.Expr, pos, kws []*ctree.Expr) *ctree.Expr {
	e.Recv, e.Sym, e.Args, e.Keywords = m.Recv, ctree.Sym{Kind: ctree.SymMethod, Name: m.Sym.Name}, pos, kws
	return e
}

// methodCall is a call at at of method attr of value v whose class the source fixes, with the arguments pos and kws:
// a method of v's repository class (a static method takes no receiver: the arguments bind its parameters from the
// first; one inherited from the class's one library base), or of v's library class. fixed is false when v's class
// is not fixed; e is nil when it is a repository class with no exact method of that name (an open call).
func (x *fn) methodCall(at ctree.Site, v *Node, attr string, typ *ctree.TypeRef, pos, kws []*ctree.Expr) (e *ctree.Expr, fixed bool) {
	if cls := x.classOf(v); cls != "" {
		if owner, exact := x.u.method(cls, attr); exact && owner != "" {
			if c := x.u.classes[owner]; x.u.decoratedBy(c.mod, c.methods[attr], "staticmethod") {
				return x.u.inherited(cls, owner, &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: typ, Static: true,
					Sym: ctree.Sym{Kind: ctree.SymMethod, Name: attr, Owner: owner}, Args: pos, Keywords: kws}), true
			}
			return x.u.inherited(cls, owner, &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: typ, Recv: x.expr(v),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Name: attr, Owner: owner}, Args: pos, Keywords: kws}), true
		}
		if pkg, base, ok := x.u.libraryBaseMember(cls, attr); ok {
			// a method the class inherits from its one library base (self.assertEqual of a unittest.TestCase)
			return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknownType(), Recv: x.expr(v),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: pkg, Owner: base, Name: attr}, Args: pos, Keywords: kws}, true
		}
		return nil, true
	}
	if pkg, cls := libraryClassOf(x.typeOf(v)); pkg != "" && !x.namesClass(v) {
		return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: libraryMethodResult(pkg, cls, attr), Recv: x.expr(v),
			Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: pkg, Owner: cls, Name: attr}, Args: pos, Keywords: kws}, true
	}
	return nil, false
}

// namesClass reports whether v is a name the source binds to a class of the unit (C in C.m(...): classAttrCall's).
func (x *fn) namesClass(v *Node) bool {
	if v.C == "Name" && (x.isLocal(v.Str("id")) || x.captured(v.Str("id"))) {
		return false
	}
	return x.u.dotted(x.m, x.local, v).kind == kClass
}

// callArgs are a call's arguments as Python binds them: the positional ones in order, a *xs among them where it is
// written and a **kw last (Spread: their elements bind the following parameters, by position or by name), then the
// keyword arguments name=v in source order (Keywords: each binds the parameter its name names).
func (x *fn) callArgs(n *Node) (pos, kws []*ctree.Expr) {
	for _, a := range n.List("args") {
		if a.C == "Starred" {
			e := x.expr(a.Node("value"))
			e.Spread = true
			pos = append(pos, e)
			continue
		}
		pos = append(pos, x.expr(a))
	}
	var double []*ctree.Expr
	for _, k := range n.List("keywords") {
		e := x.expr(k.Node("value"))
		if k.Str("arg") == "" { // **kw
			e.Spread = true
			double = append(double, e)
			continue
		}
		e.Keyword = k.Str("arg")
		kws = append(kws, e)
	}
	return append(pos, double...), kws
}

// mergedDict is the one mapping that d.update(other, x=a) puts into d: {**other, "x": a}.
func mergedDict(at ctree.Site, pos, kws []*ctree.Expr) *ctree.Expr {
	e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: ctree.MapOf(unknownType(), unknownType()), Keys: []*ctree.Expr{}}
	for _, p := range pos {
		e.Keys, e.Args = append(e.Keys, nil), append(e.Args, p) // nil: a mapping whose entries are copied
	}
	for _, k := range kws {
		v := *k
		v.Keyword = ""
		e.Keys = append(e.Keys, &ctree.Expr{Kind: ctree.ExprLit, Site: k.Site, Type: ctree.Basic(model.BasicString, 0), Lit: model.LitString, Text: k.Keyword})
		e.Args = append(e.Args, &v)
	}
	return e
}

// classAttrCall is a call of a method through its class (C.m(...)), the class named by a name the source binds to
// it: looked up on the class itself, so no subclass replaces it. A static method takes the arguments as they are, a
// class method gets the class as its receiver, a plain method takes its first argument as self. Nil when v names
// no class of the unit or the lookup is not exact.
func (x *fn) classAttrCall(n, v *Node, attr string, pos, kws []*ctree.Expr) *ctree.Expr {
	if v.C == "Name" && (x.isLocal(v.Str("id")) || x.captured(v.Str("id"))) {
		return nil
	}
	b := x.u.dotted(x.m, x.local, v)
	if b.kind != kClass {
		return nil
	}
	owner, exact := x.u.method(b.qn, attr)
	if !exact || owner == "" {
		return nil
	}
	c := x.u.classes[owner]
	at := site(n)
	e := &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: x.resultType(n), Static: true,
		Sym: ctree.Sym{Kind: ctree.SymMethod, Name: attr, Owner: owner}, Args: pos, Keywords: kws}
	switch {
	case x.u.decoratedBy(c.mod, c.methods[attr], "staticmethod"):
	case x.u.decoratedBy(c.mod, c.methods[attr], "classmethod"):
		e.Recv = &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(v), Row: rowValueRef, Reason: model.ReasonUnsupportedConstruct, Type: unknownType(), Class: b.qn}
	case len(pos) > 0 && !pos[0].Spread:
		e.Recv, e.Args = pos[0], pos[1:]
	default:
		return nil // self comes from a spread or a keyword: not bound here
	}
	return e
}

// libraryClassAttrCall is a call of a method through a class of the unit (C.m(...)) that no class of the unit along
// C's chain of single bases defines, the chain ending at one library base L: the call of L's member m (the
// catalogue keys it there: Django's View.as_view), its receiver the class C itself — a value of no variable, of C's
// type, so what is looked up on it (a registration of its methods by name) is looked up on C. Nil for any other call.
func (x *fn) libraryClassAttrCall(n, v *Node, attr string, pos, kws []*ctree.Expr) *ctree.Expr {
	if v.C == "Name" && (x.isLocal(v.Str("id")) || x.captured(v.Str("id"))) {
		return nil
	}
	b := x.u.dotted(x.m, x.local, v)
	if b.kind != kClass {
		return nil
	}
	pkg, base, ok := x.u.libraryChainMember(b.qn, attr)
	if !ok {
		return nil
	}
	recv := &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(v), Row: rowValueRef, Reason: model.ReasonUnsupportedConstruct,
		Type: ctree.PointerTo(ctree.Named(b.qn)), Class: b.qn}
	return &ctree.Expr{Kind: ctree.ExprCall, Site: site(n), Type: unknownType(), Recv: recv,
		Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: pkg, Owner: base, Name: attr}, Args: pos, Keywords: kws}
}

// failedRef is a use of what a repository module the emitter failed on defines: open, its reason the failure (the
// module's file has a syntax error the parser did not recover from), its arguments still evaluated.
func (x *fn) failedRef(n *Node, pos, kws []*ctree.Expr) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(n), Row: rowDynamicCall, Reason: model.ReasonParseRecovery, Type: unknownType(),
		Args: append(append([]*ctree.Expr(nil), pos...), kws...), Call: n.C == "Call"}
}
