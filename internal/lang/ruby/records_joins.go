package ruby

import (
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/sqlread"
)

// What a query asks of other tables (activerecord 8, relation/query_methods.rb joins!, relation/predicate_builder.rb expand_from_hash,
// associations/join_dependency.rb, reflection.rb ThroughReflection), and a query that is kept in a local and built on.

// joins adds the tables that the arguments of call n join: associations by name, those of theirs in a hash, and text.
func (x *fn) joins(q *relation, n *Node) {
	word := " JOIN "
	if n.Str("name") != "joins" {
		word = " LEFT JOIN "
	}
	for _, a := range callArgs(n) {
		if text, ok := constantText(a); ok {
			x.joinText(q, text)
			continue
		}
		x.joinsOf(q, q.c, a, word)
	}
}

// joinText adds a join that is written as text. One that names a table expression of the query (with), or that isn't read, leaves it open.
func (x *fn) joinText(q *relation, text string) {
	text = " " + strings.TrimSpace(text)
	if q.withs || strings.ContainsAny(text, "$?") || sqlread.ReadOne("SELECT 1 FROM t"+text).Gap != "" || !x.joinsKept(text) {
		q.open = true
		return
	}
	q.joined = append(q.joined, text)
}

// joinsKept reports whether each table that text joins holds the records of a model.
func (x *fn) joinsKept(text string) bool {
	words := strings.Fields(text)
	for i, w := range words[:len(words)-1] {
		if strings.EqualFold(w, "JOIN") && x.u.records.kept(strings.Trim(words[i+1], `"`)) == nil {
			return false
		}
	}
	return true
}

// joinsOf adds the associations of class c that a names: one, a list, or a hash with those of the other class.
func (x *fn) joinsOf(q *relation, c *ns, a *Node, word string) {
	switch a.T {
	case "SymbolNode":
		x.joinTo(q, c, literalName(a), word)
	case "ArrayNode":
		for _, e := range a.L("elements") {
			x.joinsOf(q, c, e, word)
		}
	case "HashNode", "KeywordHashNode":
		for _, e := range a.L("elements") {
			if e.T != "AssocNode" || literalName(e.N("key")) == "" {
				q.open = true
				continue
			}
			if to := x.joinTo(q, c, literalName(e.N("key")), word); to != nil {
				x.joinsOf(q, to, e.N("value"), word)
			}
		}
	default:
		q.open = true
	}
}

// joinTo joins the table of association name of class c, with the association's own condition; nil: it is not known, and the query is left open.
func (x *fn) joinTo(q *relation, c *ns, name, word string) *ns {
	r := x.u.records
	a := r.assoc(c, name)
	if a != nil && a.through != "" {
		if t, s := r.through(c, a); s != nil {
			if via := x.joinTo(q, c, a.through, word); via == t.class && via != nil {
				return x.joinOn(q, via, s, word)
			}
		}
		q.open = true
		return nil
	}
	return x.joinOn(q, c, a, word)
}

func (x *fn) joinOn(q *relation, c *ns, a *association, word string) *ns {
	r := x.u.records
	if a == nil || a.key == "" || a.class == nil || !x.u.isModel(a.class) || r.table(c) == "" || r.table(a.class) == "" {
		q.open = true
		return nil
	}
	own, other := r.table(c), r.table(a.class)
	text := word + other + " ON " + other + "." + a.key + " = " + own + ".id"
	if a.kind == "belongs_to" {
		text = word + other + " ON " + other + ".id = " + own + "." + a.key
	}
	if slices.Contains(q.joined, text) {
		return a.class
	}
	if other == r.table(q.c) || q.joins(other) {
		q.open = true // the table a second time, under another name
		return nil
	}
	q.joined = append(q.joined, text)
	if a.with != nil {
		sub := &relation{c: a.class}
		x.over(sub, a.with)
		q.take(sub, other)
	}
	return a.class
}

// joins reports whether the query joins table t by a name that is read.
func (q *relation) joins(t string) bool {
	return slices.ContainsFunc(q.joined, func(j string) bool { return slices.Contains(strings.Fields(j), t) })
}

// take adds what sub asks, whose own table is t.
func (q *relation) take(sub *relation, t string) {
	for _, c := range sub.conds {
		if c.own {
			c.own, c.text = false, t+"."+c.text
		}
		c.sets = ""
		q.conds = append(q.conds, c)
	}
	for _, j := range sub.joined {
		if !slices.Contains(q.joined, j) {
			q.joined = append(q.joined, j)
		}
	}
	q.open = q.open || sub.open
}

// through are the association that a of class c goes through and the one it takes from there; nil: not known, or that one goes through a third.
func (r *records) through(c *ns, a *association) (by, source *association) {
	by = r.assoc(c, a.through)
	if by == nil || by.key == "" || by.through != "" || !r.u.isModel(by.class) {
		return nil, nil
	}
	for _, name := range []string{a.source, r.u.singular(a.name), a.name} {
		if name == "" {
			continue
		}
		if s := r.assoc(by.class, name); s != nil {
			if s.key == "" || s.through != "" || !r.u.isModel(s.class) {
				return nil, nil
			}
			return by, s
		}
		if name == a.source {
			break
		}
	}
	return nil, nil
}

// many is the query of association a, of several, of the record that call n with receiver r asks, a record of class c; nil: not known.
func (x *fn) many(c *ns, a *association, r, n *Node) *relation {
	if a.through != "" {
		by, s := x.u.records.through(c, a)
		if s == nil || x.u.records.table(by.class) == "" || x.u.records.table(s.class) == "" {
			if x.u.isModel(a.class) {
				return &relation{c: a.class, open: true}
			}
			return nil
		}
		q := &relation{c: s.class}
		via, own := x.u.records.table(by.class), x.u.records.table(s.class)
		if via == own {
			q.open = true
			return q
		}
		if s.kind == "belongs_to" {
			q.joined = []string{" JOIN " + via + " ON " + via + "." + s.key + " = " + own + ".id"}
		} else {
			q.joined = []string{" JOIN " + via + " ON " + via + ".id = " + own + "." + s.key}
		}
		if by.kind == "belongs_to" {
			q.open = true // its key is in the record's own row
		} else {
			q.conds = append(q.conds, condPart{text: via + "." + by.key + " = $", vals: []*Node{ownerNode(r, n)}})
		}
		if by.with != nil {
			sub := &relation{c: by.class}
			x.over(sub, by.with)
			q.take(sub, via)
		}
		x.over(q, s.with)
		x.over(q, a.with)
		return q
	}
	if !x.u.isModel(a.class) {
		return nil
	}
	q := &relation{c: a.class, open: a.key == ""}
	if a.key != "" {
		q.conds = append(q.conds, condPart{text: a.key + " = $", own: true, vals: []*Node{ownerNode(r, n)}, sets: a.key})
	}
	x.over(q, a.with)
	return q
}

// over adds the condition of an association, -> { where(state: "active") }, which stands in another place: of its values only constants are told.
func (x *fn) over(q *relation, lambda *Node) {
	if lambda == nil {
		return
	}
	before := len(q.conds)
	b := statements(lambda.N("body"))
	if len(b) != 1 || !x.overChain(q, b[0]) {
		q.open = true
	}
	for i := range q.conds[before:] {
		c := &q.conds[before+i]
		c.stale = c.stale || slices.ContainsFunc(c.vals, func(v *Node) bool { return literal(v) == nil })
	}
}

func (x *fn) overChain(q *relation, n *Node) bool {
	if n == nil || n.T == "SelfNode" {
		return true
	}
	if n.T != "CallNode" {
		return false
	}
	name, r := n.Str("name"), n.N("receiver")
	if name == "not" && r != nil && r.T == "CallNode" && r.Str("name") == "where" && len(callArgs(r)) == 0 {
		if !x.overChain(q, r.N("receiver")) {
			return false
		}
		x.where(q, n, true)
		return true
	}
	return x.overChain(q, r) && x.narrows(q, n)
}

// narrows is relation q after call n of a method of relations; false: n is another.
func (x *fn) narrows(q *relation, n *Node) bool {
	switch name := n.Str("name"); {
	case name == "where":
		x.where(q, n, false)
	case name == "select":
		q.cols = x.columns(n)
	case name == "joins" || strings.HasPrefix(name, "left_") && narrowing[name]:
		x.joins(q, n)
	case name == "with":
		q.open, q.withs = true, true
	case chaining[name], name == batches:
	case narrowing[name]:
		q.open = true
	default:
		return false
	}
	return true
}

// tableAsked is the table that key name of a condition names, where(projects: { id: 1 }), and its class (nil: no model is kept in it): an
// association of class c, or else the table itself.
func (x *fn) tableAsked(c *ns, name string) (string, *ns) {
	r := x.u.records
	if c != nil {
		if a := r.assoc(c, name); a != nil && a.class != nil && x.u.isModel(a.class) && r.table(a.class) != "" {
			return r.table(a.class), a.class
		}
	}
	return name, r.kept(name)
}

// kept is the model whose records table t holds (nil: none): what a query calls otherwise is a name of its own, of a table expression or of a
// table that it joins under another name.
func (r *records) kept(t string) *ns {
	if r.models == nil {
		r.models = map[string]*ns{}
		for _, qn := range slices.Sorted(maps.Keys(r.u.nss)) {
			if m := r.u.nss[qn]; r.u.isModel(m) {
				if t := r.table(m); t != "" && r.models[t] == nil {
					r.models[t] = m
				}
			}
		}
	}
	return r.models[t]
}

// reaches makes sure that table t is one of the query: where no join of it is read, one that isn't has it. false: t is no table that is known.
func (x *fn) reaches(q *relation, t string) bool {
	if x.u.records.kept(t) == nil {
		q.open = true
		return false
	}
	if t != x.u.records.table(q.c) && !q.joins(t) {
		q.joined = append(q.joined, " CROSS JOIN "+t)
		q.open = true
	}
	return true
}

// constantText is the text that a states with no value in it, also in several pieces, one below the other.
func constantText(a *Node) (string, bool) {
	switch a.T {
	case "StringNode":
		return a.Str("unescaped"), !a.Lossy
	case "InterpolatedStringNode":
		var b strings.Builder
		for _, p := range a.L("parts") {
			t, ok := constantText(p)
			if !ok {
				return "", false
			}
			b.WriteString(t)
		}
		return b.String(), true
	}
	return "", false
}

// write is an assignment of a local of a scope.
type write struct {
	n *Node
	// value is what is assigned (nil: an assignment of another form)
	value *Node
	// within are the parts that may be left out or run again, outermost first, in which it stands; nested: in a block of its own locals
	within []*Node
	nested bool
	// loops are those of within that may run again
	loops []*Node
}

// writes are the assignments of each local of Prism scope root, as they are written.
func writes(root *Node) map[string][]write {
	out := map[string][]write{}
	var walk func(n, parent *Node, depth int64, within, loops []*Node)
	walk = func(n, parent *Node, depth int64, within, loops []*Node) {
		if n == nil {
			return
		}
		switch n.T {
		case "DefNode", "ClassNode", "ModuleNode", "SingletonClassNode":
			if n != root {
				return
			}
		case "BlockNode", "LambdaNode":
			if n != root {
				depth, within, loops = depth+1, append(clip(within), n), append(clip(loops), n)
			}
		case "StatementsNode":
			if parent != nil && parent != root && parent.T != "BeginNode" && parent.T != "ParenthesesNode" {
				within = append(clip(within), n)
				if parent.T == "WhileNode" || parent.T == "UntilNode" || parent.T == "ForNode" {
					loops = append(clip(loops), n)
				}
			}
		case "RescueNode", "ElseNode", "RescueModifierNode", "AndNode", "OrNode":
			within = append(clip(within), n)
		case "LocalVariableWriteNode", "LocalVariableOperatorWriteNode", "LocalVariableOrWriteNode", "LocalVariableAndWriteNode",
			"LocalVariableTargetNode":
			if d, _ := n.Int("depth"); d == depth {
				w := write{n: n, within: within, nested: depth > 0, loops: loops}
				if n.T == "LocalVariableWriteNode" {
					w.value = n.N("value")
				}
				out[n.Str("name")] = append(out[n.Str("name")], w)
			}
		}
		for _, c := range children(n) {
			walk(c, n, depth, within, loops)
		}
	}
	walk(root, nil, 0, nil, nil)
	for _, ws := range out {
		slices.SortStableFunc(ws, func(a, b write) int { return int(a.n.E) - int(b.n.E) })
	}
	return out
}

// scopeOf is the scope of the local that n reads (nil: not known).
func (x *fn) scopeOf(n *Node) *pscope {
	depth, _ := n.Int("depth")
	s := x.scope
	for i := int64(0); i < depth && s != nil && !s.barrier; i++ {
		s = s.up
	}
	if s == nil || s.root == nil {
		return nil
	}
	return s
}

// assignments are those of each local of s.
func (s *pscope) assignments() map[string][]write {
	if s.writes == nil {
		s.writes = writes(s.root)
	}
	return s.writes
}

// heldRecord is the model whose records local n holds, where every assignment of it gives one of the same (nil: not known, or a parameter).
func (x *fn) heldRecord(n *Node) *ns {
	s, name := x.scopeOf(n), n.Str("name")
	if s == nil {
		return nil
	}
	if c, ok := s.records[name]; ok {
		return c
	}
	if s.records == nil {
		s.records = map[string]*ns{}
	}
	s.records[name] = nil // for one that is asked of itself: x = x.next
	here := x.scope
	defer func() { x.scope = here }()
	x.scope = s
	var c *ns
	for _, w := range s.assignments()[name] {
		if w.value == nil || w.nested {
			return nil
		}
		of := x.recordClass(w.value)
		if of == nil || c != nil && of != c {
			return nil
		}
		c = of
	}
	if c == nil || takes(s.root, name) {
		return nil
	}
	s.records[name] = c
	return c
}

// takes reports whether def or block root has a parameter called name.
func takes(root *Node, name string) bool {
	var in func(n *Node) bool
	in = func(n *Node) bool {
		if n == nil {
			return false
		}
		if strings.Contains(n.T, "Parameter") && n.get("name") != nil && n.Str("name") == name {
			return true
		}
		return slices.ContainsFunc(children(n), in)
	}
	return in(root.N0("parameters"))
}

// held is the query that local n holds where it is read: that of the last assignment before it. Where another may have come in between, or
// comes in the next round of a loop, the query is open. nil: none is known.
func (x *fn) held(n *Node) *relation {
	depth, _ := n.Int("depth")
	s := x.scopeOf(n)
	if s == nil {
		return nil
	}
	here := x.scope
	defer func() { x.scope = here }()
	x.scope = s // the names in what was assigned are read there
	open := false
	ws := s.assignments()[n.Str("name")]
	for _, w := range ws {
		if w.n.E > n.S && slices.ContainsFunc(w.loops, n.within) {
			open = true
		}
	}
	var others []*ns
	for i := len(ws) - 1; i >= 0; i-- {
		w := ws[i]
		if w.n.E > n.S {
			continue
		}
		if w.value == nil {
			return nil
		}
		var q *relation
		if !w.nested {
			if q = x.relationOf(w.value); q == nil {
				return nil
			}
		}
		if w.nested || slices.ContainsFunc(w.within, func(b *Node) bool { return !n.within(b) }) {
			open = true
			if q != nil {
				others = append(others, q.c)
			}
			continue
		}
		for _, c := range others {
			if c != q.c {
				return nil
			}
		}
		for i := range q.conds {
			c := &q.conds[i]
			c.stale = c.stale || slices.ContainsFunc(c.vals, func(v *Node) bool { return !s.same(v, w.n, n, depth == 0) })
		}
		q.open = q.open || open
		return q
	}
	return nil
}

// same reports whether v, a value written in assignment w, is the same where n reads what was assigned.
func (s *pscope) same(v, w, n *Node, here bool) bool {
	switch v.T {
	case "SelfNode":
		return here
	case "LocalVariableReadNode":
		if d, _ := v.Int("depth"); !here || d != 0 {
			return false
		}
		return !slices.ContainsFunc(s.writes[v.Str("name")], func(o write) bool {
			return o.n.E > w.S && o.n.S < n.E || slices.ContainsFunc(o.loops, n.within)
		})
	}
	return literal(v) != nil
}

// either is the query that a choice between two has for its value: what both ask, and it is open where they differ.
func (x *fn) either(n *Node) *relation {
	other := "subsequent"
	if n.T == "UnlessNode" {
		other = "else_clause"
	}
	last := func(b *Node) *relation {
		if b != nil && b.T == "ElseNode" {
			b = b.N("statements")
		}
		st := statements(b)
		if len(st) == 0 {
			return nil
		}
		return x.relationOf(st[len(st)-1])
	}
	a, b := last(n.N("statements")), last(n.N(other))
	if a == nil || b == nil || a.c != b.c {
		return nil
	}
	out := &relation{c: a.c, self: a.self || b.self, withs: a.withs || b.withs, open: a.open || b.open}
	for _, c := range a.conds {
		if slices.ContainsFunc(b.conds, func(o condPart) bool { return o.text == c.text && slices.Equal(o.vals, c.vals) }) {
			out.conds = append(out.conds, c)
		}
	}
	for _, j := range a.joined {
		if slices.Contains(b.joined, j) {
			out.joined = append(out.joined, j)
		}
	}
	out.open = out.open || len(out.conds) != len(a.conds) || len(out.conds) != len(b.conds) || len(out.joined) != len(a.joined) || len(out.joined) != len(b.joined)
	return out
}

// from writes the tables of query q, its own called t.
func (s *statement) from(q *relation, t string) { s.add(t + strings.Join(q.joined, "")) }
