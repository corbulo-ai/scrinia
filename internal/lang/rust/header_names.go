package rust

import (
	"regexp"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// itemKinds are the items that declare a name, by grammar kind.
var itemKinds = map[string]itemKind{"struct_item": itemStruct, "enum_item": itemEnum, "union_item": itemUnion,
	"trait_item": itemTrait, "type_item": itemAlias, "function_item": itemFn, "function_signature_item": itemFn, "const_item": itemConst,
	"static_item": itemStatic, "macro_definition": itemMacro}

// deriveName is the macro name a proc_macro_derive attribute gives: its first argument.
var deriveName = regexp.MustCompile(`^proc_macro_derive\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)`)

// named records the name an item declares (an impl declares none).
func (w *walker) named(n treesitter.Node, e effect, attrs []treesitter.Node, parent int32) {
	k, ok := itemKinds[w.kind(n)]
	if !ok {
		return
	}
	f := itemFact{Kind: k, Vis: w.visibility(n), Parent: parent, Cfg: e.cfg, Start: n.Start(), End: n.End(), Line: w.line(n.Start())}
	if nm, ok := n.Field(w.f.name); ok {
		f.Name = w.text(nm)
	}
	var macros []itemFact
	for _, a := range attrs {
		at, name, _ := w.attribute(a)
		switch name {
		case "macro_export":
			f.Export = true
		case "proc_macro", "proc_macro_attribute", "proc_macro_derive":
			// a proc-macro crate's function declares a macro of the crate root (Reference "Procedural Macros"):
			// a function-like or attribute macro of the function's name, a derive macro of the name it gives
			m := itemFact{Kind: itemMacro, Name: f.Name, Vis: visPub, Export: true, Parent: parent, Cfg: e.cfg, Start: n.Start(),
				End: n.End(), Line: w.line(n.Start())}
			if name == "proc_macro_derive" {
				sub := deriveName.FindStringSubmatch(w.text(at))
				if sub == nil {
					continue // a derive attribute naming no macro declares none
				}
				m.Name = sub[1]
			}
			macros = append(macros, m)
		}
	}
	if body, ok := n.Field(w.f.body); ok && k == itemEnum {
		for i := range body.NamedChildCount() {
			v, ok := body.NamedChild(i)
			if !ok || w.kind(v) != "enum_variant" {
				continue
			}
			if nm, ok := v.Field(w.f.name); ok {
				f.Variants = append(f.Variants, w.text(nm))
			}
		}
	}
	w.h.Items = append(append(w.h.Items, f), macros...)
}

// foreignItems records the functions and statics of an extern block, each with the block's condition and its own.
func (w *walker) foreignItems(body treesitter.Node, block effect, parent int32) {
	var attrs []treesitter.Node
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok {
			continue
		}
		var k itemKind
		switch w.kind(c) {
		case "attribute_item":
			attrs = append(attrs, c)
			continue
		case "function_signature_item":
			k = itemForeignFn
		case "static_item":
			k = itemForeignStatic
		default:
			x, ok := w.externTypeAt(body, i)
			if !ok {
				attrs = nil
				continue
			}
			if w.externRows == nil {
				w.externGaps, w.externRows = map[[2]uint32]bool{}, map[uint32]uint16{}
			}
			if x.errorForm {
				w.externGaps[[2]uint32{c.Start(), c.End()}], w.externRows[x.semi.Start()] = true, rExternType
			} else {
				w.externRows[c.Start()] = rExternAssoc
			}
			w.h.Items = append(w.h.Items, itemFact{Name: w.text(x.name), Kind: itemForeignType, Vis: w.visibility(c), Parent: parent,
				Cfg: and(block.cfg, w.attrEffect(attrs).cfg), Start: x.start, End: x.end, Line: w.line(x.start)})
			attrs = nil
			continue
		}
		f := itemFact{Kind: k, Vis: w.visibility(c), Parent: parent, Cfg: and(block.cfg, w.attrEffect(attrs).cfg),
			Start: c.Start(), End: c.End(), Line: w.line(c.Start())}
		if nm, ok := c.Field(w.f.name); ok {
			f.Name = w.text(nm)
		}
		w.h.Items = append(w.h.Items, f)
		attrs = nil
	}
}

// externType is an extern type of an extern block (`[vis] type X;`; Reference "External blocks", the extern_types
// feature, which wasm_bindgen's extern blocks use): its name, its span, and in the grammar's ERROR form its `;`.
type externType struct {
	name       treesitter.Node
	semi       treesitter.Node // the ERROR form: the `;` after the ERROR node
	errorForm  bool            // the grammar's ERROR form (else its associated_type form)
	start, end uint32
}

// externTypeAt reads the extern type that is the i-th named child of an extern block's body, if it is one. The
// grammar parses `type X;` as an associated_type holding only its name, and `vis type X;` as an ERROR node holding
// the visibility modifier, the `type` token and the identifier, followed by the empty_statement `;` starting where
// it ends. Any other shape is not an extern type (an ERROR stays a syntax gap).
func (w *walker) externTypeAt(body treesitter.Node, i int) (externType, bool) {
	c, ok := body.NamedChild(i)
	if !ok {
		return externType{}, false
	}
	if w.kind(c) == "associated_type" {
		nm, ok := c.Field(w.f.name)
		if !ok || c.NamedChildCount() != 1 {
			return externType{}, false // bounds, generics or a default: no extern type
		}
		return externType{name: nm, start: c.Start(), end: c.End()}, true
	}
	if !c.IsError() {
		return externType{}, false
	}
	semi, ok := body.NamedChild(i + 1)
	if !ok || w.kind(semi) != "empty_statement" || semi.Start() != c.End() {
		return externType{}, false
	}
	var name treesitter.Node
	typ, vis, names := false, false, 0
	for k := range c.ChildCount() {
		x, ok := c.Child(k)
		if !ok {
			return externType{}, false
		}
		switch {
		case x.IsNamed() && w.kind(x) == "visibility_modifier" && !vis && !typ:
			vis = true
		case !x.IsNamed() && w.text(x) == "type" && !typ:
			typ = true
		case x.IsNamed() && w.kind(x) == "identifier" && typ && names == 0:
			name, names = x, 1
		default:
			return externType{}, false
		}
	}
	if !vis || names != 1 {
		return externType{}, false
	}
	return externType{name: name, semi: semi, errorForm: true, start: c.Start(), end: semi.End()}, true
}

// countItem counts an item's construct rows: its declaration and its bodies and initialisers translated (the
// macros and items inside a body pending: countBody), item-position macros pending, a proc-macro attribute pending,
// a where predicate on anything but a type parameter pending, and a macro_rules! definition's rules pending (they
// are expanded in R14).
func (w *walker) countItem(n treesitter.Node) {
	if n.IsError() || n.IsMissing() {
		return
	}
	k := w.kind(n)
	switch k {
	case "attribute_item":
		w.countAttr(n, true)
		return
	case "macro_invocation":
		w.hide(n, w.rowOf[n.Kind()]) // an item-position macro (a statement-form one included) may declare items
		w.countAll(n, false)
		return
	case "where_predicate":
		if l, ok := n.Field(w.f.left); !ok || w.kind(l) != "type_identifier" {
			w.countAll(n, false)
			return
		}
	case "macro_definition":
		w.h.Rows[w.rowOf[n.Kind()]]++
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				w.countAll(c, false)
			}
		}
		return
	}
	if !n.IsNamed() {
		return
	}
	if row, ok := w.rowOf[n.Kind()]; ok {
		if r, ext := w.externRows[n.Start()]; ext && (k == "empty_statement" || k == "associated_type") {
			row = r
		}
		w.h.Rows[row]++
	}
	code := map[[2]uint32]bool{}
	mark := func(f treesitter.Field) {
		if c, ok := n.Field(f); ok {
			code[[2]uint32{c.Start(), c.End()}] = true
		}
	}
	switch k {
	case "function_item":
		mark(w.f.body)
	case "const_item", "static_item", "enum_variant":
		mark(w.f.value)
	}
	for i := range n.NamedChildCount() {
		c, ok := n.NamedChild(i)
		if !ok {
			continue
		}
		if code[[2]uint32{c.Start(), c.End()}] {
			w.countBody(c)
			continue
		}
		w.countItem(c)
	}
}

// bodyPending are the kinds inside a body this stage leaves pending: macro invocations but std's (R14) and items
// declared in a body (their declarations are not written).
var bodyPending = map[string]bool{"macro_invocation": true, "function_item": true, "impl_item": true, "trait_item": true,
	"mod_item": true, "struct_item": true, "enum_item": true, "union_item": true, "const_item": true, "static_item": true,
	"macro_definition": true, "foreign_mod_item": true, "use_declaration": true, "type_item": true,
	"extern_crate_declaration": true}

// bodyHides are the kinds of bodyPending that may declare an implementation (an impl, a trait, a module, a macro
// other than std's).
var bodyHides = map[string]bool{"macro_invocation": true, "impl_item": true, "trait_item": true, "mod_item": true}

// countBody counts the rows of a body or initialiser: translated, but for the kinds left pending.
func (w *walker) countBody(n treesitter.Node) {
	if n.IsError() || n.IsMissing() {
		return
	}
	if w.kind(n) == "macro_invocation" {
		if p, ok := n.Field(w.f.macro); ok {
			if row, std := stdMacroRows[stdMacro(w.text(p))]; std && stdMacro(w.text(p)) != "" {
				w.h.Rows[row]++ // a std macro (R10): translated by its meaning, its arguments parsed again
				return
			}
		}
	}
	if bodyPending[w.kind(n)] {
		if bodyHides[w.kind(n)] {
			w.hide(n, w.rowOf[n.Kind()]) // a body's macro or item may declare an impl the index does not see
		}
		w.countAll(n, false)
		return
	}
	if n.IsNamed() {
		if row, ok := w.rowOf[n.Kind()]; ok {
			w.h.Rows[row]++
		}
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok {
			w.countBody(c)
		}
	}
}
