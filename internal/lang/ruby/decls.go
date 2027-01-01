package ruby

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// decls is the declaration walk of one file: its classes and modules, methods, constants, and the variables its
// methods name. A dry walk only learns the namespaces' names (unit.build).
type decls struct {
	u     *unit
	f     *pfile
	known map[string]bool
	dry   bool
}

// dctx is where a node stands: the lexical scope of constants, the namespace a def defines on (nil: the top level,
// Object), and what else the source fixes there.
type dctx struct {
	lex     *lexScope
	definee *ns
	single  bool // defs define singleton methods (class << self)
	inDef   bool
	// loose: inside a block, which the method it is passed to may run with another self (instance_eval, a DSL): a def
	// there defines on a class the source does not fix
	loose bool
	// body: directly in a class or module body, where attr_reader, include, private and kin declare
	body bool
	vis  *visState
	// ivars is whose instance variables @x names (nil: no class the source fixes)
	ivars *ns
	// side is, in a concern's included block, which runs in each class that includes the concern, where what it defines on
	// the class itself goes: the concern's ClassMethods, which such a class is extended with
	side *ns
}

// visState is a class body's visibility for the defs that follow: private, protected or public with no argument
// sets it; module_function makes them module functions.
type visState struct {
	def   model.Visibility
	modFn bool
}

func site(n *Node) ctree.Site { return ctree.Site{Start: n.S, End: n.E} }

// children are n's node children in field order.
func children(n *Node) []*Node {
	var out []*Node
	for i := range n.fields {
		switch f := &n.fields[i]; f.kind {
		case fNode:
			out = append(out, f.node)
		case fList:
			out = append(out, f.list...)
		}
	}
	return out
}

func (d *decls) program() {
	d.walk(d.f.d.tree, dctx{body: false, vis: &visState{def: model.VisibilityPublic}})
}

func (d *decls) walkAll(ns []*Node, c dctx) {
	for _, n := range ns {
		if n != nil {
			d.walk(n, c)
		}
	}
}

func (d *decls) walk(n *Node, c dctx) {
	if n == nil {
		return
	}
	switch n.T {
	case "ClassNode", "ModuleNode":
		d.classBody(n, c)
		return
	case "SingletonClassNode":
		d.walk(n.N("expression"), c)
		inner := dctx{lex: c.lex, definee: c.definee, loose: true, vis: &visState{def: model.VisibilityPublic}}
		if e := n.N("expression"); e.T == "SelfNode" && c.side != nil {
			inner = d.sideBody(c)
		} else if e.T == "SelfNode" && c.definee != nil && !c.inDef && !c.loose && !c.single {
			inner = dctx{lex: c.lex, definee: c.definee, single: true, body: true, vis: &visState{def: model.VisibilityPublic},
				ivars: c.definee.meta}
		}
		d.walk(n.N("body"), inner)
		return
	case "DefNode":
		d.def(n, c, model.VisibilityInvalid)
		return
	case "CallNode":
		if d.call(n, c) {
			return
		}
	case "AliasMethodNode":
		if c.body && c.definee != nil {
			nn, on := n.N("new_name"), n.N("old_name")
			if nn.T == "SymbolNode" && on.T == "SymbolNode" && !nn.Lossy && !on.Lossy {
				d.alias(c, nn.Str("unescaped"), on.Str("unescaped"), n)
			}
		}
	case "ConstantWriteNode", "ConstantOrWriteNode", "ConstantAndWriteNode", "ConstantOperatorWriteNode":
		d.constant(c, lexName(c.lex, n.Str("name")), n, n.N("value"), n.T == "ConstantWriteNode")
		return
	case "ConstantPathWriteNode", "ConstantPathOrWriteNode", "ConstantPathAndWriteNode", "ConstantPathOperatorWriteNode":
		if qn := d.qualify(c.lex, n.N("target")); qn != "" {
			d.constant(c, qn, n, n.N("value"), n.T == "ConstantPathWriteNode")
			return
		}
	case "InstanceVariableReadNode", "InstanceVariableWriteNode", "InstanceVariableOrWriteNode", "InstanceVariableAndWriteNode",
		"InstanceVariableOperatorWriteNode", "InstanceVariableTargetNode":
		if c.ivars != nil && !d.dry {
			name := n.Str("name")
			c.ivars.ivars[name] = true
			if n.T != "InstanceVariableReadNode" {
				var val *Node
				if n.T == "InstanceVariableWriteNode" || n.T == "InstanceVariableOrWriteNode" { // @x ||= v: v, or what another assignment gave
					val = n.N("value")
				}
				d.u.ivarWrites = append(d.u.ivarWrites, ivarWrite{k: ivarKey{c.ivars, name}, val: val, lex: c.lex})
			}
		}
	case "ClassVariableReadNode", "ClassVariableWriteNode", "ClassVariableOrWriteNode", "ClassVariableAndWriteNode",
		"ClassVariableOperatorWriteNode", "ClassVariableTargetNode":
		if c.lex != nil && !d.dry {
			c.lex.ns.cvars[n.Str("name")] = true
		}
	case "GlobalVariableReadNode", "GlobalVariableWriteNode", "GlobalVariableOrWriteNode", "GlobalVariableAndWriteNode",
		"GlobalVariableOperatorWriteNode", "GlobalVariableTargetNode":
		if name := n.Str("name"); !builtinGlobal(name) && !d.dry {
			if _, ok := d.u.globals[name]; !ok {
				d.u.globals[name] = d.f.path
			}
		}
	}
	for _, ch := range children(n) {
		d.walk(ch, c)
	}
}

// qualify is the name a class, module or constant definition at path (ConstantReadNode, ConstantPathNode) gives it in
// lexical scope lex; "" for a path of a computed value.
func (d *decls) qualify(lex *lexScope, path *Node) string {
	switch path.T {
	case "ConstantReadNode":
		return lexName(lex, path.Str("name"))
	case "ConstantPathNode":
		p := path.N("parent")
		if p == nil {
			return path.Str("name")
		}
		if h := d.refName(lex, p); h != "" {
			return d.loaded(lex, h, path)
		}
	}
	return ""
}

// refName is the qualified name a namespace reference names, by the names the program defines (known): the
// innermost lexical scope holding it, else the top level's.
func (d *decls) refName(lex *lexScope, n *Node) string {
	switch n.T {
	case "ConstantReadNode":
		name := n.Str("name")
		for s := lex; s != nil; s = s.up {
			if d.known[s.ns.qn+"::"+name] {
				return s.ns.qn + "::" + name
			}
		}
		return name
	case "ConstantPathNode":
		p := n.N("parent")
		if p == nil {
			return n.Str("name")
		}
		if h := d.refName(lex, p); h != "" {
			return h + "::" + n.Str("name")
		}
	}
	return ""
}

// space is namespace qn as this walk sees it: a dry walk only records its name.
func (d *decls) space(qn string, module bool, at *Node) *ns {
	d.known[qn] = true
	if d.dry {
		return &ns{qn: qn, module: module, meta: &ns{qn: metaName(qn)}, methods: map[string][]*method{}, loose: map[string]bool{},
			ivars: map[string]bool{}, cvars: map[string]bool{}}
	}
	return d.u.namespace(qn, module, d.f, site(at))
}

// classBody declares a class or module definition and walks its body.
func (d *decls) classBody(n *Node, c dctx) {
	path := n.N("constant_path")
	qn := d.qualify(c.lex, path)
	sup := n.N0("superclass")
	if sup != nil {
		d.walk(sup, c)
	}
	if qn == "" {
		d.walk(n.N("body"), dctx{lex: c.lex, definee: c.definee, loose: true, vis: &visState{def: model.VisibilityPublic}})
		return
	}
	k := d.space(qn, n.T == "ModuleNode", n)
	if sup != nil && k.super == nil {
		k.super = &cref{n: sup, lex: c.lex}
		if c.body && !c.single {
			k.super.self = c.definee
		}
	}
	inner := dctx{lex: &lexScope{ns: k, up: c.lex}, definee: k, body: true, vis: &visState{def: model.VisibilityPublic}, ivars: k.meta}
	if sup != nil {
		if base, mems, kw, ok := structCall(sup); ok {
			d.members(inner, k, base, mems, kw, sup)
		}
	}
	k.bodies = append(k.bodies, classBody{n: n, lex: inner.lex, f: d.f})
	d.walk(n.N("body"), inner)
}

// structCall reports a Struct.new or Data.define call written with its members: the library class, the members, and
// whether its initialize takes them by keyword (keyword_init: true).
func structCall(n *Node) (base string, mems []string, kw, ok bool) {
	if n.T != "CallNode" {
		return "", nil, false, false
	}
	recv := n.N("receiver")
	if recv == nil || recv.T != "ConstantReadNode" && (recv.T != "ConstantPathNode" || recv.N("parent") != nil) {
		return "", nil, false, false
	}
	switch base, name := recv.Str("name"), n.Str("name"); {
	case base == "Struct" && name == "new", base == "Data" && name == "define":
		if a := n.N("arguments"); a != nil {
			for _, x := range a.L("arguments") {
				switch x.T {
				case "SymbolNode", "StringNode":
					if x.Lossy {
						return "", nil, false, false // a member of a name no UTF-8 text holds
					}
					mems = append(mems, x.Str("unescaped"))
				case "KeywordHashNode":
					for _, e := range x.L("elements") {
						if e.T == "AssocNode" && e.N("key").T == "SymbolNode" && e.N("key").Str("unescaped") == "keyword_init" &&
							e.N("value").T == "TrueNode" {
							kw = true
						}
					}
				default:
					return "", nil, false, false // a member named by a computed value
				}
			}
		}
		return base, mems, kw || base == "Data", true
	}
	return "", nil, false, false
}

// members declares a Struct's or Data's members on class k: a reader for each (and a writer for a Struct's), and
// its initialize.
func (d *decls) members(c dctx, k *ns, base string, mems []string, kw bool, at *Node) {
	for _, m := range mems {
		if !d.dry {
			k.ivars["@"+m] = true
		}
		d.add(k, &method{name: m, kind: mReader, ivar: "@" + m, node: at, lex: c.lex, vis: model.VisibilityPublic, site: site(at)})
		if base == "Struct" {
			d.add(k, &method{name: m + "=", kind: mWriter, ivar: "@" + m, node: at, lex: c.lex, vis: model.VisibilityPublic, site: site(at)})
		}
	}
	d.add(k, &method{name: "initialize", kind: mStructInit, mems: mems, kw: kw, node: at, lex: c.lex, vis: model.VisibilityPrivate, site: site(at)})
}

// add records method m of owner (nil: a top-level def), its ordinal among the definitions of its name.
func (d *decls) add(owner *ns, m *method) *method {
	m.owner, m.file = owner, d.f
	if d.dry {
		return m
	}
	if owner == nil {
		m.ord = uint32(len(d.u.top[m.name]))
		d.u.top[m.name] = append(d.u.top[m.name], m)
	} else {
		m.ord = uint32(len(owner.methods[m.name]))
		owner.methods[m.name] = append(owner.methods[m.name], m)
		if m.loose {
			owner.loose[m.name] = true
		}
		if m.name == "method_missing" {
			owner.missing = true
		}
	}
	if isOperator(m.name) || m.name == "to_s" {
		d.u.opDefined[m.name] = true
	}
	d.f.methods = append(d.f.methods, m)
	return m
}

// def declares a def (vis: the visibility a call around it gives it, zero for none) and walks its parameters and body.
func (d *decls) def(n *Node, c dctx, vis model.Visibility) {
	name := n.Str("name")
	recv := n.N("receiver")
	// a def in a method's body defines its method only when that method runs: loose, as a def in a block
	owner, loose := c.definee, c.loose || c.inDef
	switch {
	case recv == nil && c.single && c.definee != nil:
		owner = c.definee.meta
	case recv == nil:
	case recv.T == "SelfNode" && !c.inDef && c.side != nil:
		owner = c.side
	case recv.T == "SelfNode" && !c.inDef && !c.single && c.definee != nil:
		owner = c.definee.meta
	default: // def self.x in a method, def obj.x: a singleton method of an object the source does not fix
		loose = true
		d.walk(recv, c)
	}
	if vis == model.VisibilityInvalid {
		vis = model.VisibilityPublic
		if c.vis != nil && !c.inDef && !loose && (recv == nil || owner != c.definee) {
			if recv == nil {
				vis = c.vis.def
			}
		}
	}
	switch name {
	case "initialize", "initialize_copy", "initialize_clone", "initialize_dup", "respond_to_missing?":
		vis = model.VisibilityPrivate
	}
	if owner == nil && !loose {
		vis = model.VisibilityPrivate // a top-level def is a private method of Object
	}
	m := d.add(owner, &method{name: name, kind: mDef, node: n, lex: c.lex, vis: vis, loose: loose, site: site(n)})
	if c.vis != nil && c.vis.modFn && recv == nil && !c.inDef && !loose && owner != nil && owner.of == nil {
		m.vis = model.VisibilityPrivate
		d.add(owner.meta, &method{name: name, kind: mDef, node: n, lex: c.lex, vis: model.VisibilityPublic, site: site(n)})
	}
	inner := dctx{lex: c.lex, definee: c.definee, inDef: true, loose: loose}
	switch {
	case loose:
	case owner == nil:
	case owner.of != nil:
		inner.ivars = owner
	default:
		inner.ivars = owner
	}
	if !loose && owner != nil {
		inner.ivars = owner
	}
	d.walk(n.N("parameters"), inner)
	d.walk(n.N("body"), inner)
}

// computes notes call n, which defines a method on c under a name that isn't written there (readDefinedNames).
func (c *ns) computes(n *Node) {
	c.computed = true
	c.defining = append(c.defining, n)
}

// definers are the calls defining methods on their self by the names they are passed.
var definers = map[string]bool{"define_method": true, "attr_reader": true, "attr_writer": true, "attr_accessor": true, "attr": true,
	"alias_method": true}

// literalName is the method name a symbol or string literal argument writes ("": none).
func literalName(n *Node) string {
	if n != nil && (n.T == "SymbolNode" || n.T == "StringNode") && !n.Lossy {
		return n.Str("unescaped")
	}
	return ""
}

func callArgs(n *Node) []*Node {
	if a := n.N("arguments"); a != nil {
		return a.L("arguments")
	}
	return nil
}

// call declares what a call in a class body declares (attr_reader, include, private, alias_method, define_method),
// and walks a block with what its body may define on. It reports whether it walked n's children itself.
func (d *decls) call(n *Node, c dctx) bool {
	recv := n.N("receiver")
	self := recv == nil || recv.T == "SelfNode"
	name := n.Str("name")
	args := callArgs(n)
	if self && !c.body && c.loose && !c.inDef && c.definee != nil && definers[name] && !d.dry {
		// a definer called in a block of a class body (%i[a b].each { |n| define_method(n) { } }): the block may run
		// with the class as its self, defining names the source does not write on it
		c.definee.computes(n)
		if c.single {
			c.definee.meta.computes(n)
		}
	}
	if self && c.body && c.definee != nil {
		target := c.definee
		if c.single {
			target = c.definee.meta
		}
		switch name {
		case "attr_reader", "attr_writer", "attr_accessor", "attr":
			for _, a := range args {
				d.attr(c, target, name, n, a, c.vis.def)
			}
			return true
		case "include", "prepend", "extend":
			for _, a := range args {
				r := &cref{lex: c.lex}
				if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
					r.n = a
				}
				if name == "extend" && isConcern(a) && !c.single {
					target.concern = true
				}
				if d.dry {
					continue
				}
				switch {
				case name == "extend" && c.side != nil:
					c.side.includes = append(c.side.includes, r)
				case name == "include":
					target.includes = append(target.includes, r)
				case name == "prepend":
					target.prepends = append(target.prepends, r)
				case target.of == nil:
					target.meta.includes = append(target.meta.includes, r)
				default: // extend in class << self: the singleton class's singleton
				}
			}
		case "private", "public", "protected", "module_function", "private_class_method", "public_class_method":
			d.visibility(c, target, name, args)
			return true
		case "class_methods", "included", "prepended":
			if b := n.N("block"); target.concern && len(args) == 0 && b != nil && b.T == "BlockNode" {
				d.concernBlock(name, b, c)
				return true
			}
		case "scope":
			if c.single || len(args) < 2 || literalName(args[0]) == "" {
				break
			}
			on := target.meta
			if c.side != nil {
				on = c.side // what included states, each class that has the concern does
			}
			b := scopeBlock(args)
			if b == nil && on != nil && !d.dry {
				on.loose[literalName(args[0])] = true // a method of the name, whose code isn't written here
			}
			if b != nil {
				m := d.add(on, &method{name: literalName(args[0]), kind: mDefine, node: blockCall(b), lex: c.lex, vis: model.VisibilityPublic, site: site(b)})
				if !d.dry {
					d.u.given[b] = m
				}
				d.walkAll(args[2:], c)
				d.walk(b, dctx{lex: c.lex, definee: c.definee, inDef: true, ivars: on})
				if more := n.N("block"); more != nil { // what the relation is extended with
					d.walk(more, dctx{lex: c.lex, definee: c.definee, loose: true})
				}
				return true
			}
		case "alias_method":
			if len(args) == 2 && literalName(args[0]) != "" && literalName(args[1]) != "" {
				d.alias(c, literalName(args[0]), literalName(args[1]), n)
			}
		case "define_method":
			if b := n.N("block"); len(args) >= 1 && b != nil && b.T == "BlockNode" {
				if mn := literalName(args[0]); mn != "" {
					d.add(target, &method{name: mn, kind: mDefine, node: n, lex: c.lex, vis: c.vis.def, site: site(n)})
					d.walkAll(args, c)
					d.walk(b, dctx{lex: c.lex, definee: c.definee, inDef: true, ivars: target})
					return true
				}
			}
			if !d.dry {
				target.computes(n) // a method of a computed name
			}
		case "method_missing":
		}
	}
	b := n.N("block")
	if b == nil || b.T != "BlockNode" {
		return false
	}
	d.walk(recv, c)
	d.walkAll(args, c)
	inner := dctx{lex: c.lex, definee: c.definee, single: c.single, inDef: c.inDef, loose: true, ivars: c.ivars}
	if !c.inDef {
		inner.ivars = nil // a block of a class body or the top level: a DSL may run it with any self
	}
	if self && c.body && c.definee != nil {
		switch name {
		case "class_eval", "class_exec", "module_eval", "module_exec":
			inner = c
		}
	}
	d.walk(b, inner)
	return true
}

// isConcern reports the constant ActiveSupport::Concern.
func isConcern(n *Node) bool {
	if n.T != "ConstantPathNode" || n.Str("name") != "Concern" {
		return false
	}
	p := n.N("parent")
	return p != nil && (p.T == "ConstantReadNode" || p.T == "ConstantPathNode" && p.N("parent") == nil) && p.Str("name") == "ActiveSupport"
}

// scopeBlock is the block of Active Record's scope :name, -> { … } with these arguments (scoping/named.rb: a class method of the
// name that runs it with the relation as self; nil: it isn't written there).
func scopeBlock(args []*Node) *Node {
	b := args[1]
	if b.T == "CallNode" && b.N("receiver") == nil && (b.Str("name") == "lambda" || b.Str("name") == "proc") {
		b = b.N("block")
	}
	if b == nil || b.T != "LambdaNode" && b.T != "BlockNode" {
		return nil
	}
	return b
}

// concernSide is the name of the module a concern extends its includers with (ActiveSupport::Concern: const_get or
// const_set :ClassMethods).
const concernSide = "::ClassMethods"

// concernBlock declares what the block b of a concern's class_methods or included defines (ActiveSupport::Concern,
// active_support/concern.rb): class_methods' block is the body of the concern's module ClassMethods (module_eval), and
// included's runs as the body of each class that includes the concern (class_eval). What that body defines on the class's
// instances is found through the concern, one of the class's ancestors; what it defines on the class, through ClassMethods.
func (d *decls) concernBlock(name string, b *Node, c dctx) {
	side := d.space(c.definee.qn+concernSide, true, b)
	inner := dctx{lex: c.lex, definee: c.definee, body: true, vis: &visState{def: model.VisibilityPublic}, side: side}
	if name == "class_methods" {
		inner = d.sideBody(dctx{lex: c.lex, side: side})
	}
	d.walk(b.N("body"), inner)
}

// sideBody is where code stands that defines on the classes including a concern (c.side).
func (d *decls) sideBody(c dctx) dctx {
	return dctx{lex: c.lex, definee: c.side, body: true, vis: &visState{def: model.VisibilityPublic}, ivars: c.side.meta}
}

// attr declares the methods attr_reader, attr_writer or attr_accessor (kind) defines for argument a on target.
func (d *decls) attr(c dctx, target *ns, kind string, call, a *Node, vis model.Visibility) {
	name := literalName(a)
	if name == "" {
		if !d.dry {
			target.computes(call)
		}
		d.walk(a, c)
		return
	}
	if !d.dry {
		target.ivars["@"+name] = true
	}
	if kind != "attr_writer" {
		d.add(target, &method{name: name, kind: mReader, ivar: "@" + name, node: a, lex: c.lex, vis: vis, site: site(a)})
	}
	if kind == "attr_writer" || kind == "attr_accessor" {
		d.add(target, &method{name: name + "=", kind: mWriter, ivar: "@" + name, node: a, lex: c.lex, vis: vis, site: site(a)})
	}
}

// visibility applies private, public, protected, module_function, private_class_method or public_class_method.
func (d *decls) visibility(c dctx, target *ns, call string, args []*Node) {
	v := model.VisibilityPublic
	switch call {
	case "private", "module_function", "private_class_method":
		v = model.VisibilityPrivate
	case "protected":
		v = model.VisibilityInternal
	}
	if len(args) == 0 {
		switch call {
		case "module_function":
			c.vis.modFn = true
		case "private_class_method", "public_class_method":
		default:
			c.vis.def, c.vis.modFn = v, false
		}
		return
	}
	var names []string
	for _, a := range args {
		switch a.T {
		case "DefNode":
			if call == "private_class_method" || call == "public_class_method" || call == "module_function" {
				d.def(a, c, model.VisibilityInvalid)
				names = append(names, a.Str("name"))
				continue
			}
			d.def(a, c, v)
		case "CallNode":
			switch a.Str("name") {
			case "attr_reader", "attr_writer", "attr_accessor", "attr":
				if a.N("receiver") == nil {
					for _, x := range callArgs(a) {
						d.attr(c, target, a.Str("name"), a, x, v)
					}
					continue
				}
			}
			d.walk(a, c)
		case "ArrayNode":
			for _, e := range a.L("elements") {
				if n := literalName(e); n != "" {
					names = append(names, n)
				}
			}
		default:
			if n := literalName(a); n != "" {
				names = append(names, n)
			} else {
				d.walk(a, c)
			}
		}
	}
	if d.dry {
		return
	}
	for _, name := range names {
		switch call {
		case "private_class_method", "public_class_method":
			for _, m := range target.meta.methods[name] {
				m.vis = v
			}
		case "module_function":
			ms := target.methods[name]
			for _, m := range ms {
				m.vis = model.VisibilityPrivate
			}
			if len(ms) > 0 {
				last := ms[len(ms)-1]
				cp := *last
				cp.vis, cp.fn = model.VisibilityPublic, nil
				d.add(target.meta, &cp)
			}
		default:
			for _, m := range target.methods[name] {
				m.vis = v
			}
		}
	}
}

// alias declares method nn of c's definee running what on names there.
func (d *decls) alias(c dctx, nn, on string, at *Node) {
	target := c.definee
	if c.single {
		target = c.definee.meta
	}
	m := &method{name: nn, kind: mAlias, of: on, node: at, lex: c.lex, vis: model.VisibilityPublic, site: site(at)}
	if c.vis != nil {
		m.vis = c.vis.def
	}
	if ms := target.methods[on]; len(ms) > 0 {
		m.at = ms[len(ms)-1]
		m.vis = m.at.vis
	}
	d.add(target, m)
}

// constant declares constant qn written by n (a plain write when plain) with value val: a class or module when the
// value makes one (Struct.new, Data.define, Class.new, Module.new), else a constant of the program.
func (d *decls) constant(c dctx, qn string, n, val *Node, plain bool) {
	if plain && val != nil && val.T == "CallNode" {
		if base, mems, kw, ok := structCall(val); ok {
			k := d.space(qn, false, n)
			if k.super == nil {
				k.super = &cref{n: val, lex: c.lex}
			}
			inner := dctx{lex: &lexScope{ns: k, up: c.lex}, definee: k, body: true, vis: &visState{def: model.VisibilityPublic}, ivars: k.meta}
			d.members(inner, k, base, mems, kw, val)
			d.walkAll(callArgs(val), c)
			if b := val.N("block"); b != nil && b.T == "BlockNode" {
				d.walk(b.N("body"), inner)
			}
			return
		}
		if recv := val.N("receiver"); recv != nil && recv.T == "ConstantReadNode" && val.Str("name") == "new" &&
			(recv.Str("name") == "Class" || recv.Str("name") == "Module") {
			k := d.space(qn, recv.Str("name") == "Module", n)
			args := callArgs(val)
			if k.super == nil && len(args) == 1 && (args[0].T == "ConstantReadNode" || args[0].T == "ConstantPathNode") {
				k.super = &cref{n: args[0], lex: c.lex}
			}
			d.walkAll(args, c)
			if b := val.N("block"); b != nil && b.T == "BlockNode" {
				d.walk(b.N("body"), dctx{lex: c.lex, definee: k, body: true, vis: &visState{def: model.VisibilityPublic}, ivars: k.meta})
			}
			return
		}
	}
	d.walk(val, c)
	if d.dry || d.known[qn] {
		return
	}
	if k := d.u.consts[qn]; k != nil {
		k.many = true
		return
	}
	d.u.consts[qn] = &constant{qn: qn, file: d.f.path, site: site(n), val: val, lex: c.lex, many: !plain}
}

// builtinGlobal reports a global variable the interpreter defines.
func builtinGlobal(name string) bool {
	switch name {
	case "$stdout", "$stderr", "$stdin", "$0", "$PROGRAM_NAME", "$!", "$@", "$;", "$,", "$/", "$\\", "$_", "$~", "$<", "$>",
		"$.", "$*", "$$", "$?", "$:", "$\"", "$LOAD_PATH", "$LOADED_FEATURES", "$DEBUG", "$VERBOSE", "$FILENAME", "$-0",
		"$-a", "$-d", "$-F", "$-i", "$-I", "$-l", "$-p", "$-v", "$-w", "$-W":
		return true
	}
	return false
}
