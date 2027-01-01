package ruby

import "strings"

// Methods defined under a name that isn't written there: define_method(key) in a loop over a list, attr_reader(*NAMES), define_method("#{kind}?").
// The list stands in the program as often as not, so the names are read by it, and where a part of a name isn't known, by what is
// written before and after it. Such a name is one that the class may have (ns.loose, ns.shapes), and no other. A class with a definition of
// which nothing is known may have any (ns.computed).

// nameShape are the names that begin and end as given.
type nameShape struct{ before, after string }

func (s nameShape) fits(name string) bool {
	return len(name) >= len(s.before)+len(s.after) && strings.HasPrefix(name, s.before) && strings.HasSuffix(name, s.after)
}

// mayDefine reports that code whose definee or names aren't fixed may define name on c.
func (c *ns) mayDefine(name string) bool {
	if c.computed || c.loose[name] {
		return true
	}
	for _, s := range c.shapes {
		if s.fits(name) {
			return true
		}
	}
	return false
}

// readDefinedNames reads the names of the definitions noted on each class (ns.defining).
func (u *unit) readDefinedNames() {
	for _, c := range u.order {
		for _, k := range []*ns{c, c.meta} {
			if !k.computed || len(k.defining) == 0 {
				continue
			}
			r := &definedNames{u: u, left: map[*Node]bool{}, names: map[string]bool{}}
			for _, n := range k.defining {
				r.left[n] = true
			}
			all := len(r.left)
			r.seen = map[*Node]bool{}
			for _, b := range c.bodies {
				r.visit(b.n.N("body"), scope{lex: b.lex, on: c})
			}
			if r.any || len(r.seen) != all {
				continue
			}
			k.computed, k.shapes = false, r.shapes
			if k.loose == nil {
				k.loose = map[string]bool{}
			}
			for name := range r.names {
				k.loose[name] = true
			}
		}
	}
}

// definedNames reads one class.
type definedNames struct {
	u      *unit
	left   map[*Node]bool // its definitions
	seen   map[*Node]bool // those that were come to
	names  map[string]bool
	shapes []nameShape
	any    bool // one of them may have any name
}

func (r *definedNames) visit(n *Node, s scope) {
	if n == nil {
		return
	}
	switch n.T {
	case "DefNode", "ClassNode", "ModuleNode":
		return
	case "StatementsNode":
		for _, x := range n.L("body") {
			if x.T == "LocalVariableWriteNode" {
				s = s.with(x.Str("name"), r.u.eval(x.N("value"), s))
			}
			r.visit(x, s)
		}
		return
	case "CallNode":
		if r.left[n] {
			r.seen[n] = true
			r.define(n, s)
			return
		}
		if b := blockOf(n); b != nil {
			for _, in := range r.u.rounds(n, b, s) {
				r.visit(b.N("body"), in)
			}
			return
		}
	}
	for _, x := range children(n) {
		r.visit(x, s)
	}
}

// define notes the names that call n defines.
func (r *definedNames) define(n *Node, s scope) {
	kind, args := n.Str("name"), written(n)
	if (kind == "define_method" || kind == "alias_method") && len(args) > 1 {
		args = args[:1]
	}
	for _, a := range args {
		if a.T == "SplatNode" {
			a = a.N("expression")
		}
		if names, ok := r.u.eval(a, s).texts(); ok {
			for _, name := range names {
				r.note(kind, nameShape{before: name}, true)
			}
			continue
		}
		shape, ok := r.shape(a, s)
		if !ok {
			r.any = true
			return
		}
		r.note(kind, shape, false)
	}
}

// note adds a name (whole), or the names of a shape, that kind defines.
func (r *definedNames) note(kind string, s nameShape, whole bool) {
	ends := []string{""}
	switch kind {
	case "attr_writer":
		ends = []string{"="}
	case "attr_accessor":
		ends = []string{"", "="}
	}
	for _, end := range ends {
		if whole {
			r.names[s.before+end] = true
		} else {
			r.shapes = append(r.shapes, nameShape{s.before, s.after + end})
		}
	}
}

// shape is what is known of the text a: what stands before the first part that isn't known, and after the last. false: nothing.
func (r *definedNames) shape(a *Node, s scope) (nameShape, bool) {
	if a == nil || a.T != "InterpolatedStringNode" && a.T != "InterpolatedSymbolNode" {
		return nameShape{}, false
	}
	var out nameShape
	open := false
	for _, p := range a.L("parts") {
		if p.T == "EmbeddedStatementsNode" {
			if st := statements(p.N("statements")); len(st) == 1 {
				p = st[0]
			}
		}
		t, ok := r.u.eval(p, s).str()
		switch {
		case !ok:
			open, out.after = true, ""
		case open:
			out.after += t
		default:
			out.before += t
		}
	}
	return out, out.before != "" || out.after != ""
}
