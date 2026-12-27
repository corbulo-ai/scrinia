package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// decorated is one class element (or the class) with its decorators: indexes into the module's decorator list, in
// source order, and the values they evaluated to.
type decorated struct {
	target int   // the decorated declaration
	decors []int // m.decor indexes
	vals   []model.ValIx
}

// classDecoratorsBefore evaluates, under TC39 decorators, class c's own decorators before the class (tsc:
// let _classDecorators = [...] precedes the class); nil under experimentalDecorators.
func (f *fn) classDecoratorsBefore(c int) []model.ValIx {
	if f.legacyDecorators() {
		return nil
	}
	var out []model.ValIx
	for k, dc := range f.m.decor {
		if dc.target == c {
			out = append(out, f.decoratorValue(k))
		}
	}
	return out
}

// decoratorValue evaluates decorator k's expression in the defining scope.
func (f *fn) decoratorValue(k int) model.ValIx {
	f.row(rDecorator)
	return f.expr(f.m.decor[k].expr)
}

// elements groups class c's member decorators by the element they decorate, in source order (a parameter's
// decorators join its method's, after the method's own: experimentalDecorators only).
func (f *fn) elements(c int, params bool) []*decorated {
	m := f.m
	var out []*decorated
	at := map[int]*decorated{}
	for k, dc := range m.decor {
		t := dc.target
		if t == c || t < 0 {
			continue
		}
		owner := t
		if m.decls[t].kind == model.DeclParam {
			if !params {
				continue
			}
			owner = m.decls[t].parent
		}
		if owner < 0 || !f.classMember(owner, c) {
			continue
		}
		e, ok := at[owner]
		if !ok {
			e = &decorated{target: owner}
			at[owner] = e
			out = append(out, e)
		}
		e.decors = append(e.decors, k)
	}
	return out
}

// classMember reports a member declaration of class c: its own, or a getter or setter of its accessor.
func (f *fn) classMember(d, c int) bool {
	if f.m.decls[d].parent == c {
		return true
	}
	a := f.accessorOf(d)
	return f.m.decls[d].kind == model.DeclCallable && a >= 0 && f.m.decls[a].parent == c
}

// accessorOf is the accessor field getter or setter g belongs to (-1: none).
func (f *fn) accessorOf(g int) int {
	if p := f.m.decls[g].parent; p >= 0 && f.m.decls[p].kind == model.DeclField && f.m.decls[p].sub == uint8(model.FieldAccessor) {
		return p
	}
	return -1
}

// applied records that decorator k, evaluated to val, is applied by call op apply in this callable: the
// AttributeDecorator row (decor_attrs.go) names the call whose callee the decorator resolves to, a factory's own
// call for @F(args) (the catalogue's rule is keyed on F), else the application.
func (f *fn) applied(k int, val, apply model.ValIx) {
	call := apply
	if e := f.s.unwrapParens(f.m.decor[k].expr); f.s.k(e) == "call_expression" {
		call = val
	}
	f.g.decor = append(f.g.decor, decorCall{decor: k, scope: f.decl, call: call})
}

// applyCall calls decorator value dv with args (a decorator is a function value: not proven one unless it is a
// declaration's reference).
func (f *fn) applyCall(n nid, dv model.ValIx, args ...model.ValIx) model.ValIx {
	h := f.head(n, f.unknown(), syntaxExact)
	if !f.isRef(dv) {
		h.Panics = model.PanicNilDeref
	}
	f.g.st.call("decorator")
	return f.typed(f.b.Ops().Call(h, model.CallPlain, dv, model.NoOp, args...), f.unknown())
}

// isRef reports a value that is a declaration's reference (FuncRef): a function.
func (f *fn) isRef(v model.ValIx) bool {
	k, _ := f.b.Ops().KindOf(v)
	return k == model.OpFuncRef
}

// evaluate evaluates an element's decorators in order.
func (f *fn) evaluate(e *decorated) {
	for _, k := range e.decors {
		e.vals = append(e.vals, f.decoratorValue(k))
	}
}

// memberSym is the declaring identity of a class member declaration.
func (f *fn) memberSym(d int) translate.SymSpec { return symOf(f.m.path, &f.m.decls[d]) }

// memberName is a decorated element's property name and whether it is static.
func (f *fn) memberName(d int) (string, bool) {
	dd := &f.m.decls[d]
	if a := f.accessorOf(d); a >= 0 && dd.kind == model.DeclCallable {
		dd = &f.m.decls[a]
	}
	return dd.name, dd.flags&model.DeclStatic != 0
}

// keepUnless is the value a decorator chain carries on: the decorator's result res, unless it is undefined
// (TC39) or falsy (experimentalDecorators: r = d(r) || r), then the previous value prev.
func (f *fn) keepUnless(n nid, res, prev model.ValIx, legacy bool) model.ValIx {
	if legacy {
		return f.shortCircuit(n, "||", func() model.ValIx { return res }, func() model.ValIx { return prev })
	}
	cond := f.operator(n, model.OperatorEq, res, f.undefined(n))
	from := f.b.Current()
	keep, j := f.block(), f.block()
	f.branch(n, cond, keep, j)
	f.b.Start(keep)
	kfrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	t := f.mergeType(res, prev)
	return f.typed(f.b.Ops().Merge(f.head(n, t, syntaxExact), model.MergeShortCircuit, model.Incoming{From: from, Value: res},
		model.Incoming{From: kfrom, Value: prev}), t)
}
