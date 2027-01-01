package ruby

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Active Record (activerecord 8, querying.rb, relation/query_methods.rb, relation.rb, persistence.rb, associations.rb,
// model_schema.rb): the statement that a call on a model's class, on a relation or on a record sends. The table is the
// class's name in the plural or the one it states; what where, find_by and an association ask for are the statement's
// conditions, and the values its parameters. The call carries the statement (statement.on), which its rule reads
// (catalog/activerecord). What the program computes, or asks by a scope of its own, is a
// part of the text that isn't known, never left out.

const (
	recordBase    = "ActiveRecord::Base"
	relationClass = "ActiveRecord::Relation"
)

// association is what belongs_to, has_one or has_many says of a model.
type association struct {
	kind  string
	class *ns
	key   string // the column that holds the other's id: in the model's own table for belongs_to, else in class's ("": not known)
	name  string
	// through is the association it goes through ("": none), source the one of that class it takes ("": called as it is)
	through, source string
	with            *Node // its own condition, -> { where(…) } (nil: none)
}

// records are the models of the program.
type records struct {
	u          *unit
	tables     map[*ns]string
	assocs     map[*ns]map[string]*association
	scopes     map[*ns]map[string]bool
	conditions map[*Node]bool // the lambdas that are an association's own condition
	models     map[string]*ns // by table, made when a condition first names one
}

func (u *unit) isModel(c *ns) bool {
	return c != nil && !c.module && c.of == nil && c.qn != recordBase && u.libAncestors(c)[recordBase]
}

// abstract reports a class with abstract_class = true or primary_abstract_class, which has no table.
func (u *unit) abstract(c *ns) bool {
	for _, b := range c.bodies {
		for _, s := range statements(b.n.N("body")) {
			if s.T == "CallNode" && (s.Str("name") == "abstract_class=" || s.Str("name") == "primary_abstract_class") {
				return true
			}
		}
	}
	return false
}

// table is the table of model c ("": it has none, or a name that is computed).
func (r *records) table(c *ns) string {
	if t, ok := r.tables[c]; ok {
		return t
	}
	r.tables[c] = ""
	r.tables[c] = r.tableName(c)
	return r.tables[c]
}

func (r *records) tableName(c *ns) string {
	u := r.u
	if u.abstract(c) {
		return "" // self there is one of the classes below it
	}
	for _, b := range c.bodies {
		for _, s := range statements(b.n.N("body")) {
			if s.T == "CallNode" && s.Str("name") == "table_name=" && len(callArgs(s)) == 1 {
				t, _ := u.eval(callArgs(s)[0], scope{lex: b.lex, on: c}).str()
				return t[strings.LastIndex(t, ".")+1:]
			}
		}
	}
	if s, ok := u.superOf(c); ok && s.ns != nil && u.isModel(s.ns) && !u.abstract(s.ns) {
		return r.table(s.ns) // a class below a model is kept in its table
	}
	name := u.plural(u.underscore(c.qn[strings.LastIndex(c.qn, ":")+1:]))
	// the prefix that a module around it states, the innermost first, else its own class
	var around []*ns
	for in := c.qn; strings.Contains(in, "::"); {
		in = in[:strings.LastIndex(in, "::")]
		if m := u.nss[in]; m != nil {
			around = append(around, m)
		}
	}
	if len(around) > 0 && u.isModel(around[0]) {
		return u.singular(r.table(around[0])) + "_" + name
	}
	for _, in := range append(around, c) {
		m := u.lookup(in.meta, "table_name_prefix", 0, true).m
		if m == nil {
			continue
		}
		b := statements(m.node.N("body"))
		if m.kind != mDef || len(b) != 1 {
			return ""
		}
		p, ok := u.eval(b[0], scope{lex: m.lex, on: in}).str()
		if !ok {
			return ""
		}
		return p + name
	}
	return name
}

var associationKinds = map[string]bool{"belongs_to": true, "has_one": true, "has_many": true, "has_and_belongs_to_many": true}

// read reads what the body of c states: its associations and scopes.
func (r *records) read(c *ns) {
	if r.assocs[c] != nil {
		return
	}
	as, scopes := map[string]*association{}, map[string]bool{}
	r.assocs[c], r.scopes[c] = as, scopes
	names := map[string]bool{"scope": true}
	for k := range associationKinds {
		names[k] = true
	}
	sc := &script{u: r.u, running: map[*Node]bool{}, below: func(n *Node) bool { return callsBelow(n, names) }}
	sc.call = func(n, _ *Node, at grapeAt) bool {
		kind := n.Str("name")
		if !names[kind] {
			return false
		}
		name, ok := r.u.first(written(n), at.s)
		if !ok {
			return true
		}
		if kind == "scope" {
			scopes[name] = true
			return true
		}
		as[name] = r.association(c, kind, name, n, at)
		return true
	}
	sc.class(c)
	if s, ok := r.u.superOf(c); ok && s.ns != nil && r.u.isModel(s.ns) {
		r.read(s.ns)
		for k, a := range r.assocs[s.ns] {
			if as[k] == nil {
				as[k] = a
			}
		}
		for k := range r.scopes[s.ns] {
			scopes[k] = true
		}
	}
}

func (r *records) association(c *ns, kind, name string, n *Node, at grapeAt) *association {
	opts, all := r.u.optionValues(n, at.s)
	a := &association{kind: kind}
	class := r.u.camelize(name)
	if kind == "has_many" || kind == "has_and_belongs_to_many" {
		class = r.u.camelize(r.u.singular(name))
	}
	if v, given := opts["class_name"]; given {
		class, _ = v.str()
	}
	_, poly := opts["polymorphic"]
	a.name = name
	if v, through := opts["through"]; through {
		if a.through, _ = v.str(); a.through == "" {
			a.through = "?" // its name isn't read: no association is called so
		}
		a.source, _ = opts["source"].str()
	}
	for _, arg := range callArgs(n) {
		if arg.T == "LambdaNode" {
			a.with = arg
		}
	}
	if _, through := opts["through"]; !poly && !(through && opts["source"].known) {
		a.class = r.u.modelNamed(c, class)
	}
	_, through := opts["through"]
	_, as := opts["as"]
	switch v, given := opts["foreign_key"]; {
	case !all || through || as || kind == "has_and_belongs_to_many":
	case given:
		a.key, _ = v.str()
	case kind == "belongs_to":
		a.key = name + "_id"
	default:
		a.key = r.u.underscore(c.qn[strings.LastIndex(c.qn, ":")+1:]) + "_id"
	}
	return a
}

// modelNamed is the class called name as model c names it (ActiveRecord's compute_type): below c, or below a module c
// stands in, innermost first.
func (u *unit) modelNamed(c *ns, name string) *ns {
	if top, whole := strings.CutPrefix(name, "::"); whole {
		return u.nss[top]
	}
	for in := c.qn; ; {
		if m := u.nss[in+"::"+name]; m != nil {
			return m
		}
		i := strings.LastIndex(in, "::")
		if i < 0 {
			break
		}
		in = in[:i]
	}
	return u.nss[name]
}

// assoc is association name of model c (nil: none, or the program defines a method of the name).
func (r *records) assoc(c *ns, name string) *association {
	if !r.u.isModel(c) {
		return nil
	}
	r.read(c)
	return r.assocs[c][name]
}

// One record of a class, and what makes one: the methods whose value is a record of the class they are called on.
var recordMakers = map[string]bool{"find": true, "find_by": true, "find_by!": true, "find_by_id": true, "first": true, "first!": true,
	"last": true, "last!": true, "take": true, "take!": true, "create": true, "create!": true, "find_or_create_by": true,
	"find_or_create_by!": true, "find_or_initialize_by": true, "create_or_find_by": true, "create_or_find_by!": true, "sole": true,
	"find_sole_by": true}

// chaining are the methods of a relation whose value is a relation: those with no condition.
var chaining = map[string]bool{"all": true, "order": true, "reorder": true, "limit": true, "offset": true, "includes": true, "preload": true,
	"eager_load": true, "select": true, "distinct": true, "lock": true, "readonly": true, "references": true, "strict_loading": true,
	"reverse_order": true, "in_order_of": true, "optimizer_hints": true, "annotate": true, "extending": true, "create_with": true}

// batches is a relation read some rows at a time: in_batches.delete_all changes the same rows.
const batches = "in_batches"

// narrowing are those that ask for more or for something else, in a way that isn't read.
var narrowing = map[string]bool{"joins": true, "left_joins": true, "left_outer_joins": true, "group": true, "having": true, "or": true,
	"merge": true, "from": true, "unscope": true, "rewhere": true, "with": true, "and": true, "invert_where": true, "unscoped": true,
	"only": true, "except": true}

// reading are the methods that send a relation's query.
var reading = map[string]bool{"find": true, "find_by": true, "find_by!": true, "find_by_id": true, "first": true, "first!": true, "last": true,
	"last!": true, "take": true, "take!": true, "pluck": true, "pick": true, "ids": true, "count": true, "sum": true, "maximum": true,
	"minimum": true, "average": true, "exists?": true, "any?": true, "none?": true, "many?": true, "empty?": true, "find_each": true,
	"find_in_batches": true, "in_batches": true, "to_a": true, "load": true, "each": true, "map": true, "size": true, "sole": true,
	"find_sole_by": true, "find_or_initialize_by": true}

// writing are the methods that change rows of a relation or a class.
var writing = map[string]string{"create": "INSERT", "create!": "INSERT", "insert": "INSERT", "insert!": "INSERT", "insert_all": "INSERT",
	"insert_all!": "INSERT", "upsert": "INSERT", "upsert_all": "INSERT", "find_or_create_by": "INSERT", "find_or_create_by!": "INSERT",
	"create_or_find_by": "INSERT", "create_or_find_by!": "INSERT", "update_all": "UPDATE", "touch_all": "UPDATE",
	"update_counters": "UPDATE", "delete_all": "DELETE", "destroy_all": "DELETE", "delete_by": "DELETE", "destroy_by": "DELETE"}

// saving are the methods that change a record's own row.
var saving = map[string]string{"save": "SAVE", "save!": "SAVE", "update": "UPDATE", "update!": "UPDATE", "update_columns": "UPDATE",
	"update_column": "UPDATE", "update_attribute": "UPDATE", "update_attribute!": "UPDATE", "touch": "UPDATE", "increment!": "UPDATE",
	"decrement!": "UPDATE", "toggle!": "UPDATE", "destroy": "DELETE", "destroy!": "DELETE", "delete": "DELETE"}

// relation is what a query asks for so far.
type relation struct {
	c     *ns
	conds []condPart
	// open: something else narrows it, or widens it, that isn't read
	open bool
	cols []string
	self bool // it is asked of self, a class or one below it
	// joined are the joins that are read, as text; withs: it has table expressions of its own (with), which a join may name
	joined []string
	withs  bool
}

// condPart is one condition: text with a $ for each of the values.
type condPart struct {
	text string
	vals []*Node
	sets string // the column it holds equal to its value ("": another condition): a record made through the relation has it
	// own: the text begins with a column of the relation's own table. stale: its values were computed at another place
	own, stale bool
}

// recordClass is the model whose record expression n is (nil: not known).
func (x *fn) recordClass(n *Node) *ns {
	named := func(t *ctree.TypeRef) *ns {
		if lib, name := classOf(t); !lib && name != "" {
			if c := x.u.nss[name]; x.u.isModel(c) {
				return c
			}
		}
		return nil
	}
	switch {
	case n == nil || n.T == "SelfNode":
		if x.self == selfInstance && x.cls != nil && x.cls.of == nil && x.u.isModel(x.cls) {
			return x.cls
		}
		if x.self == selfInstance && x.cls != nil && x.cls.module {
			return x.u.modelOf(x.cls)
		}
	case n.T == "ParenthesesNode":
		if st := statements(n.N("body")); len(st) == 1 {
			return x.recordClass(st[0])
		}
	case n.T == "LocalVariableReadNode":
		depth, _ := n.Int("depth")
		s := x.scope
		for i := int64(0); i < depth && s != nil && !s.barrier; i++ {
			s = s.up
		}
		if s != nil {
			if c := named(s.types[n.Str("name")]); c != nil || s.types[n.Str("name")] != nil {
				return c
			}
			return x.heldRecord(n)
		}
	case n.T == "InstanceVariableReadNode":
		if c := x.selfType(); c != nil {
			return named(x.u.ivarTypes[ivarKey{x.u.varOwner(c, n.Str("name")), n.Str("name")}])
		}
	case n.T == "CallNode":
		name, r := n.Str("name"), n.N("receiver")
		if recordMakers[name] || name == "new" || name == "build" {
			if q := x.relationOf(r); q != nil {
				if name == "find" && len(callArgs(n)) != 1 {
					return nil // several
				}
				return q.c
			}
		}
		if c := x.recordClass(r); c != nil && len(callArgs(n)) == 0 && x.u.runs(c, name) == nil {
			if a := x.u.records.assoc(c, name); a != nil && (a.kind == "belongs_to" || a.kind == "has_one") && x.u.isModel(a.class) {
				return a.class
			}
		}
	}
	return nil
}

// recordReceiver is the class whose method name a call on r runs, where what the program states of its models tells it (nil: it doesn't): that
// of the record that an association or a query gives, or, of a relation, the model's own, whose class methods answer on it.
func (x *fn) recordReceiver(r *Node, name string) *ns {
	if c := x.recordClass(r); c != nil {
		return c
	}
	if q := x.relationOf(r); q != nil && x.u.lookup(q.c.meta, name, 0, false).m != nil {
		return q.c.meta
	}
	return nil
}

// relationOf is the query that expression n, a receiver, stands for (nil: it is none that is known).
func (x *fn) relationOf(n *Node) *relation {
	if n == nil || n.T == "SelfNode" {
		if c := x.selfType(); c != nil && c.of != nil && x.u.isModel(c.of) {
			return &relation{c: c.of, self: true}
		}
		return nil
	}
	if n.T == "ConstantReadNode" || n.T == "ConstantPathNode" {
		if c := x.u.resolve(x.lex, n).ns; x.u.isModel(c) {
			return &relation{c: c}
		}
		return nil
	}
	if n.T == "ParenthesesNode" {
		if st := statements(n.N("body")); len(st) == 1 {
			return x.relationOf(st[0])
		}
	}
	switch n.T {
	case "LocalVariableReadNode":
		return x.held(n)
	case "IfNode", "UnlessNode":
		return x.either(n)
	}
	if n.T != "CallNode" {
		return nil
	}
	name, r := n.Str("name"), n.N("receiver")
	if name == "not" && r != nil && r.T == "CallNode" && r.Str("name") == "where" && len(callArgs(r)) == 0 { // where.not(…)
		q := x.relationOf(r.N("receiver"))
		if q != nil {
			x.where(q, n, true)
		}
		return q
	}
	if q := x.relationOf(r); q != nil && (r != nil || chaining[name] || narrowing[name] || name == "where" || x.u.records.scope(q.c, name)) {
		own := x.u.lookup(q.c.meta, name, 0, true).m != nil
		switch {
		case own || x.u.records.scope(q.c, name):
			q.open = true // a scope or a class method of the program's own
		case !x.narrows(q, n):
			return nil
		}
		return q
	}
	if c := x.recordClass(r); c != nil && x.u.runs(c, name) == nil {
		if a := x.u.records.assoc(c, name); a != nil && strings.HasSuffix(a.kind, "many") {
			return x.many(c, a, r, n)
		}
	}
	return nil
}

// ownerNode is receiver r of call n, self where it is not written.
func ownerNode(r, n *Node) *Node {
	if r != nil {
		return r
	}
	return maker{n}.node("SelfNode")
}

// scope reports a scope of model c called name.
func (r *records) scope(c *ns, name string) bool {
	r.read(c)
	return r.scopes[c][name]
}

// columns are the columns the arguments of call n name.
func (x *fn) columns(n *Node) []string {
	var out []string
	for _, a := range callArgs(n) {
		name := literalName(a)
		if a.T != "SymbolNode" || name == "" {
			return nil
		}
		out = append(out, name)
	}
	return out
}

// where adds the conditions the arguments of call n ask for (not: that they don't hold).
func (x *fn) where(q *relation, n *Node, not bool) {
	args := callArgs(n)
	if len(args) == 0 {
		return
	}
	if args[0].T == "KeywordHashNode" || args[0].T == "HashNode" {
		x.asks(q, args[0], not)
		return
	}
	if lit := literal(args[0]); lit != nil && lit.Lit == model.LitString && args[0].T == "StringNode" && !not {
		if t := lit.Text; !strings.Contains(t, "$") && strings.Count(t, "?") == len(args)-1 {
			q.conds = append(q.conds, condPart{text: "(" + strings.ReplaceAll(t, "?", "$") + ")", vals: args[1:]})
			return
		}
	}
	q.open = true
}

// asks adds the conditions of hash h: each key a column, or an association by its record.
func (x *fn) asks(q *relation, h *Node, not bool) { x.asksOf(q, q.c, "", h, not) }

// asksOf is asks of the columns of table of, whose class is c (nil: not known); "": the query's own.
func (x *fn) asksOf(q *relation, c *ns, of string, h *Node, not bool) {
	for _, e := range h.L("elements") {
		if e.T != "AssocNode" || literalName(e.N("key")) == "" {
			q.open = true
			continue
		}
		name, v := literalName(e.N("key")), e.N("value")
		if v.T == "HashNode" || v.T == "KeywordHashNode" { // columns of another table
			t, tc := x.tableAsked(c, name)
			if x.reaches(q, t) {
				x.asksOf(q, tc, t, v, not)
			}
			continue
		}
		own := of == ""
		if t, col, other := strings.Cut(name, "."); other { // "members.state" => 1
			if !x.reaches(q, t) {
				continue
			}
			own, name = false, t+"."+col
		} else if a := x.u.records.assoc(c, name); a != nil && a.kind == "belongs_to" {
			if a.key == "" {
				q.open = true
				continue
			}
			name = a.key
		}
		if !own && of != "" && !strings.Contains(name, ".") {
			name = of + "." + name
		}
		op, none := " = ", " IS NULL"
		if not {
			op, none = " <> ", " IS NOT NULL"
		}
		switch v.T {
		case "NilNode":
			q.conds = append(q.conds, condPart{text: name + none, own: own})
		case "RangeNode":
			from, to, last := v.N("left"), v.N("right"), " <= "
			if slices.Contains(v.Flags, "exclude_end") {
				last = " < "
			}
			switch {
			case not || from == nil && to == nil:
				q.open = true
			case to == nil:
				q.conds = append(q.conds, condPart{text: name + " >= $", own: own, vals: []*Node{from}})
			default:
				if from != nil {
					q.conds = append(q.conds, condPart{text: name + " >= $", own: own, vals: []*Node{from}})
				}
				q.conds = append(q.conds, condPart{text: name + last + "$", own: own, vals: []*Node{to}})
			}
		case "ArrayNode":
			if not {
				q.conds = append(q.conds, condPart{text: name + " NOT IN ($)", own: own, vals: []*Node{v}})
			} else {
				q.conds = append(q.conds, condPart{text: name + " IN ($)", own: own, vals: []*Node{v}})
			}
		default:
			c := condPart{text: name + op + "$", own: own, vals: []*Node{v}}
			if !not && own {
				c.sets = name
			}
			q.conds = append(q.conds, c)
		}
	}
}

// statement is the text of a statement being written: constant parts, and values between them.
type statement struct {
	x     *fn
	at    ctree.Site
	parts []*ctree.Expr
	text  strings.Builder
	vals  []*ctree.Expr
	decls []*ctree.Stmt
	kept  map[*Node]func() *ctree.Expr
	call  *ctree.Expr // the call it is put on
}

// stringType is the type of a statement's text: a string in the model's own terms, whose parts put together are read.
func stringType() *ctree.TypeRef { return ctree.Basic(model.BasicString, 0) }

func (s *statement) add(text string) { s.text.WriteString(text) }

// unknown puts a value here, or a condition, that the program computes: what the relation or the record has made of it.
func (s *statement) unknown() {
	s.flush()
	s.parts = append(s.parts, s.x.libCall(s.at, s.x.opaqueValue(s.at, rowSelfObject, model.ReasonOutsideCode), "ActiveRecord::Relation", "to_sql",
		[]*ctree.Expr{nilLit(s.at)}, nil, stringType()))
}

// otherColumns stands for the columns of a statement that aren't known: a name no table has.
const otherColumns = `"(columns not known)"`

// others sets columns that aren't known.
func (s *statement) others() {
	s.add(otherColumns + " = ")
	s.unknown()
}

func (s *statement) flush() {
	if s.text.Len() > 0 {
		s.parts = append(s.parts, &ctree.Expr{Kind: ctree.ExprLit, Site: s.at, Type: stringType(), Lit: model.LitString, Text: s.text.String()})
		s.text.Reset()
	}
}

// with writes text, each $ in it the next of vals.
func (s *statement) with(text string, vals []*Node) {
	for _, r := range text {
		if r == '$' && len(vals) > 0 {
			s.value(vals[0])
			vals = vals[1:]
			continue
		}
		s.text.WriteRune(r)
	}
}

// withOld writes condition c, whose values the program had computed before: constants as they are, and the others as such.
func (s *statement) withOld(c condPart) {
	vals := c.vals
	for _, r := range c.text {
		switch {
		case r != '$' || len(vals) == 0:
			s.text.WriteRune(r)
			continue
		case literal(vals[0]) != nil:
			s.value(vals[0])
		default:
			s.vals = append(s.vals, s.x.opaqueValue(s.at, rowSelfObject, model.ReasonOutsideCode))
			s.add("$" + strconv.Itoa(len(s.vals)))
		}
		vals = vals[1:]
	}
}

// value writes a parameter holding n, which is evaluated once, for the statement and the call.
func (s *statement) value(n *Node) {
	var e *ctree.Expr
	if lit := literal(n); lit != nil {
		e = lit
	} else if n.T == "SelfNode" {
		e = s.x.value(n)
	} else {
		use := s.kept[n]
		if use == nil {
			var d *ctree.Stmt
			d, use = s.x.temp(site(n), s.x.value(n))
			s.decls, s.kept[n] = append(s.decls, d), use
		}
		e = use()
	}
	s.vals = append(s.vals, e)
	s.add("$" + strconv.Itoa(len(s.vals)))
}

func (s *statement) where(q *relation) {
	word := " WHERE "
	for _, c := range q.conds {
		s.add(word)
		if c.own && len(q.joined) > 0 {
			s.add(s.x.u.records.table(q.c) + ".")
		}
		if c.stale {
			s.withOld(c)
		} else {
			s.with(c.text, c.vals)
		}
		word = " AND "
	}
	if q.open {
		s.add(word)
		s.unknown()
	}
}

// on puts the statement on call e, which sends it, as two keyword arguments of its own that no Ruby program writes. A call
// that isn't known otherwise is the library's method of owner. false: e holds no call.
func (s *statement) on(e *ctree.Expr, owner string) bool {
	switch {
	case e == nil:
		return false
	case e.Kind == ctree.ExprBlock || e.Kind == ctree.ExprSeq || e.Kind == ctree.ExprIndex:
		return s.on(e.X, owner)
	case e.Kind == ctree.ExprCond: // of a safe navigation
		return s.on(e.Then, owner)
	case e.Kind == ctree.ExprOpaque && e.Call && e.Sym.Kind == ctree.SymMethod:
		named(e, owner)
	case e.Kind != ctree.ExprCall || e.Sym.Pkg != Lib:
		return false
	}
	quiet(e.Recv)
	s.flush()
	text := s.parts[0]
	for _, p := range s.parts[1:] {
		text = &ctree.Expr{Kind: ctree.ExprOperator, Site: s.at, Type: stringType(), Op: model.OperatorAdd, X: text, Y: p}
	}
	text.Keyword = "sends statement"
	list := &ctree.Expr{Kind: ctree.ExprCollection, Site: s.at, Type: libType("Array"), Args: s.vals, Keyword: "sends values"}
	e.Keywords = append(clip(e.Keywords), text, list)
	s.call = e
	return true
}

// named makes the open call e one of library class owner's method of the name.
func named(e *ctree.Expr, owner string) {
	*e = ctree.Expr{Kind: ctree.ExprCall, Site: e.Site, Type: e.Type, Recv: e.Recv, Args: e.Args, Keywords: e.Keywords,
		Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: Lib, Owner: owner, Name: e.Sym.Name}}
}

// quiet names the calls that make the relation e, of which one is read or used further on, by the module that defines them:
// they send nothing.
func quiet(e *ctree.Expr) {
	for ; e != nil; e = e.Recv {
		if e.Kind == ctree.ExprOpaque && e.Call {
			if queries := e.Sym.Name == "where" || e.Sym.Name == "not" || chaining[e.Sym.Name] || narrowing[e.Sym.Name]; queries && e.Sym.Kind == ctree.SymMethod {
				named(e, "ActiveRecord::QueryMethods") // on a relation, as all of the chain is
			}
			continue
		}
		if e.Kind != ctree.ExprCall || e.Sym.Pkg != Lib || e.Sym.Owner != metaName(recordBase) && e.Sym.Owner != relationClass || e.Sym.Name != "where" && e.Sym.Name != batches && !chaining[e.Sym.Name] && !narrowing[e.Sym.Name] {
			return
		}
		e.Sym.Owner = "ActiveRecord::QueryMethods"
	}
}

// recordCall is call n with the statement it sends before it (nil: none that is known).
func (x *fn) recordCall(n *Node) *ctree.Expr {
	name := n.Str("name")
	if associationKinds[name] && n.N("receiver") == nil {
		for _, a := range callArgs(n) {
			if a.T == "LambdaNode" {
				if x.u.records.conditions == nil {
					x.u.records.conditions = map[*Node]bool{}
				}
				x.u.records.conditions[a] = true
			}
		}
	}
	if x.condition && !x.sent[n] && (name == "where" || name == "not" || chaining[name] || narrowing[name]) { // asked where the association is, and sent there
		x.sent[n] = true
		v := x.call(n)
		quiet(v)
		return v
	}
	if r := n.N("receiver"); name == "assign_attributes" && r != nil && len(callArgs(n)) == 1 {
		names, _, _ := pairs(callArgs(n)[0])
		for _, a := range names {
			x.sets(r, a)
		}
	}
	if set := attributeSet(n); set != "" {
		x.sets(n.N("receiver"), set)
	}
	kind, saves := saving[name]
	_, writes := writing[name]
	relates := reading[name] || writes || name == "where" || name == "not" || chaining[name] || narrowing[name]
	if !saves && !x.sent[n] { // first: an association may have the name of a query method (project.group)
		if c, a := x.owner(n); a != nil {
			return x.ownerCall(n, c, a)
		}
	}
	if !saves && !relates || x.sent[n] {
		return nil
	}
	r := n.N("receiver")
	s := &statement{x: x, at: site(n), kept: map[*Node]func() *ctree.Expr{}}
	var q *relation
	if relates {
		q = x.relationOf(r)
	}
	switch {
	case q != nil && (reading[name] || writes):
		if x.u.lookup(q.c.meta, name, 0, true).m != nil || !x.sends(s, q, n, name) {
			return nil
		}
	case q != nil: // a relation used as a value: its query is sent when it is read
		if q = x.relationOf(n); q == nil {
			return nil
		}
		x.selects(s, q)
	case saves:
		c := x.recordClass(r)
		if c == nil || x.u.runs(c, name) != nil || x.u.records.table(c) == "" {
			return nil
		}
		x.saves(s, c, n, name, kind)
	default:
		return nil
	}
	if q != nil && x.u.records.table(q.c) == "" {
		return nil
	}
	for in := n; in != nil && in.T == "CallNode"; in = in.N("receiver") { // the calls that make the query send none
		x.sent[in] = true
	}
	for k, use := range s.kept {
		x.kept[k] = use
	}
	v := x.call(n)
	if c := x.recordClass(n); c != nil && !(reading[name] && name == "find" && len(callArgs(n)) != 1) {
		v.Type = ctree.PointerTo(ctree.Named(c.qn))
	}
	owner, c, exact := relationClass, (*ns)(nil), false
	if q == nil {
		owner, c = recordBase, x.recordClass(r)
	} else {
		c, exact = q.c, !q.self && strings.HasPrefix(name, "create") // a new record is of the class itself
	}
	if !s.on(v, owner) {
		return v
	}
	x.ran(s.call, c, name, n, exact)
	return &ctree.Expr{Kind: ctree.ExprBlock, Site: s.at, Type: v.Type, Stmt: block(s.at, s.decls...), X: v}
}

func (x *fn) selects(s *statement, q *relation) {
	t := x.u.records.table(q.c)
	cols := t + ".*"
	if len(q.cols) > 0 {
		cols = strings.Join(q.cols, ", ")
		if len(q.joined) > 0 {
			cols = t + "." + strings.Join(q.cols, ", "+t+".")
		}
	}
	s.add("SELECT " + cols + " FROM ")
	s.from(q, t)
	s.where(q)
}

// rows says which rows a change of table t is of; those of a query with other tables are asked for by their ids.
func (s *statement) rows(q *relation, t string) {
	if len(q.joined) == 0 {
		s.where(q)
		return
	}
	s.add(" WHERE " + t + ".id IN (SELECT " + t + ".id FROM ")
	s.from(q, t)
	s.where(q)
	s.add(")")
}

// sends writes the statement of call name on relation q; false: it sends none that is known.
func (x *fn) sends(s *statement, q *relation, n *Node, name string) bool {
	args := callArgs(n)
	t := x.u.records.table(q.c)
	byID := func() {
		switch {
		case len(args) == 0:
		case args[0].T == "KeywordHashNode" || args[0].T == "HashNode":
			x.asks(q, args[0], false)
		case len(args) == 1 && args[0].T != "SplatNode" && args[0].T != "StringNode":
			q.conds = append(q.conds, condPart{text: "id = $", own: true, vals: args})
		default:
			q.open = true
		}
	}
	switch op := writing[name]; op {
	case "":
		switch name {
		case "find", "find_by_id", "exists?":
			byID()
		case "find_by", "find_by!", "find_sole_by", "find_or_initialize_by":
			x.where(q, n, false)
		case "pluck", "pick", "ids":
			if q.cols = x.columns(n); name == "ids" {
				q.cols = []string{"id"}
			}
		case "select":
			q.cols = x.columns(n)
		}
		x.selects(s, q)
	case "INSERT":
		var h *Node
		if len(args) > 0 {
			h = args[0]
		}
		x.inserts(s, t, h, q)
	case "UPDATE":
		s.add("UPDATE " + t + " SET ")
		if len(args) == 0 || !x.assigns(s, q.c, args[0]) {
			s.others()
		}
		s.rows(q, t)
	case "DELETE":
		if strings.HasSuffix(name, "_by") {
			x.where(q, n, false)
		}
		s.add("DELETE FROM " + t)
		s.rows(q, t)
	}
	return true
}

// pairs are the columns and values hash h gives; whole is false where it gives others that aren't known.
func pairs(h *Node) (cols []string, vals []*Node, whole bool) {
	if h == nil {
		return nil, nil, true
	}
	if h.T != "KeywordHashNode" && h.T != "HashNode" {
		return nil, nil, false
	}
	whole = true
	for _, e := range h.L("elements") {
		if e.T != "AssocNode" || literalName(e.N("key")) == "" {
			whole = false
			continue
		}
		cols, vals = append(cols, literalName(e.N("key"))), append(vals, e.N("value"))
	}
	return cols, vals, whole
}

// inserts writes the insertion of a row of the values of h, and of those the relation holds equal.
func (x *fn) inserts(s *statement, t string, h *Node, q *relation) {
	cols, vals, whole := pairs(h)
	for i, c := range cols {
		if a := x.u.records.assoc(q.c, c); a != nil && a.kind == "belongs_to" && a.key != "" {
			cols[i] = a.key
		}
	}
	for _, c := range q.conds {
		if c.sets != "" && !slices.Contains(cols, c.sets) {
			cols, vals = append(cols, c.sets), append(vals, c.vals[0])
		}
	}
	names := clip(cols)
	if !whole || len(cols) == 0 {
		names = append(names, otherColumns)
	}
	s.add("INSERT INTO " + t + " (" + strings.Join(names, ", ") + ") VALUES (")
	for i, v := range vals {
		if i > 0 {
			s.add(", ")
		}
		s.value(v)
	}
	if !whole || len(cols) == 0 {
		if len(cols) > 0 {
			s.add(", ")
		}
		s.unknown()
	}
	s.add(")")
}

// assigns writes the columns that hash or text h sets; false: none is known.
func (x *fn) assigns(s *statement, of *ns, h *Node) bool {
	cols, vals, whole := pairs(h)
	for i, c := range cols {
		if a := x.u.records.assoc(of, c); a != nil && a.kind == "belongs_to" && a.key != "" {
			c = a.key // update(project: p)
		}
		if i > 0 {
			s.add(", ")
		}
		s.add(c + " = ")
		s.value(vals[i])
	}
	if len(cols) == 0 {
		return false
	}
	if !whole {
		s.add(", ")
		s.others()
	}
	return true
}

// saves writes the statement by which record n's receiver of model c changes its own row.
func (x *fn) saves(s *statement, c *ns, n *Node, name, kind string) {
	t, args := x.u.records.table(c), callArgs(n)
	me := ownerNode(n.N("receiver"), n)
	if kind == "DELETE" {
		s.add("DELETE FROM " + t + " WHERE id = ")
		s.value(me)
		return
	}
	if kind == "SAVE" { // a new row, or the columns that were assigned before
		cols := x.savedColumns(c, n.N("receiver"))
		s.add("INSERT INTO " + t + " (" + strings.Join(append(append([]string{"id"}, cols...), otherColumns), ", ") + ") VALUES (")
		s.value(me)
		for range cols { // out of the record
			s.add(", ")
			s.value(me)
		}
		s.add(", ")
		s.unknown()
		s.add(") ON CONFLICT (id) DO UPDATE SET ")
		for _, c := range cols {
			s.add(c + " = EXCLUDED." + c + ", ")
		}
		s.add(otherColumns + " = EXCLUDED." + otherColumns)
		return
	}
	s.add("UPDATE " + t + " SET ")
	switch {
	case (name == "update_column" || strings.HasPrefix(name, "update_attribute")) && len(args) == 2 && literalName(args[0]) != "":
		s.add(literalName(args[0]) + " = ")
		s.value(args[1])
	case (name == "increment!" || name == "decrement!") && len(args) > 0 && literalName(args[0]) != "":
		s.add(literalName(args[0]) + " = " + literalName(args[0]) + " + 1")
	case name == "toggle!" && len(args) == 1 && literalName(args[0]) != "":
		s.add(literalName(args[0]) + " = NOT " + literalName(args[0]))
	case name == "touch" && len(args) == 0:
		s.add("updated_at = now()")
	case strings.HasPrefix(name, "update") && len(args) == 1:
		if !x.assigns(s, c, args[0]) {
			s.others()
		}
	default:
		s.others()
	}
	s.add(" WHERE id = ")
	s.value(me)
}

// recordType is the class of the record that call n, written in lex, makes wherever it stands (nil: none): a method that
// gives one record, called on a model's class.
func (u *unit) recordType(lex *lexScope, n *Node) *ctree.TypeRef {
	r := n.N("receiver")
	if u.records == nil || r == nil || r.T != "ConstantReadNode" && r.T != "ConstantPathNode" || !recordMakers[n.Str("name")] {
		return nil
	}
	c := u.resolve(lex, r).ns
	if !u.isModel(c) || u.lookup(c.meta, n.Str("name"), 0, true).m != nil {
		return nil
	}
	if n.Str("name") == "find" && (len(callArgs(n)) != 1 || callArgs(n)[0].T == "ArrayNode" || callArgs(n)[0].T == "SplatNode") {
		return nil // several
	}
	return ctree.PointerTo(ctree.Named(c.qn))
}
