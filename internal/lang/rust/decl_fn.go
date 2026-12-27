package rust

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// callSpec is how a callable is declared: its kind, names, parent, flags, the generics of its impl, its notes
// (attributes and doc comments: its own, then a foreign block's), the qualifiers to state and its role.
type callSpec struct {
	kind            model.CallableKind
	name, recv, key string // name, Recv, and the key's receiver
	parent          model.DeclIx
	flags           model.DeclFlags
	method          bool // a member of a trait or impl: without a self parameter it is Static
	impl            generics
	notes           []treesitter.Node
	quals           [][2]string // qualifiers without a model flag (key, value), after the notes
	role            model.CallableRole
	cond            *cond
	ord             uint32  // the key's ordinal: 1 for a function sharing its path with a type (two namespaces)
	access          *access // its declared visibility (nil: none of its own, a trait implementation's member)
}

// param is one parameter as read.
type param struct {
	sub      model.ParamKind
	name     string
	t        *rt
	readOnly bool
	at       treesitter.Node
	pat      treesitter.Node // the pattern (none for self and varargs)
	hasPat   bool
	form     recvForm // a receiver's form
}

// callable writes a function or method: its signature type (parameters but the receiver, then its result), its
// generic parameters (the impl's first), receiver, parameters and result, its attributes and qualifiers, and its
// Callables row when it has a body.
func (fw *fragWriter) callable(n treesitter.Node, cs callSpec, tc tctx) {
	ownerKey := cs.name
	if cs.key != "" {
		ownerKey = cs.key + "." + cs.name
	}
	g := fw.genericsOf(n, ownerKey)
	all := map[string]string{}
	for k, v := range cs.impl.names {
		all[k] = v
	}
	for k, v := range g.names {
		all[k] = v
	}
	tc = tc.with(all)
	ps := fw.params(n, tc)
	sig := &fnSig{sym: cs.sym(fw.u.id)}
	ft := &rt{kind: model.TypeFunc}
	receiver := false
	for _, p := range ps {
		if p.sub == model.ParamReceiver {
			receiver, sig.recv, sig.form = true, p.t, p.form
			continue
		}
		if p.t != nil {
			ft.mems = append(ft.mems, rmem{kind: model.MemberParam, t: p.t})
			sig.params = append(sig.params, p.t)
		}
	}
	resT := fw.typer.fieldType(n, "return_type", tc)
	res := intern(resT, fw.fb)
	if resT != nil {
		ft.mems = append(ft.mems, rmem{kind: model.MemberResult, t: resT})
	}
	sig.result = resT
	_, sig.body = fw.child(n, "body")
	fw.env.addFn(cs.envKey(), sig)
	if fw.curImpl != nil && cs.method {
		fw.curImpl.methods[cs.name] = sig // the impl's own member (two impls of one trait for a type keep theirs)
		sig.trait = fw.curImpl.tid
	}
	keyRecv := cs.key
	if cs.kind != model.CallableFunction {
		keyRecv += "::" // a method keys under Type:: — a field of the same name keys under Type
	}
	ds := fw.spec(model.DeclCallable, uint8(cs.kind), cs.name, cs.recv, keyRecv, cs.cond, cs.ord, fw.site(n))
	ds.Parent, ds.Type, ds.Flags = cs.parent, intern(ft, fw.fb), cs.flags
	body, hasBody := fw.child(n, "body")
	if hasBody {
		ds.Flags |= model.DeclHasBody
	}
	if len(g.nodes)+len(cs.impl.nodes) > 0 {
		ds.Flags |= model.DeclGeneric
	}
	if cs.method && !receiver {
		ds.Flags |= model.DeclStatic
	}
	mods := fw.modifiers(n)
	if mods["async"] != "" {
		// a coroutine: its call returns a future and runs nothing of its body, which runs as the future is polled
		// (the Reference, "Async functions"), so a body that never returns does not end its caller at the call
		ds.Flags |= model.DeclAsync | model.DeclGenerator
	}
	d := fw.fb.AddDecl(ds)
	fw.stateAccess(d, cs.access)
	fw.notes(d, cs.notes)
	if abi, ok := mods["extern"]; ok {
		cs.quals = append(cs.quals, [2]string{"extern", abi})
	}
	for _, q := range []string{"unsafe", "const"} {
		if _, ok := mods[q]; ok {
			cs.quals = append(cs.quals, [2]string{q, ""})
		}
	}
	for _, q := range cs.quals {
		fw.directiveText(d, q[0], q[1], fw.site(n))
	}
	order := fw.typeParams(cs.impl, d, ownerKey, 0, tc)
	fw.typeParams(g, d, ownerKey, order, tc)
	var pos, recvOrd uint32
	for _, p := range ps {
		o := &pos
		if p.sub == model.ParamReceiver {
			o = &recvOrd
		}
		s := fw.spec(model.DeclParam, uint8(p.sub), p.name, "", ownerKey+"("+strconv.Itoa(int(p.sub)), nil, *o, fw.site(p.at))
		s.Parent, s.Order, s.Type = d, *o, intern(p.t, fw.fb)
		if p.readOnly {
			s.Flags = model.DeclReadOnly
		}
		fw.fb.AddDecl(s)
		*o++
	}
	if res != model.NoType {
		r := fw.must(n, "return_type")
		s := fw.spec(model.DeclResult, uint8(model.ResultUnnamed), "", "", ownerKey+"->", nil, 0, fw.site(r))
		s.Parent, s.Type = d, res
		fw.fb.AddDecl(s)
	}
	if hasBody {
		name := cs.name
		if cs.kind != model.CallableFunction {
			name = cs.recv + "." + cs.name
		}
		// a closure's owner key is its callable's key (an impl member's names the impl's module and trait with its
		// arguments: Index<usize> and Index<&str> for one type keep their closures apart), under its condition
		fw.noteBody(d, n, body, name, cs.role, taskFn, tc, resT, -1, ownerKey, cs.sym(fw.u.id), cs.cond)
	}
}

// modifiers are a function's qualifiers (async, const, unsafe: "yes"; extern: its ABI, "C" when none is written).
func (fw *fragWriter) modifiers(n treesitter.Node) map[string]string {
	out := map[string]string{}
	for i := range n.NamedChildCount() {
		m, ok := n.NamedChild(i)
		if !ok || fw.w.kind(m) != "function_modifiers" {
			continue
		}
		for j := range m.ChildCount() {
			c, ok := m.Child(j)
			if !ok {
				continue
			}
			switch t := fw.w.text(c); {
			case !c.IsNamed() && (t == "async" || t == "const" || t == "unsafe" || t == "default"):
				out[t] = "yes"
			case fw.w.kind(c) == "extern_modifier":
				out["extern"] = fw.abi(c)
			}
		}
	}
	return out
}

// abi is an extern modifier's ABI string ("C" when none is written).
func (fw *fragWriter) abi(n treesitter.Node) string {
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == "string_literal" {
			if toks, err := tokenize(fw.w.text(c)); err == nil && len(toks) == 1 {
				return toks[0].text
			}
		}
	}
	return "C"
}

// params reads a callable's parameters: the receiver (self, &self, &mut self, mut self, self: T) typed by Self,
// positional parameters (named when the pattern is a name), and C varargs; a binding without mut is read-only.
func (ty *typer) params(n treesitter.Node, tc tctx) []param {
	fw := ty
	ps, ok := fw.child(n, "parameters")
	if !ok {
		return nil
	}
	var out []param
	for i := range ps.NamedChildCount() {
		c, ok := ps.NamedChild(i)
		if !ok || c.IsError() || c.IsMissing() {
			continue
		}
		switch fw.w.kind(c) {
		case "self_parameter":
			ref := false
			for j := range c.ChildCount() {
				if t, ok := c.Child(j); ok && !t.IsNamed() && fw.w.text(t) == "&" {
					ref = true
				}
			}
			typ := tc.self
			if ref {
				typ = ptrT(tc.self)
				typ.mut = fw.hasMut(c)
				typ.shared = !typ.mut
			}
			form := recvValue
			if ref {
				form = recvRef
				if typ.mut {
					form = recvRefMut
				}
			}
			out = append(out, param{sub: model.ParamReceiver, name: "self", t: typ, at: c, form: form,
				readOnly: ref || !fw.hasMut(c)})
		case "parameter":
			p := param{sub: model.ParamPositional, t: fw.fieldType(c, "type", tc), at: c, readOnly: !fw.hasMut(c)}
			if pat, ok := fw.child(c, "pattern"); ok {
				p.pat, p.hasPat = pat, true
				switch fw.w.kind(pat) {
				case "self":
					p.sub, p.name, p.form = model.ParamReceiver, "self", recvTyped
				case "identifier":
					p.name = fw.w.text(pat)
				default:
					p.readOnly = p.readOnly && !fw.contains(pat, "mutable_specifier")
				}
			}
			out = append(out, p)
		case "variadic_parameter":
			out = append(out, param{sub: model.ParamVariadic, at: c})
		}
	}
	return out
}

// contains reports a named node of the kind in a subtree.
func (ty *typer) contains(n treesitter.Node, kind string) bool {
	if ty.w.kind(n) == kind {
		return true
	}
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && ty.contains(c, kind) {
			return true
		}
	}
	return false
}

// controlKinds are the control structures a body's nesting counts.
var controlKinds = map[string]bool{"if_expression": true, "match_expression": true, "loop_expression": true,
	"while_expression": true, "for_expression": true, "closure_expression": true, "async_block": true}

// nesting is the deepest stack of control structures written in a body (model.Callables.Nesting).
func (fw *fragWriter) nesting(n treesitter.Node) uint32 {
	var deepest uint32
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok {
			deepest = max(deepest, fw.nesting(c))
		}
	}
	if controlKinds[fw.w.kind(n)] {
		deepest++
	}
	return deepest
}

// fnItem writes a module-level function: pub as written; Outside when nameable, or exported by name to foreign
// code (#[no_mangle], #[export_name]); its role: main at a binary's or build script's crate root (Main), #[test]
// (TestEntry), #[bench] (Benchmark).
func (fw *fragWriter) fnItem(n treesitter.Node, ic itemCtx) {
	q := fw.mod(ic, n)
	cs := callSpec{kind: model.CallableFunction, name: q, parent: model.NoDecl, notes: ic.notes, cond: fw.itemCond(ic), role: model.RoleNone,
		flags: pubFlags(fw.w.visibility(n), fw.vis.items[q]), access: fw.itemAccess(n, ic.mod)}
	if fw.hasAttr(ic, "no_mangle") || fw.hasAttr(ic, "export_name") {
		cs.flags |= model.DeclOutside
	}
	switch k := fw.u.target.kind; {
	case q == "main" && (k == kindBin || k == kindBuildScript || k == kindExample || k == kindBench && !fw.hasAttr(ic, "bench")):
		cs.role = model.RoleMain
	case fw.hasAttr(ic, "test"):
		cs.role = model.RoleTestEntry
	case fw.hasAttr(ic, "bench"):
		cs.role = model.RoleBenchmark
	}
	cs.ord = fw.valueOrd(ic, n, q)
	fw.callable(n, cs, tctx{mod: ic.mod})
}

// valueOrd is the key ordinal of a value-namespace item (fn, const, static) at path q: 1 when a type of the crate
// has the same path (Rust's type and value namespaces are apart: futures' fn SplitSink beside struct SplitSink,
// tracing's const PhantomNotSend beside struct PhantomNotSend; the stable key has no namespace), else 0.
func (fw *fragWriter) valueOrd(ic itemCtx, n treesitter.Node, q string) uint32 {
	for _, e := range fw.t.lookup(ic.mod, fw.w.text(fw.must(n, "name")), nsType) {
		if e.crate == fw.u.id && e.path == q && e.kind != eMod {
			return 1
		}
	}
	return 0
}

// externType declares an extern type (`[vis] type X;` in an extern block, read by externTypeAt from node c): a
// defined type with no underlying type, fields, generics or layout the index knows (an opaque type), with its
// block's ABI as a directive.
func (fw *fragWriter) externType(c treesitter.Node, x externType, ic itemCtx, abi string) {
	q := modJoin(ic.mod, fw.w.text(x.name))
	fw.env.generics[q] = nil
	site := fw.spanSite(x.start, x.end)
	ds := fw.spec(model.DeclTypeDecl, uint8(model.TypeDeclDefined), q, "", "", fw.itemCond(ic), 0, site)
	ds.Flags = pubFlags(fw.w.visibility(c), fw.vis.items[q])
	d := fw.fb.AddDecl(ds)
	fw.stateAccess(d, fw.itemAccess(c, ic.mod))
	fw.notes(d, ic.notes)
	fw.directiveText(d, "extern", abi, site)
}

// foreignItem writes an extern block's functions (no body: foreign code), statics and extern types, each with its
// own then the block's attributes and the block's ABI.
func (fw *fragWriter) foreignItem(n treesitter.Node, ic itemCtx) {
	abi := "C"
	for i := range n.NamedChildCount() {
		if c, ok := n.NamedChild(i); ok && fw.w.kind(c) == "extern_modifier" {
			abi = fw.abi(c)
		}
	}
	body, ok := fw.child(n, "body")
	if !ok {
		return
	}
	var notes []treesitter.Node
	for i := range body.NamedChildCount() {
		c, ok := body.NamedChild(i)
		if !ok || c.IsMissing() {
			continue
		}
		k := fw.w.kind(c)
		if k == "attribute_item" || fw.isDoc(c, "outer_doc_comment_marker") {
			notes = append(notes, c)
			continue
		}
		if k == "line_comment" || k == "block_comment" || k == "empty_statement" {
			continue // a plain comment between the items of an extern block; a `;` (an extern type's, read below)
		}
		ext, extType := fw.w.externTypeAt(body, i)
		if c.IsError() && !extType {
			notes = nil
			continue // a syntax gap (its opaque record is the fragment's)
		}
		own := itemCtx{mod: ic.mod, cond: ic.cond, notes: append(append([]treesitter.Node(nil), notes...), ic.notes...)}
		notes = nil
		if fw.p.target != nil && !fw.p.target.holds(fw.itemCond(own)) {
			continue // not compiled for the shape generator's target
		}
		if extType {
			fw.externType(c, ext, own, abi)
			continue
		}
		if k != "function_signature_item" && k != "static_item" {
			// no foreign item: a macro invocation (cxx's include! in an extern "C++" block, a build directive of its
			// bridge macro) or another item a bridge macro reads, none of which the block declares as written
			continue
		}
		q := fw.mod(own, c)
		flags := pubFlags(fw.w.visibility(c), fw.vis.items[q])
		switch k {
		case "function_signature_item":
			// a foreign fn is a value-namespace item too: libc's `fn stat` beside `struct stat` (valueOrd)
			fw.callable(c, callSpec{kind: model.CallableFunction, name: q, parent: model.NoDecl, notes: own.notes, flags: flags,
				cond: fw.itemCond(own), role: model.RoleNone, quals: [][2]string{{"extern", abi}}, ord: fw.valueOrd(own, c, q),
				access: fw.itemAccess(c, ic.mod)}, tctx{mod: ic.mod})
		case "static_item":
			fw.varItem(c, own, q, "", "", model.NoDecl, flags, fw.itemAccess(c, ic.mod), tctx{mod: ic.mod})
			fw.directiveText(model.DeclIx(len(fw.fb.Fragment().Decls.Kind)-1), "extern", abi, fw.site(c))
		}
	}
}
