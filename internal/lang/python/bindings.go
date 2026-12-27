package python

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Bindings. A name of a scope (a module's, a class body's, a function's) is bound by every statement or expression
// of that scope that stores it: a def or class statement, an assignment or augmented assignment target, a for or
// comprehension... target, a with or except as-name, an import, a del, a walrus, a match capture; and, for a
// module's names, a function's global statement and store. A def or class statement is the whole binding of its
// name only when nothing else binds it: otherwise which value a use sees depends on what ran last, and the name is
// dynamic (its calls are open, never the def's).

// bindingCounts counts the bindings of each name among stmts (one scope's statements: not entering the bodies of
// nested defs, classes, lambdas and comprehensions, whose names are their own; a walrus inside a comprehension binds
// the enclosing scope's name), and reports whether the statements star-import (from m import *: any name).
func bindingCounts(stmts []*Node) (counts map[string]int, star []*Node) {
	counts = map[string]int{}
	var visit func(n *Node, inComp bool)
	visit = func(n *Node, inComp bool) {
		switch n.C {
		case "FunctionDef", "AsyncFunctionDef", "ClassDef":
			if !inComp {
				counts[n.Str("name")]++
			}
			return
		case "Lambda":
			return
		case "ListComp", "SetComp", "DictComp", "GeneratorExp":
			for _, c := range n.Children() {
				visit(c, true)
			}
			return
		case "NamedExpr":
			if t := n.Node("target"); t != nil && t.C == "Name" {
				counts[t.Str("id")]++
			}
		}
		if !inComp {
			switch n.C {
			case "Name":
				if ctx := n.Node("ctx"); ctx != nil && (ctx.C == "Store" || ctx.C == "Del") {
					counts[n.Str("id")]++
				}
			case "Import", "ImportFrom":
				for _, a := range n.List("names") {
					name, as := a.Str("name"), a.Str("asname")
					switch {
					case name == "*":
						star = append(star, n)
					case as != "":
						counts[as]++
					case n.C == "Import":
						first := name
						for i := range name {
							if name[i] == '.' {
								first = name[:i]
								break
							}
						}
						counts[first]++
					default:
						counts[name]++
					}
				}
			case "ExceptHandler":
				if name := n.Str("name"); name != "" {
					counts[name]++
				}
			case "MatchAs", "MatchStar":
				if name := n.Str("name"); name != "" {
					counts[name]++
				}
			case "MatchMapping":
				if rest := n.Str("rest"); rest != "" {
					counts[rest]++
				}
			}
		}
		for _, c := range n.Children() {
			visit(c, inComp)
		}
	}
	for _, s := range stmts {
		visit(s, false)
	}
	return counts, star
}

// globalWrites counts, per name, the functions (anywhere in the module, nested ones too) that declare it global and
// store it: each is one more binding of the module's name.
func globalWrites(d *doc) map[string]int {
	out := map[string]int{}
	if !d.holds(`"declared_global"`) {
		return out // no scope of the module has the flag: nothing to find, and no node need be read for it
	}
	walk(d.Module, func(n *Node) {
		switch n.C {
		case "FunctionDef", "AsyncFunctionDef", "Lambda":
			for name, flags := range n.Scope {
				if has(flags, "declared_global") && has(flags, "assigned") {
					out[name]++
				}
			}
		}
	})
	return out
}

// moduleAssignment is what a module's top-level assignments state of one of its variables: where the first one
// binds it (its declaration's site), the literal value it is bound to when that assignment is its only binding
// anywhere (module level or a function's global store), and whether an annotation declares it Final (PEP 591: not
// to be reassigned).
type moduleAssignment struct {
	site  ctree.Site
	value *ctree.Expr
	final bool
}

// moduleAssignments are the module's variables bound by a plain top-level assignment (one Name target) or an
// annotated one, each with its first such assignment's facts.
func moduleAssignments(m *module) map[string]moduleAssignment {
	body := m.doc.Module.List("body")
	count, _ := bindingCounts(body)
	for name, n := range globalWrites(m.doc) {
		count[name] += n
	}
	out := map[string]moduleAssignment{}
	for _, s := range body {
		var target, value *Node
		final := false
		switch s.C {
		case "Assign":
			if ts := s.List("targets"); len(ts) == 1 {
				target, value = ts[0], s.Node("value")
			}
		case "AnnAssign":
			target, value, final = s.Node("target"), s.Node("value"), isFinal(s.Node("annotation"))
		}
		if target == nil || target.C != "Name" {
			continue
		}
		name := target.Str("id")
		if _, seen := out[name]; seen {
			continue
		}
		a := moduleAssignment{site: site(target), final: final}
		if count[name] == 1 && value != nil {
			a.value = literalValue(value)
		}
		out[name] = a
	}
	return out
}

// literalValue is the literal expression n states: a Constant, or a negated int or float Constant; nil for any other.
func literalValue(n *Node) *ctree.Expr {
	if n.C == "Constant" {
		return literalOf(n)
	}
	if n.C != "UnaryOp" || n.Node("op") == nil || n.Node("op").C != "USub" {
		return nil
	}
	c := n.Node("operand")
	if c == nil || c.C != "Constant" {
		return nil
	}
	e := literalOf(c)
	switch {
	case e == nil:
		return nil
	case e.Lit == model.LitInt:
		v := -int64(e.Bits)
		e.Bits, e.Text = uint64(v), strconv.FormatInt(v, 10)
	case e.Lit == model.LitFloat:
		e.Text = "-" + e.Text
	default:
		return nil // -True and -"s" are no literal
	}
	e.Site = site(n)
	return e
}

// isFinal reports whether annotation a is typing's Final (Final, Final[T], typing.Final, typing.Final[T]).
func isFinal(a *Node) bool {
	if a == nil {
		return false
	}
	if a.C == "Subscript" {
		a = a.Node("value")
	}
	switch {
	case a == nil:
		return false
	case a.C == "Name":
		return a.Str("id") == "Final"
	case a.C == "Attribute":
		v := a.Node("value")
		return a.Str("attr") == "Final" && v != nil && v.C == "Name" && v.Str("id") == "typing"
	}
	return false
}

// scopeWalk visits stmts and every node below them that belongs to the same scope: not the bodies of nested defs,
// classes, lambdas and comprehensions.
func scopeWalk(stmts []*Node, f func(*Node)) {
	var visit func(n *Node)
	visit = func(n *Node) {
		f(n)
		switch n.C {
		case "FunctionDef", "AsyncFunctionDef", "ClassDef", "Lambda", "ListComp", "SetComp", "DictComp", "GeneratorExp":
			return
		}
		for _, c := range n.Children() {
			visit(c)
		}
	}
	for _, s := range stmts {
		visit(s)
	}
}

// walrusInComprehension are the names an assignment expression inside a comprehension binds in the scope whose
// own code nodes is (PEP 572: the target is a variable of the scope containing the outermost comprehension, never
// of the comprehension): not entering the nested defs, classes and lambdas, whose names are their own.
func walrusInComprehension(nodes []*Node) map[string]bool {
	out := map[string]bool{}
	var visit func(n *Node, inComp bool)
	visit = func(n *Node, inComp bool) {
		switch n.C {
		case "FunctionDef", "AsyncFunctionDef", "ClassDef", "Lambda":
			return
		case "ListComp", "SetComp", "DictComp", "GeneratorExp":
			inComp = true
		case "NamedExpr":
			if t := n.Node("target"); inComp && t != nil && t.C == "Name" {
				out[t.Str("id")] = true
			}
		}
		for _, c := range n.Children() {
			visit(c, inComp)
		}
	}
	for _, n := range nodes {
		visit(n, false)
	}
	return out
}
