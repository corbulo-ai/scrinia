package ruby

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Web frameworks' own languages: a class body or a routes file whose calls register what answers a request (grape.go,
// rails_routes.go). Such code is run by the library with a self and an order that only the library's rules fix, so it is
// read here as the library reads it, once the program's classes are known. What is read becomes ordinary code: the block
// that answers a request is a method of the class of objects the library runs it on, and the call that registers it
// is the library's own registration, passed the request method, the whole path, what runs before and what answers.

// registration is one route as the library ends up registering it, by the method registering it there (owner, name).
type registration struct {
	owner, name string
	verb        string // the request method, upper case; ANY for every one
	path        string
	open        bool   // the path is not known: a part of it is computed
	chain       []step // what runs before the handler, in order, then the handler
}

// step is what a registration runs: a method (nil: one the program does not hold), and whether it is
// not known that it is there.
type step struct {
	m     *method
	maybe bool
}

// later is a call by which the library is given methods it runs at another time than before a handler.
type later struct {
	owner, name string
	m           *method
}

// fieldRegistration is a field of a query language's schema with what answers it (nil: not known).
type fieldRegistration struct {
	path string
	open bool // the field's name isn't known
	m    *method
}

// webCall is what a call of a framework's language does, in place of the call as written: its registrations (none: it
// declares, as define_method does).
type webCall struct {
	routes []registration
	later  []later
	fields []fieldRegistration
	unread []([2]string) // code of libraries that nothing is known of, by the class that has it and a name
	runs   []*method     // methods it calls on its receiver, and no others of their names
	keep   bool          // the call stands too, after them: its block holds more of the language
}

// webAt is what the framework's call n does, made on first use.
func (u *unit) webAt(n *Node) *webCall {
	if u.web == nil {
		u.web = map[*Node]*webCall{}
	}
	w := u.web[n]
	if w == nil {
		w = &webCall{}
		u.web[n] = w
	}
	return w
}

// add records route r, once.
func (w *webCall) add(r registration) {
	for _, o := range w.routes {
		if o.verb == r.verb && o.path == r.path && o.open == r.open && len(o.chain) == len(r.chain) {
			same := true
			for i := range o.chain {
				same = same && o.chain[i] == r.chain[i]
			}
			if same {
				return
			}
		}
	}
	w.routes = append(w.routes, r)
}

// readFrameworks reads the web frameworks' own languages, the program's classes being declared and no ancestors asked.
func (u *unit) readFrameworks() {
	u.records = &records{u: u, tables: map[*ns]string{}, assocs: map[*ns]map[string]*association{}, scopes: map[*ns]map[string]bool{}}
	u.mountedAt = map[*ns][]mountPoint{}
	u.readRails()
	u.readGrape()
	u.readPolicies()
	u.readGraphQL()
	u.readJobs()
	u.readCallbacks()
}

// mountPoint is a path a routes file mounts an application at.
type mountPoint struct {
	path string
	open bool
}

// webCallAt is call n as a framework's language reads it (nil: it is no call of one).
func (x *fn) webCallAt(n *Node) *ctree.Expr {
	w := x.u.web[n]
	if w == nil {
		return nil
	}
	at := site(n)
	str := func(s string) *ctree.Expr {
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("String"), Lit: model.LitString, Text: s}
	}
	var calls []*ctree.Expr
	call := func(owner, name string, args ...*ctree.Expr) {
		calls = append(calls, x.libCall(at, x.selfExpr(at), owner, name, append([]*ctree.Expr{nilLit(at)}, args...), nil, unknown()))
	}
	for _, r := range w.routes {
		path := str(r.path)
		if r.open {
			path = x.opaqueValue(at, rowDynamicSend, model.ReasonDynamicName)
		}
		args := []*ctree.Expr{str(r.verb), path}
		for i, s := range r.chain {
			if s.m != nil {
				args = append(args, methodRef(at, s.m))
			}
			if s.m == nil || s.maybe {
				o := x.opaqueValue(at, rowDynamicSend, model.ReasonDynamicName)
				o.Spread = i < len(r.chain)-1 // what else runs before the handler, or whether this one does, isn't known
				args = append(args, o)
			}
		}
		call(r.owner, r.name, args...)
	}
	for _, f := range w.fields {
		path, m := str(f.path), x.opaqueValue(at, rowOpenCall, model.ReasonOutsideCode)
		if f.open {
			path = x.opaqueValue(at, rowDynamicSend, model.ReasonDynamicName)
		}
		if f.m != nil {
			m = methodRef(at, f.m)
		}
		call(metaName(graphqlMember), graphqlRegister, path, m)
	}
	for _, l := range w.later {
		call(l.owner, l.name, methodRef(at, l.m))
	}
	for _, l := range w.unread { // a call of what isn't known, by the name of whose it is
		calls = append(calls, &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: rowOpenCall, Reason: model.ReasonOutsideCode, Type: unknown(), Call: true,
			Recv: x.selfExpr(at), Sym: ctree.Sym{Kind: ctree.SymMethod, Name: l[0] + "." + l[1]}, Args: []*ctree.Expr{nilLit(at)}})
	}
	for _, m := range w.runs {
		pos, _ := x.arguments(callArgs(n))
		on := x.selfExpr(at)
		if r := n.N("receiver"); r != nil {
			on = x.value(r)
		}
		calls = append(calls, &ctree.Expr{Kind: ctree.ExprCall, Site: at, Type: unknown(), Recv: on, Sym: methodSym(m),
			Args: append([]*ctree.Expr{nilLit(at)}, pos...), Static: true})
	}
	if w.keep {
		x.u.web[n] = nil // the call as written
		calls = append(calls, x.call(n))
		x.u.web[n] = w
	}
	e := nilLit(at)
	for i := len(calls) - 1; i >= 0; i-- {
		if e.Kind == ctree.ExprLit {
			e = calls[i]
			continue
		}
		e = &ctree.Expr{Kind: ctree.ExprSeq, Site: at, Type: unknown(), X: calls[i], Y: e}
	}
	return e
}

// constPath is a reference to the library constant path (A::B), as written in document d.
func constPath(d *doc, path string) *Node {
	var n *Node
	for _, name := range strings.Split(path, "::") {
		t := "ConstantPathNode"
		n = &Node{T: t, doc: d, fields: []field{{name: "parent", kind: fNode, node: n}, {name: "name", kind: fStr, str: name}}}
		if n.fields[0].node == nil {
			n.fields[0].kind = fNull
		}
	}
	return n
}

// within reports that node n holds node of the same file.
func (n *Node) within(of *Node) bool { return n.doc == of.doc && n.S >= of.S && n.E <= of.E }

// undeclare takes back the methods of file f declared in block b, whose definee the library fixes: they are declared
// again on it.
func (u *unit) undeclare(f *pfile, b *Node) {
	kept := f.methods[:0:0]
	for _, m := range f.methods {
		if !m.node.within(b) {
			kept = append(kept, m)
			continue
		}
		in := u.top
		if m.owner != nil {
			in = m.owner.methods
		}
		var left []*method
		loose := false
		for _, o := range in[m.name] {
			if o != m {
				o.ord = uint32(len(left))
				left = append(left, o)
				loose = loose || o.loose
			}
		}
		if len(left) == 0 {
			delete(in, m.name)
		} else {
			in[m.name] = left
		}
		if m.owner != nil && !loose {
			delete(m.owner.loose, m.name)
		}
	}
	f.methods = kept
}

// statements are the statements of a body: a StatementsNode, a BeginNode's, or none.
func statements(n *Node) []*Node {
	switch {
	case n == nil:
		return nil
	case n.T == "StatementsNode":
		return n.L("body")
	case n.T == "BeginNode":
		return statements(n.N("statements"))
	}
	return []*Node{n}
}

// blockOf is the block written with call n (nil: none, or a value passed as one).
func blockOf(n *Node) *Node {
	if b := n.N("block"); b != nil && b.T == "BlockNode" {
		return b
	}
	return nil
}

// optionValues are the keyword arguments of call n by name, those of a hash passed with ** among them. all is false where a
// name is not known.
func (u *unit) optionValues(n *Node, s scope) (out map[string]value, all bool) {
	out, all = map[string]value{}, true
	if v, ok := s.env[withOptions]; ok { // those of the with_options around it, which its own replace
		all = addOptions(out, v) && v.keys != nil
	}
	for i, a := range callArgs(n) {
		if a.T == "LocalVariableReadNode" && i == len(callArgs(n))-1 { // a hash held by a local, passed last
			if v := u.eval(a, s); v.keys != nil {
				all = addOptions(out, v) && all
			}
		}
		if a.T != "KeywordHashNode" && a.T != "HashNode" {
			continue
		}
		for _, e := range a.L("elements") {
			switch e.T {
			case "AssocNode":
				k, ok := u.eval(e.N("key"), s).str()
				if !ok {
					all = false
					continue
				}
				out[k] = u.eval(e.N("value"), s)
			case "AssocSplatNode":
				v := s.env["**"] // the caller's, passed on without a name
				if e.N("value") != nil {
					v = u.eval(e.N("value"), s)
				}
				if v.keys == nil {
					all = false
					continue
				}
				all = addOptions(out, v) && all
			}
		}
	}
	return out, all
}

// withOptions is what a scope holds the options of the with_options around it as (ActiveSupport's Object#with_options).
const withOptions = "with_options"

// optioned is the scope in the block of with_options call n.
func (u *unit) optioned(n *Node, s scope) scope {
	given, all := u.optionValues(n, s)
	v := value{known: all, keys: []value{}}
	for _, k := range sortedNames(given) {
		v.keys, v.vals = append(v.keys, text(k)), append(v.vals, given[k])
	}
	if !all {
		v.keys = append(v.keys, value{})
		v.vals = append(v.vals, value{})
	}
	return s.with(withOptions, v)
}

func addOptions(out map[string]value, v value) bool {
	all := true
	for i, k := range v.keys {
		if t, ok := k.str(); ok {
			out[t] = v.vals[i]
		} else {
			all = false
		}
	}
	return all
}

// written are the arguments of call n but its keywords.
func written(n *Node) []*Node {
	var out []*Node
	for _, a := range callArgs(n) {
		if a.T != "KeywordHashNode" {
			out = append(out, a)
		}
	}
	return out
}

// methodRef is method m as a value, bound to no receiver.
func methodRef(at ctree.Site, m *method) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprFuncRef, Site: at, Type: libType("UnboundMethod"), Sym: methodSym(m)}
}

// unused is name, or the first of it with a number that no method of c has: a method the library makes of a block is told
// from the others by its name alone.
func (c *ns) unused(name string) string {
	out := name
	for i := 2; len(c.methods[out]) > 0; i++ {
		out = name + " " + strconv.Itoa(i)
	}
	return out
}

// blockMethod makes block or lambda b, which a library runs with an instance of class on as its self, a method of on
// called name. What it reads of the locals around it is open, as in define_method's block.
func (u *unit) blockMethod(on *ns, name string, b *Node, lex *lexScope, f *pfile) *method {
	name = on.unused(name)
	m := &method{name: name, owner: on, kind: mDefine, node: blockCall(b), lex: lex, file: f, vis: model.VisibilityPublic, site: site(b)}
	on.methods[name] = append(on.methods[name], m)
	f.methods = append(f.methods, m)
	(&decls{u: u, f: f, known: map[string]bool{}}).walk(b.N("body"), dctx{lex: lex, definee: on, inDef: true, ivars: on})
	return m
}

// blockCall is a call with block b, as define_method's is read.
func blockCall(b *Node) *Node {
	return &Node{T: "CallNode", S: b.S, E: b.E, doc: b.doc, fields: []field{{name: "block", kind: fNode, node: b}}}
}

// rounds are the scopes in which block b of call n on a value runs: one for each element of a list or a hash the
// program writes, else one with the block's parameters not known.
func (u *unit) rounds(n, b *Node, s scope) []scope {
	var names []string
	if ps := b.N("parameters"); ps != nil && ps.T == "BlockParametersNode" && ps.N("parameters") != nil {
		for _, p := range ps.N("parameters").L("requireds") {
			name := ""
			if p.T == "RequiredParameterNode" {
				name = p.Str("name")
			}
			names = append(names, name)
		}
	}
	rows := [][]value{nil}
	if r := n.N("receiver"); r != nil && n.Str("name") == "each" {
		if v := u.eval(r, s); v.isList || v.keys != nil {
			rows = nil
			for _, e := range v.list {
				if e.isList && len(names) > 1 {
					rows = append(rows, e.list)
				} else {
					rows = append(rows, []value{e})
				}
			}
			for i := range v.keys {
				rows = append(rows, []value{v.keys[i], v.vals[i]})
			}
		}
	}
	var out []scope
	for _, row := range rows {
		in := s
		for i, name := range names {
			v := value{}
			if i < len(row) {
				v = row[i]
			}
			if name != "" {
				in = in.with(name, v)
			}
		}
		out = append(out, in)
	}
	return out
}

// bound is the scope of def d's body run by call n, written in s: its parameters are what the call passes.
func (u *unit) bound(d, n *Node, lex *lexScope, s scope) scope {
	in := scope{lex: lex, on: s.on}
	p := d.N("parameters")
	if p == nil {
		return in
	}
	args := written(n)
	for i, q := range append(append([]*Node{}, p.L("requireds")...), p.L("optionals")...) {
		switch {
		case q.T != "RequiredParameterNode" && q.T != "OptionalParameterNode":
		case i < len(args):
			in = in.with(q.Str("name"), u.eval(args[i], s))
		case q.T == "OptionalParameterNode":
			in = in.with(q.Str("name"), u.eval(q.N("value"), in))
		}
	}
	if r := p.N("rest"); r != nil && r.T == "RestParameterNode" {
		v := value{known: true, isList: true}
		for i := len(p.L("requireds")) + len(p.L("optionals")); i < len(args); i++ {
			v.list = append(v.list, u.eval(args[i], s))
		}
		if name := r.Str("name"); name != "" {
			in = in.with(name, v)
		}
	}
	given, all := u.optionValues(n, s)
	for _, q := range p.L("keywords") {
		if v, ok := given[q.Str("name")]; ok {
			in = in.with(q.Str("name"), v)
			delete(given, q.Str("name"))
		} else if q.T == "OptionalKeywordParameterNode" && all {
			in = in.with(q.Str("name"), u.eval(q.N("value"), in))
		}
	}
	if k := p.N("keyword_rest"); k != nil && k.T == "KeywordRestParameterNode" && all {
		v := value{known: true, keys: []value{}}
		for _, name := range sortedNames(given) {
			v.keys, v.vals = append(v.keys, text(name)), append(v.vals, given[name])
		}
		if name := k.Str("name"); name != "" {
			in = in.with(name, v)
		} else {
			in = in.with("**", v)
		}
	}
	return in
}

// includedBodies are the bodies module m runs in a class that includes it: a concern's included block, and the block of
// class_eval in its self.included; before them those of the concerns that a concern includes itself.
func (u *unit) includedBodies(m *ns) []classBody { return u.includedOf(m, nil) }

// prependedBodies are the bodies concern m runs in a class that prepends it: its prepended block.
func (u *unit) prependedBodies(m *ns) []classBody {
	var out []classBody
	for _, b := range m.bodies {
		for _, s := range statements(b.n.N("body")) {
			if s.T == "CallNode" && s.N("receiver") == nil && s.Str("name") == "prepended" && blockOf(s) != nil {
				out = append(out, classBody{n: blockOf(s).N("body"), lex: b.lex, f: b.f})
			}
		}
	}
	return out
}

// mixinBodies are the bodies that the module of x runs in the class it is mixed into.
func (u *unit) mixinBodies(x mixin) []classBody {
	switch x.kind {
	case "include":
		return u.includedBodies(x.m)
	case "prepend":
		return u.prependedBodies(x.m)
	}
	return nil
}

func (u *unit) includedOf(m *ns, above []*ns) []classBody {
	var out []classBody
	for _, b := range m.bodies {
		for _, s := range statements(b.n.N("body")) {
			if !m.concern || s.T != "CallNode" || s.N("receiver") != nil || s.Str("name") != "include" {
				continue
			}
			for _, a := range callArgs(s) {
				if a.T == "ConstantReadNode" || a.T == "ConstantPathNode" {
					if o := u.resolve(b.lex, a).ns; o != nil && o != m && o.module && !slices.Contains(above, o) {
						out = append(out, u.includedOf(o, append(clip(above), m))...)
					}
				}
			}
		}
	}
	add := func(b classBody, call *Node) {
		if bl := blockOf(call); bl != nil {
			out = append(out, classBody{n: bl.N("body"), lex: b.lex, f: b.f})
		}
	}
	for _, b := range m.bodies {
		for _, s := range statements(b.n.N("body")) {
			switch {
			case s.T == "CallNode" && s.N("receiver") == nil && s.Str("name") == "included":
				add(b, s)
			case s.T == "DefNode" && s.N("receiver") != nil && s.N("receiver").T == "SelfNode" && s.Str("name") == "included":
				for _, e := range statements(s.N("body")) {
					if e.T == "CallNode" && (e.Str("name") == "class_eval" || e.Str("name") == "class_exec") {
						add(b, e)
					} else if own := onParameter(e, s); own != nil { // base.before_save :x
						out = append(out, classBody{n: own, lex: b.lex, f: b.f})
					}
				}
			}
		}
	}
	return out
}

// onParameter is call n on the first parameter of def d, as the class that it is given calls it on itself (nil: it is none).
func onParameter(n, d *Node) *Node {
	p := d.N("parameters")
	if n.T != "CallNode" || p == nil || len(p.L("requireds")) != 1 {
		return nil
	}
	r, q := n.N("receiver"), p.L("requireds")[0]
	if r == nil || r.T != "LocalVariableReadNode" || q.T != "RequiredParameterNode" || r.Str("name") != q.Str("name") {
		return nil
	}
	own := *n
	own.fields = nil
	for _, f := range n.fields {
		if f.name == "receiver" {
			f = nullField(f.name)
		}
		own.fields = append(own.fields, f)
	}
	return &own
}

// queryArgument is the value of a keyword argument that a query from outside gives, or, where the program calls the method
// itself, other, which isn't known. The name of parameter n is that of the argument; the rest of them (**args) is read by name as the
// parameters of a request are.
func (x *fn) queryArgument(at ctree.Site, n *Node, other *ctree.Expr) *ctree.Expr {
	args, t := []*ctree.Expr{nilLit(at)}, unknown()
	if n.T == "KeywordRestParameterNode" {
		t = libType("ActionController::Parameters")
	} else {
		args = append(args, &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: libType("Symbol"), Lit: model.LitString, Text: n.Str("name")})
	}
	given := x.libCall(at, x.selfExpr(at), graphqlMember, graphqlArgument, args, nil, t)
	return &ctree.Expr{Kind: ctree.ExprCond, Site: at, Type: t, X: x.opaqueValue(at, rowOpenCall, model.ReasonOutsideCode), Then: given, Else: other}
}
