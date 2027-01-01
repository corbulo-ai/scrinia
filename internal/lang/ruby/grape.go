package ruby

import (
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Grape (grape 2.x lib/grape/dsl/routing.rb, inside_route.rb, callbacks.rb, helpers.rb, lib/grape/endpoint.rb,
// lib/grape/api/instance.rb, lib/grape/util/inheritable_setting.rb). The body of a class below Grape::API is a script:
//   - a verb (get, post, …) or route registers its block for the request method and the path that the prefix, the
//     version (in the path unless `using` says otherwise) and the enclosing namespaces give it;
//   - the block, and those of before, before_validation, after_validation, after and finally, run on a Grape::Endpoint
//     that is extended with the modules helpers names and the ones made of its blocks (Endpoint#initialize,
//     Helpers.helpers);
//   - an endpoint has the settings that stand before it: its namespaces', its class's, those of the class it derives from,
//     and of the class that mounts it. So a before runs before each endpoint written after it in its scope.

// grapeVerbs are the methods registering an endpoint (Grape::DSL::Routing), with the request method.
var grapeVerbs = map[string]string{"get": "GET", "post": "POST", "put": "PUT", "head": "HEAD", "delete": "DELETE", "options": "OPTIONS",
	"patch": "PATCH"}

// grapeSpaces are the methods whose block is a scope below the path they are given.
var grapeSpaces = map[string]bool{"namespace": true, "group": true, "resource": true, "resources": true, "segment": true, "route_param": true}

// grapeBefore are the callbacks run before an endpoint, in the order of the phases they run in.
var grapeBefore = map[string]int{"before": 0, "before_validation": 1, "after_validation": 2}

// grapeLater are the callbacks run after an endpoint, or when it raises.
var grapeLater = map[string]bool{"after": true, "finally": true, "rescue_from": true}

// The classes of Grape the rules name (catalog/grape).
const (
	grapeClass     = "#<Class:Grape::API::Instance>"
	grapeEndpoint  = "Grape::Endpoint"
	grapeAnyMethod = "ANY"
	// grapeRegister is the name given here to what route does in the end (Endpoint.new and @endpoints <<): a class of the
	// program may define route and call the library's with super
	grapeRegister = "register_endpoint"
)

// grapeState are the settings at a point of the script. A namespace works on its own copy.
type grapeState struct {
	prefix   string
	versions []string // in the path; nil: none
	segs     []string // the namespaces' paths, from the outermost mounting class in
	own      int      // how many of segs are of classes mounting this one
	open     bool     // a part of the path so far is not known
	before   [3][]*method
	helpers  []*cref // outermost first
	mine     int     // how many of helpers are of classes mounting this one
	at       string  // the path a Rails application mounts the outermost class at
	plain    bool    // the settings of a superclass are read: its endpoints aren't its subclass's
}

func (s *grapeState) copy() *grapeState {
	c := *s
	c.versions, c.segs, c.helpers = clip(s.versions), clip(s.segs), clip(s.helpers)
	for i := range s.before {
		c.before[i] = clip(s.before[i])
	}
	return &c
}

// clip is s with no room, so that an append makes a list of its own.
func clip[T any](s []T) []T { return s[:len(s):len(s)] }

// grape is the reading of the program's Grape classes.
type grape struct {
	u         *unit
	apis      map[*ns]bool
	mounted   map[*ns]bool
	mounting  map[*ns]bool // the classes being read, outermost first: a class mounted in itself is read once
	endpoints map[*ns]*ns
	methods   map[grapeKey]*method
	modules   map[*Node]*ns  // the modules made of blocks given to helpers
	read      map[*ns]bool   // the classes read
	running   map[*Node]bool // the program's class methods being read
}

type grapeKey struct {
	n  *Node
	on *ns
}

// at is where a statement of a script stands.
type grapeAt struct {
	c *ns // the class whose script it is
	f *pfile
	s scope
}

func (u *unit) isGrape(c *ns) bool {
	if c.module {
		return false
	}
	libs := u.libAncestors(c)
	return libs["Grape::API"] || libs["Grape::API::Instance"]
}

func (u *unit) readGrape() {
	g := &grape{u: u, apis: map[*ns]bool{}, mounted: map[*ns]bool{}, mounting: map[*ns]bool{}, endpoints: map[*ns]*ns{},
		methods: map[grapeKey]*method{}, modules: map[*Node]*ns{}, read: map[*ns]bool{}, running: map[*Node]bool{}}
	var apis []*ns
	for _, c := range u.order {
		if len(c.bodies) > 0 && u.isGrape(c) {
			g.apis[c] = true
			apis = append(apis, c)
		}
	}
	for _, c := range apis {
		for _, b := range c.bodies {
			g.mounts(b.n.N("body"), scope{lex: b.lex})
		}
	}
	for _, c := range apis {
		if g.mounted[c] {
			continue
		}
		if len(u.mountedAt[c]) == 0 {
			g.class(c, &grapeState{})
		}
		for _, p := range u.mountedAt[c] {
			g.class(c, &grapeState{at: p.path, open: p.open})
		}
	}
	for _, c := range apis { // mounted only by one another
		g.class(c, nil)
	}
}

// mounts notes the classes mounted below n.
func (g *grape) mounts(n *Node, s scope) {
	if n == nil {
		return
	}
	if n.T == "CallNode" && n.Str("name") == "mount" && n.N("receiver") == nil {
		for _, m := range g.mountees(n, s) {
			if m.c != nil {
				g.mounted[m.c] = true
			}
		}
	}
	for _, c := range children(n) {
		g.mounts(c, s)
	}
}

// mountee is one application a mount names: a Grape class of the program (c), or another; and the path it is put at.
type mountee struct {
	c    *ns
	path *Node
}

func (g *grape) mountees(n *Node, s scope) []mountee {
	var out []mountee
	for _, a := range callArgs(n) {
		if a.T != "KeywordHashNode" && a.T != "HashNode" {
			out = append(out, mountee{c: g.api(a, s)})
			continue
		}
		for _, e := range a.L("elements") {
			if e.T == "AssocNode" && e.N("key").T != "SymbolNode" { // with: its configuration
				out = append(out, mountee{c: g.api(e.N("key"), s), path: e.N("value")})
			}
		}
	}
	return out
}

func (g *grape) api(n *Node, s scope) *ns {
	if n.T != "ConstantReadNode" && n.T != "ConstantPathNode" {
		return nil
	}
	if c := g.u.resolve(s.lex, n).ns; c != nil && g.apis[c] {
		return c
	}
	return nil
}

// class reads class c mounted with settings st (nil: only where no mount has read it).
func (g *grape) class(c *ns, st *grapeState) {
	if g.mounting[c] || st == nil && g.read[c] {
		return
	}
	g.read[c] = true
	if st == nil {
		st = &grapeState{}
	}
	g.mounting[c] = true
	defer delete(g.mounting, c)
	st.own, st.mine = len(st.segs), len(st.helpers)
	var above []*ns
	for a, ok := g.u.superOf(c); ok && a.ns != nil && a.ns != c && len(above) < len(g.u.order); a, ok = g.u.superOf(a.ns) {
		above = append(above, a.ns)
	}
	st.plain = true
	for i := len(above) - 1; i >= 0; i-- {
		g.script(above[i], st)
	}
	st.plain = false
	g.script(c, st)
}

func (g *grape) script(c *ns, st *grapeState) {
	for _, b := range c.bodies {
		g.body(b.n.N("body"), st, grapeAt{c: c, f: b.f, s: scope{lex: b.lex, on: c}})
	}
}

// body reads the statements of n in order, each with the settings and the locals those before it left.
func (g *grape) body(n *Node, st *grapeState, at grapeAt) {
	for _, s := range statements(n) {
		if s.T == "LocalVariableWriteNode" {
			at.s = at.s.with(s.Str("name"), g.u.eval(s.N("value"), at.s))
			continue
		}
		g.statement(s, st, at)
	}
}

func (g *grape) statement(n *Node, st *grapeState, at grapeAt) {
	switch n.T {
	case "CallNode":
		g.call(n, st, at)
	case "IfNode", "UnlessNode", "ElseNode", "BeginNode", "ParenthesesNode", "StatementsNode", "CaseNode", "WhenNode":
		// what stands under a condition is there or not as the program starts: the registration keeps the condition above it
		for _, c := range children(n) {
			if c.T == "StatementsNode" {
				g.body(c, st, at)
			} else {
				g.statement(c, st, at)
			}
		}
	}
}

func (g *grape) call(n *Node, st *grapeState, at grapeAt) {
	name, r, b := n.Str("name"), n.N("receiver"), blockOf(n)
	if r != nil && r.T != "SelfNode" {
		if b != nil && scriptBelow(b) {
			for _, s := range g.u.rounds(n, b, at.s) {
				at.s = s
				g.body(b.N("body"), st, at)
			}
		}
		return
	}
	args := written(n)
	switch {
	case grapeVerbs[name] != "":
		if b != nil {
			g.endpoint(n, []string{grapeVerbs[name]}, true, args, st, at)
		}
	case name == "route" && b != nil && len(args) > 0:
		verbs, ok := g.u.eval(args[0], at.s).texts()
		for i, v := range verbs {
			if verbs[i] = strings.ToUpper(v); v == "any" || v == "*" {
				verbs[i] = grapeAnyMethod
			}
		}
		if !ok {
			verbs = []string{grapeAnyMethod}
		}
		g.endpoint(n, verbs, ok, args[1:], st, at)
	case grapeSpaces[name]:
		if b == nil {
			return
		}
		in := st.copy()
		if len(args) > 0 {
			seg, ok := g.u.eval(args[0], at.s).str()
			if name == "route_param" {
				seg = ":" + seg
			}
			in.segs, in.open = append(in.segs, seg), in.open || !ok
		}
		g.body(b.N("body"), in, at)
	case name == "version":
		on := st
		if b != nil {
			on = st.copy()
		}
		on.versions = nil
		opts, _ := g.u.optionValues(n, at.s)
		using, given := opts["using"]
		if u, _ := using.str(); !given || u == "path" {
			for _, a := range args {
				vs, ok := g.u.eval(a, at.s).texts()
				on.versions, on.open = append(on.versions, vs...), on.open || !ok
			}
		}
		if b != nil {
			g.body(b.N("body"), on, at)
		}
	case name == "prefix" && len(args) == 1:
		p, ok := g.u.eval(args[0], at.s).str()
		st.prefix, st.open = p, st.open || !ok
	case name == "helpers":
		g.helpers(n, b, args, st, at)
	case name == "mount":
		g.mount(n, st, at)
	case name == "include" || name == "extend":
		for _, a := range args {
			if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
				if m := g.u.resolve(at.s.lex, a).ns; m != nil {
					g.included(m, st, at)
				}
			}
		}
	default:
		if phase, ok := grapeBefore[name]; ok && b != nil {
			m := g.method(n, name, b, st, at)
			st.before[phase] = append(st.before[phase], m)
			return
		}
		if grapeLater[name] && b != nil {
			m := g.method(n, name, b, st, at)
			w := g.u.webAt(n)
			for _, l := range w.later {
				if l.m == m {
					return
				}
			}
			w.later = append(w.later, later{owner: grapeClass, name: name, m: m})
			return
		}
		g.own(n, name, st, at)
	}
}

// scriptBelow reports a call of Grape's language that scopes or registers below n.
func scriptBelow(n *Node) bool {
	if n.T == "CallNode" && n.N("receiver") == nil {
		name := n.Str("name")
		if name == "mount" || n.N("block") != nil && (grapeVerbs[name] != "" || grapeSpaces[name] || name == "route" || name == "before") {
			return true
		}
	}
	for _, c := range children(n) {
		if c.T != "DefNode" && scriptBelow(c) {
			return true
		}
	}
	return false
}

// included reads what module m runs in a class that includes it.
func (g *grape) included(m *ns, st *grapeState, at grapeAt) {
	for _, b := range g.u.includedBodies(m) {
		g.body(b.n, st, grapeAt{c: at.c, f: b.f, s: scope{lex: b.lex, on: at.c}})
	}
}

// own reads the program's own class method called in a script, which may register endpoints itself.
func (g *grape) own(n *Node, name string, st *grapeState, at grapeAt) {
	m := g.u.lookup(at.c.meta, name, 0, true).m
	if m == nil || m.kind != mDef || !scriptBelow(m.node) || g.running[m.node] {
		return
	}
	g.running[m.node] = true // it may call itself
	defer delete(g.running, m.node)
	g.body(m.node.N("body"), st, grapeAt{c: at.c, f: m.file, s: g.u.bound(m.node, n, m.lex, at.s)})
}

// helpers adds the modules a helpers names, and the one its block is the body of.
func (g *grape) helpers(n, b *Node, args []*Node, st *grapeState, at grapeAt) {
	for _, a := range args {
		r := &cref{lex: at.s.lex}
		if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
			r.n = a
		}
		st.helpers = append(st.helpers, r)
	}
	if b == nil {
		g.on(st, at)
		return
	}
	mod := g.modules[n]
	if mod == nil {
		mod = g.u.namespace(g.u.fresh("#<Helpers:"+at.c.qn+">"), true, at.f, site(n))
		g.modules[n] = mod
		g.u.undeclare(at.f, b)
		(&decls{u: g.u, f: at.f, known: map[string]bool{}}).walk(b.N("body"), dctx{lex: at.s.lex, definee: mod, body: true,
			vis: &visState{def: model.VisibilityPublic}, ivars: mod.meta})
		g.u.webAt(n)
	}
	st.helpers = append(st.helpers, &cref{n: constPath(n.doc, mod.qn)})
	g.on(st, at)
}

// on is the class of the endpoints of the class read: Grape::Endpoint's, extended with the helpers st names and those
// named before for it. A before runs on the endpoint the request is for, so it has the helpers written after it too.
func (g *grape) on(st *grapeState, at grapeAt) *ns {
	e := g.endpoints[at.c]
	if e == nil {
		e = g.u.namespace(g.u.fresh("#<Endpoint:"+at.c.qn+">"), false, at.f, site(at.c.bodies[0].n))
		e.super = &cref{n: constPath(at.f.d, grapeEndpoint)}
		g.endpoints[at.c] = e
	}
	have := map[*Node]bool{}
	for _, r := range e.includes {
		have[r.n] = true
	}
	for i, h := range st.helpers {
		if h.n == nil || !have[h.n] {
			if i < st.mine { // of a class mounting it: below its own
				e.includes = append([]*cref{h}, e.includes...)
			} else {
				e.includes = append(e.includes, h)
			}
			have[h.n] = true
		}
	}
	return e
}

// fresh is name, or the first of it with a number that no namespace of the program has.
func (u *unit) fresh(name string) string {
	for i, qn := 2, name; ; i++ {
		if u.nss[qn] == nil {
			return qn
		}
		qn = strings.TrimSuffix(name, ">") + " " + strconv.Itoa(i) + ">"
	}
}

// method is the method an endpoint of st runs block b of call n as.
func (g *grape) method(n *Node, name string, b *Node, st *grapeState, at grapeAt) *method {
	on := g.on(st, at)
	k := grapeKey{b, on}
	if m := g.methods[k]; m != nil {
		return m
	}
	name = on.unused(name)
	m := &method{name: name, owner: on, kind: mDefine, node: n, lex: at.s.lex, file: at.f, vis: model.VisibilityPublic, site: site(n)}
	on.methods[name] = append(on.methods[name], m)
	at.f.methods = append(at.f.methods, m)
	(&decls{u: g.u, f: at.f, known: map[string]bool{}}).walk(b.N("body"), dctx{lex: at.s.lex, definee: on, inDef: true, ivars: on})
	g.methods[k] = m
	g.u.webAt(n)
	return m
}

// endpoint registers the block of n for each request method and path (verbsKnown: verbs are all of them).
func (g *grape) endpoint(n *Node, verbs []string, verbsKnown bool, args []*Node, st *grapeState, at grapeAt) {
	if st.plain {
		return
	}
	paths, open := []string{""}, st.open || !verbsKnown
	if len(args) > 0 {
		ps, ok := g.u.eval(args[0], at.s).texts()
		if !ok {
			ps, open = []string{""}, true
		}
		if len(ps) > 0 {
			paths = ps
		}
	}
	label := urlPath(append(clip(st.segs[st.own:]), paths[0])...)
	if open {
		label = "?"
	}
	m := g.method(n, strings.Join(verbs, "|")+" "+label, blockOf(n), st, at)
	var chain []step
	for _, ms := range st.before {
		for _, b := range ms {
			chain = append(chain, step{m: b})
		}
	}
	chain = append(chain, step{m: m})
	versions := st.versions
	if len(versions) == 0 {
		versions = []string{""}
	}
	w := g.u.webAt(n)
	for _, v := range versions {
		for _, p := range paths {
			full := urlPath(append(append([]string{st.at, st.prefix, v}, st.segs...), p)...)
			for _, verb := range verbs {
				w.add(registration{owner: grapeClass, name: grapeRegister, verb: verb, path: full, open: open, chain: chain})
			}
		}
	}
}

// mount reads the classes a mount names below the path here; another application answers at its path.
func (g *grape) mount(n *Node, st *grapeState, at grapeAt) {
	if st.plain {
		return
	}
	for _, m := range g.mountees(n, at.s) {
		in := st.copy()
		if m.path != nil {
			p, ok := g.u.eval(m.path, at.s).str()
			in.segs, in.open = append(in.segs, p), in.open || !ok
		}
		if m.c != nil {
			g.class(m.c, in)
			continue
		}
		w := g.u.webAt(n)
		w.add(registration{owner: grapeClass, name: grapeRegister, verb: grapeAnyMethod, path: urlPath(append(append([]string{in.at, in.prefix}, in.versions...), in.segs...)...),
			open: in.open, chain: []step{{}}})
	}
}

// urlPath is the path of parts, each with or without slashes round it.
func urlPath(parts ...string) string {
	var b strings.Builder
	for _, p := range parts {
		if p = strings.Trim(p, "/"); p != "" {
			b.WriteString("/" + p)
		}
	}
	if b.Len() == 0 {
		return "/"
	}
	return b.String()
}
