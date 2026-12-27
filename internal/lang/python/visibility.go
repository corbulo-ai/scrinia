package python

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// What Python states of a declaration's visibility is its name: a leading underscore marks a name as not public (the
// convention the language's own tools follow: `from m import *` skips such a name unless the module's __all__ lists
// it), and __all__, where a module writes it as a literal list or tuple of strings, lists exactly the names the
// module exports. The language enforces neither, so what is stored is what the source writes: a declaration is
// Public when every link of its qualified chain is public (each segment of its module's dotted name, its class, its
// own name) and Private otherwise. Nothing is stored about a published API beyond that.

// publicName reports a name that does not start with an underscore. A dunder name (__init__, __call__) is the
// language's own protocol and public; __x (mangled) and _x are not.
func publicName(s string) bool {
	if !strings.HasPrefix(s, "_") {
		return true
	}
	return len(s) > 4 && strings.HasPrefix(s, "__") && strings.HasSuffix(s, "__")
}

// exportList is the module's __all__ when it states one.
type exportList struct {
	read  bool
	names map[string]bool // nil: the module states no __all__ as a literal
}

// exported reports whether module m names `name` in its literal __all__, and whether m states one at all.
func (m *module) exported(name string) (listed, stated bool) {
	if !m.exports.read {
		m.exports.read, m.exports.names = true, m.allNames()
	}
	if m.exports.names == nil {
		return false, false
	}
	return m.exports.names[name], true
}

// allNames is the names of the module's __all__: nil unless the module binds __all__ exactly once at its top level
// (an if or try block's statements included), to a literal list or tuple whose every element is a string constant,
// and never calls a method of it (__all__.extend) or augments it. Any other form leaves the module's exports to its
// names' underscores: the source states no list the index can read.
func (m *module) allNames() map[string]bool {
	if m.doc == nil || m.doc.Module == nil {
		return nil
	}
	isAll := func(n *Node) bool { return n != nil && n.C == "Name" && n.Str("id") == "__all__" }
	var names map[string]bool
	bindings, other := 0, false
	scopeWalk(m.doc.Module.List("body"), func(n *Node) {
		switch n.C {
		case "Assign":
			for _, t := range n.List("targets") {
				if isAll(t) {
					bindings++
					names = stringElements(n.Node("value"))
				} else if t.C == "Tuple" || t.C == "List" || t.C == "Starred" {
					scopeWalk([]*Node{t}, func(e *Node) { other = other || isAll(e) }) // __all__, x = …
				}
			}
		case "AnnAssign":
			if isAll(n.Node("target")) {
				bindings++
				names = stringElements(n.Node("value"))
			}
		case "AugAssign", "For", "AsyncFor", "With", "AsyncWith", "Delete", "NamedExpr":
			other = other || bindsAll(n, isAll)
		case "Attribute":
			other = other || isAll(n.Node("value")) // __all__.extend(…): the list changes after it is written
		case "Import", "ImportFrom":
			for _, a := range n.List("names") {
				other = other || a.Str("name") == "__all__" || a.Str("asname") == "__all__"
			}
		}
	})
	if bindings != 1 || other {
		return nil
	}
	return names
}

// bindsAll reports whether statement n (other than a plain assignment) binds or changes the name __all__.
func bindsAll(n *Node, isAll func(*Node) bool) bool {
	var targets []*Node
	switch n.C {
	case "AugAssign", "NamedExpr":
		targets = []*Node{n.Node("target")}
	case "For", "AsyncFor":
		targets = []*Node{n.Node("target")}
	case "With", "AsyncWith":
		for _, it := range n.List("items") {
			targets = append(targets, it.Node("optional_vars"))
		}
	case "Delete":
		targets = n.List("targets")
	}
	found := false
	for _, t := range targets {
		if t != nil {
			scopeWalk([]*Node{t}, func(e *Node) { found = found || isAll(e) })
		}
	}
	return found
}

// stringElements is the strings of expression v when it is a list or tuple of string constants (an empty one
// included), nil otherwise.
func stringElements(v *Node) map[string]bool {
	if v == nil || v.C != "List" && v.C != "Tuple" {
		return nil
	}
	out := map[string]bool{}
	for _, e := range v.List("elts") {
		if e.C != "Constant" || e.K != "str" {
			return nil
		}
		out[e.Value()] = true
	}
	return out
}

// visibility is the visibility of the declaration called name in module m: a member of class c, or (c nil) a name of
// the module's top level. Public when its module's path, its class and its own name are public, and where the
// module's __all__ is a literal list, a top-level name is public exactly when the list holds it.
func (m *module) visibility(c *class, name string) model.Visibility {
	for _, seg := range strings.Split(m.name, ".") {
		if !publicName(seg) {
			return model.VisibilityPrivate
		}
	}
	top := name
	if c != nil {
		top = c.node.Str("name")
	}
	if listed, stated := m.exported(top); stated {
		if !listed {
			return model.VisibilityPrivate
		}
	} else if !publicName(top) {
		return model.VisibilityPrivate
	}
	if c != nil && !publicName(name) {
		return model.VisibilityPrivate
	}
	return model.VisibilityPublic
}
