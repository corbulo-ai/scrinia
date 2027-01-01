package ruby

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// The routes of a Rails application (actionpack 8 action_dispatch/routing/mapper.rb): the block of `routes.draw` is run
// on the mapper, and the files draw(:name) names with it. resources, namespace, scope, member and the verbs make a path, a
// controller and an action of names; the controller's class is the name's, with Controller at its end.

// railsLevel is what the innermost resource scope is (Mapper::Scope#scope_level).
type railsLevel uint8

const (
	levelNone railsLevel = iota
	levelResources
	levelResource
	levelCollection
	levelMember
	levelNested
	levelNew
)

// railsResource is a resources or resource being read (Mapper::Resources::Resource).
type railsResource struct {
	path, param, one string // one: the singular of its name
	single           bool
}

// member is the path of one of them below the collection's.
func (r *railsResource) member() string {
	if r.single {
		return r.path
	}
	return r.path + "/:" + r.param
}

func (r *railsResource) nested() string {
	if r.single {
		return r.path
	}
	return r.path + "/:" + r.one + "_" + r.param
}

// railsState is the mapper's scope at a point of the routes: a block works on its own copy.
type railsState struct {
	path         []string
	open         bool // a part of the path is not known
	module       string
	controller   string
	unknown      bool // the controller or its module is not known
	action       string
	level        railsLevel
	res          *railsResource
	only, except *actions
	shallow      bool
	shallowPath  []string
	names        map[string]string // path_names
	via          []string
}

func (s *railsState) below(parts ...string) *railsState {
	c := *s
	c.path = clip(s.path)
	for _, p := range parts {
		if p != "" {
			c.path = append(c.path, p)
		}
	}
	return &c
}

// railsAt is where a statement of the routes stands.
type railsAt struct {
	f    *pfile
	s    scope
	defs map[string]classBody // the methods the routes define for themselves
}

// rails is the reading of the program's routes.
type rails struct {
	u        *unit
	c        *controllers
	files    map[string]*pfile
	concerns map[string]railsConcern
	running  map[*Node]bool
	drawn    map[*pfile]bool
	engines  map[*ns][]mountPoint
}

type railsConcern struct {
	body *Node
	at   railsAt
}

// routeDraw is one `routes.draw do … end`: the application or engine it is called on, and its block.
type routeDraw struct {
	n   *Node
	app *Node
	f   *pfile
}

func (u *unit) readRails() {
	r := &rails{u: u, files: map[string]*pfile{}, running: map[*Node]bool{}, drawn: map[*pfile]bool{}, engines: map[*ns][]mountPoint{}}
	r.c = &controllers{u: u, byPath: map[string][]*ns{}, chains: map[*ns][]filter{}, reading: map[*ns]bool{}, running: map[*Node]bool{},
		blocks: map[*Node]*method{}, asked: map[askKey]*method{}, files: map[*doc]*pfile{}}
	for _, c := range u.order {
		if !c.module && strings.HasSuffix(c.qn, "Controller") {
			k := folded(strings.TrimSuffix(c.qn, "Controller"))
			r.c.byPath[k] = append(r.c.byPath[k], c)
		}
	}
	for _, c := range u.order { // by its file, where a loader makes a module of a folder no file defines (class A::BController in b.rb of x/a)
		if _, p, ok := strings.Cut("/"+c.file, "/controllers/"); ok && !c.module && strings.HasSuffix(c.qn, "Controller") {
			k := folded(strings.TrimSuffix(p, "_controller.rb"))
			if own := folded(strings.TrimSuffix(c.qn, "Controller")); len(r.c.byPath[k]) == 0 && strings.HasSuffix(k, own) {
				r.c.byPath[k] = append(r.c.byPath[k], c)
			}
		}
	}
	var apps, engines []routeDraw
	for _, f := range u.files {
		r.files[f.path], r.c.files[f.d] = f, f
		for _, d := range draws(f.d.tree, f, nil) {
			if d.app != nil && u.resolve(nil, d.app).ns != nil && d.app.Str("name") == "Engine" {
				engines = append(engines, d)
			} else {
				apps = append(apps, d)
			}
		}
	}
	for _, d := range apps {
		r.draw(d, &railsState{})
	}
	for _, d := range engines {
		e := u.resolve(nil, d.app).ns
		at := r.engines[e]
		if len(at) == 0 {
			at = []mountPoint{{}}
		}
		for _, p := range at {
			st := &railsState{module: u.isolated(e), open: p.open}
			r.draw(d, st.below(p.path))
		}
	}
	u.mapper = nil
	for _, f := range u.files { // a routes file that nothing drawn names
		if routesFile.MatchString(f.path) && !r.drawn[f] && !isTestFile(f.path) {
			for _, s := range statements(f.d.tree.N("statements")) {
				if s.T == "CallNode" && s.N("receiver") == nil && s.Str("name") != "require" && s.Str("name") != "require_relative" {
					r.gap(s)
					break
				}
			}
		}
	}
	for _, c := range u.order { // the blocks of the controllers no route leads to
		if !c.module && len(c.bodies) > 0 && strings.HasSuffix(c.qn, "Controller") {
			r.c.chain(c)
		}
	}
}

// routesFile is the path of a file that draw reads.
var routesFile = regexp.MustCompile(`(^|/)config/routes(/.*)?\.rb$`)

// draws are the calls routes.draw below n.
func draws(n *Node, f *pfile, out []routeDraw) []routeDraw {
	if n == nil || n.T == "DefNode" {
		return out
	}
	if n.T == "CallNode" && n.Str("name") == "draw" && blockOf(n) != nil {
		if on := n.N("receiver"); on != nil && on.T == "CallNode" && on.Str("name") == "routes" {
			d := routeDraw{n: n, f: f}
			if a := on.N("receiver"); a != nil && a.T == "ConstantPathNode" {
				d.app = a
			}
			return append(out, d)
		}
	}
	for _, c := range children(n) {
		out = draws(c, f, out)
	}
	return out
}

// isolated is the module the routes of engine e are in: the one its isolate_namespace names.
func (u *unit) isolated(e *ns) string {
	for _, b := range e.bodies {
		for _, s := range statements(b.n.N("body")) {
			if s.T == "CallNode" && s.Str("name") == "isolate_namespace" && len(callArgs(s)) == 1 {
				if t := u.resolve(b.lex, callArgs(s)[0]); t.ns != nil {
					return t.ns.qn
				}
			}
		}
	}
	return ""
}

func (r *rails) draw(d routeDraw, st *railsState) {
	r.concerns, r.u.mapper = map[string]railsConcern{}, map[string]value{}
	r.drawn[d.f] = true
	r.body(blockOf(d.n).N("body"), st, railsAt{f: d.f, defs: map[string]classBody{}})
}

func (r *rails) body(n *Node, st *railsState, at railsAt) {
	for _, s := range statements(n) {
		switch s.T {
		case "LocalVariableWriteNode":
			at.s = at.s.with(s.Str("name"), r.u.eval(s.N("value"), at.s))
		case "DefNode":
			at.defs[s.Str("name")] = classBody{n: s, f: at.f}
		default:
			r.statement(s, st, at)
		}
	}
}

func (r *rails) statement(n *Node, st *railsState, at railsAt) {
	switch n.T {
	case "CallNode":
		r.call(n, st, at)
	case "InstanceVariableWriteNode":
		r.u.mapper[n.Str("name")] = r.u.eval(n.N("value"), at.s)
	case "IfNode", "UnlessNode", "ElseNode", "BeginNode", "ParenthesesNode", "StatementsNode", "CaseNode", "WhenNode":
		// what stands under a condition is there or not as the program starts: the registration keeps the condition above it
		var not *Node // the branch that a value the routes set themselves leaves out
		if n.T == "IfNode" || n.T == "UnlessNode" {
			or := "subsequent"
			if n.T == "UnlessNode" {
				or = "else_clause"
			}
			if v := r.u.eval(n.N("predicate"), at.s); v.truth {
				if not = n.N("statements"); v.is == (n.T == "IfNode") {
					not = n.N(or)
				}
			}
		}
		for _, c := range children(n) {
			switch {
			case c == not && not != nil:
			case c.T == "StatementsNode":
				r.body(c, st, at)
			default:
				r.statement(c, st, at)
			}
		}
	}
}

// routing are the mapper's methods read here; those with a block hold more routes.
var routing = map[string]bool{"resources": true, "resource": true, "namespace": true, "scope": true, "member": true, "collection": true,
	"new": true, "nested": true, "shallow": true, "constraints": true, "defaults": true, "controller": true, "concern": true,
	"concerns": true, "draw": true, "root": true, "match": true, "mount": true, "get": true, "post": true, "put": true, "patch": true,
	"delete": true, "options": true, "connect": true, "with_options": true}

// passing are the calls whose block holds routes as if it stood outside: the mapper's own, and those of Devise
// (devise/rails/routes.rb), which add a condition on the request.
var passing = map[string]bool{"nested": true, "constraints": true, "defaults": true, "authenticate": true,
	"authenticated": true, "unauthenticated": true, "devise_scope": true, "as": true}

// silent are the calls that register no route.
var silent = map[string]bool{"direct": true, "resolve": true, "require": true, "require_relative": true, "puts": true, "raise": true,
	"default_url_options": true, "define_singleton_method": true, "get_route": true, "proc": true, "lambda": true, "redirect": true}

func (r *rails) call(n *Node, st *railsState, at railsAt) {
	name, recv, b := n.Str("name"), n.N("receiver"), blockOf(n)
	if recv != nil && recv.T != "SelfNode" && (recv.T != "LocalVariableReadNode" || !routing[name]) {
		if b != nil && routesBelow(b) {
			for _, s := range r.u.rounds(n, b, at.s) {
				in := at
				in.s = s
				r.body(b.N("body"), st, in)
			}
		}
		return
	}
	if d, ok := at.defs[name]; ok {
		r.own(n, d, st, at)
		return
	}
	if verb := grapeVerbs[name]; verb != "" && verb != "HEAD" || name == "match" || name == "connect" {
		r.match(n, verb, st, at)
		return
	}
	opts, all := r.u.optionValues(n, at.s)
	var body *Node
	if b != nil {
		body = b.N("body")
	}
	switch name {
	case "resources", "resource":
		r.resources(n, name == "resource", written(n), opts, all, body, st, at)
	case "namespace":
		in := st.below()
		in.level, in.res = levelNone, nil
		if st.level == levelResources || st.level == levelResource {
			in = r.nested(st)
			in.level, in.res = levelNone, nil
		}
		seg, ok := r.u.first(written(n), at.s)
		mod := seg
		if v, given := opts["module"]; given {
			mod, _ = v.str()
			in.unknown = in.unknown || !v.known && !isNil(n, "module")
		}
		p := seg
		if v, given := opts["path"]; given {
			var known bool
			p, known = v.str()
			in.open = in.open || !known && !isNil(n, "path")
		} else {
			in.open = in.open || !ok
		}
		in.unknown = in.unknown || !ok && opts["module"].text == ""
		in = in.below(p)
		in.module = joinName(in.module, mod)
		in.shallowPath = in.path
		delete(opts, "path")
		delete(opts, "module")
		r.scoped(in, opts, all)
		r.body(body, in, at)
	case "scope":
		in := st.below()
		for _, a := range written(n) {
			s, ok := r.u.eval(a, at.s).str()
			in.open = in.open || !ok
			in = in.below(s)
		}
		if v, given := opts["path"]; given {
			s, ok := v.str()
			in.open = in.open || !ok && !isNil(n, "path")
			in = in.below(s)
		}
		r.scoped(in, opts, all)
		r.body(body, in, at)
	case "controller":
		in := st.below()
		s, ok := r.u.first(written(n), at.s)
		in.controller, in.unknown = s, in.unknown || !ok
		r.body(body, in, at)
	case "with_options":
		at.s = r.u.optioned(n, at.s)
		r.body(body, st, at)
	case "member", "collection", "new":
		if st.res == nil {
			r.gap(n)
			return
		}
		r.body(body, r.on(st, name), at)
	case "shallow":
		in := st.below()
		in.shallow = true
		r.body(body, in, at)
	case "concern":
		if k, ok := r.u.first(written(n), at.s); ok && body != nil && len(written(n)) == 1 {
			r.concerns[k] = railsConcern{body, at}
		} else if body != nil || len(written(n)) > 1 {
			r.gap(n)
		}
	case "concerns":
		var names []string
		for _, a := range written(n) {
			ns, ok := r.u.eval(a, at.s).texts()
			if !ok {
				r.gap(n)
			}
			names = append(names, ns...)
		}
		r.use(n, names, st)
	case "draw":
		r.file(n, st, at)
	case "root":
		in := st.below()
		if st.level == levelResources || st.level == levelResource {
			in = r.on(st, "collection")
		}
		if as := written(n); len(as) > 0 {
			opts["to"] = r.u.eval(as[0], at.s)
		}
		r.route(n, []string{"GET"}, "", "", opts, in)
	case "mount":
		r.mount(n, opts, st, at)
	default:
		switch {
		case silent[name]:
		case passing[name]:
			in := st.below()
			r.scoped(in, opts, true)
			r.body(body, in, at)
		case r.file(n, st, at):
		default: // a library's macro (devise_for, use_doorkeeper) or the program's
			r.gap(n)
			if body != nil && routesBelow(b) {
				r.body(body, st, at)
			}
		}
	}
}

// isNil reports that option name of call n is written nil or false: it is known to be none.
func isNil(n *Node, name string) bool {
	for _, a := range callArgs(n) {
		if a.T != "KeywordHashNode" {
			continue
		}
		for _, e := range a.L("elements") {
			if e.T == "AssocNode" && literalName(e.N("key")) == name {
				return e.N("value").T == "NilNode" || e.N("value").T == "FalseNode"
			}
		}
	}
	return false
}

// first is the text the first of args is.
func (u *unit) first(args []*Node, s scope) (string, bool) {
	if len(args) == 0 {
		return "", false
	}
	return u.eval(args[0], s).str()
}

func joinName(module, name string) string {
	switch {
	case module == "":
		return name
	case name == "":
		return module
	}
	return module + "/" + name
}

// routesBelow reports a call of the mapper's below n.
func routesBelow(n *Node) bool {
	if n.T == "CallNode" && n.N("receiver") == nil && routing[n.Str("name")] {
		return true
	}
	return slices.ContainsFunc(children(n), func(c *Node) bool { return c != nil && c.T != "DefNode" && routesBelow(c) })
}

// own reads a method the routes define for themselves where it is called.
func (r *rails) own(n *Node, d classBody, st *railsState, at railsAt) {
	if r.running[d.n] || !routesBelow(d.n) {
		return
	}
	r.running[d.n] = true // it may call itself
	defer delete(r.running, d.n)
	r.body(d.n.N("body"), st, railsAt{f: d.f, s: r.u.bound(d.n, n, nil, at.s), defs: at.defs})
}

// file reads the routes file a call names, draw(:name) or a method of the program that evaluates it as draw does; false:
// it names none.
func (r *rails) file(n *Node, st *railsState, at railsAt) bool {
	args := written(n)
	draw := n.Str("name") == "draw"
	name, ok := r.u.first(args, at.s)
	if !ok || len(args) != 1 {
		if draw {
			r.gap(n)
		}
		return draw
	}
	root := at.f.path
	if i := strings.Index("/"+root, "/config/routes"); i >= 0 {
		root = ("/" + root)[:i]
	} else {
		root = path.Dir(root)
	}
	f := r.files[strings.TrimPrefix(path.Join(root, "config/routes", name+".rb"), "/")]
	if f == nil || !draw && !r.u.evaluatesFiles(n.Str("name")) {
		if draw {
			r.gap(n)
		}
		return draw
	}
	r.drawn[f] = true
	if tree := f.d.tree; !r.running[tree] {
		r.running[tree] = true
		r.body(tree.N("statements"), st, railsAt{f: f, defs: at.defs})
		delete(r.running, tree)
	}
	return true
}

// evaluatesFiles reports a method name of the program in a file that evaluates text on its self.
func (u *unit) evaluatesFiles(name string) bool {
	for _, c := range u.order {
		for _, m := range c.methods[name] {
			if evaluates(m.file.d.tree) {
				return true
			}
		}
	}
	return false
}

func evaluates(n *Node) bool {
	if n == nil {
		return false
	}
	if n.T == "CallNode" && n.Str("name") == "instance_eval" && n.N("receiver") == nil && len(callArgs(n)) > 0 {
		return true
	}
	return slices.ContainsFunc(children(n), evaluates)
}

// scoped sets in in what the options of a scope state.
func (r *rails) scoped(in *railsState, opts map[string]value, all bool) {
	if v, given := opts["module"]; given {
		m, ok := v.str()
		in.module, in.unknown = joinName(in.module, m), in.unknown || !ok
	}
	if v, given := opts["controller"]; given {
		c, ok := v.str()
		in.controller, in.unknown = c, in.unknown || !ok
	}
	if v, given := opts["action"]; given {
		in.action, _ = v.str()
	}
	if _, given := opts["shallow"]; given {
		in.shallow = true
	}
	if v, given := opts["via"]; given {
		in.via, _ = v.texts()
	}
	if v := opts["path_names"]; v.keys != nil {
		names := map[string]string{}
		for k, n := range in.names {
			names[k] = n
		}
		for i, k := range v.keys {
			names[k.text] = v.vals[i].text
		}
		in.names = names
	}
	in.only, in.except = actionsOf(opts, "only", in.only), actionsOf(opts, "except", in.except)
	in.open = in.open || !all
}

func actionsOf(opts map[string]value, name string, above *actions) *actions {
	v, given := opts[name]
	if !given {
		return above
	}
	if names, ok := v.texts(); ok {
		return &actions{names: names}
	}
	return above
}

// on is the scope of the collection, of a member or of a new one of the resource read.
func (r *rails) on(st *railsState, level string) *railsState {
	switch level {
	case "member":
		in := st.below()
		if st.shallow && len(st.shallowPath) < len(st.path) {
			in.path = clip(st.shallowPath)
		}
		in = in.below(st.res.member())
		in.level = levelMember
		return in
	case "new":
		in := st.below(st.res.path, st.name("new"))
		in.level = levelNew
		return in
	}
	in := st.below(st.res.path)
	in.level = levelCollection
	return in
}

// name is the word the path has for action name (path_names).
func (s *railsState) name(name string) string {
	if n, ok := s.names[name]; ok {
		return n
	}
	return name
}

// nested is the scope of what belongs to one of the resource read.
func (r *rails) nested(st *railsState) *railsState {
	in := st.below()
	if st.shallow && len(st.shallowPath) < len(st.path) {
		in.path = clip(st.shallowPath)
	}
	in = in.below(st.res.nested())
	in.level = levelNested
	return in
}

// resources reads resources or resource (single) of the names written, one after the other.
func (r *rails) resources(n *Node, single bool, names []*Node, opts map[string]value, all bool, body *Node, st *railsState, at railsAt) {
	outer := st
	if st.level == levelResources || st.level == levelResource {
		outer = r.nested(st)
	}
	for _, a := range names {
		name, ok := r.u.eval(a, at.s).str()
		if !ok {
			r.gap(n)
		}
		in := outer.below()
		in.open = in.open || !ok
		rest := map[string]value{}
		for k, v := range opts {
			switch k {
			case "controller", "path":
			default:
				rest[k] = v
			}
		}
		r.scoped(in, rest, all)
		_, only := opts["only"]
		_, except := opts["except"]
		switch {
		case only && !except:
			in.except = nil
		case except && !only:
			in.only = nil
		}
		res := &railsResource{path: name, param: "id", one: r.u.singular(name), single: single}
		in.controller, in.unknown = name, in.unknown || !ok
		if single {
			res.one, in.controller = name, r.u.plural(name)
		}
		if v, given := opts["path"]; given {
			p, ok := v.str()
			res.path, in.open = strings.Trim(p, "/"), in.open || !ok
		}
		if v, given := opts["controller"]; given {
			c, ok := v.str()
			in.controller, in.unknown = c, in.unknown || !ok
		}
		if v, given := opts["param"]; given {
			res.param, _ = v.str()
		}
		in.res, in.level = res, levelResources
		if single {
			in.level = levelResource
		}
		in.action = ""
		if body != nil {
			inner := in.below()
			inner.only, inner.except = in.only, in.except
			r.body(body, inner, at)
		}
		if v, given := opts["concerns"]; given {
			names, ok := v.texts()
			if !ok {
				r.gap(n)
			}
			r.use(n, names, in)
		}
		r.standard(n, in, at, opts)
	}
	if len(names) == 0 {
		r.gap(n)
	}
	r.keep(n)
}

// standard registers the actions a resource has unless only and except leave them out.
func (r *rails) standard(n *Node, st *railsState, at railsAt, opts map[string]value) {
	for _, k := range []string{"only", "except"} {
		if v, given := opts[k]; given {
			if _, ok := v.texts(); !ok && !isNil(n, k) {
				r.gap(n) // which are left out isn't known
			}
		}
	}
	for _, a := range []struct{ level, action, verb string }{{"collection", "index", "GET"}, {"collection", "create", "POST"},
		{"new", "new", "GET"}, {"member", "edit", "GET"}, {"member", "show", "GET"}, {"member", "update", "PATCH"},
		{"member", "update", "PUT"}, {"member", "destroy", "DELETE"}} {
		if st.res.single && a.action == "index" || st.only != nil && !slices.Contains(st.only.names, a.action) ||
			st.except != nil && slices.Contains(st.except.names, a.action) {
			continue
		}
		in := r.on(st, a.level)
		if a.action == "edit" {
			in = in.below(st.name("edit"))
		}
		r.add(n, []string{a.verb}, in, in.controller, a.action, false)
	}
}

// use reads the routes of the concerns named where they are used.
func (r *rails) use(n *Node, names []string, st *railsState) {
	for _, k := range names {
		c, ok := r.concerns[k]
		if !ok || r.running[c.body] {
			if !ok {
				r.gap(n)
			}
			continue
		}
		r.running[c.body] = true
		r.body(c.body, st, c.at)
		delete(r.running, c.body)
	}
}

// shorthand is a path that names its controller and action itself (Mapper#using_match_shorthand?).
var shorthand = regexp.MustCompile(`^/?[-\w]+/[-\w/]+$`)

// plainAction is a path that is its action's name too (Mapper#add_route).
var plainAction = regexp.MustCompile(`^[\w\-/]+$`)

const formatPart = "(.:format)"

// match reads a verb or match: one route for each path it is given.
func (r *rails) match(n *Node, verb string, st *railsState, at railsAt) {
	opts, all := r.u.optionValues(n, at.s)
	verbs := []string{verb}
	if verb == "" {
		verbs = st.via
		if v, given := opts["via"]; given {
			verbs, _ = v.texts()
			verbs = clip(verbs)
			for i, v := range verbs {
				if verbs[i] = strings.ToUpper(v); v == "all" {
					verbs[i] = grapeAnyMethod
				}
			}
		}
		if len(verbs) == 0 {
			verbs = []string{grapeAnyMethod}
		}
	}
	if v, given := opts["on"]; given {
		on, _ := v.str()
		if st.res == nil || on != "member" && on != "collection" && on != "new" {
			r.gap(n)
			return
		}
		st = r.on(st, on)
	} else if st.level == levelResources {
		st = r.nested(st)
	} else if st.level == levelResource {
		st = r.on(st, "member")
	}
	if !all {
		st = st.below()
		st.unknown = true // an option not known may name the controller
	}
	paths := written(n)
	found := false
	for _, a := range callArgs(n) { // get "a" => "c#b"
		if a.T != "KeywordHashNode" {
			continue
		}
		for _, e := range a.L("elements") {
			if e.T == "AssocNode" && e.N("key").T != "SymbolNode" {
				if p, ok := r.u.eval(e.N("key"), at.s).str(); ok {
					opts["to"] = r.u.eval(e.N("value"), at.s)
					r.route(n, verbs, p, "", opts, st)
				} else {
					r.gap(n)
				}
				found = true
			}
		}
	}
	for _, a := range paths {
		if a.T == "LocalVariableReadNode" && r.u.eval(a, at.s).keys != nil {
			continue // its options
		}
		v := r.u.eval(a, at.s)
		ps, ok := v.texts()
		if !ok {
			r.gap(n)
		}
		for _, p := range ps {
			if a.T != "SymbolNode" {
				r.route(n, verbs, p, "", withAction(opts, p), st)
				continue
			}
			if o, given := opts["path"]; given {
				t, ok := o.str()
				in := st.below()
				in.open = in.open || !ok
				r.route(n, verbs, t, p, opts, in)
				continue
			}
			r.route(n, verbs, p, p, opts, st)
		}
		found = true
	}
	if !found {
		r.gap(n)
	}
}

// withAction is opts for a path written as a text p, which names its action as a symbol does but is never the path of one of
// the resource's own.
func withAction(opts map[string]value, p string) map[string]value {
	out := map[string]value{textPath: text(strings.TrimSuffix(p, formatPart))}
	for k, v := range opts {
		out[k] = v
	}
	return out
}

// textPath is where withAction leaves the path.
const textPath = " path"

// route registers path p, written for the action named, below st: the option to, or the names, say what answers.
func (r *rails) route(n *Node, verbs []string, p, named string, opts map[string]value, st *railsState) {
	in := st.below()
	bare := strings.TrimSuffix(p, formatPart)
	canonical := named == p && (st.level == levelMember || st.level == levelCollection || st.level == levelNew) &&
		slices.Contains([]string{"index", "create", "new", "show", "update", "destroy"}, named)
	switch {
	case canonical:
	case named == p && named != "":
		in = in.below(st.name(bare))
	default:
		in = in.below(bare)
		named, _ = opts[textPath].str()
	}
	if f := opts["format"]; f.truth && f.is && len(in.path) > 0 { // a path that has to end with one
		in.path[len(in.path)-1] += ".:format"
	}
	controller, action := st.controller, st.action
	if v, given := opts["controller"]; given {
		c, ok := v.str()
		controller, in.unknown = c, in.unknown || !ok
	}
	if v, given := opts["action"]; given {
		a, ok := v.str()
		action, in.unknown = a, in.unknown || !ok
	}
	other := false
	if to, given := opts["to"]; given {
		t, ok := to.str()
		switch c, a, cut := strings.Cut(t, "#"); {
		case !ok:
			other = true // another application, a redirect, or a computed name
		case cut:
			if c != "" {
				controller = c
			}
			action = a
		default:
			action = t
		}
	} else if _, given := opts["action"]; !given && st.action == "" {
		_, own := opts["controller"]
		switch {
		case shorthand.MatchString(bare) && !strings.Contains(bare, ":"):
			t := strings.ReplaceAll(strings.TrimPrefix(bare, "/"), "-", "_")
			i := strings.LastIndex(t, "/")
			action = t[i+1:]
			if !own && st.controller == "" || !own {
				controller = t[:i]
			}
		case plainAction.MatchString(named) && !strings.Contains(named, "/"):
			action = strings.ReplaceAll(named, "-", "_")
		}
	}
	r.add(n, verbs, in, controller, action, other)
}

// add registers the action of a controller at the path of st for each of verbs (other: something else answers).
func (r *rails) add(n *Node, verbs []string, st *railsState, controller, action string, other bool) {
	chain := []step{{}}
	if !other && !st.unknown && controller != "" && action != "" {
		if strings.HasPrefix(controller, "/") {
			controller = controller[1:]
		} else {
			controller = joinName(st.module, controller)
		}
		if cs := r.c.byPath[folded(controller)]; len(cs) == 1 {
			chain = r.c.before(cs[0], action)
			m := r.u.runs(cs[0], action)
			chain = append(chain, step{m: m})
		}
	}
	w := r.u.webAt(n)
	for _, v := range verbs {
		w.add(registration{owner: railsRoutes, name: "add_route", verb: v, path: railsPath(st.path), open: st.open, chain: chain})
	}
}

// optional is where a part of a path that may be left out begins, with the slash before it.
var optional = regexp.MustCompile(`/(\(+)/?`)

// allOptional is a path of nothing but parts that may be left out.
var allOptional = regexp.MustCompile(`^/(\(+[^)]+\)){1,}$`)

// railsPath is the path of parts as the mapper writes it (Mapper.normalize_path): the slash before a part that may be left
// out is in it.
func railsPath(parts []string) string {
	p := urlPath(parts...)
	if allOptional.MatchString(p) {
		return p
	}
	return optional.ReplaceAllString(p, "$1/")
}

// railsRoutes is the class whose method registers a route (catalog/rails).
const railsRoutes = "ActionDispatch::Routing::RouteSet"

// gap says that call n may register routes that aren't known.
func (r *rails) gap(n *Node) {
	w := r.u.webAt(n)
	w.add(registration{owner: railsRoutes, name: "add_route", verb: grapeAnyMethod, open: true, chain: []step{{}}})
	r.keep(n)
}

// keep leaves call n standing beside its registrations.
func (r *rails) keep(n *Node) { r.u.webAt(n).keep = true }

// mount registers another application at a path; a class of the program's routes itself is read there.
func (r *rails) mount(n *Node, opts map[string]value, st *railsState, at railsAt) {
	put := func(app *Node, p value) {
		in := st.below()
		if st.level == levelResources {
			in = r.nested(st)
		}
		s, ok := p.str()
		in = in.below(s)
		in.open = in.open || !ok
		point := mountPoint{path: railsPath(in.path), open: in.open}
		if app.T == "ConstantReadNode" || app.T == "ConstantPathNode" {
			t := r.u.resolve(at.s.lex, app)
			if t.ns != nil && r.u.isGrape(t.ns) {
				r.u.mountedAt[t.ns] = append(r.u.mountedAt[t.ns], point)
				return
			}
			if t.ns != nil && app.Str("name") == "Engine" {
				r.engines[t.ns] = append(r.engines[t.ns], point)
				return
			}
			if t.ns != nil {
				if m := r.u.lookup(t.ns.meta, "call", 0, false).m; m != nil { // a Rack application
					r.u.webAt(n).add(registration{owner: railsRoutes, name: "add_route", verb: grapeAnyMethod, path: point.path, open: point.open,
						chain: []step{{m: m}}})
					return
				}
			}
		}
		r.add(n, []string{grapeAnyMethod}, in, "", "", true)
	}
	if as := written(n); len(as) > 0 {
		put(as[0], opts["at"])
		return
	}
	for _, a := range callArgs(n) {
		for _, e := range a.L("elements") {
			if e.T == "AssocNode" && literalName(e.N("key")) == "" {
				put(e.N("key"), r.u.eval(e.N("value"), at.s))
			}
		}
	}
}
