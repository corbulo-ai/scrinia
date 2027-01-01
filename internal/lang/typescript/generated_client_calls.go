package typescript

import (
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/prismaschema"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/sqlread"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The statement that a call of a database's generated client sends (generated_client.go): db.user.findMany({ where: { teamId } }) reads the table
// that the schema's model User is kept in, where its column is equal to teamId. It is put on the call as two keyword arguments that no program can
// write: its text, and the values of its parameters ($1, $2, …) in order. The catalogue's rules read them. What a call asks for in a way that is
// not read, an object that is put together elsewhere, stands in the text as something that the program computes.

const (
	sendsText   = "sends statement"
	sendsValues = "sends values"
	// unknownColumns stands for columns that aren't known: a name that no table has.
	unknownColumns = `"(columns not known)"`
)

// sending is the statement of one call.
type sending struct {
	f       *fn
	at      nid
	parts   []string // the text; a part that the program computes follows each but the last
	text    strings.Builder
	vals    []model.ValIx
	aliases int
	with    []string // the changes of other tables that come with it, each a statement
	partly  bool     // it may bring tables along that aren't read: an object of include that is put together elsewhere
	byName  bool     // what the call is on is known by the names in the call alone (clientByName)
}

// databaseCall is the statement that the call at n of c with argument nodes args sends (nil: it is no call of a database's client, or nothing is
// known of what it sends).
func (f *fn) databaseCall(n nid, c callee, args nid) *sending {
	schemas := f.g.p.m.lib.schemas
	if len(schemas) == 0 || c.recv == model.NoOp || c.cls != "method typed" {
		return nil
	}
	s := f.s
	name := propName(s, s.unwrapParens(s.child(n, "function")))
	x := &sending{f: f, at: n, byName: c.byName}
	if name == "$queryRaw" || name == "$executeRaw" { // of the client whatever it is typed as: PrismaClient | Prisma.TransactionClient
		t := args
		if s.k(t) != "template_string" { // $queryRaw(Prisma.sql`…`)
			if list := s.children(args); len(list) > 0 {
				t = taggedTemplate(s, list[0])
			}
		}
		if s.k(t) != "template_string" || !x.raw(t) {
			return nil
		}
		return x
	}
	sp, ok := f.tb.specs[f.reduce(f.vt[c.recv])]
	if !ok || sp.Sym == model.NoSym {
		return nil
	}
	of := f.tb.syms[sp.Sym].Name
	var m *prismaschema.Model
	var in *prismaschema.Schema
	for _, sc := range schemas {
		if g := sc.Of(of); g != nil {
			if m != nil && m.Table != g.Table {
				return nil // two databases with a model of the name
			}
			m, in = g, sc
		}
	}
	if m == nil {
		return nil
	}
	arg := noNode
	if list := s.children(args); len(list) > 0 {
		arg = list[0]
	}
	if !x.operation(in, m, name, arg) {
		return nil
	}
	if x.partly { // in a comment: what it brings stands nowhere in the statement
		x.text.WriteString(" /* ")
		x.unknown()
		x.text.WriteString(" */")
	}
	return x
}

// rawQueries are the client's methods that send a text. Nothing else has methods of these names.
var rawQueries = []string{"$queryRaw", "$executeRaw", "$queryRawUnsafe", "$executeRawUnsafe"}

// clientByName is the callee of a call whose receiver has no type that is known, ctx.db.apiKey.findMany(…), where the two names say what it is: a
// model of the schema, as the client calls it, and an operation of the client. In three projects, some 8,000 calls, nothing else was called so. It
// rests on the names alone (Typed, Open), and a receiver of a known type is never one.
func (f *fn) clientByName(e nid, recv model.ValIx, obj nid, name string) (callee, bool) {
	lib := f.g.p.m.lib
	s := f.s
	o := s.unwrapParens(obj)
	method := func(owner string) callee {
		sym := f.tb.Sym(translate.SymSpec{Kind: model.SymMethod, Pkg: lib.client, Recv: owner, Name: name})
		ref := f.typed(f.b.Ops().FuncRef(f.head(e, f.unknown(), typedOpen), model.FuncRefMethod, sym, model.NoOp), f.unknown())
		return callee{v: ref, recv: recv, prov: typedOpen, decl: -1, cls: "method typed", byName: true}
	}
	if len(lib.schemas) > 0 && slices.Contains(rawQueries, name) && !f.established(f.vt[recv]) {
		return method(prismaschema.Client), true
	}
	if len(lib.schemas) == 0 || !slices.Contains(prismaschema.Operations, name) || s.k(o) != "member_expression" || f.established(f.vt[recv]) {
		return callee{}, false
	}
	var m *prismaschema.Model
	for _, sc := range lib.schemas {
		if g := sc.Called(propName(s, o)); g != nil {
			if m != nil && m.Table != g.Table {
				return callee{}, false
			}
			m = g
		}
	}
	if m == nil || f.established(f.staticType(s.child(o, "object"), &sctx{})) {
		return callee{}, false
	}
	t := f.named(translate.SymSpec{Kind: model.SymType, Pkg: lib.client, Name: prismaschema.DelegateOf(m)})
	f.vt[recv] = t
	return method(prismaschema.Delegate), true
}

// taggedTemplate is the template of Prisma.sql`…` at e (noNode: it is none).
func taggedTemplate(s *syntax, e nid) nid {
	e = s.unwrapParens(e)
	if s.k(e) == "call_expression" && s.k(s.child(e, "arguments")) == "template_string" {
		if fn := s.child(e, "function"); s.k(fn) == "member_expression" && propName(s, fn) == "sql" {
			return s.child(e, "arguments")
		}
	}
	return noNode
}

// raw writes the text of template t, each substitution a parameter; one that is a piece of text itself (Prisma.sql`…`) is written there. What
// somebody else wrote stands as a value that the program computes, or, where no value can stand, in a comment: … ORDER BY id ${limit}.
func (x *sending) raw(t nid) bool {
	var parts []string
	var vals []nid
	var pieces int
	var write func(t nid, depth int)
	cur := ""
	write = func(t nid, depth int) {
		strs, subs := x.f.templateParts(t)
		for i, str := range strs {
			cur += str
			if i >= len(subs) {
				break
			}
			if in := taggedTemplate(x.f.s, subs[i]); in != noNode && depth < 8 {
				write(in, depth+1)
			} else if x.piece(subs[i]) {
				parts, cur = append(parts, cur), ""
				pieces++
			} else {
				vals = append(vals, subs[i])
				cur += "$" + strconv.Itoa(len(vals))
			}
		}
	}
	write(t, 0)
	parts = append(parts, cur)
	// which of the pieces stand where a value can: all, none, or, of a few, the first choice that makes a statement
	with := func(choice int, one func(text string), piece func()) {
		for i, p := range parts {
			if i > 0 {
				if hidden := choice>>min(i-1, 30)&1 != 0; hidden {
					one("/* ")
					piece()
					one(" */")
				} else {
					piece()
				}
			}
			one(p)
		}
	}
	best := 0
	if pieces > 0 {
		choices := 1 << min(pieces, 6)
		for choice := range choices {
			if pieces > 6 && choice > 0 {
				choice = math.MaxInt32
			}
			text := ""
			with(choice, func(t string) { text += t }, func() { text += "$1" })
			if sqlread.ReadOne(text).Gap == "" {
				best = choice
				break
			}
			if choice == math.MaxInt32 {
				break
			}
		}
	}
	with(best, func(t string) { x.text.WriteString(t) }, x.unknown)
	for _, v := range vals {
		x.vals = append(x.vals, x.valueOf(v))
	}
	return true
}

// piece reports whether substitution e of a raw query is text that somebody else wrote: Prisma.raw(t), Prisma.empty, a choice between two texts, a
// const that holds one. A list of values (Prisma.join) is a value.
func (x *sending) piece(e nid) bool {
	s := x.f.s
	e = s.unwrapParens(e)
	switch s.k(e) {
	case "call_expression":
		fn := s.child(e, "function")
		return s.k(fn) == "member_expression" && propName(s, fn) == "raw" || taggedTemplate(s, e) != noNode
	case "member_expression":
		return propName(s, e) == "empty"
	case "ternary_expression":
		return x.piece(s.child(e, "consequence")) || x.piece(s.child(e, "alternative"))
	case "identifier":
		v := x.f.constValue(e)
		return v != noNode && x.piece(v)
	}
	return false
}

// constValue is the initialiser of the const that identifier e names (noNode: it names none of the file's).
func (f *fn) constValue(e nid) nid {
	s := f.s
	rf, ok := f.refOf(e)
	if !ok || rf.dynamic || rf.kind != refBinding {
		return noNode
	}
	d := s.parent[f.m.b.binds[rf.binding].node]
	if s.k(d) != "variable_declarator" || s.k(s.child(d, "name")) != "identifier" || s.k(s.parent[d]) != "lexical_declaration" || !strings.HasPrefix(s.text(s.parent[d]), "const") {
		return noNode
	}
	return s.child(d, "value")
}

// object is the object literal that e is, or that the const it names holds (noNode: neither).
func (x *sending) object(e nid) nid {
	s := x.f.s
	for range 4 {
		if e == noNode {
			return noNode
		}
		switch e = s.unwrapParens(e); s.k(e) {
		case "object":
			return e
		case "as_expression", "satisfies_expression":
			e = s.children(e)[0]
		case "identifier", "shorthand_property_identifier":
			e = x.f.constValue(e)
		default:
			return noNode
		}
	}
	return noNode
}

// pairOf is a member of an object literal: its name and its value.
type pairOf struct {
	name  string
	value nid
}

// pairs are the members of object literal o; whole is false where there may be others.
func (x *sending) pairs(o nid) (out []pairOf, whole bool) {
	s := x.f.s
	whole = true
	for _, m := range s.children(o) {
		switch s.k(m) {
		case "pair":
			if key := s.child(m, "key"); s.k(key) != "computed_property_name" {
				out = append(out, pairOf{propertyName(s, key), s.child(m, "value")})
				continue
			}
			whole = false
		case "shorthand_property_identifier":
			out = append(out, pairOf{s.text(m), m})
		case "spread_element":
			if in := x.object(lastChild(s, m)); in != noNode {
				more, all := x.pairs(in)
				out, whole = append(out, more...), whole && all
				continue
			}
			whole = false
		case "comment":
		default:
			whole = false
		}
	}
	return out, whole
}

// member is the value of member name of object o (noNode: it has none that is known); whole is false where it may have it all the same.
func (x *sending) member(o nid, name string) (v nid, whole bool) {
	if o == noNode {
		return noNode, false
	}
	v = noNode
	ps, whole := x.pairs(o)
	for _, p := range ps {
		if p.name == name {
			v, whole = p.value, true // the last one counts
		}
	}
	return v, whole
}

func (x *sending) isNull(e nid) bool { return e != noNode && x.f.s.k(x.f.s.unwrapParens(e)) == "null" }
func (x *sending) isUndefined(e nid) bool {
	return e != noNode && x.f.s.text(x.f.s.unwrapParens(e)) == "undefined"
}
func (x *sending) isFalse(e nid) bool {
	return e != noNode && x.f.s.k(x.f.s.unwrapParens(e)) == "false"
}

// unknown puts something here that the program computes.
func (x *sending) unknown() {
	x.parts = append(x.parts, x.text.String())
	x.text.Reset()
}

// value writes a parameter that holds the value of expression e.
func (x *sending) value(e nid) {
	x.vals = append(x.vals, x.valueOf(e))
	x.text.WriteString("$" + strconv.Itoa(len(x.vals)))
}

// valueOf is the value of e where this function has computed it, a constant's otherwise; of everything else it is only said that there is one.
func (x *sending) valueOf(e nid) model.ValIx {
	if v, ok := x.f.evaluated[e]; ok {
		return v
	}
	if s := x.f.s; e != noNode {
		switch u := s.unwrapParens(e); s.k(u) {
		case "string", "number", "true", "false", "null":
			return x.f.expr(u)
		}
	}
	return x.f.opaqueValue(rMethodDefinition, model.ReasonOutsideCode, x.at)
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

func (x *sending) alias() string {
	x.aliases++
	return "t" + strconv.Itoa(x.aliases)
}

var clientReads = []string{"findUnique", "findUniqueOrThrow", "findFirst", "findFirstOrThrow", "findMany", "count", "aggregate", "groupBy"}

// operation writes the statement of operation name on model m with argument arg; false: it is none that is known.
func (x *sending) operation(in *prismaschema.Schema, m *prismaschema.Model, name string, arg nid) bool {
	o := x.object(arg)
	given := arg != noNode
	switch {
	case slices.Contains(clientReads, name):
		x.read(in, m, o, given, name == "count")
	case name == "create" || name == "createMany" || name == "createManyAndReturn":
		data, _ := x.member(o, "data")
		x.changes(func() { x.insert(in, m, data) })
	case name == "update" || name == "updateMany" || name == "updateManyAndReturn":
		data, _ := x.member(o, "data")
		x.changes(func() { x.update(in, m, data, o, given) })
	case name == "upsert":
		create, _ := x.member(o, "create")
		update, _ := x.member(o, "update")
		x.changes(func() {
			x.beside(func() { x.insert(in, m, create) })
			x.update(in, m, update, o, given)
		})
	case name == "delete" || name == "deleteMany":
		x.text.WriteString("DELETE FROM " + quoted(m.Table))
		x.whereOf(in, m, quoted(m.Table), o, given)
	default:
		return false
	}
	return true
}

// changes writes a statement that changes rows, before it those that change others with it.
func (x *sending) changes(write func()) {
	outer, parts, with := x.text, x.parts, x.with
	x.text, x.parts, x.with = strings.Builder{}, nil, nil
	write()
	main, mainParts, others := x.text.String(), x.parts, x.with
	x.text, x.parts, x.with = strings.Builder{}, parts, with
	x.text.WriteString(outer.String())
	word := "WITH "
	for i, w := range others {
		x.text.WriteString(word + "w" + strconv.Itoa(i+1) + " AS (")
		x.again(w)
		x.text.WriteString(" RETURNING 1)")
		word = ", "
	}
	if len(others) > 0 {
		x.text.WriteString(" ")
	}
	for _, p := range mainParts {
		x.text.WriteString(p)
		x.unknown()
	}
	x.text.WriteString(main)
}

// splice marks, in a statement that is put aside, where something computed stands.
const splice = "\x00"

func (x *sending) again(w string) {
	for i, p := range strings.Split(w, splice) {
		if i > 0 {
			x.unknown()
		}
		x.text.WriteString(p)
	}
}

// beside puts the statement that write writes aside: it is sent with the one that is being written.
func (x *sending) beside(write func()) {
	text, parts := x.text.String(), x.parts
	x.text, x.parts = strings.Builder{}, nil
	write()
	var b strings.Builder
	for _, p := range x.parts {
		b.WriteString(p + splice)
	}
	b.WriteString(x.text.String())
	x.with = append(x.with, b.String())
	x.text, x.parts = strings.Builder{}, parts
	x.text.WriteString(text)
}

// read writes a SELECT: the table, those that select and include bring with it, and the conditions.
func (x *sending) read(in *prismaschema.Schema, m *prismaschema.Model, o nid, given, counts bool) {
	t := x.alias()
	var cols []string
	var joins strings.Builder
	sel, _ := x.member(o, "select")
	if so := x.object(sel); so != noNode {
		ps, whole := x.pairs(so)
		for _, p := range ps {
			if f := m.Field(p.name); f != nil && f.Relation == "" && !x.isFalse(p.value) {
				cols = append(cols, t+"."+quoted(f.Column))
			}
		}
		if !whole {
			cols = nil
		} else if len(cols) == 0 {
			cols = []string{"1"}
		}
	}
	if by, _ := x.member(o, "by"); by != noNode { // of groupBy: a field or a list of them
		for _, e := range x.elements(by) {
			if f := m.Field(textOf(x.f.s, e)); f != nil && f.Relation == "" {
				cols = append(cols, t+"."+quoted(f.Column))
			}
		}
	}
	if len(cols) == 0 && counts {
		cols = []string{"count(*)"}
	} else if len(cols) == 0 {
		cols = []string{t + ".*"}
	}
	start := x.text.String()
	x.text.Reset()
	before := x.parts
	x.parts = nil
	x.brings(in, m, t, o, 0)
	joined, joinParts := x.text.String(), x.parts
	x.text.Reset()
	x.parts = before
	x.text.WriteString(start + "SELECT " + strings.Join(cols, ", ") + " FROM " + quoted(m.Table) + " " + t)
	for _, p := range joinParts {
		x.text.WriteString(p)
		x.unknown()
	}
	x.text.WriteString(joined + joins.String())
	x.whereOf(in, m, t, o, given)
	if order, _ := x.member(o, "orderBy"); order != noNode {
		word := " ORDER BY "
		for _, e := range x.elements(order) {
			ps, _ := x.pairs(x.object(e))
			for _, p := range ps {
				if f := m.Field(p.name); f != nil && f.Relation == "" {
					x.text.WriteString(word + t + "." + quoted(f.Column))
					word = ", "
				}
			}
		}
	}
}

// elements are the elements of list literal e, or e itself where it is none.
func (x *sending) elements(e nid) []nid {
	s := x.f.s
	e = s.unwrapParens(e)
	if s.k(e) != "array" {
		return []nid{e}
	}
	return s.children(e)
}

func textOf(s *syntax, e nid) string {
	v, _ := s.str(s.unwrapParens(e))
	return v
}

// brings joins the tables of the relations that select and include of o name, and of those in them.
func (x *sending) brings(in *prismaschema.Schema, m *prismaschema.Model, t string, o nid, depth int) {
	if o == noNode || depth > 12 {
		return
	}
	for _, by := range []string{"select", "include"} {
		v, whole := x.member(o, by)
		vo := x.object(v)
		if vo == noNode {
			x.partly = x.partly || !whole || v != noNode && !x.isUndefined(v)
			continue
		}
		ps, whole := x.pairs(vo)
		x.partly = x.partly || !whole
		for _, p := range ps {
			if p.name == "_count" {
				if sel, _ := x.member(x.object(p.value), "select"); sel != noNode {
					counted, _ := x.pairs(x.object(sel))
					ps = append(ps, counted...)
				}
				continue
			}
			f := m.Field(p.name)
			if f == nil || f.Relation == "" || x.isFalse(p.value) || x.isUndefined(p.value) {
				continue
			}
			other, u := in.Model(f.Relation), x.alias()
			on, ok := linked(in, m, f, t, u)
			if !ok {
				x.partly = true
				continue
			}
			x.text.WriteString(" LEFT JOIN " + quoted(other.Table) + " " + u + " ON " + on)
			inner := x.object(p.value)
			if w, _ := x.member(inner, "where"); w != noNode {
				x.conditions(in, other, u, w, " AND ")
			}
			x.brings(in, other, u, inner, depth+1)
		}
	}
}

// linked is the condition that the rows t of model m and the rows u of the one that relation f gives belong together. false: the schema keeps the
// pairs in a table of its own (many to many), or doesn't say.
func linked(in *prismaschema.Schema, m *prismaschema.Model, f *prismaschema.Field, t, u string) (string, bool) {
	near, far, other := m, in.Model(f.Relation), f
	a, b := t, u
	if len(f.Keys) == 0 {
		if other = in.Other(m, f); other == nil {
			return "", false
		}
		near, far, a, b = far, m, u, t
	}
	var on []string
	for i, k := range other.Keys {
		if i >= len(other.References) {
			return "", false
		}
		own, ref := near.Field(k), far.Field(other.References[i])
		if own == nil || ref == nil {
			return "", false
		}
		on = append(on, a+"."+quoted(own.Column)+" = "+b+"."+quoted(ref.Column))
	}
	return strings.Join(on, " AND "), len(on) > 0
}

// whereOf writes the conditions of argument o. Where it is not read, or may have others, the text says so.
func (x *sending) whereOf(in *prismaschema.Schema, m *prismaschema.Model, t string, o nid, given bool) {
	if !given {
		return
	}
	w, whole := x.member(o, "where")
	if w == noNode {
		if !whole {
			x.text.WriteString(" WHERE ")
			x.unknown()
		}
		return
	}
	x.conditions(in, m, t, w, " WHERE ")
}

// conditions writes what object w asks of the rows t of model m, each after word, and then after AND.
func (x *sending) conditions(in *prismaschema.Schema, m *prismaschema.Model, t string, w nid, word string) bool {
	o := x.object(w)
	if o == noNode {
		if x.isUndefined(w) {
			return false
		}
		x.text.WriteString(word)
		x.unknown()
		return true
	}
	ps, whole := x.pairs(o)
	wrote := false
	next := func() {
		x.text.WriteString(word)
		word, wrote = " AND ", true
	}
	for _, p := range ps {
		if x.isUndefined(p.value) {
			continue
		}
		f := m.Field(p.name)
		switch {
		case p.name == "AND" || p.name == "OR" || p.name == "NOT":
			next()
			if p.name == "NOT" {
				x.text.WriteString("NOT ")
			}
			x.text.WriteString("(")
			join, some := "", false
			for _, e := range x.elements(p.value) {
				if x.f.s.k(e) == "spread_element" {
					x.text.WriteString(join)
					x.unknown()
					some = true
				} else {
					x.text.WriteString(join + "(")
					if !x.conditions(in, m, t, e, "") {
						x.text.WriteString("1 = 1")
					}
					x.text.WriteString(")")
					some = true
				}
				join = " AND "
				if p.name == "OR" {
					join = " OR "
				}
			}
			if !some {
				x.text.WriteString("1 = 1")
			}
			x.text.WriteString(")")
		case f != nil && f.Relation != "":
			next()
			x.related(in, m, t, f, p.value)
		case f != nil:
			next()
			x.compares(t+"."+quoted(f.Column), p.value)
		default: // a key of several fields: projectId_userId: { projectId, userId }
			if in := x.object(p.value); in != noNode {
				if parts, all := x.pairs(in); all && len(parts) > 0 && !slices.ContainsFunc(parts, func(q pairOf) bool { return m.Field(q.name) == nil }) {
					for _, q := range parts {
						next()
						x.compares(t+"."+quoted(m.Field(q.name).Column), q.value)
					}
					continue
				}
			}
			next()
			x.unknown()
		}
	}
	if !whole {
		next()
		x.unknown()
	}
	return wrote
}

// related writes that the rows which relation f gives are as v says: of one row, or some, every or none of several.
func (x *sending) related(in *prismaschema.Schema, m *prismaschema.Model, t string, f *prismaschema.Field, v nid) {
	other, u := in.Model(f.Relation), x.alias()
	on, ok := linked(in, m, f, t, u)
	if !ok {
		x.unknown()
		return
	}
	not := ""
	if x.isNull(v) {
		x.text.WriteString("NOT EXISTS (SELECT 1 FROM " + quoted(other.Table) + " " + u + " WHERE " + on + ")")
		return
	}
	if o := x.object(v); o != noNode {
		if ps, _ := x.pairs(o); len(ps) == 1 && slices.Contains([]string{"is", "isNot", "some", "every", "none"}, ps[0].name) {
			v = ps[0].value
			if ps[0].name == "isNot" || ps[0].name == "none" {
				not = "NOT "
			}
			if x.isNull(v) {
				v = noNode
				if not == "" {
					not = "NOT "
				} else {
					not = ""
				}
			}
		}
	}
	x.text.WriteString(not + "EXISTS (SELECT 1 FROM " + quoted(other.Table) + " " + u + " WHERE " + on)
	if v != noNode {
		x.conditions(in, other, u, v, " AND ")
	}
	x.text.WriteString(")")
}

var compared = map[string]string{"equals": " = ", "lt": " < ", "lte": " <= ", "gt": " > ", "gte": " >= ", "contains": " LIKE ", "startsWith": " LIKE ",
	"endsWith": " LIKE ", "search": " LIKE ", "string_contains": " LIKE ", "string_starts_with": " LIKE ", "string_ends_with": " LIKE ", "has": " = ", "hasSome": " = ", "hasEvery": " = ", "array_contains": " = "}

// compares writes that column col is as v says: a value, or an object of comparisons.
func (x *sending) compares(col string, v nid) {
	o := x.object(v)
	if o == noNode {
		if x.isNull(v) {
			x.text.WriteString(col + " IS NULL")
			return
		}
		x.text.WriteString(col + " = ")
		x.value(v)
		return
	}
	ps, whole := x.pairs(o)
	word := ""
	for _, p := range ps {
		if x.isUndefined(p.value) || p.name == "mode" || p.name == "path" {
			continue
		}
		x.text.WriteString(word)
		word = " AND "
		op := compared[p.name]
		switch {
		case p.name == "not" && x.isNull(p.value):
			x.text.WriteString(col + " IS NOT NULL")
		case p.name == "not" && x.object(p.value) != noNode:
			x.text.WriteString("NOT (")
			x.compares(col, p.value)
			x.text.WriteString(")")
		case p.name == "not":
			x.text.WriteString(col + " <> ")
			x.value(p.value)
		case p.name == "in" || p.name == "notIn":
			if x.text.WriteString(col); p.name == "notIn" {
				x.text.WriteString(" NOT")
			}
			x.text.WriteString(" IN (")
			x.value(p.value)
			x.text.WriteString(")")
		case op != "" && x.isNull(p.value):
			x.text.WriteString(col + " IS NULL")
		case op != "":
			x.text.WriteString(col + op)
			x.value(p.value)
		default:
			x.text.WriteString(col + " = ")
			x.unknown()
		}
	}
	if word == "" || !whole {
		x.text.WriteString(word + col + " = ")
		x.unknown()
	}
}

// insert writes an INSERT of what data gives: an object, a list of them, or a list that a callback makes (rows.map((r) => ({ … }))).
func (x *sending) insert(in *prismaschema.Schema, m *prismaschema.Model, data nid) {
	o := x.object(data)
	whole := true
	if s := x.f.s; o == noNode && data != noNode {
		switch d := s.unwrapParens(data); s.k(d) {
		case "array":
			for i, e := range s.children(d) {
				if e = x.object(e); i == 0 {
					o = e
				}
				whole = whole && e != noNode
			}
		case "call_expression":
			if fn := s.child(d, "function"); s.k(fn) == "member_expression" && propName(s, fn) == "map" {
				if list := s.children(s.child(d, "arguments")); len(list) > 0 && s.k(list[0]) == "arrow_function" {
					if b := s.unwrapParens(s.child(list[0], "body")); s.k(b) == "object" {
						o = b
					}
				}
			}
		}
	}
	cols, vals, all := x.sets(in, m, o)
	whole = whole && all
	names := make([]string, 0, len(cols)+1)
	for _, c := range cols {
		names = append(names, quoted(c))
	}
	if !whole || len(names) == 0 {
		names = append(names, unknownColumns)
	}
	x.text.WriteString("INSERT INTO " + quoted(m.Table) + " (" + strings.Join(names, ", ") + ") VALUES (")
	for i, v := range vals {
		if i > 0 {
			x.text.WriteString(", ")
		}
		x.value(v)
	}
	if !whole || len(cols) == 0 {
		if len(cols) > 0 {
			x.text.WriteString(", ")
		}
		x.unknown()
	}
	x.text.WriteString(")")
}

// update writes an UPDATE with what data gives.
func (x *sending) update(in *prismaschema.Schema, m *prismaschema.Model, data, o nid, given bool) {
	cols, vals, whole := x.sets(in, m, x.object(data))
	x.text.WriteString("UPDATE " + quoted(m.Table) + " SET ")
	word := ""
	for i, c := range cols {
		x.text.WriteString(word + quoted(c) + " = ")
		word = ", "
		v := vals[i]
		if in := x.object(v); in != noNode {
			if ps, all := x.pairs(in); all && len(ps) == 1 {
				switch ps[0].name {
				case "set":
					v = ps[0].value
				case "increment", "decrement", "multiply", "divide", "push":
					x.text.WriteString(quoted(c) + " + ")
					v = ps[0].value
				}
			}
		}
		x.value(v)
	}
	if !whole || len(cols) == 0 {
		x.text.WriteString(word + unknownColumns + " = ")
		x.unknown()
	}
	x.whereOf(in, m, quoted(m.Table), o, given)
}

// sets are the columns that object o sets in a row of model m, with their values. What it changes of other tables (create, connect, … in a relation)
// is put aside.
func (x *sending) sets(in *prismaschema.Schema, m *prismaschema.Model, o nid) (cols []string, vals []nid, whole bool) {
	if o == noNode {
		return nil, nil, false
	}
	put := func(c string, v nid) {
		if i := slices.Index(cols, c); i >= 0 {
			vals[i] = v
			return
		}
		cols, vals = append(cols, c), append(vals, v)
	}
	ps, whole := x.pairs(o)
	for _, p := range ps {
		f := m.Field(p.name)
		switch {
		case x.isUndefined(p.value):
		case f == nil:
			whole = false
		case f.Relation == "":
			put(f.Column, p.value)
		default:
			known := x.nested(in, m, f, p.value, put)
			whole = whole && known
		}
	}
	return cols, vals, whole
}

// nested is what relation f of a row that is written says of the rows it gives: made, tied, changed, taken away.
func (x *sending) nested(in *prismaschema.Schema, m *prismaschema.Model, f *prismaschema.Field, v nid, put func(c string, v nid)) bool {
	o := x.object(v)
	if o == noNode {
		return false
	}
	other := in.Model(f.Relation)
	ps, whole := x.pairs(o)
	for _, p := range ps {
		for _, e := range x.elements(p.value) {
			eo := x.object(e)
			switch p.name {
			case "create":
				x.beside(func() { x.insert(in, other, e) })
			case "createMany":
				d, _ := x.member(eo, "data")
				x.beside(func() { x.insert(in, other, d) })
			case "connectOrCreate", "upsert":
				d, _ := x.member(eo, "create")
				x.beside(func() { x.insert(in, other, d) })
				if u, _ := x.member(eo, "update"); u != noNode {
					x.beside(func() { x.update(in, other, u, eo, true) })
				}
			case "update", "updateMany":
				d, _ := x.member(eo, "data")
				if d == noNode {
					d = e
				}
				x.beside(func() { x.update(in, other, d, eo, d != e) })
			case "delete", "deleteMany":
				x.beside(func() {
					x.text.WriteString("DELETE FROM " + quoted(other.Table))
					if !x.conditions(in, other, quoted(other.Table), e, " WHERE ") {
						x.text.WriteString(" WHERE ")
						x.unknown()
					}
				})
			case "connect", "set", "disconnect":
			default:
				whole = false
				continue
			}
			if p.name == "delete" || p.name == "deleteMany" || p.name == "update" || p.name == "updateMany" {
				continue
			}
			if len(f.Keys) > 0 { // the key is in this row
				for i, k := range f.Keys {
					key := m.Field(k)
					if key == nil || i >= len(f.References) {
						continue
					}
					to, _ := x.member(eo, f.References[i])
					put(key.Column, to) // the same value, or one that the store makes
				}
			} else if back := in.Other(m, f); back != nil && (p.name == "connect" || p.name == "set" || p.name == "disconnect") {
				x.beside(func() {
					x.text.WriteString("UPDATE " + quoted(other.Table) + " SET ")
					word := ""
					for _, k := range back.Keys {
						if key := other.Field(k); key != nil {
							x.text.WriteString(word + quoted(key.Column) + " = ")
							x.value(noNode)
							word = ", "
						}
					}
					if !x.conditions(in, other, quoted(other.Table), e, " WHERE ") {
						x.text.WriteString(" WHERE ")
						x.unknown()
					}
				})
			}
		}
	}
	return whole
}

// arguments are the statement and its values as arguments of the call.
func (x *sending) arguments() (text, values model.ValIx) {
	f := x.f
	parts := append(slices.Clone(x.parts), x.text.String())
	if x.byName {
		parts[0] = sqlread.ByName + parts[0]
	}
	text = f.strLit(x.at, parts[0])
	for _, p := range parts[1:] {
		text = f.operator(x.at, model.OperatorAdd, text, f.opaqueValue(rMethodDefinition, model.ReasonOutsideCode, x.at))
		if p != "" {
			text = f.operator(x.at, model.OperatorAdd, text, f.strLit(x.at, p))
		}
	}
	values = f.typed(f.b.Ops().ConstructCollection(f.head(x.at, f.unknown(), syntaxExact), model.CollectionSliceLiteral, model.NoOp, model.NoOp), f.unknown())
	for i, v := range x.vals {
		f.b.Ops().ElemWrite(f.stmtHead(x.at, syntaxExact), model.StoreIndex, values, f.numLit(x.at, float64(i)), v)
	}
	return text, values
}
