package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// bindMode is how a pattern's names receive their values: defined (a declaration, a parameter, a catch
// parameter) or assigned (an assignment pattern, a var declarator).
type bindMode uint8

const (
	bindDefine bindMode = iota + 1
	bindAssign
)

// bindPattern binds destructuring pattern pat's names to parts of v (ECMA-262 BindingInitialization and
// DestructuringAssignmentEvaluation): an object pattern reads members, an array pattern steps the iterator protocol
// (or indexes a value of array type), a default is evaluated when the part is undefined, a rest collects what the
// pattern does not name. In an assignment pattern every target that is no pattern is evaluated before its value
// is read.
func (f *fn) bindPattern(pat nid, v model.ValIx, mode bindMode) {
	f.store(f.lref(pat, mode), v, mode)
}

// lhs is one target of a pattern with what is evaluated before its value: an assignment target's base and key
// (evaluated: t), the default the value takes when it is undefined (dflt), or a nested pattern or a name bound
// when the value is stored (node).
type lhs struct {
	node  nid
	dflt  nid // the default's expression (noNode: none)
	at    nid // the default's node (an assignment pattern)
	t     target
	ready bool // t holds an evaluated assignment target
}

// lref evaluates target n of a pattern ahead of its value: a default is split off, an assignment target that is
// no pattern and no name has its base and key evaluated (ECMA-262: lref first).
func (f *fn) lref(n nid, mode bindMode) lhs {
	s := f.s
	l := lhs{node: n, dflt: noNode, at: noNode}
	if k := s.k(n); k == "assignment_pattern" || k == "object_assignment_pattern" {
		f.kindRow(n)
		l.node, l.dflt, l.at = s.child(n, "left"), s.child(n, "right"), n
	}
	if mode == bindAssign && !patternLeaf(s, l.node) && !isPattern(s, l.node) {
		l.t, l.ready = f.targetOf(l.node), true
	}
	return l
}

// store stores v (after its default) into target l: an evaluated assignment target, a nested pattern, or a name.
func (f *fn) store(l lhs, v model.ValIx, mode bindMode) {
	s := f.s
	if l.dflt != noNode {
		v = f.defaulted(l.at, v, l.dflt)
	}
	switch {
	case l.ready:
		f.writeTarget(l.t, v)
	case s.k(l.node) == "object_pattern":
		f.objectPattern(l.node, v, mode)
	case s.k(l.node) == "array_pattern":
		f.arrayPattern(l.node, v, mode)
	case patternLeaf(s, l.node):
		f.bindLeaf(l.node, v, mode)
	default:
		f.fail("%s: pattern target %s has no row", s.at(l.node), s.k(l.node))
	}
}

// isPattern reports a nested object or array pattern.
func isPattern(s *syntax, n nid) bool {
	k := s.k(n)
	return k == "object_pattern" || k == "array_pattern"
}

// patternLeaf reports a name a pattern binds.
func patternLeaf(s *syntax, n nid) bool {
	k := s.k(n)
	return k == "identifier" || k == "undefined" || k == "shorthand_property_identifier_pattern"
}

// bindLeaf binds name id to v: the binding it declares (defined, or assigned for a var), else in an assignment
// pattern the name it refers to.
func (f *fn) bindLeaf(id nid, v model.ValIx, mode bindMode) {
	if b, ok := f.m.b.bindAt[id]; ok {
		f.writeBinding(b, v, id, mode == bindDefine)
		return
	}
	if mode != bindAssign {
		f.fail("%s: pattern name %s declares no binding", f.s.at(id), f.s.text(id))
		return
	}
	f.assignIdent(id, v)
}

// defaulted is v, or dflt's value when v is undefined (=== undefined: null does not trigger a default), merged
// (ECMA-262 Initializer evaluation in BindingInitialization).
func (f *fn) defaulted(n nid, v model.ValIx, dflt nid) model.ValIx {
	cond := f.operator(n, model.OperatorEq, v, f.undefined(n))
	from := f.b.Current()
	d, j := f.block(), f.block()
	f.branch(n, cond, d, j)
	f.b.Start(d)
	dv := f.expr(dflt)
	dfrom := f.b.Current()
	f.jump(n, model.EdgeCNext, j)
	f.b.Start(j)
	t := f.mergeType(v, dv)
	return f.typed(f.b.Ops().Merge(f.head(n, t, syntaxExact), model.MergeShortCircuit, model.Incoming{From: from, Value: v},
		model.Incoming{From: dfrom, Value: dv}), t)
}

// objectPattern reads each property of v in order (ECMA-262 PropertyBindingInitialization): a named key is the
// named member, a computed key (evaluated where it stands) a dynamic member; a rest property is a fresh object of
// every member but the named ones (CopyMembers Except; Open DynamicName when a computed key excludes a member
// known only at run time). An empty pattern reads nothing: its TypeError on null or undefined
// (RequireObjectCoercible) has no op to stand on.
func (f *fn) objectPattern(pat nid, v model.ValIx, mode bindMode) {
	s := f.s
	f.kindRow(pat)
	var excluded []model.SymIx
	computed := false
	for _, c := range s.children(pat) {
		switch s.k(c) {
		case "shorthand_property_identifier_pattern":
			f.kindRow(c)
			m := f.memberOf(v, s.text(c))
			excluded = append(excluded, m.sym)
			f.bindLeaf(c, f.fieldRead(c, v, m), mode)
		case "object_assignment_pattern":
			l := f.lref(c, mode)
			f.kindRow(l.node)
			m := f.memberOf(v, s.text(l.node))
			excluded = append(excluded, m.sym)
			f.store(l, f.fieldRead(c, v, m), mode)
		case "pair_pattern":
			f.kindRow(c)
			key := s.child(c, "key")
			f.kindRow(key)
			if s.k(key) == "computed_property_name" {
				computed = true
				k := f.expr(lastChild(s, key))
				l := f.lref(s.child(c, "value"), mode)
				f.store(l, f.elemRead(c, v, k, f.elemOf(v)), mode)
				continue
			}
			m := f.memberOf(v, propertyName(s, key))
			excluded = append(excluded, m.sym)
			l := f.lref(s.child(c, "value"), mode)
			f.store(l, f.fieldRead(c, v, m), mode)
		case "rest_pattern":
			f.kindRow(c)
			l := f.lref(lastChild(s, c), mode)
			t := f.unknown()
			rest := f.typed(f.b.Ops().ConstructObject(f.head(c, t, syntaxExact), model.ObjectPointer), t)
			p := syntaxExact
			if computed {
				p = syntaxOpen(model.ReasonDynamicName) // a computed key excludes a member named at run time
			}
			h := f.stmtHead(c, p)
			h.Panics = f.derefMark(v)
			form := model.CopyExcept
			if len(excluded) == 0 { // ({ ...rest }): no member named is excluded, the rest is every member (when a
				// computed key excludes one named at run time, which is not read: the op is open, DynamicName)
				form = model.CopyAll
			}
			f.b.Ops().CopyMembers(h, form, rest, f.copySource(c, v), excluded...)
			f.store(l, rest, mode)
		default:
			f.fail("%s: object pattern member %s has no row", s.at(c), s.k(c))
		}
	}
}

// paramInit initialises parameter p after every parameter received its argument (ECMA-262
// IteratorBindingInitialization of the formals, left to right in the parameter scope): arg, or dflt's value when
// arg is undefined, stored to the parameter's slot l (a named parameter) or destructured by pat.
func (f *fn) paramInit(p nid, l model.LocalIx, arg model.ValIx, pat, dflt nid) {
	v := arg
	if dflt != noNode {
		v = f.defaulted(p, arg, dflt)
		if pat == noNode {
			f.b.Ops().Assign(f.stmtHead(p, syntaxExact), model.AssignReference, l, v)
		}
	}
	if pat != noNode {
		f.bindPattern(pat, v, bindDefine)
	}
}
