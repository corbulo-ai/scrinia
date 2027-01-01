package ruby

import (
	"path"
	"slices"
	"strings"
)

// Who may derive from a class of the program, or mix in a module of it, that isn't in the program: only code that knows its name. That is any
// program which uses the gem that the class is a part of, the files below a *.gemspec. Nobody knows the names of an
// application: a call on self there runs what the program itself has. What the program leaves open is told class by class
// (readDerivable): a module that is mixed into a library's class, a class that a library's derives from by a setting (libParent), and the classes
// that the program makes while it runs, Class.new(base) without a name. Such a class replaces the methods it defines and no other: a call of one of these
// names has a gap (remade). Only where what it defines isn't written there is its base open as a whole.

// derivable reports whether code that isn't read may derive from c or mix it in.
func (u *unit) derivable(c *ns) bool {
	if u.derived == nil {
		u.readDerivable()
	}
	host := c
	if c.of != nil {
		host = c.of
	}
	if u.derived[host] || u.failed || u.inGem(host.file) {
		return true
	}
	for _, b := range host.bodies {
		if u.inGem(b.f.path) {
			return true
		}
	}
	return false
}

// inGem reports a file of a gem: one in the folder of a *.gemspec or below it.
func (u *unit) inGem(file string) bool {
	if u.gems == nil {
		u.gems = map[string]bool{}
		for _, f := range u.files {
			if strings.HasSuffix(f.path, ".gemspec") {
				u.gems[path.Dir(f.path)] = true
			}
		}
	}
	if len(u.gems) == 0 {
		return false
	}
	for dir := path.Dir(file); ; dir = path.Dir(dir) {
		if u.gems[dir] {
			return true
		}
		if dir == "." || dir == "/" {
			return false
		}
	}
}

// readDerivable reads the classes and modules that the program leaves open, and what the classes define that it makes while it runs (made).
func (u *unit) readDerivable() {
	u.derived, u.made = map[*ns]bool{}, map[*ns]*defined{}
	for _, c := range u.parents {
		u.derived[c] = true
	}
	r := &derivableOf{u: u, bodies: map[*Node]*lexScope{}, valued: map[*ns]bool{}, constants: map[*Node]bool{}, read: map[*Node]bool{}}
	for _, c := range u.order {
		for _, b := range c.bodies {
			r.bodies[b.n] = b.lex
		}
		if s, ok := u.superOf(c); ok && s.ns == nil && s.lib == "" { // class A < value: it has what its bodies define
			r.sites = append(r.sites, &madeClass{any: c.computed || c.meta.computed, own: methodsOf(c), meta: methodsOf(c.meta), named: c})
		}
	}
	for _, f := range u.files {
		r.scope = f.d.tree
		r.visit(f.d.tree, nil, false)
	}
	for _, m := range r.sites {
		bases := m.bases
		if bases == nil { // below a value: any class that is handed around
			bases = r.valued
		}
		for c := range bases {
			u.madeBelow(c, m)
		}
	}
}

// madeBelow notes that class m is made below c, or may be.
func (u *unit) madeBelow(c *ns, m *madeClass) {
	if m.named == c {
		return
	}
	if m.any {
		u.derived[c] = true
		return
	}
	note := func(c *ns, has map[string][]*method) {
		if c == nil {
			return
		}
		for name, by := range has {
			if len(by) > 0 && !slices.Contains(by, nil) && slices.Contains(by, u.lookup(c, name, 0, true).m) {
				continue // a module's that c has too: the same method runs
			}
			for _, a := range u.ancestors(c) {
				if a.ns == nil {
					continue
				}
				if u.made[a.ns] == nil {
					u.made[a.ns] = &defined{names: map[string]bool{}}
				}
				u.made[a.ns].names[name] = true
			}
		}
	}
	note(c, m.own)
	note(c.meta, m.meta)
}

// remade reports that an object of class c may be of one that the program makes below it while it runs, with a method name of its own.
func (u *unit) remade(c *ns, name string) bool {
	if u.derived == nil {
		u.readDerivable()
	}
	m := u.made[c]
	return m != nil && m.names[name]
}

// methodsOf are the methods that c itself has.
func methodsOf(c *ns) map[string][]*method {
	out := map[string][]*method{}
	for name := range c.methods {
		out[name] = []*method{nil}
	}
	for name := range c.loose {
		out[name] = []*method{nil}
	}
	return out
}

// derivableOf reads what the program does with its classes.
type derivableOf struct {
	u      *unit
	bodies map[*Node]*lexScope // the scope in the body of each class and module
	valued map[*ns]bool        // those that are handed around: an argument, an element, what a method gives
	sites  []*madeClass        // the classes that are made while the program runs
	read   map[*Node]bool      // the Class.new calls that are among them
	scope  *Node               // the method or file that is visited
	// constants are the calls that a constant is given the value of: a class made there is one of the program's, by that name
	constants map[*Node]bool
	defining  map[string]bool // (macros)
}

// askingCalls only compare an object's class with the one they are given.
var askingCalls = map[string]bool{"is_a?": true, "kind_of?": true, "instance_of?": true}

func isConstant(n *Node) bool {
	return n != nil && (n.T == "ConstantReadNode" || n.T == "ConstantPathNode")
}

func isClassConstant(n *Node) bool { return isConstant(n) && n.Str("name") == "Class" }

var mixingCalls = map[string]bool{"include": true, "prepend": true, "extend": true}

// visit reads n, which stands in scope lex; named: as what a call is made on, or a name is looked up below, which hands nothing around.
func (r *derivableOf) visit(n *Node, lex *lexScope, named bool) {
	if n == nil {
		return
	}
	if in := r.bodies[n]; in != nil {
		lex = in
	}
	switch n.T {
	case "DefNode":
		defer func(s *Node) { r.scope = s }(r.scope)
		r.scope = n
	case "LocalVariableWriteNode", "LocalVariableOrWriteNode", "InstanceVariableWriteNode", "InstanceVariableOrWriteNode":
		r.holds(n, lex)
	case "ConstantReadNode", "ConstantPathNode":
		if !named {
			if c := r.u.resolve(lex, n).ns; c != nil {
				r.valued[c] = true
			}
		}
		return
	case "ClassNode", "ModuleNode":
		r.visit(n.N("body"), lex, false)
		return
	case "ConstantWriteNode", "ConstantPathWriteNode":
		r.constants[n.N("value")] = true
		r.visit(n.N("value"), lex, false)
		return
	case "RescueNode": // rescue Error hands nothing around
		r.visit(n.N("statements"), lex, false)
		r.visit(n.N("subsequent"), lex, false)
		return
	case "CallNode":
		r.call(n, lex)
		r.visit(n.N("receiver"), lex, true)
		if name := n.Str("name"); mixingCalls[name] || askingCalls[name] || name == "new" && isClassConstant(n.N("receiver")) {
			for _, a := range callArgs(n) { // call reads what becomes of these
				r.visit(a, lex, isConstant(a))
			}
		} else {
			r.visit(n.N("arguments"), lex, false)
		}
		r.visit(n.N("block"), lex, false)
		return
	}
	for _, c := range children(n) {
		r.visit(c, lex, false)
	}
}

func (r *derivableOf) call(n *Node, lex *lexScope) {
	name, on, args := n.Str("name"), n.N("receiver"), callArgs(n)
	switch {
	case r.chain(n, lex) != nil:
	case (name == "send" || name == "public_send") && len(args) > 1:
		name, args = literalName(args[0]), args[1:]
	}
	if mixingCalls[name] && on != nil && on.T != "SelfNode" && !(isConstant(on) && r.u.resolve(lex, on).ns != nil) { // into what isn't the program's
		for _, a := range args {
			if isConstant(a) {
				if m := r.u.resolve(lex, a).ns; m != nil {
					r.u.derived[m] = true
				}
			}
		}
	}
}
