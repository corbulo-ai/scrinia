package golang

import (
	"go/ast"
	"go/token"
	"go/types"
	"go/version"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func (f *fn) label(l string) model.StrIx {
	if l == "" {
		return model.NoStr
	}
	return f.b.String(l)
}

// ifStmt branches to the then block and to the else block or the join; the join is reserved when a branch
// falls out of the statement.
func (f *fn) ifStmt(x *ast.IfStmt) {
	f.row(rS14)
	if x.Init != nil {
		f.stmt(x.Init, "")
	}
	cond := f.expr(x.Cond)
	then, join, els := f.b.Block(), model.NoBlock, model.NoBlock
	if x.Else != nil {
		els = f.b.Block()
		f.b.Ops().Branch(f.site(x.Cond), typedExact, cond, then, els)
	} else {
		join = f.b.Block()
		f.b.Ops().Branch(f.site(x.Cond), typedExact, cond, then, join)
	}
	out := func(n ast.Node) {
		if f.b.Live() {
			if join == model.NoBlock {
				join = f.b.Block()
			}
			f.b.Ops().Jump(f.site(n), typedExact, model.EdgeCNext, join)
		}
	}
	f.b.Start(then)
	f.stmts(x.Body.List)
	out(x.Body)
	if x.Else != nil {
		f.b.Start(els)
		f.stmt(x.Else, "")
		out(x.Else)
	}
	if join != model.NoBlock {
		f.b.Start(join)
	}
}

// perIteration lists the loop variables of a three-clause loop that need their own copy per iteration (Go 1.22):
// those a closure in the body captures or whose address the body takes.
func (f *fn) perIteration(x *ast.ForStmt) []types.Object {
	if x.Init == nil || version.Compare(f.t.fileVersion(f.file), "go1.22") < 0 {
		return nil
	}
	a, ok := x.Init.(*ast.AssignStmt)
	if !ok || a.Tok != token.DEFINE {
		return nil
	}
	var out []types.Object
	for _, l := range a.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok {
			continue
		}
		obj := f.t.info.Defs[id]
		if obj != nil && f.facts.escapes(x.Body, obj) {
			out = append(out, obj)
		}
	}
	return out
}

// addrRoot is the variable whose storage taking the address of e addresses: e itself, a field reached from it
// through no pointer, or an element of an array it holds. Nil when e is no such expression.
func (t *unitTrans) addrRoot(e ast.Expr) types.Object {
	switch x := unparen(e).(type) {
	case *ast.Ident:
		if obj := t.info.Uses[x]; obj != nil {
			return obj
		}
		return t.info.Defs[x]
	case *ast.SelectorExpr:
		if sel, ok := t.info.Selections[x]; ok && sel.Kind() == types.FieldVal && t.direct(x.X, sel.Index()[:len(sel.Index())-1]) {
			return t.addrRoot(x.X)
		}
	case *ast.IndexExpr:
		if isArray(t.info.TypeOf(x.X)) {
			return t.addrRoot(x.X)
		}
	}
	return nil
}

// pointerMethodOnValue reports whether x selects a pointer-receiver method of a value reached through no pointer,
// so the language takes the value's address (Go spec, "Method values" and "Calls").
func (t *unitTrans) pointerMethodOnValue(x *ast.SelectorExpr) bool {
	sel, ok := t.info.Selections[x]
	if !ok || sel.Kind() != types.MethodVal {
		return false
	}
	r := sel.Obj().(*types.Func).Signature().Recv()
	if r == nil || types.IsInterface(r.Type()) || !isPointer(r.Type()) {
		return false
	}
	return t.direct(x.X, sel.Index()[:len(sel.Index())-1])
}

// direct reports whether the embedded-field path steps from x passes through no pointer: x and every embedded
// field on the path are values, so the selected member lies inside x's own storage.
func (t *unitTrans) direct(x ast.Expr, steps []int) bool {
	typ := t.info.TypeOf(x)
	if typ == nil || isPointer(typ) {
		return false
	}
	for _, i := range steps {
		fld, _ := fieldOf(typ, i)
		if fld == nil || isPointer(fld.Type()) {
			return false
		}
		typ = fld.Type()
	}
	return true
}

type iterKey struct{ obj types.Object }

func (f *fn) forStmt(x *ast.ForStmt, label string) {
	f.row(rS18)
	if x.Init != nil {
		f.stmt(x.Init, "")
	}
	copies := f.perIteration(x)
	var head, body, post, after model.BlockIx
	kind := model.RegionForLoop
	if x.Cond != nil {
		head, body = f.b.Block(), f.b.Block()
	} else {
		kind = model.RegionInfiniteLoop
		body = f.b.Block()
		head = body
	}
	post, after = model.NoBlock, model.NoBlock
	if x.Post != nil || len(copies) > 0 {
		post = f.b.Block()
	}
	if x.Cond != nil {
		after = f.b.Block()
	}
	f.b.Ops().Jump(f.site(x), typedExact, model.EdgeCNext, head)
	if x.Cond != nil {
		f.b.Start(head)
		cond := f.expr(x.Cond)
		f.b.Ops().Branch(f.site(x.Cond), typedExact, cond, body, after)
	}
	cont := head
	if post != model.NoBlock {
		cont = post
	}
	f.b.PushLoop(label, true, after, cont)
	f.b.Start(body)
	inner := map[types.Object]model.LocalIx{}
	for _, obj := range copies {
		outer, _ := f.local(obj)
		v := f.b.Ops().Use(f.head(x, obj.Type()), outer)
		l := f.b.Local(iterKey{obj}, obj.Name(), f.typ(obj.Type()), model.LocalVar, f.site(x))
		sem, p := f.semantics(obj.Type())
		f.b.Ops().Define(model.OpHead{Site: f.site(x), Prov: p, Type: model.NoType}, sem, l, v)
		inner[obj] = l
		f.override[obj] = l
	}
	f.stmts(x.Body.List)
	for _, obj := range copies {
		delete(f.override, obj)
	}
	if f.b.Live() {
		if post != model.NoBlock {
			f.b.Ops().Jump(f.site(x.Body), typedExact, model.EdgeCNext, post)
		} else {
			f.b.Ops().Jump(f.site(x.Body), typedExact, model.EdgeCBack, head)
		}
	}
	if post != model.NoBlock {
		f.b.Start(post)
		for _, obj := range copies {
			outer, _ := f.local(obj)
			v := f.b.Ops().Use(f.head(x, obj.Type()), inner[obj])
			sem, p := f.semantics(obj.Type())
			f.b.Ops().Assign(model.OpHead{Site: f.site(x), Prov: p, Type: model.NoType}, sem, outer, v)
		}
		if x.Post != nil {
			f.stmt(x.Post, "")
		}
		f.b.Ops().Jump(f.site(x), typedExact, model.EdgeCBack, head)
	}
	brk := f.b.PopLoop()
	if x.Cond != nil {
		brk = after
	}
	f.b.Ops().AddRegion(kind, head, brk, f.label(label), 0, f.site(x))
	if brk != model.NoBlock {
		f.b.Start(brk)
	}
}

func iterSource(t types.Type) (model.IterSource, bool) {
	if signatureOf(t) != nil {
		return model.IterFunction, true // also one of a type parameter
	}
	switch u := under(t).(type) {
	case *types.Slice:
		return model.IterSlice, true
	case *types.Array:
		return model.IterArray, true
	case *types.Pointer:
		if isArray(u.Elem()) {
			return model.IterArrayPointer, true
		}
	case *types.Map:
		return model.IterMap, true
	case *types.Chan:
		return model.IterChannel, true
	case *types.Basic:
		if u.Info()&types.IsString != 0 {
			return model.IterString, true
		}
		if u.Info()&types.IsInteger != 0 {
			return model.IterInteger, true
		}
	}
	return model.IterUnknown, false
}

// sharedRangeVars declares, before the loop, the variables a range clause's := declares once for the whole loop
// before go1.22 (Go spec, "For statements with range clause": they are re-used in each iteration) and that may
// outlive an iteration (escapes); each starts at its zero value and is assigned each iteration. From go1.22, and
// for a variable nothing keeps past its iteration, the variable is defined in the body.
func (f *fn) sharedRangeVars(x *ast.RangeStmt, define bool) map[ast.Expr]model.LocalIx {
	if !define || version.Compare(f.t.fileVersion(f.file), "go1.22") >= 0 {
		return nil
	}
	shared := map[ast.Expr]model.LocalIx{}
	for _, e := range []ast.Expr{x.Key, x.Value} {
		id, ok := e.(*ast.Ident)
		if !ok {
			continue
		}
		obj := f.t.info.Defs[id]
		if obj == nil || !f.facts.escapes(x.Body, obj) {
			continue
		}
		l := f.declare(obj, model.LocalVar, id)
		sem, p := f.semantics(obj.Type())
		f.b.Ops().Define(model.OpHead{Site: f.site(id), Prov: p, Type: model.NoType}, sem, l, f.b.Ops().Zero(f.head(id, obj.Type())))
		shared[e] = l
	}
	return shared
}

// rangeStmt evaluates its operand once, then a head block advances the iteration and branches to the body or out.
func (f *fn) rangeStmt(x *ast.RangeStmt, label string) {
	f.row(rS19)
	src := f.expr(x.X)
	kind, known := iterSource(f.t.info.TypeOf(x.X))
	define := x.Tok == token.DEFINE
	shared := f.sharedRangeVars(x, define)
	head, body, after := f.b.Block(), f.b.Block(), f.b.Block()
	f.b.Ops().Jump(f.site(x), typedExact, model.EdgeCNext, head)
	f.b.Start(head)
	h := f.head(x, types.Typ[types.Bool])
	if kind == model.IterFunction || !known {
		h.Prov = typedOpen
	}
	it := f.b.Ops().IterNext(h, kind, src)
	f.b.Ops().Branch(f.site(x), typedExact, it, body, after)
	f.b.PushLoop(label, true, after, head)
	f.b.Start(body)
	// an unknown operand binds what the statement spells: a key and a value as written
	elemOnly := kind == model.IterChannel
	if sig := signatureOf(f.t.info.TypeOf(x.X)); sig != nil && sig.Params().Len() == 1 {
		if y, ok := sig.Params().At(0).Type().Underlying().(*types.Signature); ok && y.Params().Len() == 1 {
			elemOnly = true
		}
	}
	// a range over a function calls it with the loop's yield function: the key and the element are its yield
	// parameters by position (spec 5 row 25); other sources have no position
	position := func(elem bool) uint32 {
		switch {
		case kind != model.IterFunction:
			return uint32(model.NoOperand)
		case elem && !elemOnly:
			return 1
		}
		return 0
	}
	bind := func(e ast.Expr, elem bool) {
		if e == nil {
			return
		}
		if id, ok := e.(*ast.Ident); ok && id.Name == "_" {
			return
		}
		lv := f.target(e, define)
		if l, ok := shared[e]; ok {
			lv.define, lv.local = false, l
		}
		hh := f.head(e, lv.typ)
		var v model.ValIx
		switch {
		case elem && kind == model.IterString: // a code point: decoded from the string itself, held in no cell of it
			v = f.b.Ops().IterDerived(hh, kind, src)
		case elem:
			v = f.b.Ops().IterElem(hh, it, position(true))
		default:
			v = f.b.Ops().IterKey(hh, it, position(false))
		}
		f.store(lv, v)
	}
	bind(x.Key, elemOnly)
	if !elemOnly {
		bind(x.Value, true)
	}
	f.stmts(x.Body.List)
	if f.b.Live() {
		f.b.Ops().Jump(f.site(x.Body), typedExact, model.EdgeCBack, head)
	}
	f.b.PopLoop()
	f.b.Ops().AddRegion(model.RegionRangeLoop, head, after, f.label(label), 0, f.site(x))
	f.b.Start(after)
}
