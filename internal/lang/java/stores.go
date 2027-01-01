package java

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Repositories whose methods a library writes. An interface that extends one of the library's (Repositories.Types) has no class: the library
// makes one as the program starts, and runs for each method that the interface declares the statement written on it, or one it reads off
// the method's name (findByStatusAndCreatedBefore). The front end gives such a method that body: a call of the library's own function for
// it, with the statement. A method of the library's interface itself (findById) is called as that, with the collection the interface is of.

// Repositories is what a library of such interfaces is known by.
type Repositories struct {
	Types []string // the qualified names of its interfaces
	Query string   // the annotation that has a method's statement in its value
	// Runs is the function that runs a declared method's statement: its class's qualified name, and the function
	Runs [2]string
	// Home is the interface of the library that declares most methods of a repository, and Inherited the names of those: where the library is
	// not there, a call of one of them on a repository is named as its.
	Home      string
	Inherited []string
	// Tables are the annotations of a class that name the table its objects are kept in (name); without one the class's own name stands for it.
	Tables []string
	// Managers are the types whose methods take the object that is stored, or its class (EntityManager.persist, find).
	Managers []string
}

// Statement is the keyword argument, which no Java program writes, that states what a call sends.
const Statement = "sends statement"

// repository is what interface bin is of: the class whose objects it holds ("": not known); is false where it is none of those interfaces.
func (u *unit) repository(bin string) (of string, is bool) {
	for _, b := range u.above(bin) {
		info := u.classes[b]
		if info == nil || info.kind != "INTERFACE" {
			continue
		}
		for _, t := range info.libraryBases {
			if slices.Contains(u.annotations.repositories.Types, t) {
				is = true
				if of == "" {
					of = info.holds[t]
				}
			}
		}
	}
	return of, is
}

// holdsOf are the library types class c of d extends with the first type argument each is given, the class of the objects it holds.
func (u *unit) holdsOf(d *doc, c *Class) map[string]string {
	out := map[string]string{}
	put := func(base string, arg int) {
		if r := d.classOf(arg); r != nil && base != "" {
			out[base] = simpleName(r.Bin)
		} else if t := d.typ(arg); t != nil && t.Err != "" {
			out[base] = t.Err
		}
	}
	for _, i := range c.Ifaces {
		if r, t := d.classOf(i), d.typ(i); r != nil && r.Origin != "source" && len(t.Args) > 0 {
			put(r.Q, t.Args[0])
		}
	}
	for i, name := range c.Missing {
		if i >= len(c.MissingOf) || c.MissingOf[i] == 0 {
			continue
		}
		if !strings.Contains(name, ".") {
			if q, ok := d.importedAs(name, false); ok {
				name = q
			}
		}
		put(name, c.MissingOf[i])
	}
	return out
}

// derived is a method's name as the library reads it: what it does, and after By by which properties.
var derived = regexp.MustCompile(`^(find|read|get|query|search|stream|count|exists|delete|remove)((?:[A-Z]\w*?)??)(?:By([A-Z]\w*))?$`)

// operators are what may follow a property in such a name and the condition each is, longer ones first.
var operators = [][2]string{{"IsGreaterThanEqual", ">= ?"}, {"GreaterThanEqual", ">= ?"}, {"IsLessThanEqual", "<= ?"}, {"LessThanEqual", "<= ?"},
	{"IsNotContaining", "not like ?"}, {"NotContaining", "not like ?"}, {"IsGreaterThan", "> ?"}, {"IsStartingWith", "like ?"}, {"StartingWith", "like ?"},
	{"IsEndingWith", "like ?"}, {"IsContaining", "like ?"}, {"GreaterThan", "> ?"}, {"EndingWith", "like ?"}, {"Containing", "like ?"}, {"StartsWith", "like ?"},
	{"IsNotEmpty", "is not null"}, {"IsNotNull", "is not null"}, {"IsLessThan", "< ?"}, {"IsBetween", "between ? and ?"}, {"IsNotLike", "not like ?"},
	{"EndsWith", "like ?"}, {"Contains", "like ?"}, {"LessThan", "< ?"}, {"IsBefore", "< ?"}, {"IsNotIn", "not in (?)"}, {"IsFalse", "= false"},
	{"Between", "between ? and ?"}, {"NotNull", "is not null"}, {"NotLike", "not like ?"}, {"IsAfter", "> ?"}, {"IsEmpty", "is null"}, {"Equals", "= ?"},
	{"IsNull", "is null"}, {"IsLike", "like ?"}, {"IsTrue", "= true"}, {"Before", "< ?"}, {"NotIn", "not in (?)"}, {"IsNot", "<> ?"}, {"After", "> ?"},
	{"False", "= false"}, {"Like", "like ?"}, {"IsIn", "in (?)"}, {"True", "= true"}, {"Null", "is null"}, {"Not", "<> ?"}, {"In", "in (?)"}, {"Is", "= ?"}}

// statement is the text the library runs for a method named name over the objects of class of, whose fields are fields; ok is false where the
// name says none.
func statement(name, of string, fields map[string]bool) (text string, ok bool) {
	m := derived.FindStringSubmatch(name)
	if m == nil || of == "" || m[3] == "" && strings.Contains(m[2], "By") {
		return "", false
	}
	switch m[1] {
	case "delete", "remove":
		text = "delete from " + of
	case "count", "exists":
		text = "select count(*) from " + of
	default:
		text = "select * from " + of
	}
	all, _, _ := strings.Cut(m[3], "OrderBy")
	where := ""
	for _, p := range splitWords(all) {
		property, is := strings.TrimSuffix(strings.TrimSuffix(p[1], "AllIgnoreCase"), "IgnoreCase"), "= ?"
		for _, o := range operators {
			if q := strings.TrimSuffix(property, o[0]); q != property && q != "" && !fields[small(property)] {
				property, is = q, o[1]
				break
			}
		}
		if f := small(property); fields[f] { // a property of an object it holds is none of its own, and is left out
			if where != "" {
				where += " " + p[0] + " "
			}
			where += f + " " + is
		}
	}
	if where != "" {
		text += " where " + where
	}
	return text, true
}

// splitWords parts the properties of a name at And and Or, where a capital letter follows: each with the word before it.
func splitWords(s string) [][2]string {
	var out [][2]string
	from, word := 0, ""
	for i := 1; i < len(s); i++ {
		for _, w := range []string{"And", "Or"} {
			if strings.HasPrefix(s[i:], w) && i+len(w) < len(s) && unicode.IsUpper(rune(s[i+len(w)])) {
				out = append(out, [2]string{word, s[from:i]})
				from, word = i+len(w), strings.ToLower(w)
				i = from
				break
			}
		}
	}
	if from < len(s) {
		out = append(out, [2]string{word, s[from:]})
	}
	return out
}

func small(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToLower(r)) + s[n:]
}

// queryBody is the body the library gives method m of interface c (nil: it gives none that is known).
func (ft *fileTr) queryBody(c *Class, m *Member, f *ctree.Func, fn *fnTr) *ctree.Stmt {
	rs := ft.u.annotations.repositories
	if c.Kind != "INTERFACE" || m.Body != nil || has(m.Mods, "static") || len(rs.Types) == 0 {
		return nil
	}
	of, is := ft.u.repository(c.Bin)
	if !is {
		return nil
	}
	site := ctree.Site{Start: m.S, End: m.E}
	var sent *ctree.Expr
	for _, w := range annsOf(ft.d, m.Anns) {
		if ft.d.annotationName(w.a) != rs.Query {
			continue
		}
		site = ctree.Site{Start: w.a.S, End: w.a.E}
		sent = &ctree.Expr{Kind: ctree.ExprOpaque, Site: site, Row: rowAnnotations, Reason: model.ReasonDynamicName, Type: ctree.Basic(model.BasicString, 0)}
		if ns := named(w, []string{"value"}); len(ns) == 1 {
			if s, ok := text(ns[0]); ok {
				if len(named(w, []string{"nativeQuery"})) == 0 { // else it is SQL as it stands
					s = ft.u.asSQL(s)
				}
				sent = &ctree.Expr{Kind: ctree.ExprLit, Site: site, Row: rowAnnotations, Lit: model.LitString, Text: s, Type: ctree.Basic(model.BasicString, 0)}
			}
		}
	}
	if sent == nil {
		table, known := ft.u.tableOf(of)
		if !known {
			return nil
		}
		s, ok := statement(m.Name, table, ft.u.fieldsOf(of))
		if !ok {
			return nil
		}
		sent = &ctree.Expr{Kind: ctree.ExprLit, Site: site, Row: rowAnnotations, Lit: model.LitString, Text: s, Type: ctree.Basic(model.BasicString, 0)}
	}
	sent.Keyword = Statement
	call := &ctree.Expr{Kind: ctree.ExprCall, Site: site, Row: rowAnnotations, Type: f.Result, Static: true, Keywords: []*ctree.Expr{sent},
		Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg(rs.Runs[0][:strings.LastIndexByte(rs.Runs[0], '.')]), Owner: rs.Runs[0][strings.LastIndexByte(rs.Runs[0], '.')+1:], Name: rs.Runs[1]}}
	for i, p := range m.Params {
		call.Args = append(call.Args, fn.use(f.Params[i].Local, p.T, site))
	}
	last := &ctree.Stmt{Kind: ctree.StmtReturn, Site: site, Row: rowAnnotations, X: call}
	if t := ft.d.typ(m.Result); t == nil || t.P == "void" {
		last = &ctree.Stmt{Kind: ctree.StmtExpr, Site: site, Row: rowAnnotations, X: call}
	}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site, Row: rowAnnotations, List: []*ctree.Stmt{last}}
}

// fieldsOf are the instance fields of the unit's class of simple name of and of those it extends; none where several have the name.
func (u *unit) fieldsOf(of string) map[string]bool {
	out := map[string]bool{}
	for _, b := range u.above(u.classNamed(of)) {
		if info := u.classes[b]; info != nil {
			for f := range info.fields {
				out[f] = true
			}
		}
	}
	return out
}

// tableOf is the table the objects of class of are kept in, as the annotation on the class names it; else the class's name. Not known of a
// class that is not read: its annotation may name another.
func (u *unit) tableOf(of string) (table string, known bool) {
	info := u.classes[u.classNamed(of)]
	if info == nil {
		return "", false
	}
	for _, w := range info.anns {
		if !slices.Contains(u.annotations.repositories.Tables, w.d.annotationName(w.a)) {
			continue
		}
		if ns := named(w, []string{"name"}); len(ns) == 1 {
			if s, ok := text(ns[0]); ok && tableName.MatchString(s) {
				return s, true
			}
		}
	}
	return of, true
}

var tableName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// entity is a class that a statement in the library's own language names where SQL names a table.
var entity = regexp.MustCompile(`(?i)\b(from|join|update|into)(\s+)([A-Z]\w*)`)

// asSQL is a statement in the library's own language with the tables its classes are kept in.
func (u *unit) asSQL(statement string) string {
	return entity.ReplaceAllStringFunc(statement, func(m string) string {
		p := entity.FindStringSubmatch(m)
		table, known := u.tableOf(p[3])
		if !known {
			return m
		}
		return p[1] + p[2] + table
	})
}

// classNamed is the one class of the unit of simple name of; "" where there is none, or several.
func (u *unit) classNamed(of string) string {
	u.bySimple.Do(func() {
		u.bySimpleName = map[string]string{}
		for bin := range u.classes {
			n := simpleName(bin)
			if _, two := u.bySimpleName[n]; two {
				bin = ""
			}
			u.bySimpleName[n] = bin
		}
	})
	return u.bySimpleName[of]
}

// sent is the statement that method name sends for objects of class of, in words of SQL: what a library's method does by its name.
func (u *unit) sent(name, of string) (text string, ok bool) {
	table, known := u.tableOf(of)
	switch {
	case !known:
		return "", false
	case strings.HasPrefix(name, "save"), name == "merge": // a new row, or the one that is there changed
		return "replace into " + table + " values (?)", true
	case name == "persist":
		return "insert into " + table + " values (?)", true
	}
	return statement(name, table, u.fieldsOf(of))
}

// worksOn puts on call e, n in the source, of a method that the type declaredBy of a library has, the statement it sends: the collection is what
// the repository it is called on holds, or the class of the object, or the class itself, that a manager is given.
func (fn *fnTr) worksOn(e *ctree.Expr, n *Node, declaredBy string) {
	u, name := fn.ft.u, e.Sym.Name
	name, _, _ = strings.Cut(name, "(")
	of := ""
	switch rs := u.annotations.repositories; {
	case slices.Contains(rs.Types, declaredBy):
		if r := fn.ft.d.classOf(n.Recv.T); r != nil && r.Origin == "source" {
			of, _ = u.repository(r.Bin)
		}
	case slices.Contains(rs.Managers, declaredBy) && len(n.Args) > 0:
		t := n.Args[0].T
		if r := fn.ft.d.classOf(t); r != nil && r.Bin == "java.lang.Class" && len(fn.ft.d.typ(t).Args) == 1 {
			t = fn.ft.d.typ(t).Args[0]
		}
		if r := fn.ft.d.classOf(t); r != nil && r.Origin == "source" {
			of = simpleName(r.Bin)
		}
	}
	if of == "" {
		return
	}
	if text, ok := u.sent(name, of); ok {
		e.Keywords = append(e.Keywords, &ctree.Expr{Kind: ctree.ExprLit, Site: e.Site, Row: rowAnnotations, Lit: model.LitString, Text: text,
			Type: ctree.Basic(model.BasicString, 0), Keyword: Statement})
	}
}

// inheritedCall is call n, which javac could not resolve, of a method that a repository has from a library that is not there; nil for another.
func (fn *fnTr) inheritedCall(n *Node) *ctree.Expr {
	rs := fn.ft.u.annotations.repositories
	if n.K != "METHOD_INVOCATION" || n.Recv == nil || fn.isTypeName(n.Recv) || !slices.Contains(rs.Inherited, n.Name) {
		return nil
	}
	r := fn.ft.d.classOf(n.Recv.T)
	if r == nil || r.Origin != "source" {
		return nil
	}
	of, is := fn.ft.u.repository(r.Bin)
	if _, known := fn.ft.u.tableOf(of); !is || !known { // neither the library nor what it holds is read: the call stays open
		return nil
	}
	dot := strings.LastIndexByte(rs.Home, '.')
	e := &ctree.Expr{Kind: ctree.ExprCall, Site: nodeSite(n), Row: tableRow(n.K), Type: fn.ft.typeRef(n.T), Recv: fn.expr(n.Recv), Panics: deref(n.Recv),
		Sym: ctree.Sym{Kind: ctree.SymMethod, Pkg: libPkg(rs.Home[:dot]), Owner: rs.Home[dot+1:], Name: n.Name}}
	for _, a := range n.Args {
		e.Args = append(e.Args, fn.expr(a))
	}
	fn.worksOn(e, n, rs.Home)
	return e
}

func simpleName(bin string) string { return bin[strings.LastIndexAny(bin, ".$")+1:] }
