package lower

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Expr lowers an expression and returns its value (NoOp for one that yields none).
func (l *lowerer) Expr(e *ctree.Expr) model.ValIx {
	if e == nil {
		return model.NoOp
	}
	defer l.enter(e.Written)()
	v := l.expr(e)
	if e.Kind == ctree.ExprCall || e.Kind == ctree.ExprCallValue {
		l.stats.Calls[e] = v
		l.argRows(v, e)
	}
	return v
}

// callArgs are a call's operands: its positional arguments, then its keyword arguments.
func (l *lowerer) callArgs(e *ctree.Expr) []model.ValIx {
	return append(l.args(e.Args), l.args(e.Keywords)...)
}

// argRows states how call op's arguments that are not positional bind: a spread one's elements, a keyword one by
// its name (model.ArgSpread, model.ArgKeyword).
func (l *lowerer) argRows(op model.OpIx, e *ctree.Expr) {
	for i, a := range e.Args {
		if a.Spread {
			l.b.Ops().AddCallArg(op, uint32(i), model.ArgSpread)
		}
	}
	for j, k := range e.Keywords {
		l.b.Ops().AddKeywordArg(op, uint32(len(e.Args)+j), k.Keyword)
	}
}

func (l *lowerer) expr(e *ctree.Expr) model.ValIx {
	l.fired(e.Row)
	ops := l.b.Ops()
	switch e.Kind {
	case ctree.ExprLit:
		return ops.Literal(l.Head(e), l.b.Lit(e.Lit, e.Bits, e.Text), model.NoSym)
	case ctree.ExprLocal:
		return ops.Use(l.Head(e), l.local(e))
	case ctree.ExprAddr:
		return l.addr(e)
	case ctree.ExprSeq:
		l.Expr(e.X)
		return l.Expr(e.Y)
	case ctree.ExprZero:
		return ops.Zero(l.Head(e))
	case ctree.ExprTemp:
		if x := e.X; builtInPlace(x) {
			// a temporary a constructor builds: its address the value
			defer l.enter(x.Written)()
			l.fired(x.Row)
			_, p := l.builtTemp(x, l.Head(e))
			return p
		}
		v := l.Expr(e.X)
		t := l.typ(e.X.Type)
		lx := l.b.Local(nil, "", t, model.LocalTemp, l.site(e.Site))
		l.b.Mark(lx, model.LocalAddressTaken)
		ops.Define(l.stmtHead(e.Site), model.AssignCopy, lx, v)
		return ops.AddrLocal(l.Head(e), lx)
	case ctree.ExprThis:
		if l.this == model.NoLocal {
			l.fail("this outside a member")
			return model.NoOp
		}
		return ops.Use(l.Head(e), l.this)
	case ctree.ExprGlobal:
		return ops.GlobalRead(l.Head(e), l.sym(e.Sym))
	case ctree.ExprCall:
		args := l.callArgs(e)
		if e.Sym.Kind == ctree.SymMethod && e.Static && e.Recv == nil {
			// a static member: called with no receiver
			fr := ops.FuncRef(model.OpHead{Site: l.site(e.Site), Prov: resolved, Type: l.callType(e, append(append([]*ctree.Expr(nil), e.Args...), e.Keywords...))}, model.FuncRefFunction, l.sym(e.Sym), model.NoOp)
			return ops.Call(l.Head(e), model.CallPlain, fr, model.NoOp, args...)
		}
		if e.Sym.Kind == ctree.SymMethod {
			recv := model.NoOp
			if e.Recv != nil {
				recv = l.Expr(e.Recv)
			} else if l.this != model.NoLocal {
				recv = ops.Use(model.OpHead{Site: l.site(e.Site), Prov: typed, Type: l.typ(ctree.PointerTo(ctree.Record("", l.fn.Owner, l.env.RecordValues))), Flags: model.OpImplicit}, l.this)
			}
			return l.CallMethod(e, e.Sym, recv, args...)
		}
		fr := ops.FuncRef(model.OpHead{Site: l.site(e.Site), Prov: resolved, Type: l.callType(e, append(append([]*ctree.Expr(nil), e.Args...), e.Keywords...))}, model.FuncRefFunction, l.sym(e.Sym), model.NoOp)
		return ops.Call(l.Head(e), model.CallPlain, fr, model.NoOp, args...)
	case ctree.ExprCallValue:
		fn := l.Expr(e.X)
		return ops.Call(l.Head(e), model.CallPlain, fn, model.NoOp, l.callArgs(e)...)
	case ctree.ExprOperator:
		x := l.Expr(e.X)
		if e.Y == nil {
			return ops.Operator(l.Head(e), e.Op, x, model.NoOp)
		}
		return ops.Operator(l.Head(e), e.Op, x, l.Expr(e.Y))
	case ctree.ExprLogical:
		return l.b.ShortCircuit(e.And, l.Head(e), func() model.ValIx { return l.Expr(e.X) }, func() model.ValIx { return l.Expr(e.Y) })
	case ctree.ExprAssign:
		return l.assign(e)
	case ctree.ExprField:
		if e.X.Kind == ctree.ExprDeref && inPlace(e.X.Type) {
			// a field of the object a pointer points at ((*p).f): read through the pointer, never a copy of the object
			return ops.FieldRead(l.Head(e), l.Expr(e.X.X), l.sym(e.Sym))
		}
		return ops.FieldRead(l.Head(e), l.Expr(e.X), l.sym(e.Sym))
	case ctree.ExprIndex:
		base, index := l.Expr(e.X), l.Expr(e.Y)
		v := ops.ElemRead(l.Head(e), model.ElemIndex, base, index)
		if e.Dunder != "" {
			l.OpenMember(e, e.Dunder, base, index)
		}
		return v
	case ctree.ExprDeref:
		return ops.Load(l.Head(e), l.Expr(e.X))
	case ctree.ExprCond:
		return l.cond(e)
	case ctree.ExprConvert:
		v := l.Expr(e.X)
		if v == model.NoOp {
			// a conversion of an expression of no value ((void)(delete p)): only a cast to void takes one, and it
			// has no value either
			return model.NoOp
		}
		return ops.Convert(convertHead(l.Head(e), e.Reason), e.Convert, v)
	case ctree.ExprConstruct:
		return l.construct(e)
	case ctree.ExprRecord:
		return l.record(e)
	case ctree.ExprCollection:
		if e.Keys != nil {
			return l.mapCollection(e)
		}
		h := l.Head(e)
		form := model.CollectionArrayLiteral
		if e.Heap {
			form = model.CollectionMakeSlice
		}
		length := model.NoOp
		if e.Length != nil {
			length, form = l.Expr(e.Length), model.CollectionMakeSlice
		}
		coll := ops.ConstructCollection(h, form, length, model.NoOp)
		for i, a := range e.Args {
			v := l.Expr(a)
			idx := ops.Literal(model.OpHead{Site: l.site(a.Site), Prov: syn, Type: basic(l.b, model.BasicInt, 0), Flags: model.OpImplicit},
				l.b.Lit(model.LitInt, uint64(i), fmt.Sprint(i)), model.NoSym)
			ops.ElemWrite(model.OpHead{Site: l.site(a.Site), Prov: syn, Type: model.NoType}, model.StoreIndex, coll, idx, v)
		}
		return coll
	case ctree.ExprOpaque:
		return l.opaque(e)
	case ctree.ExprFuncRef:
		recv, form := model.NoOp, model.FuncRefFunction
		if e.Sym.Kind == ctree.SymMethod && e.X != nil {
			form = model.FuncRefMethodValue
			if e.X != nil {
				recv = l.Expr(e.X)
			}
		}
		h := l.Head(e)
		h.Prov = resolved
		return ops.FuncRef(h, form, l.sym(e.Sym), recv)
	case ctree.ExprClosure:
		return l.closure(e)
	case ctree.ExprAwait:
		return ops.Await(l.Head(e), l.Expr(e.X))
	case ctree.ExprYield:
		form := model.YieldValue
		if e.Delegate {
			form = model.YieldDelegate
		}
		return ops.Yield(l.Head(e), form, l.Expr(e.X))
	case ctree.ExprTypeAssert:
		if e.Asserted == nil || e.Assert == model.AssertInvalid {
			l.fail("a type assertion without its form or type at %d", e.Site.Start)
			return model.NoOp
		}
		return ops.TypeAssert(l.Head(e), e.Assert, l.Expr(e.X), l.typ(e.Asserted))
	case ctree.ExprBlock:
		l.stmt(e.Stmt)
		l.claim()
		l.b.Ensure() // the statement may end every path (a throw in each arm): the value is then unreachable
		l.claim()
		return l.Expr(e.X)
	case ctree.ExprExt:
		if e.Ext == nil {
			l.fail("extension node without its lowering at %d", e.Site.Start)
			return model.NoOp
		}
		return e.Ext.Lower(l, e)
	}
	l.fail("expression kind %d has no lowering", e.Kind)
	return model.NoOp
}

// CallMethod calls member s on recv: link turns it into the static call or the dispatch node the member's
// declaration and its owner's hierarchy state.
func (l *lowerer) CallMethod(e *ctree.Expr, s ctree.Sym, recv model.ValIx, args ...model.ValIx) model.ValIx {
	ops := l.b.Ops()
	form, prov := model.FuncRefMethod, resolved
	if e.Static {
		form = model.FuncRefMethodValue // the member bound to the receiver: never dispatched
	}
	if e.Other != model.ReasonInvalid {
		prov = model.ProvOpen(model.BasisResolved, e.Other)
	}
	fr := ops.FuncRef(model.OpHead{Site: l.site(e.Site), Prov: prov, Type: l.callType(e, nil)}, form, l.sym(s), recv)
	return ops.Call(l.Head(e), model.CallPlain, fr, recv, args...)
}

// OpenMember is a call of member name on recv, a value of no established type, with args (ctree.Lowerer): an opaque
// call naming the member (as an untyped member call does), Open OpenDispatch, its result of no established type.
func (l *lowerer) OpenMember(e *ctree.Expr, name string, recv model.ValIx, args ...model.ValIx) model.ValIx {
	return l.b.OpaqueCall(translate.OpaqueSpec{Row: l.opaqueRow(e.Row), Kind: model.OpaqueCall, Reason: model.ReasonOpenDispatch,
		Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: l.site(e.Site),
		Sym: l.b.Sym(translate.SymSpec{Kind: model.SymMethod, Name: name}), Type: l.typ(ctree.Unknown(model.ReasonOpenDispatch))},
		model.ProvOpen(model.BasisSyntax, model.ReasonOpenDispatch), model.CallPlain, recv, args...)
}

func (l *lowerer) args(es []*ctree.Expr) []model.ValIx {
	out := make([]model.ValIx, 0, len(es))
	for _, a := range es {
		out = append(out, l.Expr(a))
	}
	return out
}

func (l *lowerer) local(e *ctree.Expr) model.LocalIx {
	lx, ok := l.locals[e.Local]
	if !ok {
		l.fail("local %d used before its declaration at %d", e.Local, e.Site.Start)
		return model.NoLocal
	}
	return lx
}

func (l *lowerer) sym(s ctree.Sym) model.SymIx {
	sp, ok := SymSpec(l.env.Pkg, s)
	if !ok {
		l.fail("reference %q of kind %d", s.Name, s.Kind)
		return model.NoSym
	}
	return l.b.Sym(sp)
}

// SymSpec is the symbol a reference of unit pkg names (false for no reference).
func SymSpec(pkg string, s ctree.Sym) (translate.SymSpec, bool) {
	if s.Pkg != "" {
		pkg = s.Pkg
	}
	switch s.Kind {
	case ctree.SymFunction:
		return overloaded(translate.SymSpec{Kind: model.SymFunction, Pkg: pkg, Name: s.Name}, s), true
	case ctree.SymMethod:
		return overloaded(translate.SymSpec{Kind: model.SymMethod, Pkg: pkg, Name: s.Name, Recv: s.Owner}, s), true
	case ctree.SymField:
		return translate.SymSpec{Kind: model.SymField, Pkg: pkg, Name: s.Name, Recv: s.Owner}, true
	case ctree.SymGlobal:
		sp := translate.SymSpec{Kind: model.SymGlobal, Pkg: pkg, Name: s.Name}
		if s.Module {
			sp.Flags = model.SymModule
		}
		return sp, true
	case ctree.SymInvalid:
	}
	return translate.SymSpec{}, false
}

// assign stores Y (or Target Op Y) into the target: a local, a field, an element or a dereferenced pointer.
func (l *lowerer) assign(e *ctree.Expr) model.ValIx {
	ops := l.b.Ops()
	var old model.ValIx
	t := e.Target
	var base, index model.ValIx
	switch t.Kind {
	case ctree.ExprField:
		base = l.base(t.X)
	case ctree.ExprIndex:
		base, index = l.container(t.X), l.Expr(t.Y)
	case ctree.ExprDeref:
		base = l.Expr(t.X)
	case ctree.ExprLocal, ctree.ExprGlobal:
	case ctree.ExprOpaque:
		if t.Recv != nil && t.Sym.Name != "" {
			return l.memberStore(e)
		}
		fallthrough
	default:
		// a target the language did not place (an opaque member of a dependent type): the value is computed and
		// its store recorded not modelled, its inputs the target's parts and the value
		ins := []model.ValIx{l.Expr(t), l.Expr(e.Y)}
		l.b.OpaqueStmt(translate.OpaqueSpec{Row: l.opaqueRow(t.Row), Kind: model.OpaqueRegion, Reason: model.ReasonUnsupportedConstruct,
			Open: model.LayerValue, Site: l.site(e.Site), Sym: model.NoSym}, syn, ins...)
		return ins[1]
	}
	v := l.Expr(e.Y)
	if e.Op != model.OperatorInvalid {
		switch t.Kind {
		case ctree.ExprLocal:
			old = ops.Use(l.Head(t), l.local(t))
		case ctree.ExprGlobal:
			old = ops.GlobalRead(l.Head(t), l.sym(t.Sym))
		case ctree.ExprField:
			old = ops.FieldRead(l.Head(t), base, l.sym(t.Sym))
		case ctree.ExprIndex:
			old = ops.ElemRead(l.Head(t), model.ElemIndex, base, index)
			if t.Dunder != "" {
				l.OpenMember(t, "__getitem__", base, index) // the augmented store reads the entry first
			}
		case ctree.ExprDeref:
			old = ops.Load(l.Head(t), base)
		}
		v = ops.Operator(l.Head(e), e.Op, old, v)
	}
	h := l.stmtHead(e.Site)
	h.Panics = t.Panics // the store fails as the target's access does (an index out of range, a null pointer)
	switch t.Kind {
	case ctree.ExprLocal:
		ops.Assign(h, model.AssignCopy, l.local(t), v)
	case ctree.ExprGlobal:
		ops.GlobalWrite(h, model.AssignCopy, l.sym(t.Sym), v)
	case ctree.ExprField:
		ops.FieldWrite(h, model.AssignCopy, base, l.sym(t.Sym), v)
	case ctree.ExprIndex:
		ops.ElemWrite(h, model.StoreIndex, base, index, v)
		if t.Dunder != "" {
			l.OpenMember(t, t.Dunder, base, index, v)
		}
	case ctree.ExprDeref:
		ops.Store(h, model.AssignCopy, base, v)
	}
	if e.Post && e.Op != model.OperatorInvalid {
		return old
	}
	return v
}

// mapCollection is a map display (ExprCollection with Keys): a fresh map (ConstructCollection MapLiteral), then each
// entry in order — its key, then its value, stored under the key as an assignment x[k] = v stores it (ElemWrite
// StoreIndex: the kit reads x[k] as ElemIndex, so its entries are the cells that read finds); an entry with no key
// copies every entry of its value into the map (a mapping unpacked into the display).
func (l *lowerer) mapCollection(e *ctree.Expr) model.ValIx {
	ops := l.b.Ops()
	coll := ops.ConstructCollection(l.Head(e), model.CollectionMapLiteral, model.NoOp, model.NoOp)
	for i, a := range e.Args {
		if e.Keys[i] == nil {
			h := l.stmtHead(a.Site)
			h.Type = basic(l.b, model.BasicInt, 0) // the count of entries copied
			ops.CopyElems(h, coll, l.Expr(a))
			continue
		}
		k := l.Expr(e.Keys[i])
		ops.ElemWrite(l.stmtHead(a.Site), model.StoreIndex, coll, k, l.Expr(a))
	}
	return coll
}

// cond is c ? a : b: each arm in its own block, the value merged at the join. A conditional with an arm of no value
// (a C++ delete, c ? delete a : delete b, or c ? delete a : f() with f void: an arm is void only beside another
// void arm, [expr.cond]) is void: it has no value and no Merge, which would read the arm's absent value. A
// throw arm is a not-modelled value of its own, merged like any other.
func (l *lowerer) cond(e *ctree.Expr) model.ValIx {
	c := l.Expr(e.X)
	a, bb, join := l.block(), l.block(), l.block()
	l.b.Ops().Branch(l.site(e.Site), syn, c, a, bb)
	l.b.Start(a)
	av := l.Expr(e.Then)
	af := l.b.Current()
	l.b.Ops().Jump(l.site(e.Site), syn, model.EdgeCNext, join)
	l.b.Start(bb)
	bv := l.Expr(e.Else)
	bf := l.b.Current()
	l.b.Ops().Jump(l.site(e.Site), syn, model.EdgeCNext, join)
	l.b.Start(join)
	if av == model.NoOp || bv == model.NoOp {
		return model.NoOp
	}
	return l.b.Ops().Merge(l.Head(e), model.MergeShortCircuit, model.Incoming{From: af, Value: av}, model.Incoming{From: bf, Value: bv})
}

// construct is a new object of the node's type with its constructor run on it: in the place e.Target points to (the
// value is that pointer); allocated (Heap: the value is its address); of a class held in place, built in a
// temporary's own storage, which the constructor gives every value it holds (the value is the temporary's); else
// the object.
func (l *lowerer) construct(e *ctree.Expr) model.ValIx {
	ops := l.b.Ops()
	switch {
	case e.Target != nil:
		p := l.Expr(e.Target)
		l.runConstructor(e, p, l.callArgs(e))
		return p
	case e.Heap:
		p := ops.ConstructObject(l.Head(e), model.ObjectNew)
		l.runConstructor(e, p, l.callArgs(e))
		return p
	case builtInPlace(e):
		lx, _ := l.builtTemp(e, l.Head(&ctree.Expr{Site: e.Site, Type: ctree.PointerTo(e.Type)}))
		return ops.Use(l.Head(e), lx)
	}
	obj := ops.ConstructObject(l.Head(e), model.ObjectValue)
	l.runConstructor(e, obj, l.callArgs(e))
	return obj
}

// builtInPlace reports a construction of a class held in place by a constructor, with no place given: built in a
// temporary's own storage (builtTemp).
func builtInPlace(e *ctree.Expr) bool {
	return e.Kind == ctree.ExprConstruct && e.Target == nil && !e.Heap && inPlace(e.Type) && e.Sym.Kind != ctree.SymInvalid
}

// builtTemp builds construction e (builtInPlace) in a new temporary's own storage, which holds nothing before the
// constructor gives it every value: the temporary and its address (head h).
func (l *lowerer) builtTemp(e *ctree.Expr, h model.OpHead) (temp model.LocalIx, addr model.ValIx) {
	temp = l.b.Local(nil, "", l.typ(e.Type), model.LocalTemp, l.site(e.Site))
	l.b.Mark(temp, model.LocalAddressTaken)
	addr = l.b.Ops().AddrLocal(h, temp)
	l.runConstructor(e, addr, l.callArgs(e))
	return temp, addr
}

// runConstructor calls e's constructor (none: Sym not set) on recv with args.
func (l *lowerer) runConstructor(e *ctree.Expr, recv model.ValIx, args []model.ValIx) {
	if e.Sym.Kind == ctree.SymInvalid {
		return
	}
	ops := l.b.Ops()
	ft := l.callType(&ctree.Expr{Type: ctree.Void()}, append(append([]*ctree.Expr(nil), e.Args...), e.Keywords...))
	fr := ops.FuncRef(model.OpHead{Site: l.site(e.Site), Prov: resolved, Type: ft}, model.FuncRefMethod, l.sym(e.Sym), recv)
	c := ops.Call(model.OpHead{Site: l.site(e.Site), Prov: resolved, Type: basic(l.b, model.BasicVoid, 0), Flags: model.OpImplicit}, model.CallPlain, fr, recv, args...)
	l.argRows(c, e)
}

// implicitHead is the head of an op of type t the lowering adds (an address the language takes, an object it
// allocates) at site s.
func (l *lowerer) implicitHead(s ctree.Site, t *ctree.TypeRef) model.OpHead {
	return model.OpHead{Site: l.site(s), Prov: typed, Type: l.typ(t), Flags: model.OpImplicit}
}

// inPlace reports a value of type t that holds its cells in place: a class held by value (ctree.TypeRef.Value), an
// array. A store into a part of one, or a call on it, goes through its address.
func inPlace(t *ctree.TypeRef) bool {
	return t != nil && ((t.Kind == ctree.TypeNamed && t.Value) || t.Kind == ctree.TypeArray)
}

// isPlace reports an expression naming storage: a local, a global, a field, an element, what a pointer points at.
func isPlace(e *ctree.Expr) bool {
	switch e.Kind {
	case ctree.ExprLocal, ctree.ExprGlobal, ctree.ExprField, ctree.ExprIndex, ctree.ExprDeref:
		return true
	}
	return false
}

// base is the operand a field of x is reached through: x's address when x is a place holding a class by value (the
// access reaches that object, never a copy of it), else x's value (a pointer, or a value no place holds).
func (l *lowerer) base(x *ctree.Expr) model.ValIx {
	if x.Kind == ctree.ExprDeref || (inPlace(x.Type) && isPlace(x)) {
		return l.placeAddr(x, l.implicitHead(x.Site, ctree.PointerTo(x.Type)))
	}
	return l.Expr(x)
}

// container is the operand an element of x is reached through for a store or an address: x's address when x is an
// array held in place, else x's value (a pointer, a collection).
func (l *lowerer) container(x *ctree.Expr) model.ValIx {
	if x.Type != nil && x.Type.Kind == ctree.TypeArray && isPlace(x) {
		return l.placeAddr(x, l.implicitHead(x.Site, ctree.PointerTo(x.Type)))
	}
	return l.Expr(x)
}

// overloaded names one overload of its name: the declaration of ordinal s.Ord, keyed by s.Overload; and a library
// method a subtype may replace by the slot it fills (s.Match, model.SymNominal).
func overloaded(sp translate.SymSpec, s ctree.Sym) translate.SymSpec {
	if s.Overload != "" {
		sp.Ord, sp.Overload, sp.Flags = s.Ord, s.Overload, sp.Flags|model.SymOverload
	}
	if s.Match != "" {
		sp.Match, sp.Flags = s.Match, sp.Flags|model.SymNominal
	}
	return sp
}

// closure is the value of closure e.Func, capturing the enclosing callable's variables (or its receiver) in the
// order the closure's captures list them; each captured variable is marked so, and written when the closure writes it.
func (l *lowerer) closure(e *ctree.Expr) model.ValIx {
	c := e.Func
	caps := make([]model.LocalIx, 0, len(c.Captures))
	for _, cp := range c.Captures {
		lx := l.this
		if cp.Init != nil {
			// an init-capture: its value held in a variable of this callable, which the closure captures
			v := l.Expr(cp.Init)
			lx = l.b.Local(nil, "", l.typ(cp.Type), model.LocalTemp, l.site(cp.Site))
			l.b.Ops().Define(l.stmtHead(cp.Site), model.AssignCopy, lx, v)
			l.locals[cp.Outer] = lx
		} else if !cp.This {
			var ok bool
			if lx, ok = l.locals[cp.Outer]; !ok {
				l.fail("closure at %d captures local %d, which is not declared here", e.Site.Start, cp.Outer)
				return model.NoOp
			}
		}
		if lx == model.NoLocal {
			l.fail("closure at %d captures the receiver outside a member", e.Site.Start)
			return model.NoOp
		}
		flags := model.LocalCaptured
		if cp.Written || writes(c.Body, cp) {
			flags |= model.LocalCapturedWritten
		}
		l.b.Mark(lx, flags)
		caps = append(caps, lx)
	}
	// the closure's declared name ("" for an anonymous one): link resolves the op to the declaration of this name and
	// ordinal under its top callable (closureCreation), as a TypeScript closure op names its binding
	sym := l.b.Sym(translate.SymSpec{Kind: model.SymFunction, Pkg: l.env.Pkg, Recv: c.Parent, Name: c.Name, Ord: c.Ord})
	h := l.Head(e)
	h.Prov = resolved
	return l.b.Ops().Closure(h, sym, caps...)
}

// writes reports a closure body that assigns its captured variable cp.
func writes(body *ctree.Stmt, cp ctree.Capture) bool {
	found := false
	ctree.Walk(body, func(x *ctree.Expr) bool {
		if x.Kind == ctree.ExprAssign && x.Target != nil && x.Target.Kind == ctree.ExprLocal && x.Target.Local == cp.Inner && !cp.This {
			found = true
		}
		return !found
	})
	return found
}

// addr is the address of the place e.X: a local's, a global's, a field's of the object its base points to or is,
// an element's, or the pointer a dereference reads through.
func (l *lowerer) addr(e *ctree.Expr) model.ValIx { return l.placeAddr(e.X, l.Head(e)) }

// placeAddr is the address of place x, with head h.
func (l *lowerer) placeAddr(x *ctree.Expr, h model.OpHead) model.ValIx {
	ops := l.b.Ops()
	switch x.Kind {
	case ctree.ExprLocal:
		lx := l.local(x)
		l.b.Mark(lx, model.LocalAddressTaken) // reads and writes may happen through the pointer
		return ops.AddrLocal(h, lx)
	case ctree.ExprGlobal:
		return ops.AddrGlobal(h, l.sym(x.Sym))
	case ctree.ExprField:
		return ops.AddrField(h, l.base(x.X), l.sym(x.Sym))
	case ctree.ExprIndex:
		return ops.AddrElem(h, l.container(x.X), l.Expr(x.Y))
	case ctree.ExprDeref:
		return l.Expr(x.X)
	}
	l.fail("the address of expression kind %d at %d", x.Kind, x.Site.Start)
	return model.NoOp
}
