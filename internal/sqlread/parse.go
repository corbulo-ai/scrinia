package sqlread

import (
	"fmt"
	"strings"
)

// parser reads one statement's tokens. The first construct it cannot read sets err, and every parse function
// returns at once after it: the statement is then a Gap with that reason, never a part of it.
type parser struct {
	src string // the text the tokens are of
	t   []token
	i   int
	err error
	// placeholders: ? numbered in order, named ones in first-use order
	auto    int
	named   map[string]int
	names   []string
	max     int
	indexed []string // the bare columns of the index lines read (indexLine)
}

func (p *parser) peek() token {
	if p.i < len(p.t) {
		return p.t[p.i]
	}
	return token{kind: tokEOF}
}

func (p *parser) peekAt(k int) token {
	if p.i+k < len(p.t) {
		return p.t[p.i+k]
	}
	return token{kind: tokEOF}
}

func (p *parser) next() token {
	t := p.peek()
	if p.i < len(p.t) {
		p.i++
	}
	return t
}

func (p *parser) eof() bool { return p.i >= len(p.t) }

func (p *parser) fail(format string, a ...any) {
	if p.err == nil {
		at := "the end"
		if t := p.peek(); t.kind != tokEOF {
			at = fmt.Sprintf("%q", t.text)
		}
		p.err = fmt.Errorf("%s at %s", fmt.Sprintf(format, a...), at)
	}
}

// word consumes the keyword w when it is next.
func (p *parser) word(w string) bool {
	if p.peek().is(w) {
		p.i++
		return true
	}
	return false
}

// words consumes the keyword sequence ws when it is next, in whole.
func (p *parser) words(ws ...string) bool {
	for k, w := range ws {
		if !p.peekAt(k).is(w) {
			return false
		}
	}
	p.i += len(ws)
	return true
}

func (p *parser) expectWord(w string) {
	if !p.word(w) {
		p.fail("expected %s", w)
	}
}

func (p *parser) punct(s string) bool {
	if p.peek().punct(s) {
		p.i++
		return true
	}
	return false
}

func (p *parser) expect(s string) {
	if !p.punct(s) {
		p.fail("expected %q", s)
	}
}

// reserved are the keywords that end an expression, a name or an alias where they stand.
var reserved = set("SELECT", "FROM", "WHERE", "GROUP", "HAVING", "ORDER", "LIMIT", "OFFSET", "FETCH", "FOR", "UNION",
	"INTERSECT", "EXCEPT", "JOIN", "INNER", "LEFT", "RIGHT", "FULL", "CROSS", "NATURAL", "ON", "USING", "AND", "OR",
	"NOT", "AS", "SET", "VALUES", "RETURNING", "INTO", "WINDOW", "THEN", "ELSE", "END", "WHEN", "CASE", "IS", "IN",
	"LIKE", "ILIKE", "BETWEEN", "SIMILAR", "DO", "CONFLICT", "DEFAULT", "NULL", "WITH", "LATERAL", "COLLATE",
	"UPDATE", "DELETE", "INSERT", "OUTER", "ALL", "DISTINCT", "ESCAPE", "ASC", "DESC", "NULLS", "LOOP", "DUPLICATE",
	"OVER", "FILTER", "WITHIN", "TO", "BY", "OF", "NOWAIT", "SKIP", "LOCKED", "ISNULL", "NOTNULL", "STRAIGHT_JOIN")

// later are those of reserved that PostgreSQL leaves free as names and that say something only behind an expression or a table: where an expression
// begins, such a word is a column.
var later = set("FILTER", "OVER", "WITHIN", "LOCKED", "SKIP", "NOWAIT", "CONFLICT", "NULLS", "ESCAPE", "LOOP", "DUPLICATE", "BY", "OF")

func set(ws ...string) map[string]bool {
	m := make(map[string]bool, len(ws))
	for _, w := range ws {
		m[w] = true
	}
	return m
}

// ident reads a name: a word that is no reserved keyword, or a quoted identifier.
func (p *parser) ident() (string, bool) {
	t := p.peek()
	if t.kind == tokIdent || t.kind == tokWord && !reserved[t.upper] {
		p.i++
		return identText(t), true
	}
	return "", false
}

// anyName reads a name where a keyword may stand as one (a column after a dot, a column list's member).
func (p *parser) anyName() (string, bool) {
	t := p.peek()
	if t.kind == tokIdent || t.kind == tokWord {
		p.i++
		return identText(t), true
	}
	return "", false
}

// identText is the name a token states: a quoted identifier as written, an unquoted name folded to lower case
// (PostgreSQL's folding; MySQL and SQLite compare names without case either way).
func identText(t token) string {
	if t.kind == tokIdent {
		return t.text
	}
	return strings.ToLower(t.text)
}

// qualName reads a possibly qualified name (schema.name; a third part, catalog.schema.name, keeps the last two).
func (p *parser) qualName() (Name, bool) {
	a, ok := p.anyName()
	if !ok {
		return Name{}, false
	}
	n := Name{Name: a}
	for p.peek().punct(".") {
		p.i++
		b, ok := p.anyName()
		if !ok {
			p.fail("expected a name after '.'")
			return Name{}, false
		}
		n = Name{Schema: n.Name, Name: b}
	}
	return n, true
}

// nameList reads "( a, b, … )".
func (p *parser) nameList() []string {
	p.expect("(")
	var out []string
	for p.err == nil {
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a column name")
			return nil
		}
		// an index's column may carry an operator class, an order or a collation
		for !p.peek().punct(",") && !p.peek().punct(")") && !p.eof() {
			p.skipBalanced()
		}
		out = append(out, n)
		if !p.punct(",") {
			break
		}
	}
	p.expect(")")
	return out
}

// skipBalanced skips one token, or a whole parenthesised group.
func (p *parser) skipBalanced() {
	if !p.peek().punct("(") && !p.peek().punct("[") {
		p.next()
		return
	}
	depth := 0
	for !p.eof() {
		t := p.next()
		switch {
		case t.punct("(") || t.punct("["):
			depth++
		case t.punct(")") || t.punct("]"):
			depth--
			if depth == 0 {
				return
			}
		}
	}
}

// param records a placeholder token and returns its node.
func (p *parser) param(t token) *node {
	s := t.text
	switch {
	case s == "?" || s == "%s":
		p.auto++
		p.bump(p.auto)
		return &node{kind: nParam, param: p.auto}
	case strings.HasPrefix(s, "%("):
		return p.namedParam(strings.TrimSuffix(strings.TrimPrefix(s, "%("), ")s"))
	case s[0] == '$' || s[0] == '?':
		n := 0
		for _, c := range s[1:] {
			n = n*10 + int(c-'0')
		}
		p.bump(n)
		return &node{kind: nParam, param: n}
	default:
		return p.namedParam(s[1:])
	}
}

func (p *parser) namedParam(name string) *node {
	if p.named == nil {
		p.named = map[string]int{}
	}
	n, ok := p.named[name]
	if !ok {
		p.names = append(p.names, name)
		n = len(p.names)
		p.named[name] = n
	}
	return &node{kind: nParam, name: name, param: n}
}

func (p *parser) bump(n int) {
	if n > p.max {
		p.max = n
	}
}

// ---- statements ----

// dataStatement reads a query or a data-changing statement, with its WITH clause.
func (p *parser) dataStatement() *stmtAST {
	var with []cte
	if p.word("WITH") {
		p.word("RECURSIVE")
		for p.err == nil {
			name, ok := p.ident()
			if !ok {
				p.fail("expected a common table expression's name")
				return nil
			}
			c := cte{name: name}
			if p.peek().punct("(") {
				c.cols = p.nameList()
			}
			p.expectWord("AS")
			p.word("NOT")
			p.word("MATERIALIZED")
			p.expect("(")
			c.stmt = p.dataStatement()
			p.expect(")")
			with = append(with, c)
			if !p.punct(",") {
				break
			}
		}
	}
	if p.err != nil {
		return nil
	}
	var s *stmtAST
	switch t := p.peek(); {
	case t.is("SELECT") || t.is("VALUES") || t.is("TABLE") || t.punct("("):
		s = p.query()
	case t.is("INSERT") || t.is("REPLACE"):
		s = p.insert()
	case t.is("UPDATE"):
		s = p.update()
	case t.is("DELETE"):
		s = p.deleteStmt()
	default:
		p.fail("expected a query or a data statement")
		return nil
	}
	if s != nil {
		s.with = append(with, s.with...)
	}
	return s
}

// query reads a query: a select block and its set operations, ORDER BY, LIMIT and locking.
func (p *parser) query() *stmtAST {
	s := &stmtAST{kind: KindSelect}
	s.sel = p.selectBlock()
	for p.err == nil && (p.peek().is("UNION") || p.peek().is("INTERSECT") || p.peek().is("EXCEPT")) {
		p.next()
		if !p.word("ALL") {
			p.word("DISTINCT")
		}
		other := &stmtAST{kind: KindSelect, sel: p.selectBlock()}
		s.sel.union = append(s.sel.union, other)
	}
	p.queryTail(s.sel)
	return s
}

// selectBlock reads one SELECT (or VALUES, TABLE, or a parenthesised query) without its set operations' tail.
func (p *parser) selectBlock() *selectAST {
	if p.punct("(") {
		inner := p.dataStatement()
		p.expect(")")
		if inner == nil || inner.sel == nil {
			p.fail("expected a query in parentheses")
			return &selectAST{}
		}
		if len(inner.with) > 0 {
			// a parenthesised query with its own WITH: held as a sub-query source
			return &selectAST{items: []selItem{{expr: &node{kind: nStar}}}, from: []*fromItem{{kind: fromSub, sub: inner}}}
		}
		return inner.sel
	}
	b := &selectAST{}
	switch {
	case p.word("VALUES"):
		b.values = p.valueRows()
		return b
	case p.word("TABLE"):
		n, ok := p.qualName()
		if !ok {
			p.fail("expected a table name")
		}
		b.items = []selItem{{expr: &node{kind: nStar}}}
		b.from = []*fromItem{{kind: fromTable, table: n}}
		return b
	}
	p.expectWord("SELECT")
	if p.word("DISTINCT") {
		if p.word("ON") {
			p.expect("(")
			b.distinctOn = p.exprList()
			p.expect(")")
		}
	} else {
		p.word("ALL")
	}
	for p.err == nil && !p.peek().is("FROM") && !p.peek().is("INTO") && !p.eof() && !p.peek().punct(")") && !p.peek().punct(";") {
		it := selItem{expr: p.expr()}
		if p.word("AS") {
			a, ok := p.anyName()
			if !ok {
				p.fail("expected an alias")
			}
			it.alias = a
		} else if a, ok := p.ident(); ok {
			it.alias = a
		}
		b.items = append(b.items, it)
		if !p.punct(",") {
			break
		}
	}
	if p.word("INTO") {
		b.into = true
		return b
	}
	if p.word("FROM") {
		b.from = p.fromList()
	}
	if p.word("WHERE") {
		b.where = p.expr()
	}
	if p.words("GROUP", "BY") {
		b.groupBy = p.exprList()
	}
	if p.word("HAVING") {
		b.having = p.expr()
	}
	if p.word("WINDOW") {
		for p.err == nil {
			if _, ok := p.ident(); !ok {
				p.fail("expected a window name")
			}
			p.expectWord("AS")
			p.windowSpec()
			if !p.punct(",") {
				break
			}
		}
	}
	return b
}

// queryTail reads ORDER BY, LIMIT, OFFSET, FETCH and the locking clauses of a query.
func (p *parser) queryTail(b *selectAST) {
	for p.err == nil {
		switch {
		case p.words("ORDER", "BY"):
			b.orderBy = append(b.orderBy, p.orderList()...)
		case p.word("LIMIT"):
			if !p.word("ALL") {
				b.limit = append(b.limit, p.expr())
			}
			if p.punct(",") {
				b.limit = append(b.limit, p.expr())
			}
		case p.word("OFFSET"):
			b.limit = append(b.limit, p.expr())
			if !p.word("ROWS") {
				p.word("ROW")
			}
		case p.word("FETCH"):
			if !p.word("FIRST") {
				p.expectWord("NEXT")
			}
			if !p.peek().is("ROW") && !p.peek().is("ROWS") {
				b.limit = append(b.limit, p.expr())
			}
			if !p.word("ROWS") {
				p.expectWord("ROW")
			}
			if !p.word("ONLY") {
				p.words("WITH", "TIES")
			}
		case p.peek().is("FOR") && (p.peekAt(1).is("UPDATE") || p.peekAt(1).is("SHARE") || p.peekAt(1).is("NO") || p.peekAt(1).is("KEY")):
			p.next()
			lock := LockUpdate
			switch {
			case p.word("UPDATE"):
			case p.word("SHARE"):
				lock = LockShare
			case p.words("NO", "KEY", "UPDATE"):
				lock = LockNoKeyUpdate
			case p.words("KEY", "SHARE"):
				lock = LockKeyShare
			default:
				p.fail("expected a lock strength")
			}
			if lock > b.lock || b.lock == LockNone {
				b.lock = lock
			}
			if p.word("OF") {
				for p.err == nil {
					n, ok := p.qualName()
					if !ok {
						p.fail("expected a table name")
					}
					b.lockOf = append(b.lockOf, n.Name)
					if !p.punct(",") {
						break
					}
				}
			}
			if !p.word("NOWAIT") {
				p.words("SKIP", "LOCKED")
			}
		case p.words("LOCK", "IN", "SHARE", "MODE"):
			b.lock = LockShare
		default:
			return
		}
	}
}

func (p *parser) orderList() []*node {
	var out []*node
	for p.err == nil {
		out = append(out, p.expr())
		if !p.word("ASC") {
			p.word("DESC")
		}
		if p.word("USING") {
			p.next()
		}
		if p.word("NULLS") {
			if !p.word("FIRST") {
				p.expectWord("LAST")
			}
		}
		if !p.punct(",") {
			break
		}
	}
	return out
}

func (p *parser) valueRows() [][]*node {
	var rows [][]*node
	for p.err == nil {
		p.word("ROW")
		p.expect("(")
		var row []*node
		if !p.peek().punct(")") {
			row = p.exprList()
		}
		p.expect(")")
		rows = append(rows, row)
		if !p.punct(",") {
			break
		}
	}
	return rows
}

// fromList reads a FROM list: items separated by commas, each with its joins.
func (p *parser) fromList() []*fromItem {
	var out []*fromItem
	for p.err == nil {
		it := p.fromJoined()
		if it == nil {
			return out
		}
		out = append(out, it)
		if !p.punct(",") {
			break
		}
	}
	return out
}

// queryInside reports whether the bracket next holds a query, however many brackets stand around it, and not tables that are joined: ((a JOIN b) JOIN c).
func (p *parser) queryInside() bool {
	k := 1
	for p.peekAt(k).punct("(") {
		k++
	}
	t := p.peekAt(k)
	return t.is("SELECT") || t.is("WITH") || t.is("VALUES")
}

// fromJoined reads one FROM item and the joins that follow it.
func (p *parser) fromJoined() *fromItem {
	left := p.fromItem()
	for p.err == nil {
		natural := p.word("NATURAL")
		cross := false
		switch {
		case p.word("JOIN") || p.word("STRAIGHT_JOIN"):
		case p.word("INNER"):
			p.expectWord("JOIN")
		case p.word("LEFT") || p.word("RIGHT") || p.word("FULL"):
			p.word("OUTER")
			p.expectWord("JOIN")
		case p.word("CROSS"):
			cross = true
			if !p.word("JOIN") {
				p.expectWord("APPLY")
			}
		case p.peek().is("OUTER") && p.peekAt(1).is("APPLY"):
			p.i += 2
			cross = true
		default:
			if natural {
				p.fail("expected JOIN after NATURAL")
			}
			return left
		}
		right := p.fromItem()
		j := &fromItem{kind: fromJoin, left: left, right: right}
		if !cross && !natural {
			switch {
			case p.word("ON"):
				j.on = p.expr()
			case p.word("USING"):
				j.using = p.nameList()
			}
		}
		left = j
	}
	return left
}

// fromItem reads one FROM item: a table, a sub-query, a function, a VALUES list, or a parenthesised join.
func (p *parser) fromItem() *fromItem {
	it := &fromItem{}
	it.lateral = p.word("LATERAL")
	p.word("ONLY")
	switch t := p.peek(); {
	case t.punct("(") && p.queryInside():
		p.next()
		it.kind = fromSub
		it.sub = p.dataStatement()
		p.expect(")")
	case t.punct("("):
		p.next()
		inner := p.fromJoined()
		p.expect(")")
		if inner == nil {
			return nil
		}
		it = inner
	case t.kind == tokWord || t.kind == tokIdent:
		n, ok := p.qualName()
		if !ok {
			p.fail("expected a table name")
			return nil
		}
		if p.peek().punct("(") {
			args := p.callArgs()
			it.kind = fromFunc
			it.fn = &node{kind: nFunc, text: strings.ToLower(n.String()), args: args}
			p.words("WITH", "ORDINALITY")
		} else {
			it.kind = fromTable
			it.table = n
		}
	default:
		p.fail("expected a FROM item")
		return nil
	}
	if p.err != nil {
		return nil
	}
	// MySQL index hints
	for p.peek().is("USE") || p.peek().is("FORCE") || p.peek().is("IGNORE") {
		if !p.peekAt(1).is("INDEX") && !p.peekAt(1).is("KEY") {
			break
		}
		p.i += 2
		if p.word("FOR") {
			p.next()
			p.word("BY")
		}
		p.skipBalanced()
	}
	if p.word("AS") {
		a, ok := p.anyName()
		if !ok {
			p.fail("expected an alias")
			return nil
		}
		it.alias = a
	} else if a, ok := p.ident(); ok {
		it.alias = a
	}
	if it.alias != "" && p.peek().punct("(") {
		it.cols = p.nameList()
	}
	if p.word("TABLESAMPLE") {
		p.next()
		p.skipBalanced()
	}
	return it
}

// insert reads INSERT / REPLACE.
func (p *parser) insert() *stmtAST {
	s := &stmtAST{kind: KindInsert}
	if !p.word("REPLACE") {
		p.expectWord("INSERT")
		if p.word("OR") {
			p.next() // OR REPLACE / IGNORE / ABORT …
		}
		p.word("IGNORE")
	}
	p.word("INTO")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return nil
	}
	s.target = n
	if p.word("AS") {
		a, ok := p.anyName()
		if !ok {
			p.fail("expected an alias")
		}
		s.alias = a
	}
	if p.peek().punct("(") && !p.peekAt(1).is("SELECT") && !p.peekAt(1).is("WITH") && !p.peekAt(1).is("VALUES") {
		s.cols = p.nameList()
	}
	if p.words("OVERRIDING") {
		p.next()
		p.expectWord("VALUE")
	}
	switch {
	case p.words("DEFAULT", "VALUES"):
		s.defVals = true
	case p.word("VALUES") || p.word("VALUE"):
		s.rows = p.valueRows()
	case p.word("SET"):
		// MySQL: INSERT … SET a = 1, b = 2
		for _, it := range p.setList() {
			s.cols = append(s.cols, it.cols...)
			if len(s.rows) == 0 {
				s.rows = [][]*node{nil}
			}
			s.rows[0] = append(s.rows[0], it.values...)
		}
	default:
		s.query = p.dataStatement()
	}
	if p.err != nil {
		return nil
	}
	if p.words("ON", "CONFLICT") {
		if p.peek().punct("(") {
			// the conflict target: columns, or index expressions (whose columns are the key too)
			p.next()
			for p.err == nil {
				e := p.expr()
				s.conflictCols = append(s.conflictCols, columnsOf(e)...)
				for !p.eof() && !p.peek().punct(",") && !p.peek().punct(")") {
					p.skipBalanced() // COLLATE, an operator class
				}
				if !p.punct(",") {
					break
				}
			}
			p.expect(")")
		} else if p.words("ON", "CONSTRAINT") {
			p.next()
		}
		if p.word("WHERE") {
			s.conflictWhere = p.expr()
		}
		p.expectWord("DO")
		if p.word("NOTHING") {
			s.doNothing = true
		} else {
			p.expectWord("UPDATE")
			p.expectWord("SET")
			s.upsert = p.setList()
			if p.word("WHERE") {
				s.upsertWhere = p.expr()
			}
		}
	} else if p.words("ON", "DUPLICATE", "KEY", "UPDATE") {
		s.upsert = p.setList()
	}
	if p.word("RETURNING") {
		s.returning = p.selectItems()
	}
	return s
}

// update reads UPDATE.
func (p *parser) update() *stmtAST {
	s := &stmtAST{kind: KindUpdate}
	p.expectWord("UPDATE")
	if p.word("OR") {
		p.next()
	}
	p.word("ONLY")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return nil
	}
	s.target = n
	if p.word("AS") {
		a, ok := p.anyName()
		if !ok {
			p.fail("expected an alias")
		}
		s.alias = a
	} else if a, ok := p.ident(); ok {
		s.alias = a
	}
	p.expectWord("SET")
	s.set = p.setList()
	if p.word("FROM") {
		s.from = p.fromList()
	}
	if p.word("WHERE") {
		if p.words("CURRENT", "OF") {
			p.fail("UPDATE … WHERE CURRENT OF a cursor is not read")
			return nil
		}
		s.where = p.expr()
	}
	if p.words("ORDER", "BY") {
		p.orderList()
	}
	if p.word("LIMIT") {
		p.expr()
	}
	if p.word("RETURNING") {
		s.returning = p.selectItems()
	}
	return s
}

// deleteStmt reads DELETE.
func (p *parser) deleteStmt() *stmtAST {
	s := &stmtAST{kind: KindDelete}
	p.expectWord("DELETE")
	p.expectWord("FROM")
	p.word("ONLY")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return nil
	}
	s.target = n
	if p.word("AS") {
		a, ok := p.anyName()
		if !ok {
			p.fail("expected an alias")
		}
		s.alias = a
	} else if a, ok := p.ident(); ok {
		s.alias = a
	}
	if p.word("USING") {
		s.from = p.fromList()
	}
	if p.word("WHERE") {
		if p.words("CURRENT", "OF") {
			p.fail("DELETE … WHERE CURRENT OF a cursor is not read")
			return nil
		}
		s.where = p.expr()
	}
	if p.words("ORDER", "BY") {
		p.orderList()
	}
	if p.word("LIMIT") {
		p.expr()
	}
	if p.word("RETURNING") {
		s.returning = p.selectItems()
	}
	return s
}

// setList reads "a = x, (b, c) = (y, z), …".
func (p *parser) setList() []setItem {
	var out []setItem
	for p.err == nil {
		var it setItem
		if p.peek().punct("(") {
			it.cols = p.nameList()
			p.expect("=")
			p.word("ROW")
			if p.peek().punct("(") && (p.peekAt(1).is("SELECT") || p.peekAt(1).is("WITH")) {
				it.sub = p.primary()
			} else {
				p.expect("(")
				it.values = p.exprList()
				p.expect(")")
			}
		} else {
			n, ok := p.qualName()
			if !ok {
				p.fail("expected a column name")
				return nil
			}
			// SET t.col = …, SET col[1] = …, SET col.field = … (a composite's field: the column is written)
			for p.peek().punct("[") {
				p.skipBalanced()
			}
			p.expect("=")
			it.cols = []string{n.Name}
			it.values = []*node{p.expr()}
		}
		out = append(out, it)
		if !p.punct(",") {
			break
		}
	}
	return out
}

func (p *parser) selectItems() []selItem {
	var out []selItem
	for p.err == nil {
		it := selItem{expr: p.expr()}
		if p.word("AS") {
			a, ok := p.anyName()
			if !ok {
				p.fail("expected an alias")
			}
			it.alias = a
		} else if a, ok := p.ident(); ok {
			it.alias = a
		}
		out = append(out, it)
		if !p.punct(",") {
			break
		}
	}
	return out
}

// ---- expressions ----

func (p *parser) exprList() []*node {
	var out []*node
	for p.err == nil {
		out = append(out, p.expr())
		if !p.punct(",") {
			break
		}
	}
	return out
}

func (p *parser) expr() *node { return p.orExpr() }

func (p *parser) orExpr() *node {
	l := p.andExpr()
	for p.err == nil && p.peek().is("OR") {
		p.next()
		l = &node{kind: nBinary, op: "OR", args: []*node{l, p.andExpr()}}
	}
	return l
}

func (p *parser) andExpr() *node {
	l := p.notExpr()
	for p.err == nil && p.peek().is("AND") {
		p.next()
		l = &node{kind: nBinary, op: "AND", args: []*node{l, p.notExpr()}}
	}
	return l
}

func (p *parser) notExpr() *node {
	if p.word("NOT") {
		return &node{kind: nUnary, op: "NOT", args: []*node{p.notExpr()}}
	}
	return p.cmpExpr()
}

var cmpOps = set("=", "<>", "!=", "<", ">", "<=", ">=", "==", "<=>")

// cmpExpr reads a comparison: the comparison operators, IS, [NOT] IN, LIKE, BETWEEN.
func (p *parser) cmpExpr() *node {
	l := p.binExpr()
	for p.err == nil {
		t := p.peek()
		switch {
		case t.kind == tokPunct && cmpOps[t.text]:
			p.next()
			op := t.text
			if p.peek().is("ANY") || p.peek().is("SOME") || p.peek().is("ALL") {
				q := p.next().upper
				p.expect("(")
				var r *node
				if p.peek().is("SELECT") || p.peek().is("WITH") {
					r = &node{kind: nSub, sub: p.dataStatement()}
				} else {
					r = p.expr()
				}
				p.expect(")")
				l = &node{kind: nBinary, op: op, args: []*node{l, r}, any: q != "ALL"}
				continue
			}
			l = &node{kind: nBinary, op: op, args: []*node{l, p.binExpr()}}
		case t.is("IS"):
			p.next()
			not := p.word("NOT")
			switch {
			case p.word("NULL"):
				l = isNull(l, not)
			case p.word("TRUE") || p.word("FALSE") || p.word("UNKNOWN"):
				l = &node{kind: nOther, op: "IS", args: []*node{l}}
			case p.words("DISTINCT", "FROM"):
				l = &node{kind: nOther, op: "IS DISTINCT", args: []*node{l, p.binExpr()}}
			case p.word("JSON"):
				for p.peek().is("OBJECT") || p.peek().is("ARRAY") || p.peek().is("SCALAR") || p.peek().is("VALUE") {
					p.next()
				}
				l = &node{kind: nOther, op: "IS", args: []*node{l}}
			default:
				l = &node{kind: nOther, op: "IS", args: []*node{l, p.binExpr()}}
			}
		case t.is("ISNULL") || t.is("NOTNULL"):
			p.next()
			l = isNull(l, t.is("NOTNULL"))
		case t.is("NOT") && (p.peekAt(1).is("IN") || p.peekAt(1).is("LIKE") || p.peekAt(1).is("ILIKE") ||
			p.peekAt(1).is("BETWEEN") || p.peekAt(1).is("SIMILAR") || p.peekAt(1).is("REGEXP")):
			p.next()
			l = p.cmpTail(l, true)
		case t.is("IN") || t.is("LIKE") || t.is("ILIKE") || t.is("BETWEEN") || t.is("SIMILAR") || t.is("REGEXP") || t.is("GLOB"):
			l = p.cmpTail(l, false)
		default:
			return l
		}
	}
	return l
}

func (p *parser) cmpTail(l *node, not bool) *node {
	switch {
	case p.word("IN"):
		op := "IN"
		if not {
			op = "NOT IN"
		}
		if !p.peek().punct("(") {
			// SQLite: x IN table, or a parameter standing for a list
			return &node{kind: nIn, op: op, args: []*node{l, p.binExpr()}}
		}
		p.expect("(")
		n := &node{kind: nIn, op: op, args: []*node{l}}
		switch {
		case p.peek().is("SELECT") || p.peek().is("WITH") || p.peek().is("VALUES"):
			n.sub = p.dataStatement()
		case p.peek().punct(")"):
		default:
			n.args = append(n.args, p.exprList()...)
		}
		p.expect(")")
		return n
	case p.word("BETWEEN"):
		p.word("SYMMETRIC")
		a := p.binExpr()
		p.expectWord("AND")
		return &node{kind: nOther, op: "BETWEEN", args: []*node{l, a, p.binExpr()}}
	case p.word("SIMILAR"):
		p.expectWord("TO")
	default:
		p.next() // LIKE, ILIKE, REGEXP, GLOB
	}
	n := &node{kind: nOther, op: "LIKE", args: []*node{l, p.binExpr()}}
	if p.word("ESCAPE") {
		n.args = append(n.args, p.binExpr())
	}
	return n
}

// binOps are the other binary operators, read at one precedence, left to right: the facts need which values an
// expression is computed from, not the order it computes them in.
var binOps = set("+", "-", "*", "/", "%", "||", "->", "->>", "#>", "#>>", "@>", "<@", "?|", "?&", "&", "|", "^", "<<",
	">>", "~", "~*", "!~", "!~*", "@@", "&&", "-|-", "<->", "#")

func (p *parser) binExpr() *node {
	l := p.unary()
	for p.err == nil {
		t := p.peek()
		switch {
		case t.kind == tokPunct && (binOps[t.text] || t.text == "!" && p.peekAt(1).punct("~")):
			p.next()
			if t.text == "!" {
				p.next()
			}
			l = &node{kind: nBinary, op: t.text, args: []*node{l, p.unary()}}
		case t.kind == tokParam && t.text == "?":
			// a ? where an operator stands is PostgreSQL's key-exists operator, not a placeholder
			p.next()
			l = &node{kind: nBinary, op: "?", args: []*node{l, p.unary()}}
		case t.is("AT") && p.peekAt(1).is("TIME"):
			p.i += 2
			p.expectWord("ZONE")
			l = &node{kind: nOther, args: []*node{l, p.unary()}}
		case t.is("COLLATE"):
			p.next()
			p.qualName()
		case t.is("DIV") || t.is("MOD") || t.is("XOR"):
			p.next()
			l = &node{kind: nBinary, op: t.upper, args: []*node{l, p.unary()}}
		default:
			return l
		}
	}
	return l
}

func (p *parser) unary() *node {
	t := p.peek()
	if t.punct("-") || t.punct("+") || t.punct("~") || t.punct("!") {
		p.next()
		return &node{kind: nUnary, op: t.text, args: []*node{p.unary()}}
	}
	return p.postfix(p.primary())
}

// postfix reads casts (::type), subscripts and field selections after a primary.
func (p *parser) postfix(n *node) *node {
	for p.err == nil {
		switch {
		case p.punct("::"):
			p.typeName()
			n = &node{kind: nOther, op: "::", args: []*node{n}}
		case p.peek().punct("["):
			p.next()
			var args []*node
			for p.err == nil && !p.peek().punct("]") {
				if p.punct(":") {
					continue
				}
				args = append(args, p.expr())
				p.punct(":")
			}
			p.expect("]")
			n = &node{kind: nOther, op: "[]", args: append([]*node{n}, args...)}
		case p.peek().punct(".") && n.kind == nOther:
			p.next()
			if !p.punct("*") {
				p.anyName()
			}
		default:
			return n
		}
	}
	return n
}

// typeWords are the words a multi-word type name continues with.
var typeWords = set("PRECISION", "VARYING", "WITH", "WITHOUT", "TIME", "ZONE", "UNSIGNED", "SIGNED", "CHARACTER",
	"DOUBLE", "LOCAL")

// typeName reads a type as written and returns it lower-cased with its arguments ("varchar(20)", "text[]").
func (p *parser) typeName() string {
	var b strings.Builder
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a type name")
		return ""
	}
	b.WriteString(strings.ToLower(n.String()))
	for {
		t := p.peek()
		if t.kind == tokWord && typeWords[t.upper] && (t.upper != "WITH" || p.peekAt(1).is("TIME") || p.peekAt(1).is("LOCAL")) {
			b.WriteString(" " + strings.ToLower(t.text))
			p.next()
			continue
		}
		break
	}
	if p.peek().punct("(") {
		depth := 0
		var parts []string
		for !p.eof() {
			t := p.next()
			parts = append(parts, t.text)
			if t.punct("(") {
				depth++
			} else if t.punct(")") {
				depth--
				if depth == 0 {
					break
				}
			}
		}
		b.WriteString(strings.Join(parts, ""))
		for {
			t := p.peek()
			if t.kind == tokWord && typeWords[t.upper] && (t.upper != "WITH" || p.peekAt(1).is("TIME")) {
				b.WriteString(" " + strings.ToLower(t.text))
				p.next()
				continue
			}
			break
		}
	}
	for p.peek().punct("[") {
		p.skipBalanced()
		b.WriteString("[]")
	}
	if p.word("ARRAY") {
		b.WriteString("[]")
		if p.peek().punct("[") {
			p.skipBalanced()
		}
	}
	return b.String()
}

// funcKeywords are the keyword-functions written without parentheses.
var funcKeywords = set("CURRENT_TIMESTAMP", "CURRENT_DATE", "CURRENT_TIME", "LOCALTIMESTAMP", "LOCALTIME",
	"CURRENT_USER", "SESSION_USER", "USER", "CURRENT_SCHEMA", "CURRENT_CATALOG")

// primary reads a primary expression.
func (p *parser) primary() *node {
	t := p.peek()
	switch t.kind {
	case tokParam:
		p.next()
		return p.param(t)
	case tokString:
		p.next()
		return &node{kind: nLiteral, text: t.text}
	case tokNumber:
		p.next()
		return &node{kind: nLiteral, text: t.text}
	case tokPunct:
		switch t.text {
		case "(":
			p.next()
			if p.peek().is("SELECT") || p.peek().is("WITH") || p.peek().is("VALUES") {
				s := p.dataStatement()
				p.expect(")")
				return &node{kind: nSub, sub: s}
			}
			list := p.exprList()
			p.expect(")")
			if len(list) == 1 {
				return list[0]
			}
			return &node{kind: nList, args: list}
		case "*":
			p.next()
			return &node{kind: nStar}
		case "{":
			// a JDBC escape or a template placeholder ({fn …}, {{.x}}): text the program writes
			p.fail("a placeholder the program fills is not read")
			return &node{}
		}
	case tokWord:
		switch t.upper {
		case "NULL":
			p.next()
			return &node{kind: nNull}
		case "DEFAULT":
			p.next()
			return &node{kind: nDefault}
		case "TRUE", "FALSE":
			p.next()
			return &node{kind: nLiteral, text: strings.ToLower(t.text)}
		case "CASE":
			return p.caseExpr()
		case "EXISTS":
			p.next()
			p.expect("(")
			s := p.dataStatement()
			p.expect(")")
			return &node{kind: nExists, sub: s}
		case "CAST", "TRY_CAST", "CONVERT":
			p.next()
			p.expect("(")
			a := p.expr()
			if !p.word("AS") && !p.punct(",") && !p.word("USING") {
				p.fail("expected AS in a cast")
			}
			p.typeName()
			p.expect(")")
			return &node{kind: nOther, op: "::", args: []*node{a}}
		case "ARRAY":
			p.next()
			if p.peek().punct("(") {
				p.next()
				s := p.dataStatement()
				p.expect(")")
				return &node{kind: nSub, sub: s}
			}
			p.expect("[")
			var args []*node
			if !p.peek().punct("]") {
				args = p.arrayItems()
			}
			p.expect("]")
			return &node{kind: nOther, op: "ARRAY", args: args}
		case "INTERVAL":
			p.next()
			a := p.primary()
			for p.peek().kind == tokWord && !reserved[p.peek().upper] {
				p.next()
			}
			return &node{kind: nOther, args: []*node{a}}
		case "ROW":
			if p.peekAt(1).punct("(") {
				p.next()
				p.expect("(")
				var list []*node
				if !p.peek().punct(")") {
					list = p.exprList()
				}
				p.expect(")")
				return &node{kind: nList, args: list}
			}
		case "NOT":
			p.next()
			return &node{kind: nUnary, op: "NOT", args: []*node{p.cmpExpr()}}
		case "VALUES":
			// MySQL's VALUES(col) in ON DUPLICATE KEY UPDATE: the value the insert gives col
			if p.peekAt(1).punct("(") {
				p.next()
				return &node{kind: nFunc, text: "values", args: p.callArgs()}
			}
		}
		if (t.upper == "LEFT" || t.upper == "RIGHT" || t.upper == "REPLACE" || t.upper == "FILTER") && p.peekAt(1).punct("(") {
			return p.nameExpr() // a function named like a keyword
		}
		if funcKeywords[t.upper] && !p.peekAt(1).punct("(") {
			p.next()
			return &node{kind: nFunc, text: strings.ToLower(t.text)}
		}
		// a typed constant: DATE '…', TIMESTAMP '…'
		if p.peekAt(1).kind == tokString && !reserved[t.upper] {
			p.next()
			s := p.next()
			return &node{kind: nLiteral, text: s.text}
		}
		if later[t.upper] {
			p.next()
			return &node{kind: nColumn, name: identText(t)}
		}
		if reserved[t.upper] {
			p.fail("expected an expression")
			return &node{}
		}
		return p.nameExpr()
	case tokIdent:
		return p.nameExpr()
	}
	p.fail("expected an expression")
	return &node{}
}

func (p *parser) arrayItems() []*node {
	var out []*node
	for p.err == nil {
		if p.peek().punct("[") {
			p.next()
			if !p.peek().punct("]") {
				out = append(out, p.arrayItems()...)
			}
			p.expect("]")
		} else {
			out = append(out, p.expr())
		}
		if !p.punct(",") {
			break
		}
	}
	return out
}

// nameExpr reads a column reference (a, t.a, s.t.a, t.*) or a function call (f(…), s.f(…)).
func (p *parser) nameExpr() *node {
	var parts []string
	first := p.next()
	parts = append(parts, identText(first))
	star := false
	for p.peek().punct(".") {
		p.next()
		if p.punct("*") {
			star = true
			break
		}
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a name after '.'")
			return &node{}
		}
		parts = append(parts, n)
	}
	if star {
		return &node{kind: nStar, qual: parts[len(parts)-1]}
	}
	if p.peek().punct("(") {
		name := strings.ToLower(strings.Join(parts, "."))
		if name == "sqlc.arg" || name == "sqlc.narg" || name == "sqlc.slice" {
			p.expect("(")
			t := p.next()
			p.expect(")")
			return p.namedParam(identText(t))
		}
		args := p.callArgs()
		f := &node{kind: nFunc, text: name, args: args}
		if p.words("WITHIN", "GROUP") {
			p.expect("(")
			p.expectWord("ORDER")
			p.expectWord("BY")
			f.args = append(f.args, p.orderList()...)
			p.expect(")")
		}
		if p.word("FILTER") {
			p.expect("(")
			p.expectWord("WHERE")
			f.args = append(f.args, p.expr())
			p.expect(")")
		}
		if p.word("OVER") {
			if p.peek().punct("(") {
				f.args = append(f.args, p.windowSpec()...)
			} else {
				p.ident()
			}
		}
		return f
	}
	if len(parts) == 1 {
		return &node{kind: nColumn, name: parts[0]}
	}
	return &node{kind: nColumn, qual: parts[len(parts)-2], name: parts[len(parts)-1]}
}

// windowSpec reads "( [name] [PARTITION BY …] [ORDER BY …] [frame] )" and returns the expressions it reads.
func (p *parser) windowSpec() []*node {
	p.expect("(")
	var out []*node
	p.ident()
	if p.words("PARTITION", "BY") {
		out = append(out, p.exprList()...)
	}
	if p.words("ORDER", "BY") {
		out = append(out, p.orderList()...)
	}
	for p.err == nil && !p.peek().punct(")") && !p.eof() {
		p.skipBalanced()
	}
	p.expect(")")
	return out
}

// argWords are the keywords a function's argument list may hold between its arguments (EXTRACT(x FROM y),
// SUBSTRING(x FROM a FOR b), TRIM(BOTH x FROM y), string_agg(x, ',' ORDER BY y), count(DISTINCT x)).
var argWords = set("FROM", "FOR", "IN", "BOTH", "LEADING", "TRAILING", "DISTINCT", "ALL", "SEPARATOR", "PLACING",
	"USING", "VARIADIC")

// callArgs reads a function's parenthesised arguments.
func (p *parser) callArgs() []*node {
	p.expect("(")
	var out []*node
	for p.err == nil && !p.peek().punct(")") {
		switch t := p.peek(); {
		case t.punct(","):
			p.next()
		case t.kind == tokWord && argWords[t.upper]:
			p.next()
		case t.kind == tokWord && t.upper == "AS":
			p.next()
			p.typeName()
		case t.is("ORDER") && p.peekAt(1).is("BY"):
			p.i += 2
			out = append(out, p.orderList()...)
		case t.is("SELECT") || t.is("WITH"):
			out = append(out, &node{kind: nSub, sub: p.dataStatement()})
		default:
			a := p.expr()
			// a named argument: name => value, name := value
			if p.punct("=>") || p.punct(":=") {
				a = p.expr()
			}
			out = append(out, a)
		}
	}
	p.expect(")")
	return out
}

func (p *parser) caseExpr() *node {
	p.expectWord("CASE")
	n := &node{kind: nOther, op: "CASE"}
	if !p.peek().is("WHEN") {
		n.args = append(n.args, p.expr())
	}
	for p.err == nil && p.word("WHEN") {
		n.args = append(n.args, p.expr())
		p.expectWord("THEN")
		n.args = append(n.args, p.expr())
	}
	if p.word("ELSE") {
		n.args = append(n.args, p.expr())
	}
	p.expectWord("END")
	return n
}

// columnsOf are the columns an expression reads, in order, without repeats.
func columnsOf(n *node) []string {
	var out []string
	seen := map[string]bool{}
	var each func(n *node)
	each = func(n *node) {
		if n == nil {
			return
		}
		if n.kind == nColumn && !seen[n.name] {
			seen[n.name] = true
			out = append(out, n.name)
		}
		for _, a := range n.args {
			each(a)
		}
	}
	each(n)
	return out
}

// isNull is n IS [NOT] NULL.
func isNull(n *node, not bool) *node {
	text := "NULL"
	if not {
		text = "NOT NULL"
	}
	return &node{kind: nOther, op: "IS", text: text, args: []*node{n}}
}
