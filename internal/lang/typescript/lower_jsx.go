package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Rows of JSX (stored in ConstructID: never renumber).
const (
	rJSXElement     uint16 = 230
	rJSXExpression  uint16 = 235
	rJSXHTMLCharRef uint16 = 180
)

// jsxElem is one JSX element or fragment as the transform reads it: its tag (noNode: a fragment), its attributes
// in order (jsx_attribute, and jsx_expression holding a spread) and its children with text normalised.
type jsxElem struct {
	tag      nid
	attrs    []nid
	children []jsxChild
}

// jsxChild is one child that yields a value: a text (node noNode), an expression or element, or a spread of an
// expression ({...xs}).
type jsxChild struct {
	text   string
	node   nid
	at     nid
	spread bool
}

// jsx translates a JSX element or fragment (TypeScript 5.9's transformJsx): an
// implicit call of the file's runtime with the tag (an intrinsic name a string, a component its binding, a member
// tag its member, a fragment the runtime's Fragment), the props object (attributes written in order, spreads
// copying their operand's members) and the children, as the automatic or classic runtime takes them.
func (f *fn) jsx(n nid) model.ValIx {
	f.kindRow(n)
	el := f.jsxParts(n)
	rt, module, p := f.jsxRuntime()
	if rt.automatic {
		return f.jsxAutomatic(n, el, rt, module, p)
	}
	return f.jsxClassic(n, el, rt)
}

// jsxParts reads an element's tag, attributes and children (consecutive text and character references are one
// text, normalised by jsxText; an empty expression or a comment yields no child).
func (f *fn) jsxParts(n nid) jsxElem {
	s := f.s
	open := n
	if s.k(n) == "jsx_element" {
		open = s.child(n, "open_tag")
		f.kindRow(open)
		if cl := s.child(n, "close_tag"); cl != noNode {
			f.kindRow(cl)
		}
	}
	el := jsxElem{tag: s.child(open, "name"), attrs: s.all(open, "attribute")}
	if s.k(n) != "jsx_element" {
		return el
	}
	raw, rawAt := "", noNode
	flush := func() {
		if rawAt == noNode {
			return
		}
		if t, ok := jsxText(raw); ok {
			el.children = append(el.children, jsxChild{text: t, node: noNode, at: rawAt})
		}
		raw, rawAt = "", noNode
	}
	for _, c := range s.children(n) {
		switch s.k(c) {
		case "jsx_text", "html_character_reference":
			f.kindRow(c)
			if rawAt == noNode {
				rawAt = c
			}
			raw += s.text(c)
			continue
		}
		flush()
		switch s.k(c) {
		case "jsx_opening_element", "jsx_closing_element":
		case "jsx_expression":
			f.kindRow(c)
			ch := s.children(c)
			if len(ch) == 0 {
				continue
			}
			if s.k(ch[0]) == "spread_element" {
				f.kindRow(ch[0])
				el.children = append(el.children, jsxChild{node: lastChild(s, ch[0]), at: c, spread: true})
				continue
			}
			el.children = append(el.children, jsxChild{node: ch[0], at: c})
		default:
			el.children = append(el.children, jsxChild{node: c, at: c})
		}
	}
	flush()
	return el
}

// jsxAutomatic is the automatic runtime's call: jsx(tag, props, key) for at most one child that is no spread,
// jsxs with the children array otherwise (children the last prop, key not a prop), jsxDEV(tag, props, key,
// isStatic, source, this) under react-jsxdev; a key after a spread attribute makes it createElement(tag, props,
// ...children) of the import source, the key a prop.
func (f *fn) jsxAutomatic(n nid, el jsxElem, rt jsxRuntime, module string, p model.Provenance) model.ValIx {
	s := f.s
	viaCreate, key := false, noNode
	spreadSeen := false
	for _, a := range el.attrs {
		if s.k(a) == "jsx_expression" {
			spreadSeen = true
		} else if f.jsxAttrName(a) == "key" {
			if spreadSeen {
				viaCreate = true
			}
			key = a
		}
	}
	static := len(el.children) > 1 || len(el.children) == 1 && el.children[0].spread
	name, runtimeModule := "jsx", module
	switch {
	case viaCreate:
		name, module, key = "createElement", "npm:"+rt.source, noNode
		if !isBare(rt.source) {
			module = rt.source
		}
	case rt.dev:
		name = "jsxDEV"
	case static:
		name = "jsxs"
	}
	sym, cp := f.runtimeMember(module, name, p)
	sym.Kind = model.SymFunction
	callee := f.funcRef(sym, f.unknown(), cp, n)
	tag := f.jsxTagOr(el.tag, func() model.ValIx {
		frag, fp := f.runtimeMember(runtimeModule, "Fragment", p)
		return f.typed(f.b.Ops().GlobalRead(f.head(n, f.unknown(), fp), f.tb.Sym(frag)), f.unknown())
	})
	props := f.jsxProps(n, el.attrs, key)
	args := []model.ValIx{tag, props}
	switch {
	case viaCreate:
		for _, c := range el.children {
			args = append(args, f.jsxChildValue(c))
		}
	default:
		f.jsxChildrenProp(n, props, el.children)
		kv := model.NoOp
		if key != noNode {
			kv = f.jsxAttrValue(key)
		}
		if rt.dev {
			if kv == model.NoOp {
				kv = f.undefined(n)
			}
			args = append(args, kv, f.boolLit(n, static),
				f.opaqueValue(rJSXElement, model.ReasonBuildModeDependent, n),   // the source position names the build machine's file
				f.opaqueValue(rJSXElement, model.ReasonUnsupportedConstruct, n)) // the element's this
		} else if kv != model.NoOp {
			args = append(args, kv)
		}
	}
	return f.jsxCall(n, callee, model.NoOp, cp, false, args, false)
}

// runtimeMember is the declaring identity of the runtime module's export name (through its export surface: the
// automatic runtime's Fragment is react's), established as the runtime's import was (p), Open by the export's own
// reason when the module does not export it exactly.
func (f *fn) runtimeMember(module, name string, p model.Provenance) (translate.SymSpec, model.Provenance) {
	t, ok := f.g.sc.resolve(module, name, map[resolveKey]bool{})
	switch {
	case !ok:
		return unknownMember(module, name), resolvedOpen(model.ReasonTypeCheckError) // the module does not export it
	case (t.outcome != exExact || t.reason != model.ReasonInvalid) && p.Compl == model.CompletenessExact:
		return t.sym, resolvedOpen(t.reason)
	}
	return t.sym, p
}

// jsxCall emits the runtime's implicit call (nilable: the callee is not proven a function; spread: the last
// argument spreads).
func (f *fn) jsxCall(n nid, callee, recv model.ValIx, p model.Provenance, nilable bool, args []model.ValIx, spread bool) model.ValIx {
	f.g.st.call("jsx runtime")
	h := f.head(n, f.unknown(), p)
	h.Flags = model.OpImplicit
	if spread {
		h.Flags |= model.OpSpread
	}
	if nilable {
		h.Panics = model.PanicNilDeref
	}
	return f.typed(f.b.Ops().Call(h, model.CallPlain, callee, recv, args...), f.unknown())
}

// jsxTagOr is the tag's value, or fragment's for a fragment.
func (f *fn) jsxTagOr(t nid, fragment func() model.ValIx) model.ValIx {
	s := f.s
	switch s.k(t) {
	case "":
		return fragment()
	case "identifier":
		name := s.text(t)
		if jsxIntrinsic(name) {
			return f.strLit(t, name)
		}
		if _, ok := f.refOf(t); !ok {
			return f.opaqueValue(rJSXElement, model.ReasonUnsupportedConstruct, t) // a component name phase B leaves unbound
		}
		return f.ident(t)
	case "jsx_namespace_name":
		f.kindRow(t)
		return f.strLit(t, s.text(t))
	}
	return f.expr(t)
}

// jsxIntrinsic reports a tag the runtime receives as a string (TypeScript isIntrinsicJsxName: a lower-case
// initial or a dash).
func jsxIntrinsic(name string) bool {
	if name == "" {
		return false
	}
	return strings.ContainsRune(lowerASCII, rune(name[0])) || strings.Contains(name, "-")
}

// jsxProps builds the props object: each attribute written in order (no value: true) to a member marked as the
// element's attribute (model.SymAttribute), a spread attribute copying its operand's members; skip (the automatic
// runtime's key) is no prop.
func (f *fn) jsxProps(n nid, attrs []nid, skip nid) model.ValIx {
	s := f.s
	t := f.unknown()
	o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectPointer), t)
	for _, a := range attrs {
		if s.k(a) == "jsx_expression" {
			f.kindRow(a)
			sp := s.children(a)[0]
			f.kindRow(sp)
			e := lastChild(s, sp)
			src := f.copySource(e, f.expr(e))
			f.b.Ops().CopyMembers(f.stmtHead(a, syntaxExact), model.CopyAll, o, src)
			continue
		}
		f.kindRow(a)
		if a == skip {
			continue
		}
		v := f.jsxAttrValue(a)
		attr := translate.SymSpec{Kind: model.SymField, Name: f.jsxAttrName(a), Flags: model.SymAttribute}
		f.b.Ops().FieldWrite(f.stmtHead(a, syntaxExact), model.AssignReference, o, f.tb.Sym(attr), v)
	}
	return o
}

// jsxAttrName is an attribute's name (a namespaced name as written, a:b).
func (f *fn) jsxAttrName(a nid) string {
	s := f.s
	nm := s.children(a)[0]
	return s.text(nm)
}

// jsxAttrValue is an attribute's value: a string's text with its character references decoded (no escapes), an
// expression's value, an element; none is true.
func (f *fn) jsxAttrValue(a nid) model.ValIx {
	s := f.s
	ch := s.children(a)
	if s.k(ch[0]) == "jsx_namespace_name" {
		f.kindRow(ch[0])
	}
	if len(ch) < 2 {
		return f.boolLit(a, true)
	}
	v := ch[1]
	switch s.k(v) {
	case "string":
		f.kindRow(v)
		for _, c := range s.children(v) {
			f.kindRow(c)
		}
		txt := s.text(v)
		return f.strLit(v, jsxDecode(txt[1:len(txt)-1]))
	case "jsx_expression":
		f.kindRow(v)
		if e := s.children(v); len(e) > 0 {
			return f.expr(e[0])
		}
		return f.opaqueValue(rJSXExpression, model.ReasonTypeCheckError, v) // an empty attribute expression (TS17000)
	}
	return f.expr(v)
}

// jsxChildValue is a child's value.
func (f *fn) jsxChildValue(c jsxChild) model.ValIx {
	if c.node == noNode {
		return f.strLit(c.at, c.text)
	}
	return f.expr(c.node)
}

// jsxChildrenProp writes the automatic runtime's children prop: one child that is no spread as itself, more (or a
// spread) as an array of them in order.
func (f *fn) jsxChildrenProp(n nid, props model.ValIx, children []jsxChild) {
	if len(children) == 0 {
		return
	}
	field := f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: "children"})
	if len(children) == 1 && !children[0].spread {
		v := f.jsxChildValue(children[0])
		f.b.Ops().FieldWrite(f.stmtHead(children[0].at, syntaxExact), model.AssignReference, props, field, v)
		return
	}
	t := f.sliceOf(f.unknown())
	arr := f.typed(f.b.Ops().ConstructCollection(f.head(n, t, syntaxExact), model.CollectionSliceLiteral, model.NoOp, model.NoOp), t)
	for i, c := range children {
		v := f.jsxChildValue(c)
		if c.spread {
			// a spread child iterates its operand into the array from here on (the iteration protocol)
			f.opaqueStmt(rJSXExpression, model.ReasonUnsupportedConstruct, c.at, arr, v)
			continue
		}
		f.b.Ops().ElemWrite(f.stmtHead(c.at, syntaxExact), model.StoreIndex, arr, f.numLit(c.at, float64(i)), v)
	}
	f.b.Ops().FieldWrite(f.stmtHead(n, syntaxExact), model.AssignReference, props, field, arr)
}
