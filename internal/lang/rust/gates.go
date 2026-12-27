package rust

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// macroCond is an attribute macro that decides whether its item exists, kept whole: the atom
// attr_macro="<path and arguments as written>". Which alternative the expansion keeps is open: the index does not
// see the expansion, so the atom holds for no target.
func macroCond(text string) *cond {
	return &cond{op: model.CondAtom, atom: "attr_macro=" + strconv.Quote(text)}
}

// markGates records the attribute macros that gate an item of scope (a file, an inline module's body, a trait's or
// impl's body): two items of the scope share a name in one namespace and an attribute macro stands on at least one
// of them (rustversion's `#[rustversion::nightly] fn f` beside `#[rustversion::not(nightly)] fn f`). Rust accepts
// such a pair only because the macros' expansion removes all but one, so each of those macros is its item's presence
// condition (attrEffect). An attribute macro on an item no sibling shares a name with is never a gate: its item
// stays unconditional.
func (w *walker) markGates(scope treesitter.Node) {
	type entry struct{ macros []treesitter.Node }
	groups := map[[2]string][]entry{}
	var order [][2]string
	var attrs []treesitter.Node
	for i := range scope.NamedChildCount() {
		c, ok := scope.NamedChild(i)
		if !ok {
			continue
		}
		if w.kind(c) == "attribute_item" {
			attrs = append(attrs, c)
			continue
		}
		if c.IsError() || c.IsMissing() {
			attrs = nil
			continue
		}
		ns := itemNamespace(w.kind(c))
		nm, named := c.Field(w.f.name)
		if ns == "" || !named {
			attrs = nil
			continue
		}
		var e entry
		for _, it := range attrs {
			if _, name, _ := w.attribute(it); attrRow(name) == rAttrMacro {
				e.macros = append(e.macros, it)
			}
		}
		attrs = nil
		k := [2]string{ns, w.text(nm)}
		if _, seen := groups[k]; !seen {
			order = append(order, k)
		}
		groups[k] = append(groups[k], e)
	}
	for _, k := range order {
		g := groups[k]
		if len(g) < 2 {
			continue
		}
		for _, e := range g {
			for _, it := range e.macros {
				if w.gates == nil {
					w.gates = map[uint32]bool{}
				}
				w.gates[it.Start()] = true
			}
		}
	}
}

// itemNamespace is the namespace an item kind's name is declared in (Reference, "Names: Namespaces"): "t" types and
// modules, "v" values, "m" macros; "" for an item that declares no name of its own.
func itemNamespace(kind string) string {
	switch kind {
	case "struct_item", "enum_item", "union_item", "trait_item", "type_item", "mod_item", "associated_type":
		return "t"
	case "function_item", "function_signature_item", "const_item", "static_item":
		return "v"
	case "macro_definition":
		return "m"
	}
	return ""
}
