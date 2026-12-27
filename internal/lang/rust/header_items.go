package rust

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// use reads one node of a use tree under the path prefix: every leaf is one useFact.
func (w *walker) use(n treesitter.Node, prefix []string, base useFact) {
	w.useTree(n, prefix, true, func(leaf treesitter.Node, path []string, alias string, glob bool) {
		u := base
		u.Path, u.Alias, u.Glob = path, alias, glob
		u.Start, u.End, u.Line = leaf.Start(), leaf.End(), w.line(leaf.Start())
		w.h.Uses = append(w.h.Uses, u)
	})
}

// useTree walks one node of a use tree under the path prefix, calling leaf for every leaf: its path, its `as` name
// ("" for none) and whether it is a glob; count counts the construct rows (the header stage's, not a body's).
func (w *walker) useTree(n treesitter.Node, prefix []string, count bool, leaf func(at treesitter.Node, path []string, alias string, glob bool)) {
	row := func(r uint16) {
		if count {
			w.h.Rows[r]++
		}
	}
	// selfOrPath is a path under the prefix; a lone self in a list names the prefix's module itself.
	selfOrPath := func(segs []string) []string {
		if len(segs) == 1 && segs[0] == "self" && len(prefix) > 0 {
			return slices.Clone(prefix)
		}
		return append(slices.Clone(prefix), segs...)
	}
	switch w.kind(n) {
	case "use_as_clause":
		row(rUseAs)
		p, _ := n.Field(w.f.path)
		alias := ""
		if a, ok := n.Field(w.f.alias); ok {
			alias = w.text(a)
		}
		leaf(n, selfOrPath(w.segments(p)), alias, false)
	case "use_wildcard":
		row(rUseWildcard)
		var segs []string
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok {
				segs = w.segments(c)
			}
		}
		leaf(n, append(slices.Clone(prefix), segs...), "", true)
	case "scoped_use_list":
		row(rScopedUse)
		next := append(slices.Clone(prefix), "")
		if p, ok := n.Field(w.f.path); ok {
			next = append(slices.Clone(prefix), w.segments(p)...)
		}
		if l, ok := n.Field(w.f.list); ok {
			w.useTree(l, next, count, leaf)
		}
	case "use_list":
		row(rUseList)
		for i := range n.NamedChildCount() {
			if c, ok := n.NamedChild(i); ok && !c.IsError() && !c.IsMissing() && !c.IsExtra() {
				w.useTree(c, prefix, count, leaf)
			}
		}
	default:
		leaf(n, selfOrPath(w.segments(n)), "", false)
	}
}

// segments are a path's segments; a scoped identifier without a path is rooted at the global root ("").
func (w *walker) segments(n treesitter.Node) []string {
	if w.kind(n) != "scoped_identifier" {
		return []string{w.text(n)}
	}
	var out []string
	if p, ok := n.Field(w.f.path); ok {
		out = w.segments(p)
	} else {
		out = []string{""}
	}
	if nm, ok := n.Field(w.f.name); ok {
		out = append(out, w.text(nm))
	}
	return out
}

// attribute is an attribute item's attribute node and its path text.
func (w *walker) attribute(item treesitter.Node) (treesitter.Node, string, bool) {
	for i := range item.NamedChildCount() {
		if c, ok := item.NamedChild(i); ok && w.kind(c) == "attribute" {
			name := ""
			if p, ok := c.NamedChild(0); ok {
				name = w.text(p)
			}
			return c, name, true
		}
	}
	return treesitter.Node{}, "", false
}

// readAttr reads an attribute item's attribute: its path, and its value or arguments as tokens. Text the tokenizer
// cannot read is returned as the error.
func (w *walker) readAttr(item treesitter.Node) (attr, error) {
	at, name, found := w.attribute(item)
	a := attr{name: name}
	if !found {
		return a, fmt.Errorf("an attribute item without its attribute")
	}
	if v, ok := at.Field(w.f.value); ok {
		toks, err := tokenize(w.text(v))
		if err != nil {
			return a, err
		}
		if len(toks) != 1 {
			return a, fmt.Errorf("attribute %s: a value of %d tokens", a.name, len(toks))
		}
		a.value = &toks[0]
	}
	if args, ok := at.Field(w.f.arguments); ok {
		toks, err := tokenize(w.text(args))
		if err != nil {
			return a, err
		}
		if len(toks) < 2 || !closes(toks[0].kind, toks[len(toks)-1].kind) {
			return a, fmt.Errorf("attribute %s: unbalanced arguments", a.name)
		}
		a.args = toks[1 : len(toks)-1]
	}
	return a, nil
}

// attrsOf reads an item's outer attributes: their cfg, cfg_attr and path effect, each counted on its row —
// translated when the item is (a proc-macro attribute stays pending: nothing expands it), pending otherwise.
func (w *walker) attrsOf(attrs []treesitter.Node, translated bool) effect {
	for _, it := range attrs {
		w.countAttr(it, translated)
	}
	return w.attrEffect(attrs)
}

// countAttr counts one attribute item on its row; a proc-macro attribute, or a derive naming a macro other than
// std's, is a place whose expansion the index does not see (hidden) — written directly or inside a cfg_attr.
func (w *walker) countAttr(it treesitter.Node, translated bool) {
	_, name, _ := w.attribute(it)
	row := attrRow(name)
	switch {
	case row == rAttrMacro:
		w.hide(it, row)
	case row == rAttrDerive || name == "cfg_attr":
		w.macroAttrs(it, row)
	}
	if translated && row != rAttrMacro {
		w.h.Rows[row]++
		return
	}
	w.h.Pending[row]++
}

// attrEffect is the cfg and path effect of an item's outer attributes. A cfg this stage cannot decompose is kept
// whole as one atom (its text holds or not) and listed unread; an unreadable path leaves the module's file unknown.
// An attribute macro that gates its item (markGates) is a condition too, kept whole (macroCond).
func (w *walker) attrEffect(attrs []treesitter.Node) effect {
	var e effect
	for _, it := range attrs {
		if w.gates[it.Start()] {
			if at, _, ok := w.attribute(it); ok {
				e.cfg = and(e.cfg, macroCond(w.text(at)))
			}
			continue
		}
		a, rerr := w.readAttr(it)
		if !shapesPresence(a.name) {
			continue
		}
		err := rerr
		if err == nil {
			err = e.apply(a)
		}
		if err == nil {
			continue
		}
		w.h.Unread = append(w.h.Unread, fmt.Sprintf("line %d: %v", w.line(it.Start()), err))
		switch a.name {
		case "path":
			e.paths = append(e.paths, pathAlt{})
		default:
			e.cfg = and(e.cfg, unreadCond(w.text(it)))
		}
	}
	return e
}

// attrsPending counts outer attributes of an item this stage does not translate.
func (w *walker) attrsPending(attrs []treesitter.Node) {
	for _, it := range attrs {
		w.countAttr(it, false)
	}
}

// innerAttr reads an inner attribute of a scope: its cfg (cfg, cfg_attr) is the scope's condition; at a file's top
// level every inner attribute is recorded as a crate attribute.
func (w *walker) innerAttr(n treesitter.Node, parent int32) *cond {
	a, rerr := w.readAttr(n)
	if parent < 0 {
		w.h.Attrs = append(w.h.Attrs, crateAttr{Name: a.name, Text: w.text(n)})
	}
	if a.name != "cfg" && a.name != "cfg_attr" {
		w.h.Pending[rInnerAttr]++
		return nil
	}
	w.h.Rows[rInnerAttr]++
	var e effect
	err := rerr
	if err == nil {
		err = e.apply(a)
	}
	if err != nil {
		w.h.Unread = append(w.h.Unread, fmt.Sprintf("line %d: %v", w.line(n.Start()), err))
		return unreadCond(w.text(n))
	}
	return e.cfg
}

// commentRows are the rows of comments and the shebang: nothing is translated from them in any stage.
var commentRows = map[uint16]bool{57: true, 58: true, 59: true, 60: true, 61: true, 62: true}

// countAll counts every named node of a subtree on its kind row (translated or pending); a syntax gap's subtree is
// counted once, on the gap row, by the caller.
func (w *walker) countAll(n treesitter.Node, done bool) {
	c := w.t.Walk(n)
	defer c.Close()
	for {
		x := c.Node()
		descend := true
		switch {
		case x.IsError() || x.IsMissing():
			descend = false
		case x.IsNamed():
			if row, ok := w.rowOf[x.Kind()]; ok {
				if done || commentRows[row] {
					w.h.Rows[row]++
				} else {
					w.h.Pending[row]++
				}
			}
		}
		if descend && c.FirstChild() {
			continue
		}
		for !c.NextSibling() {
			if !c.Parent() { // a cursor never leaves the node it was made on
				return
			}
		}
	}
}

// stdDerives are the derive macros the language defines (Reference, "Derive"): each implements the std trait of its
// name, never a trait of the crate.
var stdDerives = map[string]bool{"Clone": true, "Copy": true, "Debug": true, "Default": true, "Eq": true, "Hash": true,
	"Ord": true, "PartialEq": true, "PartialOrd": true}

// stdDeriveUse is a derive attribute (Start, End, counted on Row) whose every name is written bare and names a std
// derive: std's unless a use declaration of the file binds the name to another crate's macro (checked once the
// file's uses are read: shadowedDerives).
type stdDeriveUse struct {
	start, end uint32
	row        uint16
	names      []string
}

// macroAttrs reads a derive or cfg_attr attribute item: a place hiding declarations when it applies a proc-macro
// attribute (inside a cfg_attr) or derives by a macro other than std's. A derive path is std's when written bare
// or from std, core or alloc; a bare std name waits for the file's uses (stdDeriveUse). An attribute this stage
// cannot read may name any macro: hidden.
func (w *walker) macroAttrs(it treesitter.Node, row uint16) {
	a, err := w.readAttr(it)
	if err != nil {
		w.hide(it, row)
		return
	}
	var bare []string
	foreign := false
	var visit func(a attr)
	visit = func(a attr) {
		switch {
		case a.name == "cfg_attr":
			parts := splitTop(a.args)
			for _, p := range parts[min(1, len(parts)):] {
				inner, err := attrOf(p)
				if err != nil {
					foreign = true
					continue
				}
				visit(inner)
			}
		case a.name == "derive":
			for _, t := range a.args {
				if t.kind != 'i' {
					continue // punctuation between the paths
				}
				segs := strings.Split(strings.TrimPrefix(t.text, "::"), "::")
				name := segs[len(segs)-1]
				switch {
				case !stdDerives[name]:
					foreign = true
				case len(segs) == 1:
					bare = append(bare, name)
				case segs[0] != "std" && segs[0] != "core" && segs[0] != "alloc":
					foreign = true // another crate's macro of a std derive's name
				}
			}
		case attrRow(a.name) == rAttrMacro:
			foreign = true
		}
	}
	visit(a)
	switch {
	case foreign:
		w.hide(it, row)
	case len(bare) > 0:
		w.stdUses = append(w.stdUses, stdDeriveUse{start: it.Start(), end: it.End(), row: row, names: bare})
	}
}

// shadowedDerives hides the derive attributes of the walk deriving by a bare std name a use of the file may bind
// to another crate's macro (stdDeriveShadowed). outer are the uses of the file around the walked text (an
// expansion's walk), read with the walk's own.
func (w *walker) shadowedDerives(outer []useFact) {
	uses := append(append([]useFact(nil), outer...), w.h.Uses...)
	for _, d := range w.stdUses {
		for _, n := range d.names {
			if stdDeriveShadowed(uses, n) {
				w.h.Hidden = append(w.h.Hidden, hidden{Start: d.start, End: d.end, Row: d.row})
				break
			}
		}
	}
	w.stdUses = nil
}

// stdDeriveShadowed reports whether one of a file's uses may bind bare derive name to another crate's macro (the
// Reference, "Names: preludes": a name a use brings into scope shadows the standard library prelude's): a use
// naming it from a path outside std, core and alloc, or any glob outside them — another crate's path or one of
// this crate's modules, which may re-export such a derive (any of its names may be one). The derive's binding is
// then not proven std's: it may be that crate's macro and implement any trait. (A glob of a module that exports
// no such name opens it too: over-open, never wrong.) The #[macro_use] extern crate case is the unit's
// (macEnv.macroUseOther).
func stdDeriveShadowed(uses []useFact, name string) bool {
	for _, u := range uses {
		if len(u.Path) == 0 {
			continue
		}
		first := u.Path[0]
		if first == "" && len(u.Path) > 1 {
			first = u.Path[1]
		}
		if first == "std" || first == "core" || first == "alloc" {
			continue
		}
		if u.Glob {
			return true
		}
		bound := u.Alias
		if bound == "" {
			bound = u.Path[len(u.Path)-1]
		}
		if bound == name {
			return true
		}
	}
	return false
}

// hide records n, counted on row, as a place whose expansion may declare items the index does not see.
func (w *walker) hide(n treesitter.Node, row uint16) {
	w.h.Hidden = append(w.h.Hidden, hidden{Start: n.Start(), End: n.End(), Row: row})
}
