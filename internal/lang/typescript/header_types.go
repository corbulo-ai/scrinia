package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// typeUse is what the signature of one top-level declaration names in its types, outside every body: the types a module that
// uses the declaration reads to know what a value of it has (declarers). A name is as written, a dotted one (ns.Type) whole.
type typeUse struct {
	// Of is the declared name ("default" for an anonymous export default); of a declaration in a declare global block, the name
	// after globalUse.
	Of    string
	Names []string
}

// globalUse is before the name of a declaration of a declare global block in typeUse.Of: it is no name of the module.
const globalUse = "global."

// typeUses records what the top-level declarations name in their types.
func (w *walker) typeUses() {
	root := w.t.Root()
	for _, n := range w.named(root) {
		dflt := false
		if w.kind(n) == "export_statement" {
			dflt = w.hasToken(n, "default")
			d, ok := n.Field(w.f.declaration)
			if !ok {
				if d, ok = n.Field(w.f.value); !ok {
					continue
				}
			}
			n = d
		}
		for w.kind(n) == "ambient_declaration" {
			ch := w.named(n)
			if len(ch) == 0 {
				break
			}
			n = ch[0]
		}
		switch w.kind(n) {
		case "lexical_declaration", "variable_declaration":
			for _, d := range w.named(n) {
				if nm, ok := d.Field(w.f.name); ok && w.kind(d) == "variable_declarator" {
					for _, id := range w.patternNames(nm) {
						w.typeUse(w.text(id), d)
					}
				}
			}
			continue
		case "import_statement", "expression_statement":
			continue
		}
		if nm, ok := n.Field(w.f.name); ok {
			w.typeUse(w.name(nm), n)
		} else if dflt {
			w.typeUse("default", n)
		}
	}
}

// globalTypeUse records what declaration n of a declare global block names in its types.
func (w *walker) globalTypeUse(n treesitter.Node) {
	switch w.kind(n) {
	case "lexical_declaration", "variable_declaration":
		for _, d := range w.named(n) {
			if nm, ok := d.Field(w.f.name); ok && w.kind(d) == "variable_declarator" {
				w.typeUse(globalUse+w.text(nm), d)
			}
		}
		return
	}
	if nm, ok := n.Field(w.f.name); ok {
		w.typeUse(globalUse+w.name(nm), n)
	}
}

// typeUse records the names the types of declaration d, of the name of, are written with.
func (w *walker) typeUse(of string, d treesitter.Node) {
	u := typeUse{Of: of}
	seen := map[string]bool{strings.TrimPrefix(of, globalUse): true}
	add := func(n treesitter.Node) {
		if t := w.text(n); !seen[t] {
			seen[t] = true
			u.Names = append(u.Names, t)
		}
	}
	c := w.t.Walk(d) // one pass: a declaration may be a table of a hundred thousand rows
	defer c.Close()
	var above []string // the kinds of the nodes around the cursor's
	for {
		n := c.Node()
		k := w.kind(n)
		in := ""
		if len(above) > 0 {
			in = above[len(above)-1]
		}
		descend := true
		switch {
		case k == "statement_block":
			descend = false // a body: what it does is no part of the signature
		case k == "type_identifier" || k == "nested_type_identifier",
			(k == "identifier" || k == "member_expression") && (in == "type_query" || in == "class_heritage" || in == "extends_clause"):
			add(n) // a type; typeof value; class A extends B
			descend = false
		}
		if descend && c.FirstChild() {
			above = append(above, k)
			continue
		}
		for !c.NextSibling() {
			if len(above) == 0 || !c.Parent() {
				above = nil
				break
			}
			above = above[:len(above)-1]
		}
		if len(above) == 0 {
			break
		}
	}
	w.madeNames(d, add, 0)
	if len(u.Names) > 0 {
		w.h.Types = append(w.h.Types, u)
	}
}

// madeNames adds the names by which expression or declaration n states its type without writing it (madeType): the class of new C(), the function or the
// object that a call is on, a type that is claimed inside a function of no stated result.
func (w *walker) madeNames(n treesitter.Node, add func(treesitter.Node), depth int) {
	if depth > madeDepth {
		return
	}
	ch := w.named(n)
	switch k := w.kind(n); k {
	case "variable_declarator":
		if v, ok := n.Field(w.f.value); ok {
			w.madeNames(v, add, depth+1)
		}
	case "identifier":
		add(n)
	case "new_expression":
		if len(ch) > 0 && w.kind(ch[0]) == "identifier" {
			add(ch[0])
		}
	case "parenthesized_expression", "ternary_expression", "binary_expression", "satisfies_expression", "non_null_expression", "return_statement":
		for _, c := range ch {
			w.madeNames(c, add, depth+1)
		}
	case "as_expression":
		if len(ch) == 2 && (w.kind(ch[1]) == "type_identifier" || w.kind(ch[1]) == "nested_type_identifier") {
			add(ch[1])
		}
	case "call_expression":
		fn, ok := n.Field(w.f.function)
		if !ok {
			return
		}
		if w.kind(fn) == "member_expression" {
			if fn, ok = fn.Field(w.f.object); !ok {
				return
			}
		}
		w.madeNames(fn, add, depth+1)
	case "function_declaration", "function_expression", "arrow_function":
		for _, c := range ch {
			if w.kind(c) == "type_annotation" {
				return // its result is stated, which the signature's own names say
			}
		}
		b, ok := n.Field(w.f.body)
		if !ok {
			return
		}
		if w.kind(b) != "statement_block" {
			w.madeNames(b, add, depth+1)
			return
		}
		for _, st := range w.named(b) {
			switch w.kind(st) {
			case "return_statement":
				w.madeNames(st, add, depth+1)
			case "lexical_declaration":
				for _, d := range w.named(st) {
					w.madeNames(d, add, depth+1)
				}
			}
		}
	}
}
