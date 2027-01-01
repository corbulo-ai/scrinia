package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// jsxClassic is the classic runtime's call: factory(tag, props or null, ...children), the factory and the fragment
// factory being dotted names bound where the element stands (the @jsx and @jsxFrag pragmas name others). The key
// is an ordinary prop.
func (f *fn) jsxClassic(n nid, el jsxElem, rt jsxRuntime) model.ValIx {
	factory, fragment := rt.factory, rt.fragment
	for _, d := range f.m.h.Directives {
		if d.Name == "jsx" && d.Value != "" {
			factory, fragment = d.Value, "" // a custom factory needs its fragment factory named (TS17017)
		}
	}
	for _, d := range f.m.h.Directives {
		if d.Name == "jsx-frag" && d.Value != "" {
			fragment = d.Value
		}
	}
	c := f.jsxName(n, factory, true)
	tag := f.jsxTagOr(el.tag, func() model.ValIx {
		if fragment == "" {
			return f.opaqueValue(rJSXElement, model.ReasonTypeCheckError, n) // a fragment without a fragment factory (TS17016)
		}
		return f.jsxName(n, fragment, false).v
	})
	var props model.ValIx
	if len(el.attrs) == 0 {
		props = f.nullLit(n)
	} else {
		props = f.jsxProps(n, el.attrs, noNode)
	}
	args := []model.ValIx{tag, props}
	spread := false
	for i, ch := range el.children {
		v := f.jsxChildValue(ch)
		switch {
		case ch.spread && i == len(el.children)-1:
			spread = true
		case ch.spread:
			v = f.opaqueValue(rJSXExpression, model.ReasonUnsupportedConstruct, ch.at, v) // a spread child before the last argument
		}
		args = append(args, v)
	}
	return f.jsxCall(n, c.v, c.recv, c.prov, !c.sure, args, spread)
}

// jsxName evaluates a factory's dotted name where element n stands: the first name through the file's bindings
// (a module namespace's or namespace's member by its declaring identity), else an environment global; the rest as
// members. As a callee (call) the last member is a method of the value before it.
func (f *fn) jsxName(n nid, dotted string, call bool) callee {
	parts := strings.Split(dotted, ".")
	var base model.ValIx
	b, bound := f.m.b.lookup(f.scopeAt(n), parts[0], spValue)
	switch {
	case !bound && len(parts) == 1:
		sym := f.globalValue(parts[0])
		sym.Kind = model.SymFunction
		return callee{v: f.funcRef(sym, f.unknown(), resolvedExact, n), recv: model.NoOp, prov: resolvedExact, decl: -1, sure: true}
	case !bound:
		base = f.envGlobal(n, parts[0])
	default:
		if len(parts) == 2 {
			if sym, p, ok := f.staticNameOf(b, parts[1]); ok {
				if call || sym.Kind == model.SymFunction {
					return callee{v: f.funcRef(sym, f.unknown(), p, n), recv: model.NoOp, prov: p, decl: -1, sure: true}
				}
				return callee{v: f.typed(f.b.Ops().GlobalRead(f.head(n, f.unknown(), p), f.tb.Sym(sym)), f.unknown()),
					recv: model.NoOp, prov: p, decl: -1}
			}
		}
		if len(parts) == 1 && call {
			if c, ok := f.bindingCallee(n, b); ok {
				return c
			}
		}
		v, ok := f.bindingAt(n, b)
		if !ok {
			return callee{v: v, recv: model.NoOp, prov: syntaxOpen(model.ReasonUnsupportedConstruct), decl: -1}
		}
		base = v
		if len(parts) == 1 {
			return callee{v: base, recv: model.NoOp, prov: syntaxExact, decl: -1}
		}
	}
	for _, p := range parts[1 : len(parts)-1] {
		base = f.fieldRead(n, base, f.memberOf(base, p))
	}
	last := parts[len(parts)-1]
	if !call {
		return callee{v: f.fieldRead(n, base, f.memberOf(base, last)), recv: model.NoOp, prov: syntaxExact, decl: -1}
	}
	return f.methodCallee(n, base, last)
}

// bindingAt reads binding b where n stands, for a name no reference of phase B names (a JSX factory): a slot of
// this callable or a global of the unit; a binding of an enclosing callable is not captured by any closure (no
// reference names it), so its value here is not modeled.
func (f *fn) bindingAt(n nid, b int) (model.ValIx, bool) {
	pl := f.placeOf(b)
	if pl.kind == plCapture {
		if _, ok := f.locals[pl.key]; !ok {
			return f.opaqueValue(rJSXElement, model.ReasonUnsupportedConstruct, n), false
		}
	}
	return f.readBinding(b, n), true
}

// scopeAt is the innermost scope holding node n.
func (f *fn) scopeAt(n nid) int {
	for p := n; p != noNode; p = f.s.parent[p] {
		if sc, ok := f.m.b.scopeAt[p]; ok {
			return sc
		}
	}
	return 0
}

// bindingCallee is binding b as a callee proven a function: an import, or a function declaration of the module
// nothing rewrites.
func (f *fn) bindingCallee(n nid, b int) (callee, bool) {
	bd := &f.m.b.binds[b]
	pl := f.placeOf(b)
	switch {
	case pl.kind == plImport:
		return callee{v: f.funcRef(pl.sym, f.unknown(), pl.prov, n), recv: model.NoOp, prov: pl.prov, decl: -1, sure: true}, true
	case pl.kind == plGlobal && bd.kind == bFunction && !bd.written && pl.decl >= 0 && f.m.decls[pl.decl].kind == model.DeclCallable:
		return callee{v: f.funcRef(pl.sym, f.w.declType(pl.decl), syntaxExact, n), recv: model.NoOp, prov: syntaxExact, decl: pl.decl,
			sure: true}, true
	}
	return callee{}, false
}

// exportEqualsModule is the module whose export = value import binding b binds (a default import of an export =
// module, sym its target): its members are the module's exports, as a namespace import's are, so React.createElement of import React from 'react' is
// (npm:react, "", createElement).
func (f *fn) exportEqualsModule(b int, sym translate.SymSpec) (string, bool) {
	fact, imported := -1, ""
	if l, ok := f.m.loadedBinding(b); ok {
		fact, imported = l.fact, f.m.loadedName(l)
	} else if fb, ok := f.m.imports[f.m.b.binds[b].name]; ok {
		fact, imported = fb[0], f.m.h.Facts[fb[0]].Bindings[fb[1]].Imported
	}
	if imported != "default" && imported != "module" {
		return "", false
	}
	module := f.g.sc.factModule(f.m, fact)
	t, ok := f.g.sc.resolve(module, "export=", map[resolveKey]bool{})
	if !ok || t.outcome != exExact || t.sym != sym {
		return "", false
	}
	return module, true
}
