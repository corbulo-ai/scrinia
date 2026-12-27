package rust

import (
	"errors"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// itemCtx is where an item is: its module, the condition of the inline modules around it, and the outer
// attributes and doc comments before it, in source order.
type itemCtx struct {
	mod   string
	cond  *cond
	notes []treesitter.Node // attribute items and outer doc comments
	// scope is, for an item declared in a body, the enclosing callable's name, and leaf its name there
	// (fileExp.items): the item's path is scope::leaf (rustc's own path for it, as type_name prints), while its
	// names resolve from the module mod; "" for an item of a module
	scope, leaf string
}

// items lists the emitters of the items of a source file or an inline module's body (modules, use and extern crate
// items are written from the header; inline modules' items are walked here). Inner attributes and doc comments
// belong to the file (mod < 0) or to the inline module's namespace.
func (fw *fragWriter) items(n treesitter.Node, mod string, c *cond, inline int32) []emitter {
	var out []emitter
	var notes []treesitter.Node
	fw.w.markGates(n)
	for i := range n.ChildCount() {
		x, ok := n.Child(i)
		if !ok || !x.IsNamed() || x.IsError() || x.IsMissing() {
			continue
		}
		if m, ok := semiMacro(x, fw.w.kind); ok {
			x = m // `name!(…);` at item position: the invocation (thread_local!(…);)
		}
		switch k := fw.w.kind(x); {
		case k == "attribute_item" || fw.isDoc(x, "outer_doc_comment_marker"):
			notes = append(notes, x)
			continue
		case k == "inner_attribute_item" || fw.isDoc(x, "inner_doc_comment_marker"):
			out = append(out, emitter{start: x.Start(), emit: func() { fw.innerNote(x, inline) }})
			continue
		case k == "line_comment" || k == "block_comment":
			continue
		case k == "mod_item":
			if body, ok := fw.child(x, "body"); ok {
				ix := fw.modIndex(x)
				if ix < 0 || !fw.p.target.holds(and(c, fw.h.Mods[ix].Cfg)) {
					break
				}
				inner := modJoin(mod, fw.h.Mods[ix].Name)
				out = append(out, fw.items(body, inner, and(c, fw.h.Mods[ix].Cfg), ix)...)
			}
		case k == "macro_invocation" && fw.isCfgSelect(x):
			ic := itemCtx{mod: mod, cond: c, notes: notes}
			out = append(out, fw.cfgSelectItems(x, mod, fw.itemCond(ic), inline)...)
		default:
			ic := itemCtx{mod: mod, cond: c, notes: notes}
			if fw.p.target != nil && !fw.p.target.holds(fw.itemCond(ic)) {
				break // not compiled for the shape generator's target
			}
			out = append(out, emitter{start: x.Start(), emit: func() { fw.item(x, ic) }})
			out = append(out, fw.expansionItems(x, mod, c, inline)...)
		}
		notes = nil
	}
	return out
}

// modIndex is the header's module fact of an inline module item.
func (fw *fragWriter) modIndex(n treesitter.Node) int32 {
	for i, m := range fw.h.Mods {
		if m.Start == n.Start() {
			return int32(i)
		}
	}
	return -1
}

// isDoc reports a comment carrying a doc comment marker of the kind given.
func (fw *fragWriter) isDoc(n treesitter.Node, marker string) bool {
	k := fw.w.kind(n)
	if k != "line_comment" && k != "block_comment" {
		return false
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == marker {
			return true
		}
	}
	return false
}

// docText is a doc comment's text: its doc_comment content without the one space after the marker and the line end.
func (fw *fragWriter) docText(n treesitter.Node) string {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == "doc_comment" {
			t := strings.TrimRight(fw.w.text(c), "\r\n")
			return strings.TrimPrefix(t, " ")
		}
	}
	return ""
}

// item writes one item.
func (fw *fragWriter) item(n treesitter.Node, ic itemCtx) {
	defer func(m string) { fw.noteMod = m }(fw.noteMod)
	fw.noteMod = ic.mod
	switch fw.w.kind(n) {
	case "struct_item", "union_item":
		fw.structItem(n, ic)
	case "enum_item":
		fw.enumItem(n, ic)
	case "trait_item":
		fw.traitItem(n, ic)
	case "impl_item":
		fw.implItem(n, ic)
	case "type_item":
		fw.aliasItem(n, ic)
	case "function_item", "function_signature_item": // a function without a body: a compiler intrinsic (core::intrinsics)
		fw.fnItem(n, ic)
	case "const_item", "static_item":
		fw.moduleVar(n, ic)
	case "foreign_mod_item":
		fw.foreignItem(n, ic)
	case "macro_definition":
		fw.macroItem(n, ic)
	case "macro_invocation":
		if p, ok := fw.child(n, "macro"); ok && stdMacro(fw.w.text(p)) == "thread_local" {
			fw.threadLocal(n, ic)
		}
	}
}

// mod is an item's qualified name: its module path and name.
func (fw *fragWriter) mod(ic itemCtx, n treesitter.Node) string {
	if ic.scope != "" {
		return bodyItemPath(ic.scope, ic.leaf)
	}
	nm := fw.must(n, "name")
	return modJoin(ic.mod, fw.w.text(nm))
}

// bodyItemPath is the path of an item named leaf (fileExp.items) declared in the body of the callable named scope.
func bodyItemPath(scope, name string) string { return scope + "::" + name }

// bodyItemKinds are the named items of a body the index declares, each by the entry kind a path naming it resolves
// to (an impl in a body is declared too: it has no name). A module or a macro of a body is not translated: a path
// naming one is Open (UnsupportedConstruct).
var bodyItemKinds = map[string]entryKind{"function_item": eFn, "static_item": eStatic, "const_item": eConst,
	"struct_item": eStruct, "enum_item": eEnum, "union_item": eUnion, "trait_item": eTrait, "type_item": eAlias}

// addBodyItems adds the items under n, of one callable's body, that the index declares to at: each item's start to the
// last segment of its path, its name. A name several blocks of one body declare is told apart as rustc does, by a
// disambiguator the source does not write: its k-th item, from the second, is name#k (seen counts each name's items so
// far). The items of a nested closure or async block are its own.
func (w *walker) addBodyItems(n treesitter.Node, at map[uint32]string, seen map[string]int) {
	var walk func(p treesitter.Node)
	walk = func(p treesitter.Node) {
		for i := range p.NamedChildCount() {
			c, ok := p.NamedChild(i)
			if !ok || c.IsError() || c.IsMissing() {
				continue
			}
			k := w.kind(c)
			switch {
			case itemKindsInBody[k]:
				if _, declared := bodyItemKinds[k]; declared {
					if nm, ok := c.Field(w.f.name); ok {
						name := w.text(nm)
						seen[name]++
						if seen[name] > 1 {
							name += "#" + strconv.Itoa(seen[name])
						}
						at[c.Start()] = name
					}
				}
			case k == "closure_expression" || k == "async_block":
			default:
				walk(c)
			}
		}
	}
	walk(n)
}

// itemCond is an item's own condition: the inline modules' and its cfg attributes'.
func (fw *fragWriter) itemCond(ic itemCtx) *cond {
	var attrs []treesitter.Node
	for _, x := range ic.notes {
		if fw.w.kind(x) == "attribute_item" {
			attrs = append(attrs, x)
		}
	}
	return and(ic.cond, fw.w.attrEffect(attrs).cfg)
}

// hasAttr reports an outer attribute of the given path.
func (fw *fragWriter) hasAttr(ic itemCtx, name string) bool {
	for _, x := range ic.notes {
		if fw.w.kind(x) != "attribute_item" {
			continue
		}
		if _, n, _ := fw.w.attribute(x); n == name {
			return true
		}
	}
	return false
}

// notes writes an item's doc comments (joined, one Doc attribute) and its other attributes (directives as written:
// path and arguments or value); cfg, cfg_attr and path are its condition and module file, already stated.
func (fw *fragWriter) notes(target model.DeclIx, notes []treesitter.Node) {
	var doc []string
	for _, x := range notes {
		if fw.w.kind(x) != "attribute_item" {
			doc = append(doc, fw.docText(x))
			continue
		}
		if _, name, _ := fw.w.attribute(x); name == "doc" {
			if a, err := fw.w.readAttr(x); err == nil && a.value != nil {
				doc = append(doc, a.value.text)
			}
		}
	}
	if len(doc) > 0 {
		fw.fb.AddAttribute(target, model.AttributeDoc, model.NoStr, fw.fb.String(strings.Join(doc, "\n")), fw.site(notes[0]))
	}
	for _, x := range notes {
		if fw.w.kind(x) == "attribute_item" {
			fw.directive(target, x)
		}
	}
}

// directive writes one attribute as a directive of target: its path, and its arguments or value as written.
func (fw *fragWriter) directive(target model.DeclIx, x treesitter.Node) {
	at, name, ok := fw.w.attribute(x)
	if !ok || name == "cfg" || name == "cfg_attr" || name == "path" || name == "doc" {
		return
	}
	value := ""
	if v, ok := at.Field(fw.fld["value"]); ok {
		value = fw.w.text(v)
	}
	if a, ok := at.Field(fw.fld["arguments"]); ok {
		value = fw.w.text(a)
	}
	if attrRow(name) == rAttrMacro {
		fw.fb.AddAttributeRef(target, model.AttributeMacro, fw.fb.String(name), fw.fb.String(value), fw.site(x),
			model.AttributeRef{Scope: model.NoDecl, Call: model.NoOp, Ref: fw.attrMacro(at)})
		return
	}
	fw.fb.AddAttribute(target, model.AttributeDirective, fw.fb.String(name), fw.fb.String(value), fw.site(x))
}

// attrMacro is the macro an attribute macro's path resolves to in the item's module: a procedural macro (a
// function of a proc-macro crate, through the re-exports that name it: actix_web::get is actix_web_codegen's get)
// or a macro, by its declaring crate and path (a crate the index has no surface of: the identity the re-export
// names, its kind unknown); NoSym when the path resolves to no single one.
func (fw *fragWriter) attrMacro(at treesitter.Node) model.SymIx {
	p, ok := at.NamedChild(0)
	if !ok {
		return model.NoSym
	}
	segs, ok := fw.typeSegments(p)
	if !ok {
		return model.NoSym
	}
	var found []entry
	for _, e := range fw.t.resolve(fw.noteMod, segs, nsMacro|nsValue, false).entries {
		if e.kind == eMacro || e.kind == eFn || e.external { // a crate without a surface: the re-export names it
			found = append(found, e)
		}
	}
	e, ok := pick(found)
	if !ok {
		return model.NoSym
	}
	return fw.fb.Sym(symOf(e))
}

// innerNote writes an inner attribute or inner doc comment: of the file at its top level, else of the inline
// module's namespace.
func (fw *fragWriter) innerNote(x treesitter.Node, inline int32) {
	target := model.NoDecl
	if d, ok := fw.nsDecl[inline]; ok && inline >= 0 {
		target = d
	}
	if fw.w.kind(x) == "inner_attribute_item" {
		fw.directive(target, x)
		return
	}
	fw.fb.AddAttribute(target, model.AttributeDoc, model.NoStr, fw.fb.String(fw.docText(x)), fw.site(x))
}

// directiveText writes a qualifier the model has no flag for (extern ABI, unsafe, const) as a directive.
func (fw *fragWriter) directiveText(target model.DeclIx, key, value string, at model.Site) {
	fw.fb.AddAttribute(target, model.AttributeDirective, fw.fb.String(key), fw.fb.String(value), at)
}

// isCfgSelect reports a cfg_select! invocation.
func (fw *fragWriter) isCfgSelect(n treesitter.Node) bool {
	p, ok := fw.child(n, "macro")
	return ok && isCfgSelect(fw.w.text(p))
}

// cfgSelectItems lists the emitters of a cfg_select!'s arms' items, each arm's under its condition; the trees the arms
// are parsed into stay open until the file's fragment is written.
func (fw *fragWriter) cfgSelectItems(n treesitter.Node, mod string, c *cond, inline int32) []emitter {
	arms, ok := cfgSelectArms(n, fw.src, fw.w.kind)
	if !ok {
		return nil
	}
	var out []emitter
	for _, a := range arms {
		ac := and(c, a.cond)
		if fw.p.target != nil && !fw.p.target.holds(ac) {
			continue
		}
		tr, err := reparseItems(fw.ctx, fw.p.lang.grammar, fw.fe.scratch(), fw.src, a.start, a.end)
		if err != nil {
			fw.err = errors.Join(fw.err, err)
			return nil
		}
		fw.trees = append(fw.trees, tr)
		out = append(out, fw.items(tr.Root(), mod, ac, inline)...)
	}
	return out
}

// expansionItems are the emitters of the items the expansions of item x declare (an expanded invocation, or the
// derives of a struct, enum or union), under its module and condition: each declaration DeclExpanded.
func (fw *fragWriter) expansionItems(x treesitter.Node, mod string, c *cond, inline int32) []emitter {
	var out []emitter
	for _, s := range fw.fe.byCall[span{x.Start(), x.End()}] {
		tr, err := parseSegment(fw.ctx, fw.p.lang.grammar, fw.fe, s)
		if err != nil {
			fw.err = errors.Join(fw.err, err)
			return nil
		}
		fw.trees = append(fw.trees, tr)
		fw.w.placed(s, tr.Root())
		for _, e := range fw.items(tr.Root(), mod, and(c, s.cond), inline) {
			e := e
			out = append(out, emitter{start: e.start, emit: func() { fw.expanded(e.emit) }})
		}
	}
	return out
}
