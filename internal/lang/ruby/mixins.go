package ruby

import (
	"slices"
	"strings"
)

// Modules mixed into a class by a method of the program: Post.extend_with("Post"), whose method puts a constant's name together from a
// list and a text and prepends what const_get gives (Ruby's Module#prepend, include, extend, const_get and const_defined?); and
// what a module does to the class that takes it (Module#included, prepended, extended: base.extend ClassMethods). The method is
// followed as the program writes it, for the class it is called on, and only for what it mixes in: a module it comes to is one of the
// class's as if include, prepend or extend were written there. A condition that isn't known is followed both ways. Where the module
// itself isn't known, the class is one that others may be mixed into (ns.open): a method that a module of the program has which no
// class mixes in by its name may stand before the class's own.

// mixin is a module that a method mixes into a class.
type mixin struct {
	kind string // include, prepend or extend
	m    *ns
}

// mkind is what is known of a value in such a method.
type mkind uint8

const (
	mUnknown mkind = iota
	mSpace         // a class or module of the program
	mRoot          // Object, below which every constant is
	mNothing       // nil or false
	mTrue
	mText
	mList
	mEither // one of a list
	mFresh  // a module made there (Module.new)
)

type mval struct {
	kind mkind
	ns   *ns
	text string
	list []mval
}

func (v mval) truthy() bool { return v.kind != mUnknown && v.kind != mNothing && v.kind != mEither }

// or is a value that is v or w.
func (v mval) or(w mval) mval {
	switch {
	case v.kind == mList && w.kind == mList:
		out := mval{kind: mList, list: clip(v.list)}
		for _, e := range w.list {
			if !slices.ContainsFunc(out.list, func(o mval) bool { return o.kind == e.kind && o.ns == e.ns && o.text == e.text }) {
				out.list = append(out.list, e)
			}
		}
		return out
	case v.kind == mNothing:
		return w
	case w.kind == mNothing || v.kind == w.kind && v.ns == w.ns && v.text == w.text && v.list == nil && w.list == nil:
		return v
	}
	return mval{kind: mEither, list: []mval{v, w}}
}

// menv is one run of a method or a block: its locals, its self and the block it is given.
type menv struct {
	vars  map[string]mval
	up    *menv // of a block: where it is written
	self  *ns
	lex   *lexScope
	block *mblock
}

type mblock struct {
	n   *Node
	env *menv
}

func (e *menv) get(name string) mval {
	for s := e; s != nil; s = s.up {
		if v, ok := s.vars[name]; ok {
			return v
		}
	}
	return mval{}
}

// mixing follows the methods that mix modules in.
type mixing struct {
	u        *unit
	everyone []*ns           // the modules that every class and module has (Module.prepend(M)), last first
	mixers   map[string]bool // the names of the methods that may mix in a module they compute
	stack    []*Node
	below    map[*ns][]*ns
	n        *Node // the call that is followed
}

// readMixins adds the modules that the program's methods mix in, before the program's ancestors are settled.
func (u *unit) readMixins() {
	u.readDefinedNames()
	r := &mixing{u: u}
	r.hooks()
	r.everyClass()
	if r.mixers = u.mixers(); len(r.mixers) > 0 {
		for _, f := range u.files {
			r.calls(f.d.tree.N("statements"), nil, nil)
		}
		for _, c := range slices.Clone(u.order) {
			for _, b := range c.bodies {
				r.calls(b.n.N("body"), c, b.lex)
			}
		}
	}
	// what was asked of the ancestors meanwhile was asked of fewer
	for _, c := range u.order {
		for _, k := range []*ns{c, c.meta} {
			k.ancs, k.state = nil, 0
		}
	}
	u.below, u.mixed, u.byMixed, u.unnamed, u.before = nil, nil, nil, nil, nil
}

// everyClass reads the modules that Module, Class, Object or Kernel is given at the top of a file.
func (r *mixing) everyClass() {
	for _, f := range r.u.files {
		for _, n := range statements(f.d.tree.N("statements")) {
			if n.T != "CallNode" {
				continue
			}
			on, name, args := n.N("receiver"), n.Str("name"), callArgs(n)
			if on == nil || on.T != "ConstantReadNode" && on.T != "ConstantPathNode" {
				continue
			}
			if (name == "send" || name == "public_send") && len(args) > 1 {
				name, args = literalName(args[0]), args[1:]
			}
			switch of := on.Str("name"); {
			case of != "Module" && of != "Class" && of != "Object" && of != "Kernel":
			case name == "prepend" || name == "include":
				for _, a := range args {
					if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
						if m := r.u.resolve(nil, a).ns; m != nil {
							r.everyone = append([]*ns{m}, r.everyone...)
						}
					}
				}
			}
		}
	}
	for _, name := range []string{"Module", "Class", "Object", "Kernel"} { // opened again
		if m := r.u.nss[name]; m != nil {
			r.everyone = append(r.everyone, m)
		}
	}
}

// hooks runs what the modules mixed in by their name do to the class that takes them.
func (r *mixing) hooks() {
	for _, c := range slices.Clone(r.u.order) {
		for _, k := range []struct {
			refs []*cref
			kind string
		}{{c.includes, "include"}, {c.prepends, "prepend"}, {c.meta.includes, "extend"}} {
			for _, ref := range slices.Clone(k.refs) {
				if ref.n == nil {
					continue
				}
				if m := r.u.resolve(ref.lex, ref.n).ns; m != nil && m.module {
					r.n = ref.n
					r.hook(c, k.kind, m)
				}
			}
		}
	}
}

var hookOf = map[string]string{"include": "included", "prepend": "prepended", "extend": "extended"}

func (r *mixing) hook(c *ns, kind string, m *ns) {
	if ms := m.meta.methods[hookOf[kind]]; len(ms) == 1 && ms[0].kind == mDef && mixesBelow(ms[0].node.N("body"), map[string]bool{}, false) {
		r.run(ms[0], m, []mval{{kind: mSpace, ns: c}}, nil, nil)
	}
}

// calls follows the calls of such methods among statements n of the body of c (nil: of a file).
func (r *mixing) calls(n *Node, c *ns, lex *lexScope) {
	for _, s := range statements(n) {
		switch s.T {
		case "IfNode", "UnlessNode", "ElseNode", "BeginNode", "ParenthesesNode":
			for _, k := range children(s) {
				if k != nil && (k.T == "StatementsNode" || k.T == "ElseNode" || k.T == "IfNode" && s.T == "IfNode") { // elsif
					r.calls(k, c, lex)
				}
			}
			if s.T == "ParenthesesNode" && s.N("body") != nil {
				r.calls(s.N("body"), c, lex)
			}
		case "CallNode":
			if !r.mixers[s.Str("name")] {
				continue
			}
			t := c
			if on := s.N("receiver"); on != nil && (on.T == "ConstantReadNode" || on.T == "ConstantPathNode") {
				t = r.u.resolve(lex, on).ns
			} else if on != nil && on.T != "SelfNode" {
				continue
			}
			if t != nil {
				r.n = s
				r.send(t, s.Str("name"), s, &menv{self: t, lex: lex})
			}
		}
	}
}

// method is the program's method name that class object t answers (nil: none, or which isn't known).
func (r *mixing) method(t *ns, name string) *method {
	for _, a := range r.u.ancestors(t.meta) {
		if a.ns != nil && len(a.ns.methods[name]) == 1 {
			return a.ns.methods[name][0]
		}
	}
	for _, m := range r.everyone {
		for _, a := range r.u.ancestors(m) {
			if a.ns != nil && len(a.ns.methods[name]) == 1 {
				return a.ns.methods[name][0]
			}
		}
	}
	return nil
}

// send is call n of method name on t, written in e.
func (r *mixing) send(t *ns, name string, n *Node, e *menv) mval {
	m := r.method(t, name)
	if m == nil || m.kind != mDef {
		return mval{}
	}
	var pos []mval
	kws := map[string]mval{}
	for _, a := range callArgs(n) {
		if a.T != "KeywordHashNode" {
			pos = append(pos, r.value(a, e))
			continue
		}
		for _, el := range a.L("elements") {
			if el.T == "AssocNode" && literalName(el.N("key")) != "" {
				kws[literalName(el.N("key"))] = r.value(el.N("value"), e)
			}
		}
	}
	var b *mblock
	if bl := blockOf(n); bl != nil {
		b = &mblock{n: bl, env: e}
	}
	return r.run(m, t, pos, kws, b)
}

// mixingDepth ends methods that call each other on and on.
const mixingDepth = 40

// run is method m run with self t.
func (r *mixing) run(m *method, t *ns, pos []mval, kws map[string]mval, b *mblock) mval {
	again := 0
	for _, n := range r.stack {
		if n == m.node {
			again++
		}
	}
	if again > 1 || len(r.stack) > mixingDepth {
		return mval{}
	}
	r.stack = append(r.stack, m.node)
	defer func() { r.stack = r.stack[:len(r.stack)-1] }()
	e := &menv{vars: map[string]mval{}, self: t, lex: m.lex, block: b}
	if p := m.node.N("parameters"); p != nil {
		for i, q := range append(clip(p.L("requireds")), p.L("optionals")...) {
			switch {
			case q.T != "RequiredParameterNode" && q.T != "OptionalParameterNode": // (a, b): of what isn't known
			case i < len(pos):
				e.vars[q.Str("name")] = pos[i]
			case q.T == "OptionalParameterNode":
				e.vars[q.Str("name")] = r.value(q.N("value"), e)
			}
		}
		for _, q := range p.L("keywords") {
			if v, ok := kws[q.Str("name")]; ok {
				e.vars[q.Str("name")] = v
			} else if q.T == "OptionalKeywordParameterNode" {
				e.vars[q.Str("name")] = r.value(q.N("value"), e)
			}
		}
	}
	return r.value(m.node.N("body"), e)
}

// yield runs block b with args.
func (r *mixing) yield(b *mblock, args []mval, self *ns) mval {
	if b == nil {
		return mval{}
	}
	e := &menv{vars: map[string]mval{}, up: b.env, self: b.env.self, lex: b.env.lex, block: b.env.block}
	if self != nil {
		e.self = self
	}
	if ps := b.n.N("parameters"); ps != nil && ps.T == "BlockParametersNode" && ps.N("parameters") != nil {
		for i, q := range ps.N("parameters").L("requireds") {
			if i < len(args) && q.T == "RequiredParameterNode" {
				e.vars[q.Str("name")] = args[i]
			}
		}
	}
	return r.value(b.n.N("body"), e)
}

// value is what n gives, once what it mixes in is noted.
func (r *mixing) value(n *Node, e *menv) mval {
	if n == nil {
		return mval{kind: mNothing}
	}
	switch n.T {
	case "StatementsNode":
		v := mval{kind: mNothing}
		for _, s := range n.L("body") {
			if v = r.value(s, e); s.T == "ReturnNode" {
				return v
			}
		}
		return v
	case "BeginNode":
		return r.value(n.N("statements"), e)
	case "ParenthesesNode":
		return r.value(n.N("body"), e)
	case "ReturnNode":
		if a := n.N("arguments"); a != nil && len(a.L("arguments")) == 1 {
			return r.value(a.L("arguments")[0], e)
		}
		return mval{kind: mNothing}
	case "NilNode", "FalseNode":
		return mval{kind: mNothing}
	case "TrueNode":
		return mval{kind: mTrue}
	case "SelfNode":
		return mval{kind: mSpace, ns: e.self}
	case "StringNode", "SymbolNode":
		return mval{kind: mText, text: n.Str("unescaped")}
	case "InterpolatedStringNode", "InterpolatedSymbolNode":
		var b strings.Builder
		for _, p := range n.L("parts") {
			v := mval{}
			if p.T == "EmbeddedStatementsNode" {
				v = r.value(p.N("statements"), e)
			} else {
				v = r.value(p, e)
			}
			switch v.kind {
			case mText:
				b.WriteString(v.text)
			case mSpace:
				b.WriteString(v.ns.qn)
			case mUnknown, mRoot, mNothing, mTrue, mList, mEither, mFresh:
				return mval{}
			}
		}
		return mval{kind: mText, text: b.String()}
	case "ArrayNode":
		out := mval{kind: mList}
		for _, x := range n.L("elements") {
			out.list = append(out.list, r.value(x, e))
		}
		return out
	case "LocalVariableReadNode":
		return e.get(n.Str("name"))
	case "LocalVariableWriteNode":
		v := r.value(n.N("value"), e)
		for s := e; s != nil; s = s.up {
			if _, ok := s.vars[n.Str("name")]; ok {
				s.vars[n.Str("name")] = v
				return v
			}
		}
		if e.vars == nil {
			e.vars = map[string]mval{}
		}
		e.vars[n.Str("name")] = v
		return v
	case "InstanceVariableWriteNode", "InstanceVariableOrWriteNode":
		return r.value(n.N("value"), e)
	case "ConstantReadNode", "ConstantPathNode":
		t := r.u.resolve(e.lex, n)
		switch {
		case t.ns != nil:
			return mval{kind: mSpace, ns: t.ns}
		case t.lib == "Object":
			return mval{kind: mRoot}
		case t.c != nil && !t.c.many:
			return r.value(t.c.val, &menv{self: e.self, lex: t.c.lex})
		}
		return mval{}
	case "AndNode":
		l := r.value(n.N("left"), e)
		if l.kind == mNothing {
			return l
		}
		v := r.value(n.N("right"), e)
		if l.truthy() || v.kind == mNothing || v.kind == mSpace { // of a module: it, or nothing
			return v
		}
		return mval{}
	case "OrNode":
		l := r.value(n.N("left"), e)
		if l.truthy() {
			return l
		}
		v := r.value(n.N("right"), e)
		if l.kind == mNothing {
			return v
		}
		return l.or(v)
	case "IfNode", "UnlessNode":
		p, not := r.value(n.N("predicate"), e), n.T == "UnlessNode"
		then, rest := n.N("statements"), "subsequent"
		if not {
			rest = "else_clause"
		}
		other := n.N(rest)
		switch {
		case p.truthy() != not && (p.truthy() || p.kind == mNothing):
			return r.value(then, e)
		case p.truthy() || p.kind == mNothing:
			return r.value(other, e)
		}
		return r.value(then, e).or(r.value(other, e))
	case "ElseNode":
		return r.value(n.N("statements"), e)
	case "YieldNode":
		var args []mval
		if a := n.N("arguments"); a != nil {
			for _, x := range a.L("arguments") {
				args = append(args, r.value(x, e))
			}
		}
		return r.yield(e.block, args, nil)
	case "SingletonClassNode": // class << base
		if v := r.value(n.N("expression"), e); v.kind == mSpace && v.ns.meta != nil {
			r.value(n.N("body"), &menv{up: e, vars: map[string]mval{}, self: v.ns.meta, lex: e.lex})
		}
		return mval{}
	case "CallNode":
		return r.call(n, e)
	}
	return mval{}
}

func (r *mixing) call(n *Node, e *menv) mval {
	name, args, on := n.Str("name"), callArgs(n), mval{kind: mSpace, ns: e.self}
	own := n.N("receiver") == nil || n.N("receiver").T == "SelfNode"
	if r := n.N("receiver"); name == "new" && r != nil && r.T == "ConstantReadNode" && r.Str("name") == "Module" {
		return mval{kind: mFresh}
	}
	if !own {
		on = r.value(n.N("receiver"), e)
	}
	if (name == "send" || name == "public_send" || name == "__send__") && len(args) > 0 {
		if s := r.value(args[0], e); s.kind == mText {
			name, args = s.text, args[1:]
		}
	}
	arg := func(i int) mval {
		if i < len(args) {
			return r.value(args[i], e)
		}
		return mval{}
	}
	b := blockOf(n)
	block := func() *mblock {
		if b == nil {
			return nil
		}
		return &mblock{n: b, env: e}
	}
	if name == "tap" && b != nil {
		r.yield(block(), []mval{on}, nil)
		return on
	}
	switch on.kind {
	case mSpace, mRoot:
		switch name {
		case "const_set":
			return arg(1)
		case "prepend", "include", "extend":
			if on.kind == mRoot {
				return mval{}
			}
			for _, a := range args {
				r.mix(on.ns, name, a, r.value(a, e), e)
			}
			return on
		case "const_defined?", "const_get":
			v := r.constant(on, arg(0))
			if name == "const_defined?" && v.kind == mSpace {
				return mval{kind: mTrue}
			}
			return v
		case "class_eval", "class_exec", "module_eval", "instance_eval":
			if on.kind == mSpace {
				return r.yield(block(), []mval{on}, on.ns)
			}
			return mval{}
		case "!":
			return mval{kind: mNothing}
		}
		if on.kind == mRoot {
			return mval{}
		}
		switch name {
		case "singleton_class":
			if on.ns.meta != nil {
				return mval{kind: mSpace, ns: on.ns.meta}
			}
			return mval{}
		case "name", "to_s":
			if len(args) == 0 && r.methodOf(on.ns, name) == nil && on.ns.of == nil {
				return mval{kind: mText, text: on.ns.qn}
			}
		case "descendants", "subclasses":
			if len(args) == 0 && r.methodOf(on.ns, name) == nil {
				out := mval{kind: mList}
				for _, d := range r.classesBelow(on.ns) {
					out.list = append(out.list, mval{kind: mSpace, ns: d})
				}
				return out
			}
		}
		if on.ns.meta == nil {
			return mval{}
		}
		return r.send(on.ns, name, n, e)
	case mNothing:
		if name == "!" || name == "nil?" {
			return mval{kind: mTrue}
		}
		return mval{kind: mNothing}
	case mText:
		if len(args) == 0 {
			switch name {
			case "to_s", "to_sym", "to_str", "freeze", "dup", "itself", "presence":
				return on
			case "constantize", "safe_constantize":
				return r.constant(mval{kind: mRoot}, on)
			case "camelize":
				return mval{kind: mText, text: r.u.camelize(on.text)}
			case "underscore":
				return mval{kind: mText, text: r.u.underscore(on.text)}
			case "pluralize":
				return mval{kind: mText, text: r.u.plural(on.text)}
			case "singularize":
				return mval{kind: mText, text: r.u.singular(on.text)}
			}
			if f := naming[name]; f != nil {
				return mval{kind: mText, text: f(on.text)}
			}
		}
		if a := arg(0); name == "+" && a.kind == mText {
			return mval{kind: mText, text: on.text + a.text}
		}
		return mval{}
	case mList:
		if p := n.N("block"); p != nil && p.T == "BlockArgumentNode" && p.N("expression") != nil && literalName(p.N("expression")) != "" { // map(&:upcase)
			out := mval{kind: mList}
			mk := maker{n}
			for _, v := range on.list {
				in := &menv{up: e, vars: map[string]mval{" it": v}, self: e.self, lex: e.lex}
				out.list = append(out.list, r.value(mk.call(mk.node("LocalVariableReadNode", field{name: "name", kind: fStr, str: " it"}), literalName(p.N("expression"))), in))
			}
			return out
		}
		switch name {
		case "each", "map", "flat_map", "filter_map", "each_with_object":
			out := mval{kind: mList}
			for _, v := range on.list {
				out.list = append(out.list, r.yield(block(), []mval{v}, nil))
			}
			if name == "each" {
				return on
			}
			return out
		case "compact", "uniq", "to_a", "freeze", "reverse", "dup":
			return on
		}
	case mUnknown, mTrue, mEither, mFresh:
	}
	if b != nil { // it may run, with what isn't known
		r.yield(block(), nil, nil)
	}
	return mval{}
}

// methodOf is the program's own method name of class object t, but one that is asked for where every object has it.
func (r *mixing) methodOf(t *ns, name string) *method {
	if t.meta == nil {
		return nil
	}
	return r.method(t, name)
}

// constant is the constant called name below on.
func (r *mixing) constant(on, name mval) mval {
	if name.kind != mText || name.text == "" {
		return mval{}
	}
	qn := strings.TrimPrefix(name.text, "::")
	if on.kind == mSpace {
		qn = on.ns.qn + "::" + qn
	}
	if c := r.u.nss[qn]; c != nil {
		return mval{kind: mSpace, ns: c}
	}
	if _, core := r.u.l.core.consts[qn]; core || r.u.failed || r.u.consts[qn] != nil {
		return mval{}
	}
	return mval{kind: mNothing} // the program has none
}

// classesBelow are the classes of the program that derive from c.
func (r *mixing) classesBelow(c *ns) []*ns {
	if r.below == nil {
		r.below = map[*ns][]*ns{}
		for _, d := range r.u.order {
			seen := map[*ns]bool{d: true}
			for s, ok := r.u.superOf(d); ok && s.ns != nil && !seen[s.ns]; s, ok = r.u.superOf(s.ns) {
				seen[s.ns] = true
				r.below[s.ns] = append(r.below[s.ns], d)
			}
		}
	}
	return r.below[c]
}

// mix notes that c is given v, as argument a of kind says.
func (r *mixing) mix(c *ns, kind string, a *Node, v mval, e *menv) {
	switch v.kind {
	case mNothing:
		return
	case mFresh:
		if kind == "prepend" {
			r.wrapped(c)
		}
		return
	case mEither:
		for _, o := range v.list {
			r.mix(c, kind, a, o, e)
		}
		return
	case mSpace:
		if !v.ns.module || v.ns == c {
			return
		}
	case mUnknown, mRoot, mTrue, mText, mList:
		ref := &cref{n: a, lex: e.lex}
		if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" { // of a library
			r.add(c, kind, ref)
			return
		}
		if c.open = true; c.meta != nil {
			c.meta.open = true
		}
		c.opened = r.n
		return
	}
	at := maker{r.n}
	if !r.add(c, kind, &cref{n: at.constant(v.ns.qn)}) {
		return
	}
	c.mixins = append(c.mixins, mixin{kind: kind, m: v.ns})
	r.hook(c, kind, v.ns)
}

// wrapped notes the methods that a module made for c, and mixed in before it, may define again: the names that the body of c gives to a method of
// the program that defines methods (request_cache :total). What such a method defines under a name that it makes of one isn't told.
func (r *mixing) wrapped(c *ns) {
	if c.wrapped != nil || c.of != nil {
		return
	}
	c.wrapped = map[string]bool{}
	for _, b := range c.bodies {
		for _, n := range statements(b.n.N("body")) {
			if n.T != "CallNode" || n.N("receiver") != nil && n.N("receiver").T != "SelfNode" {
				continue
			}
			m := r.method(c, n.Str("name"))
			if m == nil || m.kind != mDef || !definesBelow(m.node.N("body")) {
				continue
			}
			for _, a := range callArgs(n) {
				if a.T == "DefNode" {
					c.wrapped[a.Str("name")] = true
				} else if name := literalName(a); name != "" {
					c.wrapped[name] = true
				}
			}
		}
	}
}

// definesBelow reports a call of define_method below n.
func definesBelow(n *Node) bool {
	return n != nil && (n.T == "CallNode" && n.Str("name") == "define_method" || slices.ContainsFunc(children(n), definesBelow))
}

// add adds ref to what c mixes in, once.
func (r *mixing) add(c *ns, kind string, ref *cref) bool {
	to := &c.includes
	if kind == "prepend" {
		to = &c.prepends
	} else if kind == "extend" {
		if c.meta == nil {
			return false
		}
		to = &c.meta.includes
	}
	t := r.u.resolve(ref.lex, ref.n)
	for _, o := range *to {
		if o.n == nil {
			continue
		}
		if w := r.u.resolve(o.lex, o.n); w.ns == t.ns && w.lib == t.lib {
			return false
		}
	}
	*to = append(*to, ref)
	return true
}

// mixingHooks are the methods that Ruby calls as a module is mixed in, and those of a concern's own language (ActiveSupport::Concern), which is read by
// what they mean (decls.go) also where the program changes how they do it: a call of one is none of a method that mixes in.
var mixingHooks = map[string]bool{"included": true, "extended": true, "prepended": true, "inherited": true, "append_features": true,
	"prepend_features": true, "extend_object": true, "class_methods": true, "concerning": true}

// mixers are the names of the program's methods that include, prepend or extend with a module they compute, themselves or by another method
// of the same module.
func (u *unit) mixers() map[string]bool {
	out := map[string]bool{}
	for _, c := range u.order {
		for _, k := range []*ns{c, c.meta} {
			calls := map[string]map[string]bool{} // by method
			mixes := map[string]bool{}
			for name, ms := range k.methods {
				for _, m := range ms {
					if m.kind != mDef {
						continue
					}
					if calls[name] == nil {
						calls[name] = map[string]bool{}
					}
					mixes[name] = mixesBelow(m.node.N("body"), calls[name], true) || mixes[name]
				}
			}
			for more := true; more; {
				more = false
				for name, to := range calls {
					for t := range to {
						if mixes[t] && !mixes[name] {
							mixes[name], more = true, true
						}
					}
				}
			}
			for name, m := range mixes {
				if m && !mixingHooks[name] {
					out[name] = true
				}
			}
		}
	}
	return out
}

// mixesBelow reports a call below n that mixes in a module (computed: one that isn't named there); calls are told the methods called on
// self.
func mixesBelow(n *Node, calls map[string]bool, computed bool) bool {
	if n == nil {
		return false
	}
	found := false
	if n.T == "CallNode" {
		name := n.Str("name")
		if n.N("receiver") == nil {
			calls[name] = true
		}
		args := callArgs(n)
		if (name == "send" || name == "public_send") && len(args) > 0 {
			name, args = literalName(args[0]), args[1:]
		}
		if name == "include" || name == "prepend" || name == "extend" {
			for _, a := range args {
				found = found || !computed || a.T == "LocalVariableReadNode" || a.T == "CallNode"
			}
		}
	}
	for _, c := range children(n) {
		found = mixesBelow(c, calls, computed) || found
	}
	return found
}

// mayStandBefore reports that a module that isn't known may stand before a, one of the ancestors ancs of an object's class, and have method
// name: one that is made for a (wrapped), or one that is mixed into a, or into a class that a is mixed into in front, and one of the program's modules that no class has among its ancestors
// defines the name.
func (u *unit) mayStandBefore(ancs []anc, a *ns, name string) bool {
	if a.wrapped[name] {
		return true
	}
	if u.before == nil { // the classes that this can be so of, and what stands in front of them: few, and asked at every lookup
		u.before = map[*ns]bool{}
		for _, c := range u.order {
			for _, k := range []*ns{c, c.meta} {
				for _, x := range u.ancestors(k) {
					if !k.open {
						break
					}
					if x.ns != nil {
						u.before[x.ns] = true
					}
					if x.ns == k {
						break
					}
				}
			}
		}
	}
	if !u.before[a] {
		return false
	}
	open := a.open
	for i := 0; i < len(ancs) && !open; i++ {
		if c := ancs[i].ns; c != nil && c.open && c != a {
			front := u.ancestors(c)
			at := slices.IndexFunc(front, func(x anc) bool { return x.ns == a })
			open = at >= 0 && at < slices.IndexFunc(front, func(x anc) bool { return x.ns == c })
		}
	}
	if !open {
		return false
	}
	if u.unnamed == nil {
		u.unnamed = map[string]bool{}
		has := map[*ns]bool{}
		for _, d := range u.order {
			if !d.module {
				for _, k := range []*ns{d, d.meta} {
					for _, a := range u.ancestors(k) {
						has[a.ns] = true
					}
				}
			}
		}
		for _, m := range u.order {
			if m.module && !has[m] {
				for n := range m.methods {
					u.unnamed[n] = true
				}
			}
		}
	}
	return u.unnamed[name]
}
