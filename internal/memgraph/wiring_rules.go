package memgraph

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog/fronts"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A program may state what is asked before its routes by their paths, in a configuration (fronts.Rules): the first rule whose paths
// match the request decides. It is read for each route by the route's own path: a rule that certainly matches is what stands in front,
// one that may (a variable of the path against a word of the pattern) is named as open. What belongs together is told by the module a
// file is in: the program's folder of sources.

// pathRule is one rule: its paths, the request method it is for ("": any), and what it asks.
type pathRule struct {
	paths   []string
	unknown bool   // some of its paths are not read
	method  string // upper case
	asks    bool
	name    string // what it asks, as written
	at      string
}

// ruleChain is one chain of rules, or what no filter runs for.
type ruleChain struct {
	module  string
	at      string
	rules   []pathRule
	scope   []string // the paths it is for (nil: all)
	narrow  bool     // it is for some, which are not read
	filters []front
	open    []string
}

// inside is a callback registered for paths.
type inside struct {
	module        string
	fronts        []front
	at            string
	with, without []string
	unknown       bool
}

type callback struct {
	module string
	f      front
	name   string // the library type it is of
	class  string
	made   bool
	inner  bool
}

// appRules is what a program configures in front of its routes, read once.
type appRules struct {
	chains    []*ruleChain
	callbacks []callback
	insides   []inside
	beside    []beside
	turnedOn  map[string]bool // the modules with a class that turns the methods' checks on
}

// beside is a registered type of fronts.Rules.Beside, and where.
type beside struct{ name, at string }

// moduleOf is the folder of the program a place is in: what stands before its folder of sources.
func moduleOf(place string) string {
	if i := strings.Index(place, "/src/"); i >= 0 {
		return place[:i]
	}
	return ""
}

// nameCalled is the last part of what call op i of b is a call of, whether its type is known or not.
func nameCalled(b *model.Body, i model.OpIx) string {
	switch k := b.Ops.Kind[i]; {
	case k == model.OpCall:
		return lastName(b, calledSym(b, i))
	case k == model.OpOpaqueCall:
		return lastName(b, b.Opaques.Sym[b.Ops.A[i]])
	}
	return ""
}

func (c *wrapper) rulesOf(fw fronts.Framework) *appRules {
	if c.app != nil {
		return c.app
	}
	r := fw.Rules
	c.app = &appRules{turnedOn: map[string]bool{}}
	c.readGlobalWrites()
	for x := range c.w.Fn {
		aw, i, ok := c.row(uint32(x))
		if !ok || aw.Kind[i] != model.ItemRegister {
			continue
		}
		f, op := c.opOfItem(uint32(x))
		name := lastName(f.b, calledSym(f.b, op))
		if slices.Contains(r.Beside, name) {
			c.app.beside = append(c.app.beside, beside{name: name, at: c.place(c.node[x])})
			continue
		}
		if aw.Framework[i] != fw.ID {
			continue
		}
		form, outer := r.Callbacks[name]
		inForm, inner := r.Inside[name]
		if !outer && !inner {
			continue
		}
		if inner {
			form = inForm
		}
		for _, h := range c.handlersOf(uint32(x)) {
			if c.gr.libraryNode(h) {
				continue
			}
			at := c.place(c.node[x])
			made := false
			if args := callArgs(f.b, op); len(args) > 1 {
				t, _ := c.dotted(f, args[1])
				made = t == r.Made
			}
			k := c.gr.keys[c.idOf(f)]
			c.app.callbacks = append(c.app.callbacks, callback{module: moduleOf(at), name: name, made: made, inner: inner,
				class: k[:max(0, strings.LastIndexByte(k, '.'))], f: front{fn: h, at: at, v: c.refuses(h, fw, form)}})
		}
	}
	for _, f := range c.gr.fns {
		if f == nil || f.absent || c.gr.libraryNode(c.idOf(f)) {
			continue
		}
		c.gr.Stats.WrapWork.Add(1)
		c.readRules(f, r)
	}
	return c.app
}

// readRules reads the configuration calls of function f.
func (c *wrapper) readRules(f *fnInfo, r *fronts.Rules) {
	b := f.b
	var chain *ruleChain
	// what a function written in another states belongs to the chain that one configures
	home := c.gr.keys[c.idOf(f)]
	home, _, _ = strings.Cut(home, "#")
	get := func(i model.OpIx) *ruleChain {
		if chain == nil {
			at := c.place(f.value(uint32(i)))
			if chain = c.chainOf[home]; chain == nil {
				chain = &ruleChain{module: moduleOf(at), at: at}
				c.chainOf[home] = chain
				c.app.chains = append(c.app.chains, chain)
			}
		}
		return chain
	}
	var cur *pathRule
	var last *inside
	ignoring := false
	for i := range b.Ops.Kind {
		op := model.OpIx(i)
		name := nameCalled(b, op)
		if name == "" {
			continue
		}
		at := func() string { return c.place(f.value(uint32(i))) }
		switch {
		case slices.Contains(r.TurnedOn, name):
			c.app.turnedOn[moduleOf(at())] = true
		case name == r.Ignore && name != "":
			ignoring = true
		case slices.Contains(r.Matchers, name):
			cur = &pathRule{at: at()}
			cur.paths, cur.method, cur.unknown = c.pathsGiven(f, op)
			if len(cur.paths) == 0 && !cur.unknown && cur.method != "" {
				cur.paths = []string{"/**"} // requestMatchers(HttpMethod.OPTIONS)
			}
			if name == "regexMatchers" {
				cur.unknown, cur.paths = true, nil
			}
			if ignoring {
				cur.name = r.Ignore
				ch := get(op)
				ch.rules = append([]pathRule{*cur}, ch.rules...)
				cur = nil
			}
		case slices.Contains(r.All, name):
			cur = &pathRule{at: at(), paths: []string{"/**"}}
		case cur != nil && (slices.Contains(r.Lets, name) || slices.Contains(r.Asks, name)):
			cur.asks, cur.name = slices.Contains(r.Asks, name), name+c.textOf(f, op)
			if cur.name == "access" {
				cur.name = "access(…)"
			}
			ch := get(op)
			ch.rules = append(ch.rules, *cur)
			cur = nil
		case slices.Contains(r.For, name) && len(callArgs(b, op)) > 0:
			ch := get(op)
			ps, _, unknown := c.pathsGiven(f, op)
			ch.scope, ch.narrow = append(ch.scope, ps...), ch.narrow || unknown || len(ps) == 0
		case slices.Contains(r.Filter, name):
			ch := get(op)
			args := callArgs(b, op)
			if len(args) == 0 {
				continue
			}
			class := c.classGiven(f, args[0])
			if !c.eachCallback(class, func(cb callback) {
				fr := cb.f
				fr.at = at()
				ch.filters = append(ch.filters, fr)
			}) {
				ch.open = append(ch.open, at()+": "+name+" puts a filter in front that is not read")
			}
		case name == r.Inner:
			args := callArgs(b, op)
			if len(args) == 0 {
				continue
			}
			in := inside{module: moduleOf(at()), at: at()}
			c.eachCallback(c.classGiven(f, args[0]), func(cb callback) {
				fr := cb.f
				fr.at = in.at
				in.fronts = append(in.fronts, fr)
			})
			c.app.insides = append(c.app.insides, in)
			last = &c.app.insides[len(c.app.insides)-1]
		case last != nil && name == r.With:
			ps, _, unknown := c.pathsGiven(f, op)
			last.with, last.unknown = append(last.with, ps...), last.unknown || unknown
		case last != nil && name == r.Without:
			ps, _, unknown := c.pathsGiven(f, op)
			last.without, last.unknown = append(last.without, ps...), last.unknown || unknown
		}
	}
}

// eachCallback visits the callbacks of class; false when it is none that is read.
func (c *wrapper) eachCallback(class string, visit func(callback)) bool {
	found := false
	for i := range c.app.callbacks {
		if cb := &c.app.callbacks[i]; class != "" && cb.class == class {
			found = true
			visit(*cb)
		}
	}
	return found
}

// classGiven is the full name of the program's class that value v of f is an object of ("": not read).
func (c *wrapper) classGiven(f *fnInfo, v model.OpIx) string {
	for _, x := range valuesIn(f.b, v) {
		if n, ok := c.classTyped(f, x); ok {
			return c.typeIdentOf(n)
		}
		if f.b.Ops.Kind[x] == model.OpCall { // a method that makes it: jwtFilter()
			for _, t := range c.calleesOf(f, x) {
				if g := c.gr.fns[t]; g != nil && !g.absent && g != f {
					for blk, e := range g.b.Blocks.Exit {
						if sp := g.b.Blocks.Args[blk]; e == model.ExitReturn && sp.N > 0 {
							for _, y := range valuesIn(g.b, model.OpIx(g.b.Operands[sp.Off])) {
								if n, ok := c.classTyped(g, y); ok {
									return c.typeIdentOf(n)
								}
							}
						}
					}
				}
			}
		}
	}
	return ""
}

// textOf is the constant texts call op of f is given, in parentheses ("" for none).
func (c *wrapper) textOf(f *fnInfo, op model.OpIx) string {
	var ts []string
	for _, a := range callArgs(f.b, op) {
		if l, ok := f.b.AsLiteral(a); ok {
			if t, is := litText(&f.b.Lits, &f.b.Strings, l.Lit()); is {
				ts = append(ts, t)
			}
		}
	}
	if len(ts) == 0 {
		return ""
	}
	return "(" + strings.Join(ts, ", ") + ")"
}

// pathsGiven are the paths call op of f is given, and the request method; unknown when some of them are not read.
func (c *wrapper) pathsGiven(f *fnInfo, op model.OpIx) (paths []string, method string, unknown bool) {
	for _, a := range callArgs(f.b, op) {
		ps, m, ok := c.pathsAt(ownPlace{f: f, x: a}, 0)
		paths, unknown = append(paths, ps...), unknown || !ok
		if m != "" {
			method = m
		}
	}
	return paths, method, unknown
}

func (c *wrapper) pathsAt(v ownPlace, depth int) (paths []string, method string, ok bool) {
	if v.f == nil || depth > ownDepth {
		return nil, "", false
	}
	b := v.f.b
	ok = true
	for _, x := range valuesIn(b, v.x) {
		c.gr.Stats.WrapWork.Add(1)
		if l, is := b.AsLiteral(x); is {
			t, text := litText(&b.Lits, &b.Strings, l.Lit())
			ok = ok && text
			paths = append(paths, t)
			continue
		}
		name := ""
		switch k := b.Ops.Kind[x]; {
		case k == model.OpConstructCollection || k == model.OpGlobalRead:
			if es, whole := c.listed(v.at(x), 0); whole {
				for _, e := range es {
					ps, m, known := c.pathsAt(e, depth+1)
					paths, ok = append(paths, ps...), ok && known
					if m != "" {
						method = m
					}
				}
				continue
			}
			if k == model.OpGlobalRead {
				s := model.SymIx(b.Ops.A[x])
				name = lastName(b, s)
				if ws := c.globalWrites[symPkg(b, s)+"."+nameOfSym(b, s)]; len(ws) == 1 {
					ps, m, known := c.pathsAt(ownPlace{f: ws[0].f, x: model.OpIx(ws[0].f.b.Ops.B[ws[0].op])}, depth+1)
					paths, ok = append(paths, ps...), ok && known
					if m != "" {
						method = m
					}
					continue
				}
			}
		case k == model.OpOpaqueValue:
			name = lastName(b, b.Opaques.Sym[b.Ops.A[x]])
		case k == model.OpCall || k == model.OpOpaqueCall: // antMatcher("/x"), new AntPathRequestMatcher("/x")
			for _, a := range callArgs(b, x) {
				ps, m, known := c.pathsAt(v.at(a), depth+1)
				paths, ok = append(paths, ps...), ok && known
				if m != "" {
					method = m
				}
			}
			continue
		}
		if name != "" && strings.ToUpper(name) == name { // HttpMethod.POST
			method = name
			continue
		}
		ok = false
	}
	return paths, method, ok
}

// covers is whether pattern pat covers path: yes, no, or, where a variable of the path stands against a word of the pattern, unknown.
func patternCovers(pat, path string) (yes, known bool) {
	split := func(s string) []string { return strings.Split(strings.Trim(s, "/"), "/") }
	ps, rs := split(pat), split(path)
	variable := func(s string) bool { return strings.ContainsAny(s, "{<$") }
	var match func(i, j int) (bool, bool)
	match = func(i, j int) (bool, bool) {
		switch {
		case i == len(ps):
			return j == len(rs), true
		case ps[i] == "**":
			if i == len(ps)-1 {
				return true, true
			}
			sure := true
			for k := j; k <= len(rs); k++ {
				y, kn := match(i+1, k)
				if y && kn {
					return true, true
				}
				sure = sure && kn
			}
			return false, sure
		case j == len(rs):
			return false, true
		}
		p, r := ps[i], rs[j]
		one, known := false, true
		switch {
		case p == "*" || strings.HasPrefix(p, "{") && strings.HasSuffix(p, "}") && !strings.Contains(p, ":"):
			one = r != "" || p == r
		case p == r:
			one = true
		case variable(r) || strings.ContainsAny(p, "*?{"):
			known = false
			if !variable(r) { // a pattern of a part: *.js
				pre, post, star := strings.Cut(p, "*")
				if star && !strings.ContainsAny(p, "?{") && !strings.Contains(post, "*") {
					one, known = strings.HasPrefix(r, pre) && strings.HasSuffix(r, post) && len(r) >= len(pre)+len(post), true
				}
			}
		}
		if known && !one {
			return false, true
		}
		y, kn := match(i+1, j+1)
		if !known {
			return false, kn && !y // it may be: unknown unless the rest does not match
		}
		return y, kn
	}
	return match(0, 0)
}

// anyCovers is patternCovers of the first of pats that does, or may.
func anyCovers(pats []string, path string) (yes, known bool) {
	known = true
	for _, p := range pats {
		y, k := patternCovers(p, path)
		if y && k {
			return true, true
		}
		known = known && k
	}
	return false, known
}

// ruledFronts are what the program's configuration puts in front of route x, in the order it runs.
func (c *wrapper) ruledFronts(x uint32, fw fronts.Framework) (out []front, open []string) {
	if fw.Rules == nil {
		return nil, nil
	}
	app := c.rulesOf(fw)
	aw, i, _ := c.row(x)
	at := c.place(c.node[x])
	module := moduleOf(at)
	path, hasPath := "", aw.Path[i] != model.NoStr
	if hasPath {
		path = c.gr.fns[c.w.Fn[x]].x.Strings.At(aw.Path[i])
	}
	method := ""
	if aw.Method[i] != model.MethodAny {
		method = strings.ToUpper(aw.Method[i].String())
	}
	covers := func(pats []string, unknown bool) (yes, known bool) {
		if !hasPath {
			return slices.Contains(pats, "/**"), slices.Contains(pats, "/**")
		}
		y, k := anyCovers(pats, path)
		return y && k, k && (y || !unknown)
	}
	placed := map[uint32]bool{}
	var mine []*ruleChain
	elsewhere := ""
	for _, ch := range app.chains {
		if ch.module != module {
			elsewhere = ch.at
			continue
		}
		if ch.scope == nil && !ch.narrow {
			mine = append(mine, ch)
			continue
		}
		switch y, k := covers(ch.scope, ch.narrow); {
		case y:
			mine = append(mine, ch)
		case !k:
			open = append(open, ch.at+": a chain of rules for some paths; whether the route's is one is not known")
		}
	}
	for _, b := range app.beside {
		open = append(open, b.at+": a "+b.name+"; whether it runs in front of this route is not read")
	}
	switch {
	case len(fw.Rules.Matchers) == 0: // it has no chains of rules
	case len(app.chains) == 0 || len(mine) == 0 && elsewhere == "":
		open = append(open, "no chain of rules is configured for the program: what a library on its class path puts in front by itself is not read")
	case len(mine) == 0:
		open = append(open, elsewhere+": a chain of rules in another module; whether it is for this route is not read")
	case len(mine) > 1:
		for _, ch := range mine {
			open = append(open, ch.at+": one of several chains of rules for the route; which comes first is not read")
		}
	default:
		ch := mine[0]
		ignored := false
		var rule *front
		var notes []string
		for _, r := range ch.rules {
			y, k := covers(r.paths, r.unknown)
			if y && r.method != "" && r.method != method {
				y, k = false, method != ""
			}
			if !k {
				if r.method == "" || method == "" || r.method == method {
					notes = append(notes, r.at+": "+r.name+" may be the rule for the route: its paths are not read, or depend on a variable of the route's")
				}
				continue
			}
			if !y {
				continue
			}
			v := verdict{refuses: model.FrontNo}
			if r.asks {
				v = verdict{refuses: model.FrontYes, at: []string{r.at}}
			}
			if len(notes) == 0 {
				rule = &front{fn: model.NoIndex, name: r.name, at: r.at, v: v}
				ignored = r.name == fw.Rules.Ignore
			} else {
				notes = append(notes, r.at+": "+r.name+" is the rule for the route where none before it is")
			}
			break
		}
		if !ignored {
			out = append(out, ch.filters...)
			for _, f := range ch.filters {
				placed[f.fn] = true
			}
			open = append(open, ch.open...)
		}
		if rule != nil {
			out = append(out, *rule)
		} else if len(notes) == 0 {
			open = append(open, ch.at+": no rule of this chain that is read is for the route")
		}
		open = append(open, notes...)
	}
	for _, cb := range app.callbacks {
		switch {
		case cb.inner || placed[cb.f.fn]:
		case cb.made && cb.module == module:
			placed[cb.f.fn] = true
			out = append(out, cb.f)
		case cb.module == module:
			open = append(open, cb.f.at+": a "+cb.name+"; where the program puts it in front is not read")
		case cb.made:
			open = append(open, cb.f.at+": a "+cb.name+" of another module; whether it is part of this route's program is not read")
		}
	}
	for _, in := range app.insides {
		if in.module != module {
			open = append(open, in.at+": registered in another module; whether it is part of this route's program is not read")
			continue
		}
		with := in.with
		if len(with) == 0 {
			with = []string{"/**"}
		}
		y, k := covers(with, in.unknown)
		n, nk := covers(in.without, in.unknown)
		if len(in.without) == 0 {
			n, nk = false, true
		}
		switch {
		case k && !y || nk && n:
		case y && nk && len(in.fronts) > 0:
			out = append(out, in.fronts...)
		case y && nk:
			open = append(open, in.at+": "+fw.Rules.Inner+" puts something in front that is not read")
		default:
			open = append(open, in.at+": "+fw.Rules.Inner+" puts something in front for some paths; whether the route's is one is not known")
		}
	}
	return out, open
}

// checkFront is the row of a check written on the handler (fronts.Rules.Checks): with its text, and not certain where nothing turns
// such checks on.
func (c *wrapper) checkFront(u uint32, fw fronts.Framework) (out []front, open []string, is bool) {
	if fw.Rules == nil {
		return nil, nil, false
	}
	f, op := c.opOfItem(u)
	s := calledSym(f.b, op)
	if !slices.Contains(fw.Rules.Checks, lastName(f.b, s)) {
		return nil, nil, false
	}
	at := c.place(c.node[u])
	r := c.libraryFront(libraryName(symPkg(f.b, s), "", nameOfSym(f.b, s)), at)
	text := ""
	if args := callArgs(f.b, op); len(args) > 1 {
		var ts []string
		for _, a := range args[1:] {
			t, _ := c.dotted(f, a)
			ts = append(ts, t)
		}
		text = strings.Join(ts, ", ")
	}
	if slices.Contains(fw.Rules.Lets, strings.TrimSuffix(strings.TrimSpace(text), "()")) {
		r.v.refuses = model.FrontNo
	}
	if text != "" {
		r.name += "(" + text + ")"
	}
	if r.v.refuses == model.FrontYes {
		r.v.at = []string{at}
	}
	if !c.rulesOf(fw).turnedOn[moduleOf(at)] {
		r.v.refuses = model.FrontUnknown
		if len(fw.Rules.TurnedOn) == 0 {
			return []front{r}, append(open, at+": "+r.name+" is asked where the program's server is set to; that is not read"), true
		}
		open = append(open, at+": "+r.name+" is asked only where one of "+strings.Join(fw.Rules.TurnedOn, ", ")+" is on a class, and none is in this module")
	}
	return []front{r}, open, true
}
