package rust

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// vecMacro is vec![a, b, …] (a slice literal of a Vec, each element written) or vec![x; n] (a Vec made with length
// n holding x).
func (x *bx) vecMacro(n treesitter.Node, s, e int, want *rt) model.ValIx {
	var elemWant *rt
	if a := x.expand(want).args(); len(a) == 1 {
		elemWant = a[0]
	}
	st, ok := x.reparse(s, e, "[", "];}")
	if strings.TrimSpace(string(x.fc.src[s:e])) == "" {
		st, ok = treesitter.Node{}, true
	}
	if !ok {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	var arr treesitter.Node
	hasArr := false
	if st != (treesitter.Node{}) {
		arr, hasArr = st.NamedChild(0)
		if !hasArr || x.w.kind(arr) != "array_expression" {
			return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
		}
	}
	vecOf := func(et *rt) *rt {
		if et == nil {
			return nil
		}
		v := x.itemType("vec::Vec")
		if v == nil {
			return nil
		}
		v.kind, v.mems = model.TypeInstance, []rmem{{kind: model.MemberTypeArg, t: et}}
		return v
	}
	if hasArr {
		if l, ok := x.child(arr, "length"); ok {
			v := x.exprWant(x.nth(arr, 0), elemWant)
			ln := x.exprWant(l, basicT(model.BasicUint, 0))
			t := vecOf(x.typeOf(v))
			c := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionMakeSlice, ln, model.NoOp), t)
			x.repeatInto(n, c, v)
			return c
		}
	}
	var es []treesitter.Node
	if hasArr {
		for i := range arr.NamedChildCount() {
			if c, ok := arr.NamedChild(i); ok && x.w.kind(c) != "attribute_item" {
				es = append(es, c)
			}
		}
	}
	vals := make([]model.ValIx, len(es))
	et := elemWant
	for i, c := range es {
		vals[i] = x.exprWant(c, et)
		if et == nil {
			et = x.typeOf(vals[i])
		}
	}
	t := vecOf(et)
	v := x.typedV(x.b.Ops().ConstructCollection(x.head(n, t), model.CollectionSliceLiteral, model.NoOp, model.NoOp), t)
	for i, c := range es {
		if vals[i] != model.NoOp {
			x.b.Ops().ElemWrite(x.stmt(c, syn), model.StoreIndex, v, x.indexLit(c, i), vals[i])
		}
	}
	return v
}

// matchesMacro is matches!(e, pat [if guard]): e matched against the pattern (and the guard), true or false.
func (x *bx) matchesMacro(n treesitter.Node, s, e int) model.ValIx {
	comma := topLevel(x.fc.src, s, e, ",")
	if comma < 0 {
		return x.opaque(n, model.ReasonTypeCheckError, rMacroCall)
	}
	pe := e
	guard := topLevel(x.fc.src, comma+1, e, " if ")
	if guard >= 0 {
		pe = guard
	}
	args, ok := x.macroArgs(s, comma)
	if !ok || len(args) != 1 {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	ls, ok := x.reparse(comma+1, pe, "let ", ";}")
	if !ok || x.w.kind(ls) != "let_declaration" {
		return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
	}
	pat := x.must(ls, "pattern")
	var g treesitter.Node
	if guard >= 0 {
		gs, ok := x.macroArgs(guard+len(" if "), e)
		if !ok || len(gs) != 1 {
			return x.opaque(n, model.ReasonUnexpandedMacro, rMacroCall)
		}
		g = gs[0]
	}
	bt := basicT(model.BasicBool, 0)
	x.noMove++
	v := x.expr(args[0])
	x.noMove--
	fail := x.b.Block()
	x.openScope(n)
	x.matchPat(pat, v, x.typeOf(v), fail)
	if guard >= 0 {
		x.test(g, x.exprWant(g, bt), fail)
	}
	j := newJoin(bt)
	tv := x.boolLit(n, true)
	x.closeScope()
	x.arrive(j, n, tv)
	x.start(fail)
	x.arrive(j, n, x.boolLit(n, false))
	return x.land(j, n)
}

// boolLit is a bool literal anchored at n.
func (x *bx) boolLit(n treesitter.Node, v bool) model.ValIx {
	bt := basicT(model.BasicBool, 0)
	bits, text := uint64(0), "false"
	if v {
		bits, text = 1, "true"
	}
	return x.typedV(x.b.Ops().Literal(x.head(n, bt), x.b.Lit(model.LitBool, bits, text), model.NoSym), bt)
}

// topLevel is the offset of sep in src[s:e] outside brackets, strings and chars; -1 when absent.
func topLevel(src []byte, s, e int, sep string) int {
	depth := 0
	for i := s; i < e; i++ {
		switch c := src[i]; c {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
		case '"':
			for i++; i < e && src[i] != '"'; i++ {
				if src[i] == '\\' {
					i++
				}
			}
		default:
			if depth == 0 && strings.HasPrefix(string(src[i:e]), sep) {
				return i
			}
		}
	}
	return -1
}

// dbgMacro is dbg!(e): e printed (std's io::_eprint), then its value.
func (x *bx) dbgMacro(n treesitter.Node, args []treesitter.Node) model.ValIx {
	if len(args) != 1 {
		return x.opaque(n, model.ReasonNotBuilt, rMacroCall) // dbg!() and dbg!(a, b): a unit or a tuple of the values
	}
	v := x.expr(args[0])
	callee, p := x.stdCallee("io::_eprint")
	f := x.b.Ops().FuncRef(x.headP(n, nil, p), model.FuncRefFunction, x.b.Sym(callee), model.NoOp)
	x.b.Ops().Call(x.headP(n, tupleT(), p), model.CallPlain, f, model.NoOp, v)
	return v
}

// addrOfMacro is addr_of!(place) / addr_of_mut!(place): the place's address as a raw pointer.
func (x *bx) addrOfMacro(n treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	if len(args) != 1 {
		return x.opaque(n, model.ReasonTypeCheckError, rMacroCall)
	}
	v := x.addrOf(x.placeOf(args[0]))
	t := x.typeOf(v)
	if t != nil {
		c := *t
		c.raw, c.mut = true, name == "addr_of_mut"
		t = &c
	}
	return x.typedV(v, t)
}

// constMacro is a macro whose value the compiler computes: line!() and column!() (the invocation's position) and
// concat! of literals are literals; env!, option_env! (the build's environment), file!, module_path!, stringify!,
// include_str!, include_bytes! (not read in this stage) and concat! of anything else are opaque values.
func (x *bx) constMacro(n treesitter.Node, name string, args []treesitter.Node) model.ValIx {
	switch name {
	case "line", "column":
		line := 1 + strings.Count(string(x.fc.src[:n.Start()]), "\n")
		v := int64(line)
		if name == "column" {
			v = int64(1 + utf8.RuneCount(x.fc.src[strings.LastIndex(string(x.fc.src[:n.Start()]), "\n")+1:n.Start()]))
		}
		t := basicT(model.BasicUint, 32)
		return x.typedV(x.b.Ops().Literal(x.head(n, t), x.b.Lit(model.LitInt, uint64(v), strconv.FormatInt(v, 10)), model.NoSym), t)
	case "concat":
		if s, ok := x.concatLits(args); ok {
			return x.strLit(n, s)
		}
		return x.opaque(n, model.ReasonNotBuilt, rMacroCall)
	case "env", "option_env", "cfg": // cfg!: true when the build's configuration satisfies the predicate
		return x.opaque(n, model.ReasonBuildModeDependent, rMacroCall)
	}
	return x.opaque(n, model.ReasonNotBuilt, rMacroCall)
}

// concatLits is the text concat! makes of literal arguments (strings without escapes, integers, bools); false
// for any other argument.
func (x *bx) concatLits(args []treesitter.Node) (string, bool) {
	var b strings.Builder
	for _, a := range args {
		t := x.w.text(a)
		switch x.w.kind(a) {
		case "string_literal":
			if strings.Contains(t, `\`) {
				return "", false
			}
			b.WriteString(strings.TrimSuffix(strings.TrimPrefix(t, `"`), `"`))
		case "integer_literal", "boolean_literal":
			b.WriteString(t)
		default:
			return "", false
		}
	}
	return b.String(), true
}

// repeatInto stores v into every slot of the fresh collection c ([x; n], vec![x; n]): one write at an index the
// model cannot name (every index), an opaque value.
func (x *bx) repeatInto(n treesitter.Node, c, v model.ValIx) {
	if v == model.NoOp {
		return
	}
	every := x.opaque(n, model.ReasonNotBuilt, x.rowOfNode(n))
	x.b.Ops().ElemWrite(x.stmt(n, syn), model.StoreIndex, c, every, v)
}
