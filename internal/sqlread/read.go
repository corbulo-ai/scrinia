package sqlread

import (
	"strings"
)

// Read reads every statement of a SQL text (a migration file, a statement written in code), in order. A statement
// the reader cannot read is a KindGap row with why; the others are still read.
func Read(text string) []Statement {
	toks := lex(text)
	var out []Statement
	for _, part := range split(toks) {
		out = append(out, readTokens(part, text))
	}
	return out
}

// ReadOne reads a text that is one statement (what a call runs): its statement, or a Gap when the text holds none
// or more than one.
func ReadOne(text string) Statement {
	all := Read(text)
	switch len(all) {
	case 0:
		return Statement{Kind: KindGap, Gap: "no statement", End: len(text)}
	case 1:
		all[0].ByName = strings.HasPrefix(text, ByName)
		return all[0]
	}
	return Statement{Kind: KindGap, Gap: "several statements in one text", End: len(text)}
}

// readTokens reads one statement's tokens.
func readTokens(toks []token, src string) Statement {
	st := Statement{Start: toks[0].start, End: toks[len(toks)-1].end}
	if bad := badToken(toks); bad != "" {
		st.Kind, st.Gap = KindGap, bad
		return st
	}
	p := &parser{src: src, t: toks}
	p.statement(&st)
	if p.err == nil && !p.eof() {
		p.fail("unexpected text")
	}
	if p.err != nil {
		return Statement{Kind: KindGap, Gap: p.err.Error(), Start: st.Start, End: st.End}
	}
	st.Params = p.max + len(p.names) // the distinct placeholders: numbered ones, then named ones
	st.ParamNames = p.names
	return st
}

func badToken(toks []token) string {
	for _, t := range toks {
		if t.kind == tokBad {
			return t.text
		}
	}
	return ""
}

// statement reads one statement by its leading keywords.
func (p *parser) statement(st *Statement) {
	t := p.peek()
	switch {
	case t.is("SELECT") || t.is("WITH") || t.is("VALUES") || t.is("TABLE") || t.is("INSERT") || t.is("UPDATE") ||
		t.is("DELETE") || t.is("REPLACE") || t.punct("("):
		s := p.dataStatement()
		if p.err != nil || s == nil {
			return
		}
		if s.kind == KindSelect && s.sel != nil && s.sel.into {
			p.fail("SELECT … INTO is not read")
			return
		}
		st.Kind = s.kind
		r := &resolver{st: st}
		r.statement(s, nil, true)
	case t.is("CREATE"):
		p.next()
		p.words("OR", "REPLACE")
		temp := p.word("TEMP") || p.word("TEMPORARY")
		p.word("UNLOGGED")
		switch u := p.peek(); {
		case u.is("TABLE"):
			p.createTable(st, temp)
		case u.is("VIEW") || u.is("MATERIALIZED") || u.is("RECURSIVE"):
			p.createView(st)
		case u.is("UNIQUE"):
			p.next()
			p.createIndex(st, true)
		case u.is("INDEX"):
			p.createIndex(st, false)
		case u.is("TYPE"):
			p.createType(st)
		case u.is("TRIGGER") || u.is("CONSTRAINT") && p.peekAt(1).is("TRIGGER"):
			p.word("CONSTRAINT")
			p.createTrigger(st)
		case u.is("FUNCTION") || u.is("PROCEDURE"):
			p.createFunction(st)
		default:
			// EXTENSION, SCHEMA, SEQUENCE, ROLE, POLICY, DOMAIN, …: no collection
			st.Kind = KindNoData
			p.i = len(p.t)
		}
	case t.is("ALTER"):
		p.next()
		if p.peek().is("TABLE") {
			p.alterTable(st)
			return
		}
		st.Kind = KindNoData
		p.i = len(p.t)
	case t.is("DROP"):
		p.next()
		p.dropStatement(st)
	case t.is("TRUNCATE"):
		p.next()
		p.word("TABLE")
		st.Kind = KindTruncate
		for p.err == nil {
			p.word("ONLY")
			n, ok := p.qualName()
			if !ok {
				p.fail("expected a table name")
				return
			}
			st.Dropped = append(st.Dropped, n)
			st.Accesses = append(st.Accesses, Access{Table: n, Mode: ModeDelete, Every: true})
			if !p.punct(",") {
				break
			}
		}
		for !p.eof() {
			if p.word("CASCADE") {
				st.Cascade = true
				continue
			}
			p.next()
		}
	case t.is("BEGIN") || t.is("START"):
		p.next()
		st.Kind = KindBegin
		if !p.word("TRANSACTION") {
			p.word("WORK")
		}
		p.word("DEFERRED")
		p.word("IMMEDIATE")
		p.word("EXCLUSIVE")
		p.transactionModes(st)
	case t.is("COMMIT") || t.is("END"):
		p.next()
		st.Kind = KindCommit
		p.i = len(p.t)
	case t.is("ROLLBACK") || t.is("ABORT"):
		p.next()
		st.Kind = KindRollback
		if !p.word("TRANSACTION") {
			p.word("WORK")
		}
		if p.word("TO") {
			p.word("SAVEPOINT")
			st.Savepoint, _ = p.anyName()
		}
		p.i = len(p.t)
	case t.is("SAVEPOINT"):
		p.next()
		st.Kind = KindSavepoint
		st.Savepoint, _ = p.anyName()
	case t.is("RELEASE"):
		p.next()
		st.Kind = KindRelease
		p.word("SAVEPOINT")
		st.Savepoint, _ = p.anyName()
	case t.is("SET"):
		p.next()
		st.Kind = KindSet
		if !p.word("SESSION") {
			p.word("LOCAL")
		}
		if p.words("CHARACTERISTICS", "AS") || p.peek().is("TRANSACTION") {
			p.word("TRANSACTION")
			p.transactionModes(st)
			return
		}
		p.i = len(p.t)
	case t.is("LOCK"):
		p.next()
		st.Kind = KindLock
		p.word("TABLE")
		p.word("TABLES")
		for p.err == nil {
			p.word("ONLY")
			n, ok := p.qualName()
			if !ok {
				p.fail("expected a table name")
				return
			}
			st.Locked = append(st.Locked, n)
			if !p.punct(",") {
				break
			}
		}
		p.i = len(p.t)
	case t.is("DO"):
		p.next()
		st.Kind = KindCreateFunction
		fn := &Function{Language: "plpgsql"}
		for !p.eof() {
			u := p.next()
			switch {
			case u.is("LANGUAGE"):
				fn.Language = strings.ToLower(identText(p.next()))
			case u.kind == tokString:
				fn.Body, fn.BodyGap = readProcedural(u.text)
			}
		}
		if fn.Language != "plpgsql" {
			fn.Body, fn.BodyGap = nil, "a body in language "+fn.Language+" is not read"
		}
		st.Function = fn
		// an anonymous block runs where it is written: its statements' accesses are the statement's
		for _, b := range fn.Body {
			st.Accesses = append(st.Accesses, b.Accesses...)
		}
	case t.is("COMMENT") || t.is("GRANT") || t.is("REVOKE") || t.is("ANALYZE") || t.is("VACUUM") ||
		t.is("REFRESH") || t.is("REINDEX") || t.is("CLUSTER") || t.is("NOTIFY") || t.is("LISTEN") ||
		t.is("PRAGMA") || t.is("SHOW") || t.is("EXPLAIN") || t.is("RESET") || t.is("DISCARD") || t.is("USE") ||
		t.is("CHECKPOINT") || t.is("DEALLOCATE") || t.is("PREPARE") || t.is("EXECUTE") || t.is("CALL") ||
		t.is("COPY") || t.is("ATTACH") || t.is("DETACH") || t.is("SECURITY") || t.is("DECLARE") || t.is("FETCH") ||
		t.is("CLOSE") || t.is("MOVE") || t.is("MERGE") || t.is("UPSERT") || t.is("UNLISTEN") || t.is("LOAD"):
		// statements that touch rows in ways this reader does not state (EXECUTE, CALL, COPY, MERGE) are gaps;
		// the rest read and write no collection's rows
		switch t.upper {
		case "EXECUTE", "CALL", "COPY", "MERGE", "UPSERT", "PREPARE", "EXPLAIN", "FETCH", "MOVE", "DECLARE":
			p.fail("%s is not read", t.upper)
		default:
			st.Kind = KindNoData
			p.i = len(p.t)
		}
	default:
		p.fail("not a statement this reader knows")
	}
}

// transactionModes reads ISOLATION LEVEL …, READ ONLY / READ WRITE, [NOT] DEFERRABLE.
func (p *parser) transactionModes(st *Statement) {
	for p.err == nil && !p.eof() {
		switch {
		case p.words("ISOLATION", "LEVEL"):
			var ws []string
			for p.peek().kind == tokWord && !p.peek().is("READ") || p.peek().is("READ") && (p.peekAt(1).is("COMMITTED") || p.peekAt(1).is("UNCOMMITTED")) {
				ws = append(ws, p.next().upper)
			}
			st.Isolation = strings.Join(ws, " ")
		case p.words("READ", "ONLY"):
			st.ReadOnly = true
		case p.words("READ", "WRITE"):
		case p.words("NOT", "DEFERRABLE") || p.word("DEFERRABLE"):
		case p.punct(","):
		default:
			p.fail("expected a transaction mode")
		}
	}
}

// createView reads CREATE [MATERIALIZED | RECURSIVE] VIEW [IF NOT EXISTS] name [(cols)] AS query, after CREATE.
func (p *parser) createView(st *Statement) {
	st.Kind = KindCreateView
	p.word("MATERIALIZED")
	p.word("RECURSIVE")
	p.expectWord("VIEW")
	st.IfExists = p.words("IF", "NOT", "EXISTS")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a view name")
		return
	}
	def := &TableDef{Name: n, View: true}
	st.Table = def
	var cols []string
	if p.peek().punct("(") {
		cols = p.nameList()
	}
	if p.word("WITH") {
		p.skipBalanced()
	}
	p.expectWord("AS")
	q := p.dataStatement()
	if p.err != nil {
		return
	}
	r := &resolver{st: st}
	r.statement(q, nil, true)
	def.Columns, def.Like = outputColumns(st, cols)
	p.words("WITH", "DATA")
	p.words("WITH", "NO", "DATA")
	p.words("WITH", "CHECK", "OPTION")
}

// outputColumns are the columns a query's outputs make (a view's, CREATE TABLE … AS's), named by cols where given,
// and the tables whose every column a * output copies (every source's, for a * no qualifier ties to one).
func outputColumns(st *Statement, cols []string) ([]ColumnDef, []Name) {
	var out []ColumnDef
	var like []Name
	seen := map[Name]bool{}
	copyOf := func(n Name) {
		if !seen[n] {
			seen[n] = true
			like = append(like, n)
		}
	}
	i := 0
	for _, o := range st.Outputs {
		if o.Star {
			for _, a := range o.Sources {
				copyOf(st.Accesses[a].Table)
			}
			if o.Derived && st.Gap == "" {
				st.Gap = "a * of a sub-query, common table expression or function: its columns are not read"
			}
			continue
		}
		name := outputName(o)
		if i < len(cols) {
			name = cols[i]
		}
		out = append(out, ColumnDef{Name: name})
		i++
	}
	return out, like
}

// outputName is the name a query's output column takes when it states none (PostgreSQL's rule): a column's own
// name, a function's name, "?column?" for any other expression.
func outputName(o Output) string {
	switch {
	case o.Name != "":
		return o.Name
	case o.Expr.Kind == ExprColumn:
		return o.Expr.Name
	case o.Expr.Kind == ExprFunc:
		if i := strings.LastIndexByte(o.Expr.Text, '.'); i >= 0 {
			return o.Expr.Text[i+1:]
		}
		return o.Expr.Text
	}
	return "?column?"
}

// procKeywords are the PL/pgSQL statements that hold no SQL statement of their own (or only an expression).
var procKeywords = set("DECLARE", "BEGIN", "END", "ELSE", "LOOP", "RAISE", "RETURN", "NULL", "EXIT", "CONTINUE",
	"GET", "ASSERT", "OPEN", "CLOSE", "FETCH", "MOVE", "COMMIT", "ROLLBACK", "EXCEPTION", "CASE", "WHEN")

// readProcedural reads a PL/pgSQL body: the SQL statements it runs (an IF's, a WHILE's, a FOR's query, a PERFORM's
// expression read as a SELECT), and an assignment's sub-queries. A block's DECLARE section (up to its BEGIN) holds
// declarations, not statements. EXECUTE runs a text built at run time: the body is then not wholly read (gap).
func readProcedural(body string) (stmts []Statement, gap string) {
	toks := lex(body)
	if bad := badToken(toks); bad != "" {
		return nil, bad
	}
	var out []Statement
	var gaps []string
	declaring := false
	for _, part := range split(toks) {
		for len(part) > 0 {
			t := part[0]
			switch {
			case t.kind == tokPunct && (t.text == "<<" || t.text == ">>"):
				part = part[1:]
				continue
			case t.kind == tokWord && len(part) > 1 && part[1].punct(">>"):
				part = part[2:] // a block label
				continue
			case t.is("DECLARE"):
				declaring = true
				part = part[1:]
				continue
			}
			break
		}
		if declaring {
			k := 0
			for k < len(part) && !part[k].is("BEGIN") {
				k++
			}
			if k == len(part) {
				continue // a declaration
			}
			declaring = false
			part = part[k:]
		}
		if len(part) > 0 {
			out = append(out, procStatements(part, body, &gaps)...)
		}
	}
	return out, strings.Join(dedupe(gaps), "; ")
}

func dedupe(s []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// sqlStarts are the keywords a SQL statement this reader reads starts with, inside a procedural body.
var sqlStarts = set("SELECT", "WITH", "INSERT", "UPDATE", "DELETE", "LOCK", "CREATE", "ALTER", "DROP", "TRUNCATE",
	"SET", "SAVEPOINT", "RELEASE", "COMMENT", "GRANT", "REVOKE", "ANALYZE", "REFRESH", "NOTIFY")

// procStatements reads one PL/pgSQL statement's tokens: its SQL statement, or the queries in its expressions.
func procStatements(part []token, body string, gaps *[]string) []Statement {
	for len(part) > 0 && (part[0].is("BEGIN") || part[0].is("ELSE") || part[0].is("THEN") || part[0].is("LOOP") ||
		part[0].is("END") && len(part) > 1 && (part[1].is("IF") || part[1].is("LOOP") || part[1].is("CASE"))) {
		if part[0].is("END") {
			part = part[2:]
			continue
		}
		part = part[1:]
	}
	if len(part) == 0 {
		return nil
	}
	t := part[0]
	switch {
	case sqlStarts[t.upper] && t.kind == tokWord && (len(part) < 2 || !part[1].punct(":=") && !part[1].punct(".")):
		// SELECT … INTO var reads into a variable: the INTO clause is dropped
		part = dropInto(part)
		st := readTokens(part, body)
		return []Statement{st}
	case t.is("PERFORM"):
		sel := append([]token{{kind: tokWord, text: "SELECT", upper: "SELECT", start: t.start, end: t.end}}, part[1:]...)
		return []Statement{readTokens(sel, body)}
	case t.is("EXECUTE"):
		*gaps = append(*gaps, "EXECUTE runs a statement built at run time")
		return nil
	case t.is("IF") || t.is("ELSIF") || t.is("WHILE") || t.is("FOR") || t.is("FOREACH") || t.is("RETURN") ||
		t.is("RAISE") || t.is("WHEN") || t.is("CASE") || t.is("ASSERT") || t.is("EXIT") || t.is("CONTINUE") ||
		procKeywords[t.upper] || len(part) > 1 && (part[1].punct(":=") || part[1].punct("=") || part[1].punct(".")):
		// a control statement or an assignment: the queries its expressions hold, and a statement after THEN / LOOP
		var out []Statement
		for k := 0; k < len(part); k++ {
			u := part[k]
			if u.is("THEN") || u.is("LOOP") || u.is("ELSE") {
				return append(out, procStatements(part[k+1:], body, gaps)...)
			}
			if u.punct("(") && k+1 < len(part) && (part[k+1].is("SELECT") || part[k+1].is("WITH")) {
				end := closing(part, k)
				out = append(out, readTokens(part[k+1:end], body))
				k = end
			}
			if (u.is("IN") || u.is("QUERY")) && k+1 < len(part) && (part[k+1].is("SELECT") || part[k+1].is("WITH")) {
				end := k + 1
				for end < len(part) && !part[end].is("LOOP") {
					end++
				}
				out = append(out, readTokens(part[k+1:end], body))
				k = end - 1
			}
		}
		return out
	}
	*gaps = append(*gaps, "a statement starting "+t.text+" is not read")
	return nil
}

// closing is the index of the parenthesis closing the one at part[k].
func closing(part []token, k int) int {
	depth := 0
	for i := k; i < len(part); i++ {
		switch {
		case part[i].punct("("):
			depth++
		case part[i].punct(")"):
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return len(part)
}

// dropInto removes a PL/pgSQL SELECT's "INTO [STRICT] target[, …]" (the variables it reads into).
func dropInto(part []token) []token {
	if !part[0].is("SELECT") {
		return part
	}
	depth := 0
	for k, t := range part {
		switch {
		case t.punct("("):
			depth++
		case t.punct(")"):
			depth--
		case depth == 0 && t.is("INTO"):
			end := k + 1
			if end < len(part) && part[end].is("STRICT") {
				end++
			}
			for end < len(part) && !part[end].is("FROM") && !part[end].is("WHERE") {
				end++
			}
			return append(append([]token{}, part[:k]...), part[end:]...)
		}
	}
	return part
}

// ByName stands before a statement whose table a front end knows by the names in the call alone (Statement.ByName). To who reads the statement it is a
// comment.
const ByName = "/* by the names in the call: the type of what it is on is not known */ "
