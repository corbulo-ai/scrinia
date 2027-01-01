package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

var binOps = map[string]model.OperatorKind{"Add": model.OperatorAdd, "Sub": model.OperatorSub, "Mult": model.OperatorMul,
	"Div": model.OperatorQuo, "FloorDiv": model.OperatorQuo, "Mod": model.OperatorRem, "Pow": model.OperatorExp,
	"LShift": model.OperatorShl, "RShift": model.OperatorShr, "BitOr": model.OperatorOr, "BitXor": model.OperatorXor,
	"BitAnd": model.OperatorAnd}

var cmpOps = map[string]model.OperatorKind{"Eq": model.OperatorEq, "NotEq": model.OperatorNe, "Lt": model.OperatorLt,
	"LtE": model.OperatorLe, "Gt": model.OperatorGt, "GtE": model.OperatorGe, "In": model.OperatorIn}

var unOps = map[string]model.OperatorKind{"Not": model.OperatorNot, "USub": model.OperatorNeg, "UAdd": model.OperatorPlus,
	"Invert": model.OperatorBitNot}

func (x *fn) row(n *Node) uint16 { return x.u.l.byName[n.C] }

// stmt translates one statement.
func (x *fn) stmt(n *Node) *ctree.Stmt {
	at := site(n)
	if n.C == "Delete" {
		block := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n)}
		for _, t := range n.List("targets") {
			block.List = append(block.List, x.deleteTarget(n, t)...)
		}
		return block
	}
	if notModeled[n.C] {
		return x.opaqueStmt(n, x.row(n))
	}
	switch n.C {
	case "Expr":
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: x.expr(n.Node("value"))}
	case "Return":
		return &ctree.Stmt{Kind: ctree.StmtReturn, Site: at, X: x.expr(n.Node("value"))}
	case "Try":
		return x.try(n)
	case "Raise":
		return x.raise(n)
	case "Assert":
		return x.assert(n)
	case "With":
		return x.with(n)
	case "Match":
		return x.match(n)
	case "Pass", "Global":
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: at}
	case "Import", "ImportFrom":
		for _, a := range n.List("names") {
			if a.Str("name") == "*" { // a star import: the names it binds are not known statically
				return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct}
			}
		}
		return x.importAssign(n)
	case "Break":
		return &ctree.Stmt{Kind: ctree.StmtBreak, Site: at}
	case "Continue":
		return &ctree.Stmt{Kind: ctree.StmtContinue, Site: at}
	case "If":
		s := &ctree.Stmt{Kind: ctree.StmtIf, Site: at, X: x.test(n.Node("test")), Then: x.block(n.List("body"), at)}
		if els := n.List("orelse"); len(els) > 0 {
			s.Else = x.block(els, at)
		}
		return s
	case "While":
		return x.loopElse(n, &ctree.Stmt{Kind: ctree.StmtWhile, Site: at, Row: x.row(n), X: x.test(n.Node("test")), Body: x.block(n.List("body"), at)})
	case "For", "AsyncFor":
		iter, runs := x.iterated(n.Node("iter"), n.C == "AsyncFor")
		s := x.forEach(n, n.Node("target"), iter, x.block(n.List("body"), at), n.C == "AsyncFor", runs)
		s.Row = x.row(n)
		return x.loopElse(n, s)
	case "Assign":
		ts := n.List("targets")
		if len(ts) == 1 && ts[0].C != "Tuple" && ts[0].C != "List" {
			return x.assign(n, ts[0], n.Node("value"), model.OperatorInvalid)
		}
		if len(ts) == 1 {
			if s, ok := x.literalUnpack(n, ts[0], n.Node("value")); ok {
				return s
			}
		}
		// a = b = v, a, b = v: v evaluated once, stored into each target in order
		tmp := x.tempLocal("value", n, x.expr(n.Node("value")))
		out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n), List: []*ctree.Stmt{tmp}}
		for _, t := range ts {
			out.List = append(out.List, x.bindTarget(t, x.useTemp(tmp))...)
		}
		return out
	case "AsyncWith":
		return x.with(n)
	case "Nonlocal":
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: at} // its names are captures by reference (closures.go)
	case "AnnAssign":
		if n.Node("value") == nil {
			return &ctree.Stmt{Kind: ctree.StmtNull, Site: at}
		}
		return x.assign(n, n.Node("target"), n.Node("value"), model.OperatorInvalid)
	case "AugAssign":
		op, ok := binOps[n.Node("op").C]
		if !ok {
			return x.opaqueStmt(n, x.row(n))
		}
		return x.assign(n, n.Node("target"), n.Node("value"), op)
	case "FunctionDef", "AsyncFunctionDef":
		return x.defStmt(n)
	case "ClassDef":
		return x.classStmt(n)
	}
	return x.opaqueStmt(n, x.row(n))
}

// assign is target = value (target op= value with op set).
func (x *fn) assign(n, target, value *Node, op model.OperatorKind) *ctree.Stmt {
	if s, ok := x.propertyWrite(n, target, value, op); ok {
		return s
	}
	if obj, key, ok := x.dictEntry(target); ok && op == model.OperatorInvalid {
		return &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(n), X: x.memberStore(n, obj, key, value)}
	}
	t := x.target(target)
	if t == nil {
		return x.opaqueStmt(n, x.row(n))
	}
	y := x.expr(value)
	if op == model.OperatorInvalid && target.C == "Name" && value.C == "Lambda" {
		// f = lambda …: the lambda is named by the name it is bound to, as TypeScript names an arrow by its
		// declarator; an attribute or subscript target names nothing
		namedLambda(y, target.Str("id"))
	}
	e := &ctree.Expr{Kind: ctree.ExprAssign, Site: site(n), Op: op, Target: t, Y: y}
	if op != model.OperatorInvalid {
		e = x.augmented(e, n.Node("op").C, target, value)
	}
	return x.bodyValue(target, &ctree.Stmt{Kind: ctree.StmtExpr, Site: site(n), X: e})
}

// namedLambda names the closure a lambda's value e holds (past its defaults, evaluated before it: lambda).
func namedLambda(e *ctree.Expr, name string) {
	for e != nil && e.Kind == ctree.ExprSeq {
		e = e.Y
	}
	if e != nil && e.Kind == ctree.ExprClosure && e.Func != nil {
		e.Func.Name = name
	}
}

// dictEntry reports a target that is an entry of an object's __dict__ (obj.__dict__[key], vars(obj)[key]): a store
// into it sets the attribute key names (Language Reference 3.1, "Custom classes": an attribute assignment updates
// the instance's dictionary), as setattr(obj, key, value) does.
func (x *fn) dictEntry(t *Node) (obj, key *Node, ok bool) {
	if t.C != "Subscript" || t.Node("slice").C == "Slice" {
		return nil, nil, false
	}
	if obj, ok := x.instanceDict(t.Node("value")); ok {
		return obj, t.Node("slice"), true
	}
	return nil, nil, false
}

// instanceDict reports an expression that is an object's __dict__ (obj.__dict__, vars(obj)), and the object.
func (x *fn) instanceDict(d *Node) (obj *Node, ok bool) {
	switch {
	case d.C == "Attribute" && d.Str("attr") == "__dict__":
		return d.Node("value"), true
	case d.C == "Call" && d.Node("func").C == "Name" && d.Node("func").Str("id") == "vars" && len(d.List("args")) == 1 &&
		len(d.List("keywords")) == 0 && x.u.unbound(x.m, x.local, "vars"):
		return d.List("args")[0], true
	}
	return nil, false
}

// dictUpdate is obj.__dict__.update(...) or vars(obj).update(...) written at n (Library Reference, Mapping Types:
// update sets each key of its argument and each keyword argument; an attribute assignment updates the instance's
// __dict__ and the reverse): each entry of a dict display argument with a constant string key and each keyword
// argument stores the attribute it names (setAttribute), in source order; any other argument — a dict computed at run
// time, an entry whose key is computed, **kw — sets the attributes its keys name, decided at run time: the builtin
// setattr's call on the object with that value and a name the translation does not know, a reflective member write
// (open, reason Reflection). Then None, what update returns. ok is false when obj is no name (the object is then not
// evaluated once per store): the call is translated as any other.
func (x *fn) dictUpdate(n, obj *Node) (*ctree.Expr, bool) {
	if obj.C != "Name" {
		return nil, false
	}
	at := site(n)
	var parts []*ctree.Expr
	reflective := func(value *ctree.Expr) {
		key := &ctree.Expr{Kind: ctree.ExprOpaque, Site: value.Site, Row: x.row(n), Reason: model.ReasonReflection, Type: unknownType()}
		parts = append(parts, x.libraryCall(n, "setattr", []*ctree.Expr{x.expr(obj), key, value}, nil))
	}
	store := func(key string, value *Node) {
		if e := x.setAttribute(n, obj, key, value); e != nil {
			parts = append(parts, e)
			return
		}
		reflective(x.expr(value))
	}
	for _, a := range n.List("args") {
		if a.C != "Dict" {
			reflective(x.expr(a))
			continue
		}
		vals := a.List("values")
		for i, k := range a.List("keys") {
			switch {
			case k == nil || k.C == "": // {**m}: every key of m
				reflective(x.expr(vals[i]))
			case k.C == "Constant" && k.K == "str":
				store(k.Value(), vals[i])
			default:
				parts = append(parts, x.expr(k)) // the key is evaluated, then names the attribute at run time
				reflective(x.expr(vals[i]))
			}
		}
	}
	for _, k := range n.List("keywords") {
		if k.Str("arg") == "" { // **kw
			reflective(x.expr(k.Node("value")))
			continue
		}
		store(k.Str("arg"), k.Node("value"))
	}
	none := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Unknown(model.ReasonMissingType), Lit: model.LitNil, Text: "None"}
	out := none
	for i := len(parts) - 1; i >= 0; i-- {
		out = &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: none.Type, X: parts[i], Y: out}
	}
	return out, true
}

// memberStore is setattr(obj, key, value) written at n: the store of the attribute a constant key names
// (setAttribute), else the builtin's call, a reflective member write.
func (x *fn) memberStore(n, obj, key, value *Node) *ctree.Expr {
	if key.C == "Constant" && key.K == "str" {
		if e := x.setAttribute(n, obj, key.Value(), value); e != nil {
			return e
		}
	}
	return x.libraryCall(n, "setattr", []*ctree.Expr{x.expr(obj), x.expr(key), x.expr(value)}, nil)
}

// target is what an assignment stores into: a local, a module variable, a field, a member of a value of no
// established class, or an element; nil for any other target (a tuple, a slice, a name no binding fixes).
func (x *fn) target(t *Node) *ctree.Expr {
	at := site(t)
	switch t.C {
	case "Name":
		return x.nameTarget(t.Str("id"), at)
	case "Attribute":
		return x.attributeTarget(t)
	case "Subscript":
		if t.Node("slice").C != "Slice" {
			e := &ctree.Expr{Kind: ctree.ExprIndex, Site: at, X: x.expr(t.Node("value")), Y: x.key(t)}
			if x.runsMember(t.Node("value"), e.X) {
				e.Dunder, e.Row = "__setitem__", x.row(t)
			}
			return e
		}
	}
	return nil
}

// untyped reports a value of no established type: a container whose subscript runs whatever __getitem__,
// __setitem__ or __delitem__ its class defines (Python reference, "Emulating container types"); a value of a known
// type (a builtin list or dict, an annotated parameter) runs its own.
func untyped(e *ctree.Expr) bool {
	return e != nil && e.Type != nil && e.Type.Kind == ctree.TypeUnknown
}

// runsMember reports whether a subscript of v, which e evaluates, runs a member of v's class: one no source fixes, or a
// class of the repository.
func (x *fn) runsMember(v *Node, e *ctree.Expr) bool { return untyped(e) || x.classOf(v) != "" }

// isStr reports whether e's type is established as str (a string literal, a name its annotation declares str).
func isStr(e *ctree.Expr) bool {
	return e != nil && e.Type != nil && e.Type.Kind == ctree.TypeBasic && e.Type.Basic == model.BasicString
}

// attributeTarget is a store into attribute t, resolved as a read of it is (attribute): a field of self, a field of
// a value whose class is fixed, a module's variable (a library module's by its dotted path); any other attribute is
// the member of a value of no established class, stored by name: the object it is stored into, the member's name
// and the value are all the source states (the store may run a setter no translation sees). nil for an attribute of
// a module that binds no variable of that name, or of an import that failed.
func (x *fn) attributeTarget(t *Node) *ctree.Expr {
	return x.attributeTargetOf(site(t), t.Node("value"), t.Str("attr"))
}

// attributeTargetOf is attributeTarget's store into attribute attr of value v, at at (an attribute target, or a
// setattr call naming the attribute by a constant).
func (x *fn) attributeTargetOf(at ctree.Site, v *Node, attr string) *ctree.Expr {
	if e := x.classValueWrite(at, v, attr); e != nil {
		return e
	}
	if v.C == "Name" && v.Str("id") == x.self && x.self != "" {
		if owner := x.u.fieldOwner(x.cls.qn, attr); owner != "" {
			return &ctree.Expr{Kind: ctree.ExprField, Site: at, X: &ctree.Expr{Kind: ctree.ExprThis, Site: site(v)},
				Sym: ctree.Sym{Kind: ctree.SymField, Name: attr, Owner: owner}}
		}
	}
	if cls := x.classOf(v); cls != "" {
		if owner := x.u.fieldOwner(cls, attr); owner != "" {
			return &ctree.Expr{Kind: ctree.ExprField, Site: at, X: x.expr(v), Sym: ctree.Sym{Kind: ctree.SymField, Name: attr, Owner: owner}}
		}
	}
	if v.C != "Name" || !x.isLocal(v.Str("id")) {
		switch b := x.u.dotted(x.m, x.local, v); b.kind {
		case kModule:
			if m := x.u.member(b.qn, attr); m.kind == kGlobal {
				return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: m.qn}}
			}
			return nil
		case kFailed:
			return nil
		case kLibrary:
			// a library module's attribute written (ssl._create_default_https_context = …): its variable, by the
			// path a read of it is named by
			if m, ok := x.u.libMember(b.qn, attr); ok && m.kind == kLibrary {
				return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Sym: librarySym(ctree.SymGlobal, m.qn)}
			} else if ok {
				return nil // a function or class of a library module the run reads, rebound
			}
			return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Sym: librarySym(ctree.SymGlobal, b.qn+"."+attr)}
		}
	}
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowUntypedAttr, Reason: model.ReasonMissingType, Type: unknownType(),
		Recv: x.expr(v), Sym: ctree.Sym{Kind: ctree.SymField, Name: attr}}
}

// nameTarget is a store into a name: a local of the function, or a variable of the module; nil when the name is
// neither (a name a module-level star import may bind).
func (x *fn) nameTarget(name string, at ctree.Site) *ctree.Expr {
	if x.top || has(x.scope[name], "global") {
		if b, ok := x.global(name); ok && b.kind == kGlobal {
			return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: b.qn}}
		}
		return nil
	}
	return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: x.typeOfLocal(name)}
}

// expr translates one expression.
func (x *fn) expr(n *Node) *ctree.Expr {
	if n == nil {
		return nil
	}
	at := site(n)
	unknown := ctree.Unknown(model.ReasonMissingType)
	if notModeled[n.C] {
		return x.opaque(n, x.row(n), model.ReasonUnsupportedConstruct, n.Children())
	}
	switch n.C {
	case "Constant":
		return x.constant(n)
	case "JoinedStr":
		return x.fstring(n)
	case "TemplateStr":
		return x.template(n)
	case "Name":
		return x.name(n)
	case "Attribute":
		return x.attribute(n)
	case "Subscript":
		if n.Node("slice").C == "Slice" {
			return x.opaque(n, x.row(n), model.ReasonUnsupportedConstruct, n.Children())
		}
		if b := x.u.dotted(x.m, x.local, n.Node("value")); b.kind == kLibrary && (strings.HasPrefix(b.qn, "typing.") || strings.HasPrefix(b.qn, "typing_extensions.")) {
			// Annotated[str, Depends(f)], Optional[C]: an object of its own that holds the arguments (typing, "get_args"), no element
			// read from anywhere. It is kept as the tuple of them.
			args := []*Node{n.Node("slice")}
			if args[0].C == "Tuple" {
				args = args[0].List("elts")
			}
			return &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: builtinTypeOf(&Node{C: "Tuple"}), Args: x.exprs(args)}
		}
		var k *ctree.Expr // translated once: subscripts nest in each other's keys
		if x.classOf(n.Node("value")) != "" {
			k = x.expr(n.Node("slice"))
			if e, _ := x.methodCall(at, n.Node("value"), "__getitem__", unknown, []*ctree.Expr{k}, nil); e != nil {
				return e
			}
		}
		// IndexError or KeyError: the index or key may be absent
		e := &ctree.Expr{Kind: ctree.ExprIndex, Site: at, Type: unknown, X: x.expr(n.Node("value")), Panics: model.PanicIndexRange}
		if k == nil {
			k = x.expr(n.Node("slice"))
		}
		e.Y = x.keyed(n, k)
		if x.runsMember(n.Node("value"), e.X) {
			e.Dunder, e.Row = "__getitem__", x.row(n)
		}
		return e
	case "BinOp":
		if op, ok := binOps[n.Node("op").C]; ok {
			e := &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: unknown, Op: op, X: x.expr(n.Node("left")), Y: x.expr(n.Node("right")),
				Panics: divisionFails(op, n.Node("left"))}
			if op == model.OperatorAdd && isStr(e.X) && isStr(e.Y) {
				e.Type = ctree.Basic(model.BasicString, 0) // str.__add__ of a str: the concatenation, a str
			}
			return x.operator(e, n.Node("op").C, n.Node("left"), n.Node("right"))
		}
	case "Compare":
		ops, cs := n.List("ops"), n.List("comparators")
		if len(ops) == 1 && len(cs) == 1 {
			if c := ops[0].C; c == "Is" || c == "IsNot" {
				// identity: whether the operands are one object, which runs no method of either (never __eq__)
				e := &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorIs,
					X: x.expr(n.Node("left")), Y: x.expr(cs[0])}
				if c == "IsNot" {
					e = &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorNot, X: e}
				}
				return e
			}
			if op, ok := cmpOps[ops[0].C]; ok {
				return x.operator(&ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: ctree.Basic(model.BasicBool, 0), Op: op,
					X: x.expr(n.Node("left")), Y: x.expr(cs[0])}, ops[0].C, n.Node("left"), cs[0])
			}
		}
	case "BoolOp":
		return x.boolOp(n, x.expr)
	case "UnaryOp":
		if op, ok := unOps[n.Node("op").C]; ok {
			if op == model.OperatorNot {
				return &ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: unknown, Op: op, X: x.test(n.Node("operand"))}
			}
			return x.operator(&ctree.Expr{Kind: ctree.ExprOperator, Site: at, Type: unknown, Op: op, X: x.expr(n.Node("operand"))},
				n.Node("op").C, n.Node("operand"), nil)
		}
	case "NamedExpr":
		// an assignment expression stores its value in the target and is that value; the target is a variable of
		// the function or module (inside a comprehension the enclosing one's, which the comprehension holds)
		v := n.Node("value")
		if tg := x.target(n.Node("target")); tg != nil {
			return &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Type: unknown, Target: tg, Y: x.expr(v)}
		}
		return x.opaque(n, x.row(n), model.ReasonUnsupportedConstruct, []*Node{v})
	case "IfExp":
		return &ctree.Expr{Kind: ctree.ExprCond, Site: at, Type: unknown, X: x.test(n.Node("test")), Then: x.expr(n.Node("body")), Else: x.expr(n.Node("orelse"))}
	case "List", "Tuple", "Set":
		e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: builtinTypeOf(n), Args: x.exprs(n.List("elts"))}
		if n.C == "Set" { // each element is hashed; a *xs among them is no element
			for i, v := range n.List("elts") {
				if v.C != "Starred" {
					e.Args[i] = x.hashed(v, e.Args[i])
				}
			}
		}
		return e
	case "Dict":
		// {k: v, **m}: a fresh dict, each entry's key then value stored in order; a ** entry (a null key) copies
		// the mapping's entries
		e := &ctree.Expr{Kind: ctree.ExprCollection, Site: at, Type: builtinTypeOf(n), Keys: []*ctree.Expr{}}
		keys, vals := n.List("keys"), n.List("values")
		if len(keys) != len(vals) {
			n.fail("a dict display of %d keys and %d values", len(keys), len(vals))
			return x.opaque(n, x.row(n), model.ReasonInternalFailure, n.Children())
		}
		for i, v := range vals {
			e.Keys = append(e.Keys, x.hashed(keys[i], x.expr(keys[i]))) // nil for a ** entry
			e.Args = append(e.Args, x.expr(v))
		}
		return e
	case "Call":
		return x.call(n)
	case "Lambda":
		return x.lambda(n)
	case "ListComp", "SetComp", "DictComp", "GeneratorExp":
		return x.comprehension(n)
	case "Await":
		return &ctree.Expr{Kind: ctree.ExprAwait, Site: at, Type: unknown, X: x.expr(n.Node("value"))}
	case "Yield":
		return &ctree.Expr{Kind: ctree.ExprYield, Site: at, Type: unknown, X: x.expr(n.Node("value"))}
	case "YieldFrom":
		return &ctree.Expr{Kind: ctree.ExprYield, Site: at, Type: unknown, X: x.expr(n.Node("value")), Delegate: true}
	}
	return x.opaque(n, x.row(n), model.ReasonUnsupportedConstruct, n.Children())
}

func (x *fn) constant(n *Node) *ctree.Expr {
	if e := literalOf(n); e != nil {
		return e
	}
	return x.opaque(n, x.row(n), model.ReasonUnsupportedConstruct, nil)
}

// literalOf is Constant n as a literal: an int (one that fits 64 bits), bool, str, float or None; nil for any other
// (bytes, a complex number, the ellipsis).
func literalOf(n *Node) *ctree.Expr {
	at := site(n)
	switch n.K {
	case "int":
		if v, ok := n.IntValue(); ok {
			return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicInt, 0), Lit: model.LitInt, Text: n.Value(), Bits: v}
		}
	case "bool":
		b := uint64(0)
		if n.Value() == "true" {
			b = 1
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicBool, 0), Lit: model.LitBool, Text: n.Value(), Bits: b}
	case "str":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicString, 0), Lit: model.LitString, Text: n.Value()}
	case "float":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicFloat, 64), Lit: model.LitFloat, Text: n.Value()}
	case "NoneType":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Unknown(model.ReasonMissingType), Lit: model.LitNil, Text: "None"}
	}
	return nil
}

// name reads a name: self, a local, a module variable; anything else (a function or class as a value, a library's
// name, a builtin, a capture) is open on its row.
func (x *fn) name(n *Node) *ctree.Expr {
	at, name := site(n), n.Str("id")
	switch {
	case name == x.self && x.self != "":
		return &ctree.Expr{Kind: ctree.ExprThis, Site: at, Type: ctree.PointerTo(ctree.Named(x.cls.qn))}
	case x.top && x.caughtNames[name] > 0:
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: unknownType()}
	case name == classCell: // the class object a method's super() reads: no variable of the translation
		return x.opaque(n, rowValueRef, model.ReasonUnsupportedConstruct, nil)
	case x.captured(name): // a variable of an enclosing function, captured by reference (closures.go)
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: x.typeOfLocal(name)}
	case x.isLocal(name):
		return &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Local: x.id(name), Type: x.typeOfLocal(name)}
	}
	b, ok := x.global(name)
	switch {
	case !ok && isBuiltinName(name):
		// a name of the builtins module as a value: the library's name, as a library name not read is
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, name)}
	case !ok:
		return x.opaque(n, rowBuiltin, model.ReasonUnsupportedConstruct, nil) // bound nowhere: a NameError
	case b.kind == kGlobal:
		t := ctree.Unknown(model.ReasonMissingType)
		if gt, ok := x.u.globalTypes[b.qn]; ok {
			t = gt // a module variable bound once from a value whose type the source fixes (moduleTypes)
		}
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: t, Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: b.qn}}
	case b.kind == kDynamic:
		return x.dynamicRef(n, b.qn)
	case b.kind == kFunction:
		return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: b.qn}}
	case b.kind == kFailed:
		return x.failedRef(n, nil, nil)
	case b.kind == kLibrary:
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, b.qn)}
	case b.kind == kClass && x.u.libraryClass(b.qn):
		// a library class as a value: the library's name, by its defining module (as a library name not read is)
		return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, b.qn)}
	case b.kind == kModule:
		return moduleRef(at, b.qn) // a module of the unit as a value: its module object
	}
	return x.classRef(n, b.qn)
}

// dynamicRef is a name the source does not fix, read at n: what the decorators of a class made of it names the class.
func (x *fn) dynamicRef(n *Node, qn string) *ctree.Expr {
	e := x.opaque(n, rowDynamicCall, model.ReasonOutsideCode, nil)
	if c := x.u.classes[qn]; c != nil && c.mod.lib == nil {
		e.Class = qn
	}
	return e
}

// classRef is class qn of the unit as a value, named at n.
func (x *fn) classRef(n *Node, qn string) *ctree.Expr {
	e := x.opaque(n, rowValueRef, model.ReasonUnsupportedConstruct, nil)
	e.Class = qn
	return e
}

// attribute reads a field of a value whose class is fixed, or a module's variable; any other attribute is open.
func (x *fn) attribute(n *Node) *ctree.Expr {
	return x.attributeOf(n, n.Node("value"), n.Str("attr"))
}

// attributeOf is the read of attribute attr of value v, written at node n (an attribute, or a getattr call naming
// the attribute by a constant). v.__dict__, every attribute the object holds, is vars(v) (vars returns the __dict__
// attribute): a reflective member read, the builtins' vars rule's call (Reflects), never a read of one member.
func (x *fn) attributeOf(n, v *Node, attr string) *ctree.Expr {
	at := site(n)
	if attr == "__dict__" {
		return x.libraryCall(n, "vars", []*ctree.Expr{x.expr(v)}, nil)
	}
	if pkg, cls := libraryClassOf(x.typeOf(v)); pkg == pyPkg("django.http") && cls == "HttpRequest" && (requestParts[attr] || attr == "body") {
		t := unknownType()
		if requestParts[attr] {
			t = ctree.PointerTo(ctree.LibraryNamed(pkg, "QueryDict"))
		}
		return &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: t, Recv: x.expr(v), Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: pkg, Owner: cls, Name: attr}} // its getter
	}
	if cls := x.classOf(v); cls != "" && x.u.isProperty(cls, attr) {
		if read, ok := x.accessorCall(at, v, cls, attr, accessorGetter); ok {
			return read // reading a property runs its getter on the value
		}
		return x.opaque(n, rowProperty, model.ReasonUnsupportedConstruct, []*Node{v})
	}
	if e := x.classValueRead(at, v, attr); e != nil {
		return e
	}
	if cls := x.classOf(v); cls != "" {
		if owner := x.u.fieldOwner(cls, attr); owner != "" {
			return &ctree.Expr{Kind: ctree.ExprField, Site: at, Type: ctree.Unknown(model.ReasonMissingType), X: x.expr(v),
				Sym: ctree.Sym{Kind: ctree.SymField, Name: attr, Owner: owner}}
		}
	}
	if cls := x.classOf(v); cls != "" {
		if owner, exact := x.u.method(cls, attr); exact && owner != "" { // a bound method as a value
			return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: unknownType(), X: x.expr(v),
				Sym: ctree.Sym{Kind: ctree.SymMethod, Name: attr, Owner: owner}}
		}
	}
	if v.C != "Name" || !x.isLocal(v.Str("id")) {
		switch b := x.u.dotted(x.m, x.local, v); b.kind {
		case kModule:
			switch m := x.u.member(b.qn, attr); m.kind {
			case kGlobal:
				return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymGlobal, Name: m.qn}}
			case kFunction:
				return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: m.qn}}
			case kModule:
				return moduleRef(at, m.qn) // a submodule (app.urls): its module object
			case kClass:
				if x.u.libraryClass(m.qn) {
					return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, m.qn)}
				}
				return x.classRef(n, m.qn) // views.A
			case kDynamic:
				if c := x.u.classes[m.qn]; c != nil && c.mod.lib == nil {
					return x.dynamicRef(n, m.qn)
				}
			}
		case kFailed:
			return x.failedRef(n, nil, nil)
		case kLibrary:
			if m, ok := x.u.libMember(b.qn, attr); ok && m.kind == kFunction { // a function of a library module read
				return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: unknownType(), Sym: ctree.Sym{Kind: ctree.SymFunction, Name: m.qn}}
			} else if ok && m.kind == kLibrary {
				return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, m.qn)}
			}
			// a library module's attribute (os.environ): its variable
			return &ctree.Expr{Kind: ctree.ExprGlobal, Site: at, Type: unknownType(), Sym: librarySym(ctree.SymGlobal, b.qn+"."+attr)}
		}
	}
	// the member of a value of no established class: the object it is read from and the member's name are all the
	// source states
	e := x.opaque(n, rowUntypedAttr, model.ReasonMissingType, nil)
	e.Recv, e.Sym = x.expr(v), ctree.Sym{Kind: ctree.SymField, Name: attr}
	return e
}

// isLocal reports a variable of the function (not one its import statements bind).
func (x *fn) isLocal(name string) bool {
	_, imported := x.local[name]
	return !x.top && has(x.scope[name], "local") && !has(x.scope[name], "global") && !imported
}

// divisionFails is the mark of a division, floor division or remainder: ZeroDivisionError when the divisor is 0.
// A % whose left operand is a string literal formats the string: no division.
func divisionFails(op model.OperatorKind, left *Node) model.MayPanic {
	if op == model.OperatorRem && left != nil && (left.C == "JoinedStr" || left.C == "Constant" && left.K == "str") {
		return 0
	}
	if op == model.OperatorQuo || op == model.OperatorRem {
		return model.PanicDivideByZero
	}
	return 0
}
