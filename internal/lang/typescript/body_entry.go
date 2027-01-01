package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// entry fills the entry block: the captures (a closure), the receiver, the parameters, the arguments object, and
// the scope's hoisted bindings (var undefined, function declarations created: ECMA-262
// FunctionDeclarationInstantiation).
func (f *fn) entry() {
	m := f.m
	// an object literal's getter or setter is made where the literal is evaluated, as its methods are
	// (objectAccessor), and a class's methods, accessors and constructor where the class is (classHeld): each
	// holds the variables of the enclosing callables it names as a closure does
	// (a constructor also those its class's instance field initialisers name, which run in it; a synthesised
	// constructor's node is its class)
	if owner := f.s.k(f.s.parent[f.node]); f.kind == model.CallableClosure || accessorKinds[f.kind] && owner == "object" || owner == "class_body" || m.decls[f.decl].synth {
		for i, k := range m.captures(f.decl) {
			name, typ, _ := f.capSpec(k)
			l := f.newSlot(k, name, typ, model.LocalCapture, f.node)
			f.caps = append(f.caps, k)
			f.typed(f.b.Ops().CaptureIn(f.head(f.node, typ, syntaxExact), model.CaptureByReference, l, uint32(i)), typ)
		}
	}
	if f.kind == model.CallablePackageInit {
		f.hoist(0, f.node)
		return
	}
	if rt, ok := f.receiverType(); ok {
		l := f.newSlot(localKey{kind: keyThis, id: f.scope}, "this", rt, model.LocalReceiver, f.node)
		f.typed(f.b.Ops().Param(f.head(f.node, rt, syntaxExact), model.ParamReceiver, l, 0), rt)
	}
	params, inits := f.params()
	if f.usesOwn(refArguments) {
		v := f.opaqueValue(rIdentifier, model.ReasonDynamicName, f.node, params...)
		l := f.slot(localKey{kind: keyArguments, id: f.scope}, f.node)
		f.b.Ops().Define(f.stmtHead(f.node, syntaxExact), model.AssignReference, l, v)
	}
	for _, in := range inits {
		f.paramInit(in.node, in.local, in.arg, in.pat, in.dflt)
	}
	if f.kind == model.CallableConstructor {
		f.ctorPrelude()
	}
	f.hoist(f.scope, f.node)
}

// capSpec is the name and type of a captured slot: as the slot it captures is declared.
func (f *fn) capSpec(k localKey) (string, model.TypeIx, model.LocalRole) {
	if k.kind == keyThis {
		if d, ok := f.m.index().scopeOf[k.id]; ok {
			if t, ok := f.receiverOf(d); ok {
				return "this", t, model.LocalCapture
			}
		}
	}
	return f.slotSpec(k)
}

// receiverType is the type of the callable's receiver when it has one: a class member's or a declared this
// parameter's (its declaration), or the this of a function that reads its own this (not established).
func (f *fn) receiverType() (model.TypeIx, bool) {
	if f.m.b.scopes[f.scope].kind == scArrow {
		return 0, false
	}
	if t, ok := f.receiverOf(f.decl); ok {
		return t, true
	}
	if class := f.m.protoClass(f.m.decls[f.decl].node); class != "" {
		return f.classType(class), true // a function of a class stated without class syntax: its this is the class's
	}
	if f.usesOwn(refThis) {
		return f.unknown(), true
	}
	return 0, false
}

// receiverOf is the declared receiver type of callable d (its receiver parameter's declaration).
func (f *fn) receiverOf(d int) (model.TypeIx, bool) {
	for j := d + 1; j < len(f.m.decls) && f.m.decls[j].parent == d; j++ {
		if p := &f.m.decls[j]; p.kind == model.DeclParam && p.sub == uint8(model.ParamReceiver) {
			return f.w.declType(j), true
		}
	}
	return 0, false
}

// paramInitSpec is a parameter initialised after every parameter received its argument (paramInit): one with a
// default or a pattern.
type paramInitSpec struct {
	node, pat, dflt nid
	local           model.LocalIx
	arg             model.ValIx
}

// params declares the formal parameters in order (a this parameter declares the receiver's type and is no
// parameter) and returns their values, with the parameters to initialise once every one has its argument: a
// destructured parameter is an unnamed one whose pattern binds its names, a default is evaluated when the
// argument is undefined (paramInit).
func (f *fn) params() ([]model.ValIx, []paramInitSpec) {
	s := f.s
	var list []nid
	if ps := s.child(f.node, "parameters"); ps != noNode {
		list = s.children(ps)
	} else if p := s.child(f.node, "parameter"); p != noNode {
		list = []nid{p}
	}
	var out []model.ValIx
	var inits []paramInitSpec
	pos := uint32(0)
	for _, p := range list {
		pat, dflt, typ := p, noNode, f.contextParam(pos)
		if k := s.k(p); k == "required_parameter" || k == "optional_parameter" {
			pat, dflt = s.child(p, "pattern"), s.child(p, "value")
			if how, tn := annotated(s, p); how == tyNode {
				typ = f.w.typ(tn)
			}
		}
		if s.k(pat) == "this" {
			continue
		}
		sub := model.ParamPositional
		if s.k(p) == "optional_parameter" {
			sub = model.ParamOptional
		}
		if s.k(pat) == "assignment_pattern" {
			pat, dflt = s.child(pat, "left"), s.child(pat, "right")
		}
		if dflt != noNode {
			sub = model.ParamOptional
		}
		if s.k(pat) == "rest_pattern" {
			sub = model.ParamRest
			if ch := s.children(pat); len(ch) == 1 {
				pat = ch[0]
			}
		}
		f.kindRow(p)
		var l model.LocalIx
		named := s.k(pat) == "identifier" || s.k(pat) == "undefined"
		if b, ok := f.m.b.bindAt[pat]; ok && named {
			l = f.newSlot(localKey{kind: keyBinding, id: b}, s.text(pat), typ, model.LocalParam, p)
		} else {
			l = f.b.Local(nil, "", typ, model.LocalParam, f.site(p))
			f.ltype[l] = typ
		}
		v := f.typed(f.b.Ops().Param(f.head(p, typ, syntaxExact), sub, l, pos), typ)
		out = append(out, v)
		pos++
		if !named || dflt != noNode {
			in := paramInitSpec{node: p, pat: noNode, dflt: dflt, local: l, arg: v}
			if !named {
				in.pat = pat
			}
			inits = append(inits, in)
		}
	}
	if len(list) > 0 {
		f.row(rFormalParameters)
	}
	return out, inits
}

// hoist makes scope sc's hoisted bindings at its entry (n anchors them): every var binding undefined (a module's
// written to its global), then every function declaration created (at module level a function declaration is
// its declaration's identity, written only when the module rewrites the binding).
func (f *fn) hoist(sc int, n nid) {
	m, s := f.m, f.s
	binds := m.index().bindsOf[sc]
	for _, b := range binds {
		if m.b.binds[b].kind != bVar {
			continue
		}
		if _, member := m.namespaceOf(b); member {
			continue // the namespace object's member: tsc declares no variable (export var v; emits nothing)
		}
		v := f.undefined(n)
		f.writeBinding(b, v, n, true)
	}
	for _, b := range binds {
		bd := &m.b.binds[b]
		if bd.kind != bFunction {
			continue
		}
		decl := s.parent[bd.node]
		pl := f.placeOf(b)
		if k := s.k(decl); k != "function_declaration" && k != "generator_function_declaration" {
			// a named function expression's own name, bound in its own scope to the function itself: a reference to
			// it (never a local nothing defines, whose read would claim no value)
			if d, ok := m.index().declAt[decl]; ok && pl.kind == plLocal {
				l := f.slot(localKey{kind: keyBinding, id: b}, bd.node)
				f.b.Ops().Define(f.stmtHead(decl, syntaxExact), model.AssignReference, l,
					f.funcRef(symOf(m.path, &m.decls[d]), f.w.declType(d), syntaxExact, bd.node))
			}
			continue
		}
		switch {
		case pl.kind == plGlobal && bd.written && pl.decl >= 0:
			f.writeBinding(b, f.funcRef(pl.sym, f.w.declType(pl.decl), syntaxExact, bd.node), n, true)
		case pl.kind == plLocal:
			if d, ok := m.index().declAt[decl]; ok {
				l := f.slot(localKey{kind: keyBinding, id: b}, bd.node)
				v := f.closure(d)
				f.b.Ops().Define(f.stmtHead(decl, syntaxExact), model.AssignReference, l, v)
			}
		}
	}
}

// callableBody translates the callable's own code: a module's statements, a function's block, or an arrow's
// expression (its value returned).
func (f *fn) callableBody() {
	s := f.s
	if f.kind == model.CallablePackageInit {
		f.row(rProgram)
		f.stmts(s.statements(f.node))
		return
	}
	f.kindRow(f.node)
	body := s.child(f.node, "body")
	if body == noNode {
		return
	}
	if s.k(body) != "statement_block" {
		v := f.expr(body)
		f.ret(body, v)
		return
	}
	f.row(rStatementBlock)
	f.stmts(s.statements(body))
}
