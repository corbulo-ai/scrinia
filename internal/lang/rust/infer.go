package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Local type inference inside one function.
//
// A `let` binding without a complete type (no annotation or one with `_`, and a value whose type the translation
// does not establish: `Vec::new()`, an unsuffixed literal, `iter.collect()`) is an inference variable. Translating
// the body records what the function's own facts say of it:
//   - an exact expectation: the binding used whole as a call's argument (the parameter's type), returned (the
//     declared result), assigned to a typed place or given to an annotated let; only a type no coercion can reach
//     (no reference, pointer, dyn, slice or function type in it) is taken, so the value's type is that type;
//   - a method call on it whose parameters bind the receiver impl's parameters from typed arguments
//     (`v.push(x)` with x: u32 makes v a Vec<u32>);
//   - for a binding of an array of unsuffixed literals (`[0; 8]`), the primitive type of a value assigned to an element
//     or of the slice a borrow of it is given for (meetElem);
//   - for a binding of an unsuffixed integer or float literal, the primitive type of the operator, compound
//     assignment or parameter it meets (Rust's built-in arithmetic and comparisons are homogeneous).
//
// A variable with exactly one solution, consistent with what was known, is solved: the body is translated again
// with the binding typed as if annotated, until no variable is newly solved. A literal binding no fact constrains
// takes the language's default (i32, f64) only when every mention of its name in its scope was a use the
// translation explained (a cast operand, a format argument, a comparison with another literal); any other use (a
// macro's tokens, a call whose parameter is unknown) leaves it open. Nothing else is guessed: two different
// solutions, or none, leave the binding's type open (MissingType where it is needed).
type inference struct {
	vars   map[localKey]*inferVar
	expect map[span]*rt // exact expectation sites: the expression's span and the type it must have
	hints  map[span]*rt // types solved by an earlier translation, by the binding's identifier span
}

type localKey struct {
	b  *translate.Body
	ix model.LocalIx
}

// inferVar is one binding whose type is being inferred.
type inferVar struct {
	at    span // the binding's identifier
	name  string
	base  *rt             // what the translation established (nil: nothing)
	lit   model.BasicKind // BasicInt or BasicFloat for a binding of an unsuffixed literal; BasicInvalid otherwise
	elem  model.BasicKind // the class of the unsuffixed literals an array literal's elements are; BasicInvalid otherwise
	scope treesitter.Node // the callable holding the binding: its mentions are counted there
	from  uint32          // the binding statement's end: mentions are counted after it
	sols  []*rt
	uses  map[span]bool // each use's syntax, and whether a context explained it
}

func newInference(hints map[span]*rt) *inference {
	return &inference{vars: map[localKey]*inferVar{}, expect: map[span]*rt{}, hints: hints}
}

// hint is the solved type of the binding at id, if an earlier translation solved it.
func (x *bx) hint(id treesitter.Node) *rt {
	if x.inf == nil {
		return nil
	}
	return x.inf.hints[span{id.Start(), id.End()}]
}

// bindingIdent is the identifier a let pattern binds when it is one name (`x`, `mut x`).
func (x *bx) bindingIdent(pat treesitter.Node) (treesitter.Node, bool) {
	switch x.w.kind(pat) {
	case "identifier":
		return pat, true
	case "mut_pattern":
		for i := range pat.NamedChildCount() {
			if c, ok := pat.NamedChild(i); ok && x.w.kind(c) == "identifier" {
				return c, true
			}
		}
	}
	return treesitter.Node{}, false
}

// track makes the binding id of the let statement n an inference variable when its type t is incomplete.
func (x *bx) track(n, id, val treesitter.Node, t *rt) {
	if x.inf == nil || complete(t) {
		return
	}
	l, ok := x.lookupLocal(x.hyg(x.w.text(id), id))
	if !ok {
		return
	}
	tk := x.tasks[x.task]
	scope, ok := x.node(tk.start, tk.end) // the callable: mentions past the binding's scope only over-count
	if !ok {
		return
	}
	v := &inferVar{at: span{id.Start(), id.End()}, name: x.w.text(id), base: t, scope: scope, from: n.End(), uses: map[span]bool{}}
	if t == nil {
		v.lit = x.literalClass(val)
	} else if t.kind == model.TypeArray {
		v.elem = x.elementClass(val)
	}
	x.inf.vars[localKey{x.b, l.ix}] = v
}

// literalClass is the class of an unsuffixed numeric literal (through parentheses and negation).
func (x *bx) literalClass(n treesitter.Node) model.BasicKind {
	switch x.w.kind(n) {
	case "parenthesized_expression":
		if c, ok := n.NamedChild(0); ok {
			return x.literalClass(c)
		}
	case "unary_expression":
		if x.hasToken(n, "-") {
			if c, ok := n.NamedChild(0); ok {
				return x.literalClass(c)
			}
		}
	case "integer_literal":
		if suffixType(x.w.text(n)) == nil {
			return model.BasicInt
		}
	case "float_literal":
		if suffixType(x.w.text(n)) == nil {
			return model.BasicFloat
		}
	}
	return model.BasicInvalid
}

// elementClass is the class of the unsuffixed numeric literals the array literal n repeats or lists.
func (x *bx) elementClass(n treesitter.Node) model.BasicKind {
	if x.w.kind(n) != "array_expression" {
		return model.BasicInvalid
	}
	if e, ok := n.NamedChild(0); ok {
		return x.literalClass(e)
	}
	return model.BasicInvalid
}

// meetElem records that the elements of the array n names have type t: an element is assigned a t, or a borrow of the
// array or of a range of it is given where a slice or array of t is expected.
func (x *bx) meetElem(n treesitter.Node, t *rt) {
	if x.inf == nil || x.w.kind(n) != "identifier" {
		return
	}
	l, ok := x.lookupLocal(x.hyg(x.w.text(n), n))
	if !ok {
		return
	}
	v := x.varOf(l)
	if v == nil || v.elem == model.BasicInvalid || !literalFits(v.elem, t) {
		return
	}
	a := *v.base
	a.elem = t
	v.sols = append(v.sols, &a)
}

// varOf is the inference variable a local of this body is (a closure's capture is its parent's variable).
func (x *bx) varOf(l local) *inferVar {
	if x.inf == nil {
		return nil
	}
	return x.inf.vars[localKey{x.b, l.ix}]
}

// expectAt records that the expression n must have type t (an argument, a returned value, an assignment).
func (x *bx) expectAt(n treesitter.Node, t *rt) {
	if x.inf == nil || t == nil {
		return
	}
	for x.w.kind(n) == "parenthesized_expression" {
		c, ok := n.NamedChild(0)
		if !ok {
			return
		}
		n = c
	}
	x.inf.expect[span{n.Start(), n.End()}] = t
}

// used records a use of local l at n whose context fixes want (nil: none known): a constraint when the context is
// an exact expectation of a type no coercion reaches, or, for a literal binding, the primitive type it meets.
func (x *bx) used(l local, n treesitter.Node, want *rt) {
	v := x.varOf(l)
	if v == nil {
		return
	}
	at := span{n.Start(), n.End()}
	if _, seen := v.uses[at]; !seen {
		v.uses[at] = false
	}
	if t, ok := x.inf.expect[at]; ok && exactTarget(t) {
		v.sols = append(v.sols, t)
		v.uses[at] = true
		return
	}
	if v.lit != model.BasicInvalid && literalFits(v.lit, want) {
		v.sols = append(v.sols, want)
		v.uses[at] = true
	}
}

// explain records that the use of local l at n is in a context that does not constrain its type (a cast operand, a
// format argument), or constrains it to t (non-nil).
func (x *bx) explain(l local, n treesitter.Node, t *rt) {
	v := x.varOf(l)
	if v == nil {
		return
	}
	v.uses[span{n.Start(), n.End()}] = true
	if t != nil {
		v.sols = append(v.sols, t)
	}
}

// explainNode explains the use at n when n names an inference variable (a local path).
func (x *bx) explainNode(n treesitter.Node, t *rt) {
	for x.w.kind(n) == "parenthesized_expression" {
		c, ok := n.NamedChild(0)
		if !ok {
			return
		}
		n = c
	}
	if k := x.w.kind(n); k != "identifier" {
		return
	}
	if l, ok := x.lookupLocal(x.hyg(x.w.text(n), n)); ok && x.varOf(l) != nil {
		x.explain(l, n, t)
	}
}

// literalFits reports that a literal binding of class lit may take the primitive type t.
func literalFits(lit model.BasicKind, t *rt) bool {
	if t == nil || t.kind != model.TypeBasic || t.prim == "char" {
		return false
	}
	if lit == model.BasicInt {
		return t.basic == model.BasicInt || t.basic == model.BasicUint
	}
	return t.basic == model.BasicFloat
}

// solveReceiver records the receiver type a method call fixes: the receiver is local l (taken by the lookup
// without deref steps), the method's receiver pattern recv over the impl's parameters vars, its parameters
// params, and args the arguments' types. Each typed argument binds the parameters its parameter's type names; the
// receiver pattern with its parameters bound fills the local's unknown parts.
func (x *bx) solveReceiver(l local, h hit, args []*rt) {
	v := x.varOf(l)
	if v == nil || h.sig == nil || h.recvPat == nil || len(h.steps) > 0 {
		return
	}
	b := newBinding(h.vars)
	for k, t := range h.bind {
		if complete(t) {
			b.set[k] = t
		}
	}
	for i, p := range h.sig.params {
		if i >= len(args) || !complete(args[i]) {
			continue
		}
		nb := newBinding(h.vars)
		for k, t := range b.set {
			nb.set[k] = t
		}
		if nb.unify(p, args[i]) && !nb.unknown {
			b = nb
		}
	}
	pat := b.subst(h.recvPat)
	if h.autoref > 0 && pat.kind == model.TypePointer {
		pat = pat.elem
	}
	if t, ok := fill(v.base, pat); ok && complete(t) && !names(t, h.vars) {
		v.sols = append(v.sols, t)
	}
}

// solve is the bindings this translation solved that no earlier one had: one distinct solution consistent with
// what was known, or a literal binding's default when every mention of it was explained.
func (x *bx) solve() map[span]*rt {
	out := map[span]*rt{}
	for _, v := range x.inf.vars {
		if _, done := x.inf.hints[v.at]; done {
			continue
		}
		var sol *rt
		agree := true
		for _, s := range v.sols {
			t, ok := fill(v.base, s)
			if !ok || !complete(t) {
				agree = false
				break
			}
			if sol != nil && !equalType(sol, t) {
				agree = false
				break
			}
			sol = t
		}
		if !agree {
			continue
		}
		if sol == nil && v.lit != model.BasicInvalid && allExplained(v.uses) && x.mentions(v.scope, v.name, v.from) <= len(v.uses) {
			if v.lit == model.BasicInt {
				sol = &rt{kind: model.TypeBasic, basic: model.BasicInt, bits: 32, prim: "i32"}
			} else {
				sol = &rt{kind: model.TypeBasic, basic: model.BasicFloat, bits: 64, prim: "f64"}
			}
		}
		if sol != nil {
			out[v.at] = sol
		}
	}
	return out
}

// mentions counts the identifier tokens spelling name in n after offset from (token trees included: a macro's
// arguments mention the binding though no translated use does).
func (x *bx) mentions(n treesitter.Node, name string, from uint32) int {
	if n.End() <= from {
		return 0
	}
	c := 0
	if n.Start() >= from && x.w.kind(n) == "identifier" && x.w.text(n) == name {
		c++
	}
	for i := range n.ChildCount() {
		if ch, ok := n.Child(i); ok {
			c += x.mentions(ch, name, from)
		}
	}
	return c
}

// translateInferred translates a body, then again with the bindings it solved typed, until a translation solves
// no binding the one before did not.
func translateInferred(newX func() *bx) (*model.Body, error) {
	hints := map[span]*rt{}
	for {
		x := newX()
		x.inf = newInference(hints)
		body, err := x.translate()
		if err != nil {
			return nil, err
		}
		solved := x.solve()
		if len(solved) == 0 {
			return body, nil
		}
		for k, t := range solved {
			hints[k] = t
		}
	}
}

// meet explains a literal binding's use as one operand of a built-in operator whose other operand is other (of
// type ot): the binding takes ot when it is a primitive of its class; beside a literal of its own (a fresh
// unconstrained value) a comparison or compound assignment leaves it unconstrained (cmp: the result is not the
// operand's type). Any other pairing explains nothing.
func (x *bx) meet(n, other treesitter.Node, ot *rt, cmp bool) {
	for x.w.kind(n) == "parenthesized_expression" {
		c, ok := n.NamedChild(0)
		if !ok {
			return
		}
		n = c
	}
	if x.inf == nil || x.w.kind(n) != "identifier" {
		return
	}
	l, ok := x.lookupLocal(x.hyg(x.w.text(n), n))
	if !ok {
		return
	}
	v := x.varOf(l)
	if v == nil || v.lit == model.BasicInvalid {
		return
	}
	switch {
	case literalFits(v.lit, ot):
		x.explain(l, n, ot)
	case cmp && x.literalClass(other) == v.lit:
		x.explain(l, n, nil)
	}
}

// allExplained reports every use explained.
func allExplained(uses map[span]bool) bool {
	for _, ok := range uses {
		if !ok {
			return false
		}
	}
	return true
}
