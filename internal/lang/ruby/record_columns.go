package ruby

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
)

// Which columns a record's own code touches: the attributes set before a save, and the association of a record.

// holder names the variable of a method that n reads or writes, self, or a method of self without arguments (an attr_reader): what holds a
// record between the lines that set its attributes and the one that saves it ("": something else).
func holder(n *Node) string {
	switch {
	case n == nil || n.T == "SelfNode":
		return "self"
	case strings.HasPrefix(n.T, "LocalVariable"):
		return "local " + n.Str("name")
	case strings.HasPrefix(n.T, "InstanceVariable"):
		return "instance " + n.Str("name")
	case n.T == "CallNode" && n.N("receiver") == nil && len(callArgs(n)) == 0 && n.N("block") == nil:
		return "method " + n.Str("name")
	}
	return ""
}

// sets notes that attribute name of the record that r holds is set (record.name = v).
func (x *fn) sets(r *Node, name string) {
	h := holder(r)
	if h == "" || name == "" {
		return
	}
	if x.assigned == nil {
		x.assigned = map[string][]string{}
	}
	if !slices.Contains(x.assigned[h], name) {
		x.assigned[h] = append(x.assigned[h], name)
	}
}

// attributeSet is the attribute that call n sets ("": it is no assignment).
func attributeSet(n *Node) string {
	name, ok := strings.CutSuffix(n.Str("name"), "=")
	if !ok || len(callArgs(n)) != 1 || name == "" || strings.ContainsAny(name, "=!<>[]") {
		return ""
	}
	return name
}

// column is the column in which a record of model c keeps its attribute name: the key of an association, else the one of the name. "": the
// program defines how it is set.
func (r *records) column(c *ns, name string) string {
	if len(r.u.ancestors(c)) > 0 && r.u.runs(c, name+"=") != nil {
		return ""
	}
	if a := r.assoc(c, name); a != nil {
		if a.kind != "belongs_to" {
			return "" // the rows of another table
		}
		return a.key
	}
	return name
}

// savedColumns are the columns of the record of model c that r holds which were set before.
func (x *fn) savedColumns(c *ns, r *Node) []string {
	var out []string
	add := func(names []string) {
		for _, name := range names {
			if col := x.u.records.column(c, name); col != "" && !slices.Contains(out, col) {
				out = append(out, col)
			}
		}
	}
	h := holder(r)
	if h == "" {
		add(x.madeWith(r))
		return out
	}
	for _, v := range x.valuesOf(r) {
		add(x.madeWith(v))
	}
	for in := x; in != nil; in = in.parent { // x.save! in a block around it, as of a transaction
		add(in.assigned[h])
	}
	return out
}

// madeBy are the calls that make a record with the attributes that they are given and don't store it.
var madeBy = map[string]bool{"new": true, "build": true, "find_or_initialize_by": true}

// madeWith are the attributes that call n, where it makes a record, gives it.
func (x *fn) madeWith(n *Node) []string {
	if n == nil || n.T != "CallNode" || !madeBy[n.Str("name")] || x.recordClass(n) == nil {
		return nil
	}
	for _, a := range callArgs(n) {
		if a.T == "KeywordHashNode" || a.T == "HashNode" {
			names, _, _ := pairs(a)
			return names
		}
	}
	return nil
}

// valuesOf are what the assignments before it, in the method around it, give the variable that r reads.
func (x *fn) valuesOf(r *Node) []*Node {
	var out []*Node
	switch {
	case r == nil:
	case r.T == "LocalVariableReadNode":
		if s := x.scopeOf(r); s != nil {
			for _, w := range s.assignments()[r.Str("name")] {
				if v := w.n.N0("value"); v != nil && w.n.E <= r.S {
					out = append(out, v)
				}
			}
		}
	case r.T == "InstanceVariableReadNode":
		s := x.scope
		for s != nil && s.up != nil && !s.barrier {
			s = s.up
		}
		if s == nil || s.root == nil {
			return nil
		}
		var walk func(n *Node)
		walk = func(n *Node) {
			if n == nil || n != s.root && (n.T == "DefNode" || n.T == "ClassNode" || n.T == "ModuleNode") {
				return
			}
			if strings.HasPrefix(n.T, "InstanceVariable") && n.T != "InstanceVariableReadNode" && n.Str("name") == r.Str("name") && n.E <= r.S {
				if v := n.N0("value"); v != nil {
					out = append(out, v)
				}
			}
			for _, c := range children(n) {
				walk(c)
			}
		}
		walk(s.root)
	}
	return out
}

// owner is the association of a record that call n reads (domain.project), and the record's model. The record is loaded where the program asks for
// it, by the key that its own row holds.
func (x *fn) owner(n *Node) (*ns, *association) {
	c := x.recordClass(n.N("receiver"))
	if c == nil || len(callArgs(n)) != 0 || n.N("block") != nil || x.u.runs(c, n.Str("name")) != nil {
		return nil, nil
	}
	a := x.u.records.assoc(c, n.Str("name"))
	if a == nil || a.key == "" || a.kind != "belongs_to" && a.kind != "has_one" || !x.u.isModel(a.class) ||
		x.u.records.table(c) == "" || x.u.records.table(a.class) == "" {
		return nil, nil
	}
	return c, a
}

// ownerCall is call n of association a of a record of model c: the call itself, and after it the statement that loads the other record. For
// belongs_to its condition is the key in the record's own row, which is so told to be read.
func (x *fn) ownerCall(n *Node, c *ns, a *association) *ctree.Expr {
	s := &statement{x: x, at: site(n), kept: map[*Node]func() *ctree.Expr{}}
	own, other := x.u.records.table(c), x.u.records.table(a.class)
	s.add("SELECT " + other + ".* FROM " + other)
	if a.kind == "belongs_to" {
		s.add(" JOIN " + own + " ON " + other + ".id = " + own + "." + a.key + " WHERE " + own + ".id = ")
	} else {
		s.add(" WHERE " + a.key + " = ")
	}
	s.value(ownerNode(n.N("receiver"), n))
	x.sent[n] = true
	for k, use := range s.kept {
		x.kept[k] = use
	}
	typ := ctree.PointerTo(ctree.Named(a.class.qn))
	loads := &ctree.Expr{Kind: ctree.ExprCall, Site: s.at, Type: typ, Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: Lib, Owner: relationClass, Name: "take"}}
	s.on(loads, relationClass)
	v := x.call(n)
	then := &v
	if v.Kind == ctree.ExprCond { // of a safe navigation: nothing is loaded for nil
		then = &v.Then
	}
	first, _ := x.temp(s.at, *then)
	*then = &ctree.Expr{Kind: ctree.ExprBlock, Site: s.at, Type: typ, Stmt: block(s.at, first), X: loads}
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: s.at, Type: typ, Stmt: block(s.at, s.decls...), X: v}
}

// modelOf is the model whose records run the methods of module m: the one that has it, and the classes below that one (nil: none has it, or
// another class has it too).
func (u *unit) modelOf(m *ns) *ns {
	in := u.includers(m)
	for _, top := range in {
		if !u.isModel(top) {
			return nil
		}
		if !slices.ContainsFunc(in, func(c *ns) bool { return !slices.ContainsFunc(u.ancestors(c), func(a anc) bool { return a.ns == top }) }) {
			return top
		}
	}
	return nil
}
