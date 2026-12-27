package solidity

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// creation is the contract `new C(…)` (with options or without) creates, when n is one.
func (x *bx) creation(n treesitter.Node) (typeRef, bool) {
	u := x.unwrap(n)
	if x.w.kind(u) != "call_expression" {
		return typeRef{}, false
	}
	fn, _ := u.Field(x.fl.function)
	fn = x.unwrap(fn)
	if x.w.kind(fn) == "struct_expression" {
		fn, _ = fn.Field(x.fl.typ)
		fn = x.unwrap(fn)
	}
	if x.w.kind(fn) != "new_expression" {
		return typeRef{}, false
	}
	tn, ok := fn.NamedChild(0)
	if !ok {
		return typeRef{}, false
	}
	te, err := x.w.typeOf(tn)
	if err != nil {
		return typeRef{}, false
	}
	t := x.p.stOf(te, x.f, x.tk.contract, "")
	if t.k != kUser || t.ref.kind != declContract {
		return typeRef{}, false
	}
	return t.ref, true
}

// madeHere reports a receiver expression whose value is provably the creation of this body (Solidity
// documentation, "Creating Contracts via new"): `new C(…)` itself, or a local declared with it as its initialiser,
// of type C, that the callable never assigns (a contract value is an address held by value: no reference to the
// local can change it). Then the instance's contract is exactly C.
func (x *bx) madeHere(recv treesitter.Node, t *st) bool {
	u := x.unwrap(recv)
	if ref, ok := x.creation(u); ok {
		return t != nil && t.k == kUser && t.ref == ref
	}
	if x.w.kind(u) != "identifier" {
		return false
	}
	for i := len(x.scopes) - 1; i >= 0; i-- {
		if l, ok := x.scopes[i][x.w.text(u)]; ok {
			return l.made
		}
	}
	return false // a parameter, a state variable, or a capture of the enclosing body
}

// madeLocal reports a local declaration whose initialiser val creates exactly its type t and whose name the
// callable never assigns.
func (x *bx) madeLocal(name string, t *st, val treesitter.Node) bool {
	ref, ok := x.creation(val)
	if !ok || t == nil || t.k != kUser || t.ref != ref {
		return false
	}
	return !x.assigns(name)
}

// assigns reports whether the callable that this body belongs to writes a variable named name anywhere: an
// assignment or compound assignment to it (alone or in a tuple), a delete of it, or any use of the name in inline
// assembly (which may assign it). Shadowing is not told apart: any such write of the name counts.
func (x *bx) assigns(name string) bool {
	root := x
	for root.parent != nil {
		root = root.parent
	}
	decl, ok := x.nodes[[2]uint32{root.tk.start, root.tk.end}]
	if !ok {
		return true
	}
	var writes func(n treesitter.Node) bool
	writes = func(n treesitter.Node) bool {
		u := x.unwrap(n)
		switch x.w.kind(u) {
		case "identifier":
			return x.w.text(u) == name
		case "tuple_expression":
			for _, s := range x.slots(u) {
				if s != nil && writes(*s) {
					return true
				}
			}
		}
		return false
	}
	var walk func(n treesitter.Node) bool
	walk = func(n treesitter.Node) bool {
		switch x.w.kind(n) {
		case "assignment_expression", "augmented_assignment_expression":
			if l, ok := n.Field(x.fl.left); ok && writes(l) {
				return true
			}
		case "unary_expression":
			if a, ok := n.Field(x.fl.argument); ok && strings.HasPrefix(strings.TrimSpace(x.w.text(n)), "delete") && writes(a) {
				return true
			}
		case "yul_identifier":
			if x.w.text(n) == name {
				return true
			}
		}
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok && walk(c) {
				return true
			}
		}
		return false
	}
	return walk(decl)
}

// getter is the getter of a public state variable or constant of a contract's linearisation (Solidity
// documentation, "Getter Functions"): its declaring contract, its name, its parameters (each mapping level's key, each
// array level's uint256 index) and results (the value, or a struct's members but arrays and mappings; a string or
// bytes in memory).
type getter struct {
	owner  ckey
	name   string
	ps, rs []*st
}

// getterOf finds the getter name of contract ref (the first of its linearisation declaring a public variable of it).
func (x *bx) getterOf(ref typeRef, name string) (getter, bool) {
	k := ckey{ref.file, ref.name}
	for _, c := range x.p.linearize(k).declaring(k) {
		cf := x.p.contractOf(c)
		if cf == nil {
			continue
		}
		for _, v := range cf.Vars {
			if v.Name != name || !v.Public {
				continue
			}
			g := getter{owner: c, name: name}
			t := x.p.stText(v.Type, c.file, c.name, "")
			for t != nil && (t.k == kMap || t.k == kArray) {
				if t.k == kMap {
					g.ps = append(g.ps, t.key.withLoc("memory"))
				} else {
					g.ps = append(g.ps, tUint256)
				}
				t = t.elem
			}
			if t != nil && t.k == kUser && t.ref.kind == declStruct {
				_, ms := x.p.fieldsOf(t)
				for _, m := range ms {
					if m.k != kMap && m.k != kArray {
						g.rs = append(g.rs, m.withLoc("memory"))
					}
				}
			} else {
				g.rs = []*st{t.withLoc("memory")}
			}
			return g, true
		}
	}
	return getter{}, false
}

// getterCall is c.v(…) of a public state variable's getter on a contract value: FuncRef.Method naming the getter (the
// implicit callable declared after the variable of its name: ordinal 1), its keys and indexes converted to the
// parameters' types; the symbol says it names that one declaration (SymOverload), so link never also matches the
// variable's field of the same name. On another contract's value the code at its address is outside code (Open
// OutsideCode); on this or a contract created here the getter is the variable's own (no function overrides a public
// state variable): Resolved.
func (x *bx) getterCall(n, callee treesitter.Node, recv model.ValIx, g getter, known bool) model.ValIx {
	opts := x.takeOptions()
	args := x.callArgs(n)
	if len(args) != len(g.ps) {
		x.fail("line %d: the getter %s takes %d arguments, called with %d", x.w.line(n.Start()), g.name, len(g.ps), len(args))
		return model.NoOp
	}
	ch := chosen{ps: g.ps, rs: g.rs, ok: true}
	for i, a := range args {
		ch.vals = append(ch.vals, x.exprWant(a.n, g.ps[i]))
	}
	prov := open(model.ReasonOutsideCode)
	if known {
		prov = resolved
	}
	nargs := len(ch.vals)
	ch.vals = append(ch.vals, optValues(opts)...)
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(g.owner.file), Recv: g.owner.name, Name: g.name, Ord: 1, Flags: model.SymOverload}
	x.ctxRow(n, rMemberCall)
	v := x.callTo(n, callee, ch, sym, model.FuncRefMethod, recv, prov, 0)
	x.withOptions(v, nargs, opts)
	return v
}
