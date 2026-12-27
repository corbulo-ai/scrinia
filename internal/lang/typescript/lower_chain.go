package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Optional chaining (ECMA-262 OptionalExpression). An optional link (o?.p, o?.[k],
// f?.(…)) tests its base: when the base is null or undefined (base == null) the whole chain it belongs to is
// skipped and its value is undefined; otherwise the link and the rest of the chain run on the base, which is then
// known not to be nullish. A chain is the run of member accesses, element accesses and calls whose object or
// callee is the previous one, up to the outermost (parentheses end it: (a?.b).c reads c of the chain's value). It
// is translated as one Branch per link to a join after the chain, where a Merge takes the chain's value or
// undefined.

// Rows the lowerings of this file and lower_async.go / lower_iter.go name (stored in ConstructID: never renumber).
const (
	rForIn         uint16 = 320
	rForOf         uint16 = 321
	rForAwait      uint16 = 322
	rYieldDelegate uint16 = 348
)

// chain is an optional chain being translated: its outermost node, the block after it (reserved at the first
// optional link) and the short-circuit edges into that block with the undefined each one carries.
type chain struct {
	root  nid
	join  model.BlockIx
	skips []model.Incoming
}

// chainLink reports whether chain node n continues into its parent (the parent's object or callee is n).
func (s *syntax) chainLink(n nid) bool {
	p := s.parent[n]
	if p == noNode {
		return false
	}
	switch s.k(p) {
	case "member_expression", "subscript_expression":
		return s.child(p, "object") == n
	case "call_expression":
		return s.child(p, "function") == n
	}
	return false
}

// optionalLink reports a link that tests its base: o?.p, o?.[k] or f?.(…).
func (s *syntax) optionalLink(n nid) bool {
	switch s.k(n) {
	case "member_expression", "subscript_expression":
		return s.child(n, "optional_chain") != noNode
	case "call_expression":
		return s.token(n, "?.")
	}
	return false
}

// optionalBelow reports a chain whose links below n (n included) test a base.
func (s *syntax) optionalBelow(n nid) bool {
	for n != noNode {
		if s.optionalLink(n) {
			return true
		}
		switch s.k(n) {
		case "member_expression", "subscript_expression":
			n = s.child(n, "object")
		case "call_expression":
			n = s.child(n, "function")
		default:
			return false
		}
	}
	return false
}

// chained reports a chain node that belongs to an optional chain: an optional link, or the outermost node of a
// chain holding one. member, subscript and call hand such a node to optionalMember / optionalCall.
func (f *fn) chained(n nid) bool {
	s := f.s
	return s.optionalLink(n) || (!s.chainLink(n) && s.optionalBelow(n))
}

// inChain runs link (the translation of chain node n) inside n's chain: the outermost node opens the chain and
// merges its value with the short-circuits' undefined at the join.
func (f *fn) inChain(n nid, link func() model.ValIx) model.ValIx {
	if f.s.chainLink(n) {
		return link()
	}
	f.chains = append(f.chains, chain{root: n, join: model.NoBlock})
	v := link()
	c := f.chains[len(f.chains)-1]
	f.chains = f.chains[:len(f.chains)-1]
	if c.join == model.NoBlock {
		f.fail("%s: an optional chain without an optional link", f.s.at(n))
		return v
	}
	in := append([]model.Incoming{{From: f.b.Current(), Value: v}}, c.skips...)
	f.jump(n, model.EdgeCNext, c.join)
	f.b.Start(c.join)
	t := f.unionType(f.vt[v], f.basic(model.BasicUndefined))
	return f.typed(f.b.Ops().Merge(f.head(n, t, syntaxExact), model.MergeShortCircuit, in...), t)
}

// skipIfNullish ends the chain with undefined when v is null or undefined: a branch to a block carrying undefined
// to the join, and on to the rest of the chain, where v is known not nullish.
func (f *fn) skipIfNullish(n nid, v model.ValIx) {
	f.row(rOptionalChain)
	c := &f.chains[len(f.chains)-1]
	skip, rest := f.block(), f.block()
	if c.join == model.NoBlock {
		c.join = f.block()
	}
	f.branch(n, f.nullish(n, v), skip, rest)
	f.b.Start(skip)
	u := f.undefined(n)
	c.skips = append(c.skips, model.Incoming{From: skip, Value: u})
	f.jump(n, model.EdgeCNext, c.join)
	f.b.Start(rest)
	f.proveNotNil(v)
}

// optionalMember translates a member or element access of an optional chain (o?.p, o?.[k], or a plain access on
// a chain that holds an optional link): the base, its test when the link is optional, then the access.
func (f *fn) optionalMember(n nid) model.ValIx {
	return f.inChain(n, func() model.ValIx {
		s := f.s
		f.kindRow(n)
		base := f.expr(s.child(n, "object"))
		if s.optionalLink(n) {
			f.skipIfNullish(n, base)
		}
		if s.k(n) == "member_expression" {
			f.kindRow(s.child(n, "property"))
			return f.fieldRead(n, base, f.memberAt(n, base, propName(s, n)))
		}
		idx := s.unwrapParens(s.child(n, "index"))
		if name, ok := s.str(idx); ok {
			f.kindRow(idx)
			return f.fieldRead(n, base, f.memberOf(base, name))
		}
		key := f.expr(idx)
		return f.elemRead(n, base, key, f.elemOf(base))
	})
}

// optionalCall translates a call of an optional chain (f?.(…), o.m?.(…), o?.m(…), or a plain call on a chain that
// holds an optional link): the callee (a method of its receiver, the receiver tested when its link is optional),
// the callee's own test when the call is optional, then the arguments and the call.
func (f *fn) optionalCall(n nid) model.ValIx {
	return f.inChain(n, func() model.ValIx {
		s := f.s
		f.kindRow(n)
		fnNode, argsNode := s.child(n, "function"), s.child(n, "arguments")
		var c callee
		if s.k(fnNode) == "member_expression" {
			f.kindRow(fnNode)
			f.kindRow(s.child(fnNode, "property"))
			recv := f.expr(s.child(fnNode, "object"))
			if s.optionalLink(fnNode) {
				f.skipIfNullish(fnNode, recv)
			}
			c = f.methodCallee(fnNode, recv, propName(s, fnNode))
		} else {
			c = f.calleeOf(fnNode)
		}
		if s.optionalLink(n) {
			f.skipIfNullish(n, c.v)
			c.sure = true
		}
		f.kindRow(argsNode)
		return f.finishCall(n, c, f.callArgs(argsNode))
	})
}

// unionType is the type a | b (one of them when they agree).
func (f *fn) unionType(a, b model.TypeIx) model.TypeIx {
	if a == b {
		return a
	}
	if sp, ok := f.tb.specs[a]; !ok || sp.Kind == model.TypeUnresolved {
		return f.unknown()
	}
	t := spec(model.TypeUnion)
	t.Members = []model.MemberSpec{f.w.member(model.MemberTerm, "", a, 0), f.w.member(model.MemberTerm, "", b, 0)}
	return f.tb.Type(t)
}

// proveNotNil records v proven neither null nor undefined (an access to it raises no NilDeref).
func (f *fn) proveNotNil(v model.ValIx) {
	if f.notNil == nil {
		f.notNil = map[model.ValIx]bool{}
	}
	f.notNil[v] = true
}
