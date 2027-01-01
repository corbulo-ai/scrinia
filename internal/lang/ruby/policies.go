package ruby

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// Policies of the gem declarative_policy (2.x, lib/declarative_policy/base.rb, rule_dsl.rb, policy_dsl.rb, runner.rb). The
// body of a class below DeclarativePolicy::Base says, for each ability, which conditions give it and which take it away:
//   - condition(:name) { … } defines the method name? (Base.condition);
//   - rule { a & ~b }.enable :x, .prevent :x, .prevent_all, or .policy do … end with several, add a rule to the abilities named;
//   - an ability is given where a rule enables it and none prevents it, the superclass's rules and those of the policies it
//     delegates to among them (Base#runner, Runner#pass?).
// So each ability the class has rules for becomes a method of the class that asks its rules, each where the program writes
// it: `ability x`, which asks `prevents x`, then `enables x`.

const policyBase = "DeclarativePolicy::Base"

// The methods an ability becomes, by how their names begin.
const (
	abilityWord  = "ability "
	preventsWord = "prevents "
	enablesWord  = "enables "
	everyAbility = "every ability"
)

// policyRule is one rule for one ability of a policy: its condition, and whether it gives or takes the ability.
type policyRule struct {
	n       *Node // the call that says so
	test    *Node
	lex     *lexScope
	f       *pfile
	enables bool
	except  []string // of a rule for every ability: those it isn't for
}

// policy is what the body of a policy class says.
type policy struct {
	c         *ns
	abilities []string // in the order they are first named
	rules     map[string][]policyRule
	all       []policyRule // prevent_all
	delegates []policyDelegate
	overrides []string
	unread    []policyRule // rules for abilities that aren't known
}

type policyDelegate struct {
	name string
	m    *method // what gives its subject
	n    *Node
	f    *pfile
}

type policies struct {
	u    *unit
	read map[*ns]*policy
}

func (u *unit) readPolicies() {
	r := &policies{u: u, read: map[*ns]*policy{}}
	var all []*policy
	for _, c := range u.order {
		if !c.module && len(c.bodies) > 0 && u.libAncestors(c)[policyBase] {
			p := &policy{c: c, rules: map[string][]policyRule{}}
			r.read[c] = p
			all = append(all, p)
		}
	}
	for _, p := range all {
		sc := &script{u: u, running: map[*Node]bool{}, below: func(n *Node) bool { return callsBelow(n, policyCalls) },
			call: func(n, _ *Node, at grapeAt) bool { return r.call(n, p, at) }}
		sc.rule = func(n, rule *Node, at grapeAt) { r.rule(n, rule, p, at) }
		sc.class(p.c)
	}
	for _, p := range all { // the names first: a rule asks for abilities of its superclass
		r.declare(p)
	}
}

// policyCalls are the calls of a policy's language that a class method of the program's own may make.
var policyCalls = map[string]bool{"condition": true, "rule": true, "delegate": true, "overrides": true}

// call reads call n of a policy's body; false: it is none of the language.
func (r *policies) call(n *Node, p *policy, at grapeAt) bool {
	b := blockOf(n)
	switch n.Str("name") {
	case "condition":
		cond, ok := r.u.first(written(n), at.s)
		if b != nil && ok && p.c.methods[cond+"?"] == nil {
			r.u.given[b] = r.u.blockMethod(p.c, cond+"?", b, at.s.lex, at.f)
		}
	case "delegate":
		d := policyDelegate{n: n, f: at.f}
		d.name, _ = r.u.first(written(n), at.s)
		if d.name == "" {
			d.name = "anonymous_" + strconv.Itoa(len(p.delegates)+1)
		}
		if b != nil {
			d.m = r.u.blockMethod(p.c, "delegate "+d.name, b, at.s.lex, at.f)
			r.u.given[b] = d.m
		}
		p.delegates = append(p.delegates, d)
	case "overrides":
		for _, a := range written(n) {
			names, _ := r.u.eval(a, at.s).texts()
			p.overrides = append(p.overrides, names...)
		}
	default:
		return false
	}
	return true
}

// rule reads what call n on a rule says: its condition is the block of rule.
func (r *policies) rule(n, rule *Node, p *policy, at grapeAt) {
	st := statements(blockOf(rule).N("body"))
	if len(st) == 0 {
		return
	}
	base := policyRule{test: r.test(st[len(st)-1], p, at), lex: at.s.lex, f: at.f}
	r.u.webAt(n) // the rule's block is an expression over the names of conditions, not code that runs for its value
	if n.Str("name") != "policy" {
		r.says(n, base, p, at)
		return
	}
	if b := blockOf(n); b != nil {
		r.saysAll(b.N("body"), base, p, at)
	}
}

// saysAll reads the enable and prevent calls of a policy block.
func (r *policies) saysAll(n *Node, base policyRule, p *policy, at grapeAt) {
	for _, s := range statements(n) {
		switch {
		case s.T == "LocalVariableWriteNode":
			at.s = at.s.with(s.Str("name"), r.u.eval(s.N("value"), at.s))
		case s.T == "CallNode" && s.N("receiver") == nil:
			r.says(s, base, p, at)
		case s.T == "CallNode" && blockOf(s) != nil:
			for _, round := range r.u.rounds(s, blockOf(s), at.s) {
				in := at
				in.s = round
				r.saysAll(blockOf(s).N("body"), base, p, in)
			}
		case s.T == "IfNode" || s.T == "UnlessNode":
			r.saysAll(s.N("statements"), base, p, at)
		}
	}
}

func (r *policies) says(n *Node, rule policyRule, p *policy, at grapeAt) {
	rule.n = n
	switch n.Str("name") {
	case "enable", "prevent":
		rule.enables = n.Str("name") == "enable"
		var names []string
		for _, a := range callArgs(n) {
			if a.T == "SplatNode" {
				a = a.N("expression")
			}
			ns, ok := r.u.eval(a, at.s).texts()
			if !ok {
				p.unread = append(p.unread, rule)
			}
			names = append(names, ns...)
		}
		for _, name := range names {
			if p.rules[name] == nil {
				p.abilities = append(p.abilities, name)
			}
			p.rules[name] = append(p.rules[name], rule)
		}
	case "prevent_all":
		if b := blockOf(n); b != nil {
			for _, s := range statements(b.N("body")) {
				for _, a := range callArgsOf(s) { // except :a, :b
					if a.T == "SplatNode" {
						a = a.N("expression")
					}
					ns, ok := r.u.eval(a, at.s).texts()
					if !ok { // it isn't known which are left out: asked under a condition that isn't said
						mk := maker{a}
						rule.test = mk.and(rule.test, mk.call(nil, "send", mk.call(nil, "except")))
					}
					rule.except = append(rule.except, ns...)
				}
			}
		}
		p.all = append(p.all, rule)
	}
}

func callArgsOf(n *Node) []*Node {
	if n.T != "CallNode" {
		return nil
	}
	return callArgs(n)
}

// test is rule expression n as Ruby asks it of the policy: a name is the condition's method.
func (r *policies) test(n *Node, p *policy, at grapeAt) *Node {
	mk := maker{n}
	switch n.T {
	case "ParenthesesNode":
		if st := statements(n.N("body")); len(st) == 1 {
			return r.test(st[0], p, at)
		}
	case "CallNode":
		name, recv, args := n.Str("name"), n.N("receiver"), callArgs(n)
		switch {
		case recv != nil && len(args) == 1 && name == "&":
			return mk.and(r.test(recv, p, at), r.test(args[0], p, at))
		case recv != nil && len(args) == 1 && name == "|":
			return mk.or(r.test(recv, p, at), r.test(args[0], p, at))
		case recv != nil && len(args) == 0 && name == "~":
			return mk.not(r.test(recv, p, at))
		case recv != nil && recv.T == "CallNode" && recv.N("receiver") == nil && len(args) == 0:
			// a condition of the policy delegated to under that name
			return mk.call(mk.call(nil, "delegate "+recv.Str("name")), name+"?")
		case recv != nil:
		case name == "can?" && len(args) == 1:
			if a, ok := r.u.eval(args[0], at.s).str(); ok {
				return mk.call(nil, abilityWord+a)
			}
		case name == "cond" && len(args) == 1:
			if c, ok := r.u.eval(args[0], at.s).str(); ok {
				return mk.call(nil, c+"?")
			}
		case (name == "all?" || name == "any?" || name == "none?") && len(args) > 0:
			out := r.test(args[0], p, at)
			for _, a := range args[1:] {
				if name == "all?" {
					out = mk.and(out, r.test(a, p, at))
				} else {
					out = mk.or(out, r.test(a, p, at))
				}
			}
			if name == "none?" {
				out = mk.not(out)
			}
			return out
		case len(args) == 0:
			return mk.call(nil, name+"?")
		}
	}
	return n // no form of the rule language: asked as it is written
}

// addMethod makes a method of a policy called name of the statements stmts, which stands at node at of file f.
type addMethod func(name string, at *Node, f *pfile, lex *lexScope, stmts ...*Node) *method

// declare makes the methods of the abilities p's class has rules for.
func (r *policies) declare(p *policy) {
	c := p.c
	add := func(name string, at *Node, f *pfile, lex *lexScope, stmts ...*Node) *method {
		mk := maker{at}
		return r.u.blockMethod(c, name, mk.block(mk.body(stmts...)), lex, f)
	}
	var every []policyRule // of prevent_all, those for every ability without exception
	for _, q := range p.all {
		if len(q.except) == 0 {
			every = append(every, q)
		}
	}
	shared := false // one method asks them
	if s, ok := r.u.superOf(c); len(every) > 0 {
		shared = true
		r.half(p, preventsWord+everyAbility, every, every[0], false, add)
	} else if ok && s.ns != nil {
		shared = r.has(s.ns, preventsWord+everyAbility)
	}
	r.declareUnread(p, add)
	for _, x := range p.abilities {
		var enable, prevent []policyRule
		for _, q := range p.rules[x] {
			if q.enables {
				enable = append(enable, q)
			} else {
				prevent = append(prevent, q)
			}
		}
		for _, q := range p.all {
			if len(q.except) > 0 && !slices.Contains(q.except, x) {
				prevent = append(prevent, q)
			}
		}
		first := p.rules[x][0]
		mk := maker{first.n}
		if shared {
			prevent = append(prevent, policyRule{n: first.n, f: first.f, test: mk.call(nil, preventsWord+everyAbility)})
		}
		own := !slices.Contains(p.overrides, x)
		r.half(p, preventsWord+x, prevent, first, own, add)
		r.half(p, enablesWord+x, enable, first, own, add)
		add(abilityWord+x, first.n, first.f, first.lex,
			mk.cond(mk.call(nil, preventsWord+x), mk.ret(mk.truth(false)), false),
			mk.call(nil, enablesWord+x))
	}
}

// declareUnread makes the methods of the rules whose abilities the program computes: which these are isn't known.
func (r *policies) declareUnread(p *policy, add addMethod) {
	for _, enables := range []bool{true, false} {
		var rules []policyRule
		for _, q := range p.unread {
			if q.enables == enables {
				rules = append(rules, q)
			}
		}
		word := preventsWord
		if enables {
			word = enablesWord
		}
		if len(rules) > 0 {
			r.half(p, word+"an ability not known", rules, rules[0], false, add)
		}
	}
}

// half is the method that asks the rules that give an ability, or those that take it: the first that holds decides. Those of
// the superclass and of the policies delegated to follow (more false: an ability the class overrides has none of the latter).
func (r *policies) half(p *policy, name string, rules []policyRule, first policyRule, more bool, add addMethod) {
	for i, q := range rules { // where most of its rules stand: the class's own file, or their first's
		if i == 0 || q.f.path == p.c.file && first.f.path != p.c.file {
			first = q
		}
	}
	mk := maker{first.n}
	var stmts []*Node
	asked := func(q policyRule) *Node {
		at := maker{q.n}
		return at.cond(q.test, at.ret(at.truth(true)), false)
	}
	var others []*pfile // a method stands in one file: the rules of another are one of its own, which this one asks
	for _, q := range rules {
		if q.f == first.f {
			stmts = append(stmts, asked(q))
		} else if !slices.Contains(others, q.f) {
			others = append(others, q.f)
		}
	}
	for _, f := range others {
		var part []*Node
		var one policyRule
		for _, q := range rules {
			if q.f == f {
				part, one = append(part, asked(q)), q
			}
		}
		m := add(name+" by "+strings.TrimSuffix(path.Base(f.path), ".rb"), one.n, f, one.lex, append(part, maker{one.n}.truth(false))...)
		stmts = append(stmts, mk.cond(mk.call(nil, m.name), mk.ret(mk.truth(true)), false))
	}
	if s, ok := r.u.superOf(p.c); ok && s.ns != nil && r.has(s.ns, name) {
		stmts = append(stmts, mk.cond(mk.node("ForwardingSuperNode", nullField("block")), mk.ret(mk.truth(true)), false))
	}
	if more {
		for _, d := range p.delegates {
			dk := maker{d.n}
			if d.f != first.f {
				dk = mk
			}
			on := dk.call(nil, "delegate "+d.name)
			if d.m != nil {
				on = dk.call(nil, d.m.name)
			}
			_, x, _ := strings.Cut(name, " ")
			ask := dk.call(dk.call(nil, "policy_for", on), "allowed?", dk.symbol(x))
			if strings.HasPrefix(name, preventsWord) {
				// its own rules that take it take it here too (Runner#merge_runner)
				ask = dk.call(dk.call(nil, "policy_for", on), "prevented?", dk.symbol(x))
			}
			stmts = append(stmts, dk.cond(ask, dk.ret(dk.truth(true)), false))
		}
	}
	stmts = append(stmts, mk.truth(false))
	add(name, first.n, first.f, first.lex, stmts...)
}

// has reports that policy class c, or one above it, has method name of its rules.
func (r *policies) has(c *ns, name string) bool {
	for seen := 0; c != nil && seen < len(r.u.order); seen++ {
		if p := r.read[c]; p != nil {
			kind, x, _ := strings.Cut(name, " ")
			if x == everyAbility && slices.ContainsFunc(p.all, func(q policyRule) bool { return len(q.except) == 0 }) || p.rules[x] != nil && kind+" " != abilityWord {
				return true
			}
		}
		s, ok := r.u.superOf(c)
		if !ok || s.ns == c {
			return false
		}
		c = s.ns
	}
	return false
}
