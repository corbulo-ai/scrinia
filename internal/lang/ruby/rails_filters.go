package ruby

import (
	"slices"
	"strconv"
	"strings"
)

// The callbacks of a Rails controller (actionpack abstract_controller/callbacks.rb, activesupport callbacks.rb): a
// class body adds before_action, around_action and after_action filters to the chain it inherits; an action runs behind
// those whose only, except, if and unless let it. A filter is a method of the controller by its name, or a block that runs
// on it. A name added twice stands where it was added last; skip_before_action takes one out.

// filterCalls are the class methods that change the chain: the kind of filter, whether it is put first, whether it is taken out.
var filterCalls = func() map[string]filterCall {
	out := map[string]filterCall{}
	for _, kind := range []string{"before", "around", "after"} {
		for _, noun := range []string{"_action", "_filter"} {
			out[kind+noun] = filterCall{kind: kind}
			out["append_"+kind+noun] = filterCall{kind: kind}
			out["prepend_"+kind+noun] = filterCall{kind: kind, first: true}
			out["skip_"+kind+noun] = filterCall{kind: kind, skip: true}
		}
	}
	return out
}()

type filterCall struct {
	kind        string
	first, skip bool
}

// filter is one filter of a chain.
type filter struct {
	kind  string
	name  string  // the method it names ("": a block's, m)
	m     *method // the block's, or a filter class's own
	when  []actions
	maybe bool // whether it is there, or for which actions, isn't known
	// conds decide as the request comes, all of them. at is the call that stated the last of them
	conds []filterCond
	at    *filterSite
}

// filterSite is the call that adds or skips a filter: where the method that asks its conditions stands.
type filterSite struct {
	n   *Node
	on  *ns
	lex *lexScope
}

// filterCond is a condition of if or unless: a method's name, or a lambda.
type filterCond struct {
	n    *Node
	lex  *lexScope
	name string
	not  bool
}

// actions are the actions a filter is for, or (not) all but them.
type actions struct {
	names []string
	not   bool
}

// allow reports whether action name is one of those when names.
func allow(when []actions, name string) bool {
	for _, a := range when {
		if slices.Contains(a.names, name) == a.not {
			return false
		}
	}
	return true
}

// controllers reads the callback chains of the program's controllers.
type controllers struct {
	u       *unit
	byPath  map[string][]*ns // by the folded name (folded)
	chains  map[*ns][]filter
	reading map[*ns]bool
	running map[*Node]bool
	blocks  map[*Node]*method
	asked   map[askKey]*method
	files   map[*doc]*pfile
}

// chain is controller c's callback chain.
func (r *controllers) chain(c *ns) []filter {
	if fs, ok := r.chains[c]; ok {
		return fs
	}
	if r.reading[c] {
		return nil
	}
	r.reading[c] = true
	var fs []filter
	if s, ok := r.u.superOf(c); ok {
		if s.ns == nil {
			s.ns = r.u.libParent(s.lib)
		}
		if s.ns != nil {
			fs = slices.Clone(r.chain(s.ns))
		}
	}
	for _, b := range c.bodies {
		r.body(b.n.N("body"), &fs, grapeAt{c: c, f: b.f, s: scope{lex: b.lex, on: c}}, c)
	}
	for _, x := range c.mixins {
		for _, b := range r.u.mixinBodies(x) {
			r.body(b.n, &fs, grapeAt{c: c, f: b.f, s: scope{lex: b.lex, on: c}}, x.m)
		}
	}
	r.chains[c] = fs
	return fs
}

// body reads the statements of n, which run with class at.c as self; on is the class or concern they are written in.
func (r *controllers) body(n *Node, fs *[]filter, at grapeAt, on *ns) {
	for _, s := range statements(n) {
		if s.T == "LocalVariableWriteNode" {
			at.s = at.s.with(s.Str("name"), r.u.eval(s.N("value"), at.s))
			continue
		}
		r.statement(s, fs, at, on, false)
	}
}

func (r *controllers) statement(n *Node, fs *[]filter, at grapeAt, on *ns, maybe bool) {
	switch n.T {
	case "CallNode":
		r.call(n, fs, at, on, maybe)
	case "IfNode", "UnlessNode", "ElseNode", "StatementsNode": // decided as the program starts
		for _, c := range children(n) {
			r.statement(c, fs, at, on, true)
		}
	}
}

func (r *controllers) call(n *Node, fs *[]filter, at grapeAt, on *ns, maybe bool) {
	name, recv, b := n.Str("name"), n.N("receiver"), blockOf(n)
	if recv != nil && recv.T != "SelfNode" {
		if b != nil && name == "each" {
			for _, s := range r.u.rounds(n, b, at.s) {
				at.s = s
				r.body(b.N("body"), fs, at, on)
			}
		}
		return
	}
	if fc, ok := filterCalls[name]; ok {
		r.filters(n, fc, fs, at, on, maybe)
		return
	}
	switch name {
	case "include", "extend", "prepend":
		if name != "include" {
			return
		}
		for i := len(callArgs(n)) - 1; i >= 0; i-- {
			a := callArgs(n)[i]
			if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
				if m := r.u.resolve(at.s.lex, a).ns; m != nil && m.module {
					r.included(m, fs, at)
				}
			}
		}
		return
	case "with_options":
		if b != nil {
			at.s = r.u.optioned(n, at.s)
			r.body(b.N("body"), fs, at, on)
		}
		return
	}
	m := r.u.lookup(at.c.meta, name, 0, true).m
	if m == nil || m.kind != mDef || r.running[m.node] || !filtersBelow(m.node) {
		return
	}
	r.running[m.node] = true // it may call itself
	defer delete(r.running, m.node)
	r.body(m.node.N("body"), fs, grapeAt{c: at.c, f: m.file, s: r.u.bound(m.node, n, m.lex, at.s)}, r.home(m, at.c))
}

// home is the class or concern that class method m's filters' blocks belong to: the one it is written in, whose instances
// run them.
func (r *controllers) home(m *method, c *ns) *ns {
	if m.lex == nil {
		return c
	}
	on := m.lex.ns
	if u := r.u.nss[strings.TrimSuffix(on.qn, concernSide)]; u != nil {
		on = u
	}
	return on
}

// filtersBelow reports a call that changes a callback chain below n.
func filtersBelow(n *Node) bool {
	if n.T == "CallNode" {
		if _, ok := filterCalls[n.Str("name")]; ok {
			return true
		}
	}
	return slices.ContainsFunc(children(n), func(c *Node) bool { return c != nil && filtersBelow(c) })
}

// included reads what concern m runs in a class that includes it.
func (r *controllers) included(m *ns, fs *[]filter, at grapeAt) {
	if r.reading[m] {
		return
	}
	r.reading[m] = true
	defer delete(r.reading, m)
	in := grapeAt{c: at.c}
	for _, body := range r.u.includedBodies(m) {
		in.f, in.s = body.f, scope{lex: body.lex, on: at.c}
		r.body(body.n, fs, in, m)
	}
}

// filters applies call n of the chain's methods.
func (r *controllers) filters(n *Node, fc filterCall, fs *[]filter, at grapeAt, on *ns, maybe bool) {
	proto := filter{kind: fc.kind, maybe: maybe}
	opts, all := r.u.optionValues(n, at.s)
	proto.maybe = proto.maybe || !all
	for _, o := range []string{"only", "except"} {
		v, given := opts[o]
		if !given {
			continue
		}
		names, ok := v.texts()
		if !ok {
			proto.maybe = true
			continue
		}
		proto.when = append(proto.when, actions{names: names, not: o == "except"})
	}
	proto.conds = condsOf(opts)
	proto.at = &filterSite{n: n, on: on, lex: at.s.lex}
	var added []filter
	one := func(name string, m *method) {
		f := proto
		f.name, f.m = name, m
		added = append(added, f)
	}
	for _, a := range written(n) {
		switch {
		case a.T == "LambdaNode":
			one("", r.block(a, fc.kind+"_action", at, on))
		case a.T == "CallNode" && (a.Str("name") == "lambda" || a.Str("name") == "proc") && a.N("receiver") == nil && blockOf(a) != nil:
			one("", r.block(blockOf(a), fc.kind+"_action", at, on))
		default:
			if c := r.u.eval(a, at.s); c.known {
				if names, ok := c.texts(); ok {
					for _, name := range names {
						one(name, nil)
					}
					continue
				}
			}
			if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
				if t := r.u.resolve(at.s.lex, a); t.ns != nil { // an object that answers before(controller)
					one("", r.u.lookup(t.ns.meta, fc.kind, 0, false).m)
					continue
				}
			}
			if v := opts; len(v) > 0 && a.T == "LocalVariableReadNode" && r.u.eval(a, at.s).keys != nil {
				continue // its options
			}
			one("", nil) // a filter that is computed
		}
	}
	if b := blockOf(n); b != nil {
		one("", r.block(b, fc.kind+"_action", at, on))
	}
	for _, f := range added {
		at := slices.IndexFunc(*fs, func(o filter) bool { return f.name != "" && o.kind == f.kind && o.name == f.name })
		if fc.skip {
			if at >= 0 {
				r.skip(fs, at, f)
			}
			continue
		}
		if at >= 0 && !f.maybe {
			*fs = slices.Delete(*fs, at, at+1)
		}
		if fc.first {
			*fs = slices.Insert(*fs, 0, f)
		} else {
			*fs = append(*fs, f)
		}
	}
}

// skip takes the filter at i out of the chain where f, the skip's options, says.
func (r *controllers) skip(fs *[]filter, i int, f filter) {
	switch {
	case f.maybe:
		(*fs)[i].maybe = true
	case len(f.when) == 0 && len(f.conds) == 0:
		*fs = slices.Delete(*fs, i, i+1)
	default:
		// each option of the skip is turned round and added on its own (Callback#merge_conditional_options): with
		// `only: :show, if: :c` the filter doesn't run for show, and for the others runs unless c
		o := &(*fs)[i]
		o.when, o.conds = clip(o.when), clip(o.conds)
		for _, w := range f.when {
			o.when = append(o.when, actions{names: w.names, not: !w.not})
		}
		for _, c := range f.conds {
			c.not = !c.not
			o.conds, o.at = append(o.conds, c), f.at
		}
	}
}

// condsOf are the conditions the options if and unless name.
func condsOf(opts map[string]value) []filterCond {
	var out []filterCond
	for _, k := range []string{"if", "unless"} {
		v, given := opts[k]
		if !given {
			continue
		}
		vs := []value{v}
		if v.isList {
			vs = v.list
		}
		for _, v := range vs {
			c := filterCond{not: k == "unless"}
			if name, ok := v.str(); ok {
				c.name = name
			} else if v.n != nil && v.n.T == "LambdaNode" {
				c.n, c.lex = v.n, v.lex
			}
			out = append(out, c)
		}
	}
	return out
}

// asking is the method a controller runs filter f as where conditions decide it, or where its name is no method of the
// program's: it asks them and runs the filter, or hands the name to the controller's method_missing (by). It is the
// library's (Callbacks::Callback), written nowhere in the program.
func (r *controllers) asking(f *filter, by answer) *method {
	conds, at := f.conds, f.at
	k := askKey{n: at.n, name: f.name, m: f.m, by: by}
	for _, c := range conds {
		k.conds += c.name + "\x00"
		if c.n != nil {
			k.conds += strconv.Itoa(int(c.n.S))
		}
		if c.not {
			k.conds += "!"
		}
	}
	if m := r.asked[k]; m != nil {
		return m
	}
	name := f.name
	if name == "" {
		name = f.m.name
	}
	mk := maker{at.n}
	b := mk.call(nil, name)
	if by != byName {
		b = mk.call(nil, "method_missing", mk.symbol(name))
		if by == byEither { // it may have one of the name: which of the two answers isn't said
			b = mk.node("IfNode", nodeField("predicate", mk.call(nil, "respond_to?", mk.symbol(name))), nodeField("statements", mk.body(mk.call(nil, name))),
				nodeField("subsequent", mk.node("ElseNode", nodeField("statements", mk.body(b)))))
		}
	}
	for i := len(conds) - 1; i >= 0; i-- {
		c := conds[i]
		var p *Node
		switch {
		case c.name != "":
			p = mk.call(nil, c.name)
		case c.n != nil:
			p = mk.call(nil, r.block(c.n, name+" condition", grapeAt{s: scope{lex: c.lex}}, at.on).name)
		default: // not said
			p = mk.call(nil, "send", mk.call(nil, "filter"))
		}
		b = mk.cond(p, b, c.not)
	}
	word := name + " if"
	if len(conds) == 0 {
		word = f.kind + "_action " + name
	}
	switch by {
	case byMissing:
		word += " by method_missing"
	case byEither:
		word += " or by method_missing"
	case byName:
	}
	m := r.u.blockMethod(at.on, word, mk.block(mk.body(b)), at.lex, r.files[at.n.doc])
	r.asked[k] = m
	return m
}

// fromModule reports a module of a library among c's ancestors, whose methods aren't known.
func (r *controllers) fromModule(c *ns) bool {
	for _, a := range r.u.ancestors(c) {
		if a.ns == nil && a.lib != "Object" && !strings.HasPrefix(a.lib, "ActionController::") {
			return true
		}
	}
	return false
}

// askKey is one filter asked under one set of conditions, at the call stating them last.
type askKey struct {
	n     *Node
	name  string
	m     *method
	conds string
	by    answer
}

// answer is what answers the name of a filter: a method of the name, the controller's method_missing, or, where a library's
// module among its ancestors may have one of the name, either.
type answer uint8

const (
	byName answer = iota
	byMissing
	byEither
)

// block is the method the controllers of on run block b as.
func (r *controllers) block(b *Node, name string, at grapeAt, on *ns) *method {
	if m := r.blocks[b]; m != nil {
		return m
	}
	m := r.u.blockMethod(on, name, b, at.s.lex, r.files[b.doc])
	r.blocks[b] = m
	r.u.given[b] = m
	return m
}

// before is what runs before action name of controller c, in order: its before and around filters. One by a name
// that no method of the program has, a library's, is the method that calls it.
func (r *controllers) before(c *ns, name string) []step {
	var out []step
	for i := range r.chain(c) {
		f := &r.chains[c][i]
		if f.kind == "after" {
			continue
		}
		if !allow(f.when, name) {
			continue
		}
		m := f.m
		if f.name != "" {
			m = r.u.runs(c, f.name)
		}
		if f.name != "" && (m == nil || len(f.conds) > 0) || m != nil && len(f.conds) > 0 {
			by := byName
			if m == nil && !r.u.answers(c, f.name) && r.u.runs(c, "method_missing") != nil {
				if by = byMissing; r.fromModule(c) {
					by = byEither
				}
			}
			m = r.asking(f, by)
		}
		out = append(out, step{m: m, maybe: f.maybe})
	}
	return out
}

// runs is the program's method that a controller of class c runs by name: the first of its ancestors' (nil: none, or which
// isn't fixed). That a library's module among them has an action or a filter of this name is left out.
func (u *unit) runs(c *ns, name string) *method {
	for _, a := range u.ancestors(c) {
		if a.ns == nil {
			continue
		}
		if ms := a.ns.methods[name]; len(ms) == 1 && !a.ns.loose[name] && !u.mayStandBefore(u.ancestors(c), a.ns, name) {
			return ms[0]
		} else if len(ms) > 0 || a.ns.mayDefine(name) {
			return nil
		}
	}
	return nil
}

// answers reports that a namespace of the program among c's ancestors defines name, however often.
func (u *unit) answers(c *ns, name string) bool {
	for _, a := range u.ancestors(c) {
		if a.ns != nil && (len(a.ns.methods[name]) > 0 || a.ns.loose[name]) {
			return true
		}
	}
	return false
}
