package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// targetKind is what an assignment stores into.
type targetKind uint8

const (
	tIdent   targetKind = iota + 1 // a binding
	tField                         // a named member of a value
	tElem                          // an element of an array, or a member named by a run-time key
	tPattern                       // a destructuring pattern
	tInvalid                       // no assignment target (an early error: --{}, [a]++): a syntax gap
)

// target is an assignment target with its base and key evaluated (once, as ECMA-262 evaluates them before the
// value).
type target struct {
	kind      targetKind
	node      nid
	base, key model.ValIx
	field     member // tField
	elem      elemAccess
}

// targetOf evaluates an assignment target's base and key.
func (f *fn) targetOf(n nid) target {
	s := f.s
	n = s.unwrap(n)
	switch s.k(n) {
	case "identifier", "undefined", "shorthand_property_identifier_pattern":
		return target{kind: tIdent, node: n}
	case "member_expression":
		f.kindRow(n)
		f.kindRow(s.child(n, "property"))
		obj := s.child(n, "object")
		if pl, ok := f.nsMemberOf(obj, propName(s, n)); ok {
			t, _ := f.staticValue(pl.sym, pl.prov)
			base := f.expr(obj)
			return target{kind: tField, node: n, base: base, field: member{sym: f.tb.Sym(pl.sym), prov: pl.prov, decl: pl.decl, typ: t}}
		}
		base := f.expr(obj)
		return target{kind: tField, node: n, base: base, field: f.memberAt(n, base, propName(s, n))}
	case "subscript_expression":
		f.kindRow(n)
		base := f.expr(s.child(n, "object"))
		idx := s.unwrapParens(s.child(n, "index"))
		if name, ok := s.str(idx); ok {
			f.kindRow(idx)
			return target{kind: tField, node: n, base: base, field: f.memberOf(base, name)}
		}
		key := f.expr(idx)
		return target{kind: tElem, node: n, base: base, key: key, elem: f.elemOf(base)}
	}
	if isPattern(s, n) {
		return target{kind: tPattern, node: n}
	}
	// ECMA-262 early error (AssignmentTargetType of the operand is not simple, and it is no pattern): a syntax
	// error the parser accepted. It is a syntax gap like any other: its read is a gap
	// value and its store a gap statement. Read as a pattern it would recurse (a pattern target that is no pattern
	// is evaluated as a target again) until the stack overflows and the whole run dies.
	return target{kind: tInvalid, node: n}
}

// readTarget reads a target's current value (a compound or logical assignment, an update).
func (f *fn) readTarget(t target) model.ValIx {
	switch t.kind {
	case tIdent:
		return f.ident(t.node)
	case tField:
		return f.fieldRead(t.node, t.base, t.field)
	case tElem:
		return f.elemRead(t.node, t.base, t.key, t.elem)
	case tInvalid:
		return f.typed(f.b.OpaqueValue(f.opaque(rSyntaxGap, model.OpaqueSyntaxGap, model.ReasonParseRecovery, t.node), syntaxOpen(model.ReasonParseRecovery)), f.unknown())
	case tPattern:
	}
	return f.opaqueValue(rAssignment, model.ReasonUnsupportedConstruct, t.node)
}

// writeTarget stores v into a target.
func (f *fn) writeTarget(t target, v model.ValIx) {
	switch t.kind {
	case tIdent:
		f.assignIdent(t.node, v)
	case tField:
		h := f.stmtHead(t.node, t.field.prov)
		h.Panics = f.derefMark(t.base)
		if t.field.accessor {
			h.Flags = model.OpOverloadable
		}
		f.b.Ops().FieldWrite(h, model.AssignReference, t.base, t.field.sym, v)
	case tElem:
		h := f.stmtHead(t.node, f.elemProv(t.node, t.base, t.elem))
		h.Panics = f.derefMark(t.base)
		sub := model.StoreMember
		if t.elem == elemIndex {
			sub = model.StoreIndex
		}
		f.b.Ops().ElemWrite(h, sub, t.base, t.key, v)
	case tPattern:
		f.bindPattern(t.node, v, bindAssign)
	case tInvalid:
		f.gap(t.node)
	}
}

// assign translates a = b: the target's base and key, the value, the store; its value is the value stored.
func (f *fn) assign(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	left, right := s.child(n, "left"), s.child(n, "right")
	t := f.targetOf(left)
	v := f.expr(right)
	f.writeTarget(t, v)
	return v
}

// augmented translates a op= b: the target read and written once with its base and key evaluated once; the
// logical forms &&= ||= ??= evaluate and assign b only where a does not decide (Branch + Assign).
func (f *fn) augmented(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	op := strings.TrimSuffix(f.opText(n), "=")
	t := f.targetOf(s.child(n, "left"))
	cur := f.readTarget(t)
	right := s.child(n, "right")
	switch op {
	case "&&", "||", "??":
		f.row(rLogicalAssign)
		return f.shortCircuit(n, op, func() model.ValIx { return cur }, func() model.ValIx {
			v := f.expr(right)
			f.writeTarget(t, v)
			return v
		})
	}
	k, ok := binaryOps[op]
	if !ok {
		f.fail("%s: compound operator %q has no kind", s.at(n), op)
		return cur
	}
	v := f.operator(n, k, cur, f.expr(right))
	f.writeTarget(t, v)
	return v
}

// update translates x++ / --x: read, step by one, write; its value is the old one (postfix) or the new one.
func (f *fn) update(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	t := f.targetOf(s.child(n, "argument"))
	old := f.readTarget(t)
	one := f.numLit(n, 1)
	k := model.OperatorAdd
	if f.opText(n) == "--" {
		k = model.OperatorSub
	}
	v := f.typed(f.b.Ops().Operator(f.head(n, f.arith(old, model.NoOp), syntaxExact), k, old, one), f.arith(old, model.NoOp))
	f.writeTarget(t, v)
	if s.start[s.child(n, "operator")] < s.start[s.child(n, "argument")] {
		return v
	}
	return old
}

// declaration translates a var, let or const declaration: each declarator's value is written to its name (var:
// assigned, the binding being hoisted; let/const: defined, a declarator without a value defining undefined), a
// destructuring declarator binds its pattern's names.
func (f *fn) declaration(n nid) {
	s := f.s
	f.kindRow(n)
	kind := s.text(s.child(n, "kind"))
	switch {
	case s.k(n) == "variable_declaration":
		f.row(rVar)
	case kind == "const":
		f.row(rConst)
	default:
		f.row(rLet)
	}
	isVar := s.k(n) == "variable_declaration"
	for _, d := range s.children(n) {
		if s.k(d) != "variable_declarator" {
			continue
		}
		f.kindRow(d)
		name, value := s.child(d, "name"), s.child(d, "value")
		if value == noNode && isVar {
			continue
		}
		var v model.ValIx
		if value != noNode {
			v = f.expr(value)
		} else {
			v = f.undefined(d)
		}
		if b, ok := f.m.b.bindAt[name]; ok && (s.k(name) == "identifier" || s.k(name) == "undefined") {
			f.inferLocal(b, v, name)
			f.writeBinding(b, v, name, !isVar)
			continue
		}
		mode := bindDefine
		if isVar {
			mode = bindAssign
		}
		f.bindPattern(name, v, mode)
	}
}
