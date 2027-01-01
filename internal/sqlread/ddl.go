package sqlread

import (
	"slices"
	"strings"
)

// Definition statements: CREATE / ALTER / DROP of tables, views, indexes, enum types, triggers and functions.

// createTable reads CREATE [TEMP] TABLE [IF NOT EXISTS] name ( column | constraint, … ) [AS query], after CREATE.
func (p *parser) createTable(st *Statement, temp bool) {
	st.Kind = KindCreateTable
	p.expectWord("TABLE")
	if p.words("IF", "NOT", "EXISTS") {
		st.IfExists = true
	}
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return
	}
	def := &TableDef{Name: n, Temporary: temp}
	st.Table = def
	if p.words("PARTITION", "OF") {
		// a partition holds rows of its parent: its columns are the parent's
		parent, ok := p.qualName()
		if !ok {
			p.fail("expected the parent table")
			return
		}
		def.PartitionOf = parent
		for p.err == nil && !p.eof() {
			p.skipBalanced()
		}
		return
	}
	for p.err == nil && (p.peek().is("ON") && p.peekAt(1).is("COMMIT") || p.peek().is("WITH") && p.peekAt(1).punct("(")) {
		if p.word("WITH") {
			p.skipBalanced()
			continue
		}
		p.i += 2
		p.next() // DROP, DELETE, PRESERVE
		p.word("ROWS")
	}
	if p.word("AS") || p.peek().is("SELECT") {
		// CREATE TABLE … AS query: its columns are the query's outputs
		r := &resolver{st: st}
		r.statement(p.dataStatement(), nil, true)
		def.Columns, def.Like = outputColumns(st, nil)
		return
	}
	if p.word("LIKE") {
		p.likeTable(def)
		return
	}
	p.expect("(")
	for p.err == nil && !p.peek().punct(")") {
		if c, ok := p.tableConstraint(); ok {
			def.Constraints = append(def.Constraints, c)
		} else if p.err == nil {
			if p.word("LIKE") {
				p.likeTable(def)
				if !p.punct(",") {
					break
				}
				continue
			}
			col, cons := p.columnDef()
			def.Columns = append(def.Columns, col)
			def.Constraints = append(def.Constraints, cons...)
		}
		if !p.punct(",") {
			break
		}
	}
	p.expect(")")
	for _, n := range p.indexed {
		if !slices.ContainsFunc(def.Columns, func(c ColumnDef) bool { return strings.EqualFold(c.Name, n) }) {
			st.Gap = "a line of " + def.Name.Name + " is an index of " + n + ", no column of it, or a column whose type takes that word"
		}
	}
	// table options (INHERITS, PARTITION BY, WITH, ENGINE=…, WITHOUT ROWID, STRICT): not facts of the schema here
	for p.err == nil && !p.eof() {
		p.skipBalanced()
	}
}

// likeTable reads LIKE source [INCLUDING … | EXCLUDING …]: the table takes the source's columns (and, with
// INCLUDING DEFAULTS / CONSTRAINTS / ALL, more of its definition: held as its columns here).
func (p *parser) likeTable(def *TableDef) {
	src, ok := p.qualName()
	if !ok {
		p.fail("expected the table copied")
		return
	}
	def.Like = append(def.Like, src)
	for p.peek().is("INCLUDING") || p.peek().is("EXCLUDING") {
		p.i += 2
	}
}

// tableConstraint reads a table constraint when one is next: [CONSTRAINT name] PRIMARY KEY (…) | UNIQUE (…) |
// FOREIGN KEY (…) REFERENCES … | CHECK (…) | EXCLUDE …; and MySQL's KEY / INDEX (…) lines (no constraint: indexLine).
func (p *parser) tableConstraint() (Constraint, bool) {
	var c Constraint
	start := p.i
	if p.indexLine() {
		// a plain index, or an exclusion constraint (rows may not overlap): held as no constraint here
		for !p.eof() && !p.peek().punct(",") && !p.peek().punct(")") {
			p.skipBalanced()
		}
		return Constraint{}, true
	}
	if p.word("CONSTRAINT") {
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a constraint name")
			return c, false
		}
		c.Name = n
	}
	switch {
	case p.words("PRIMARY", "KEY"):
		c.Kind = ConstraintPrimaryKey
		c.Columns = p.nameList()
	case p.word("UNIQUE"):
		c.Kind = ConstraintUnique
		p.word("KEY")
		p.word("INDEX")
		if !p.peek().punct("(") {
			p.anyName()
		}
		c.Columns = p.nameList()
	case p.words("FOREIGN", "KEY"):
		c.Kind = ConstraintForeignKey
		if !p.peek().punct("(") {
			p.anyName()
		}
		c.Columns = p.nameList()
		p.references(&c)
	case p.word("CHECK"):
		p.check(&c)
	case c.Name != "" && p.word("EXCLUDE"):
		for !p.eof() && !p.peek().punct(",") && !p.peek().punct(")") {
			p.skipBalanced()
		}
		return Constraint{}, true
	default:
		if c.Name != "" {
			p.fail("expected a constraint after CONSTRAINT %s", c.Name)
		}
		p.i = start
		return c, false
	}
	p.constraintTail(&c)
	c.Line = p.lineAt(start)
	return c, true
}

// check reads (condition) after CHECK.
func (p *parser) check(c *Constraint) {
	c.Kind = ConstraintCheck
	p.expect("(")
	from := p.i
	e := p.expr()
	to := p.i
	p.expect(")")
	if p.err != nil {
		return
	}
	c.Condition = p.between(from, to)
	c.Columns, c.Allowed = checkAllowed(e)
	c.Checks = checksOf(e)
}

// between is the source from token a up to token b, which isn't of it, on one line.
func (p *parser) between(a, b int) string {
	if a >= b || b > len(p.t) {
		return ""
	}
	return strings.Join(strings.Fields(p.src[p.t[a].start:p.t[b-1].end]), " ")
}

// lineAt is on which line of the statement token i stands, the first being 0.
func (p *parser) lineAt(i int) int {
	if i >= len(p.t) || len(p.t) == 0 {
		return 0
	}
	return strings.Count(p.src[p.t[0].start:p.t[i].start], "\n")
}

// indexLine reports whether the line next is an index or an exclusion constraint, not a column named by the word it
// starts with, which PostgreSQL and SQLite leave a plain name: KEY | INDEX | {FULLTEXT | SPATIAL} [KEY | INDEX], then
// [IF NOT EXISTS] [name] [USING method] and a bracket of columns or expressions; EXCLUDE [USING method] and one. A
// bracket holding a constant is a column's type (VARCHAR(20), ENUM('a')), as is one of bare words with a column's
// constraint after it. Bare words alone are an index's columns: they are kept in p.indexed, for the table to hold.
func (p *parser) indexLine() bool {
	k := 1
	switch t := p.peek(); {
	case t.is("FULLTEXT") || t.is("SPATIAL"):
		if p.peekAt(k).is("KEY") || p.peekAt(k).is("INDEX") {
			k++
		}
	case !t.is("KEY") && !t.is("INDEX") && !t.is("EXCLUDE"):
		return false
	}
	if p.peekAt(k).is("IF") && p.peekAt(k+1).is("NOT") && p.peekAt(k+2).is("EXISTS") {
		k += 3
	}
	if t := p.peekAt(k); !p.peek().is("EXCLUDE") && (t.kind == tokWord || t.kind == tokIdent) && !t.is("USING") {
		k++
	}
	if p.peekAt(k).is("USING") {
		k += 2
	}
	if !p.peekAt(k).punct("(") {
		return false
	}
	var bare []string
	expr := false
	for depth := 0; ; {
		t := p.peekAt(k)
		switch {
		case t.punct("("):
			depth++
		case t.punct(")"):
			depth--
		case t.kind == tokEOF:
			return true // no end: the statement's reading says so
		}
		k++
		if depth == 0 {
			break
		}
		if depth != 1 || !t.punct("(") && !t.punct(",") {
			continue
		}
		switch e, after := p.peekAt(k), p.peekAt(k+1); {
		case e.punct("("):
			expr = true
		case e.kind != tokWord && e.kind != tokIdent:
			return false
		case after.punct(",") || after.punct(")"):
			bare = append(bare, identText(e))
		default:
			expr = true // an order, a prefix length, a function's call
		}
	}
	if t := p.peekAt(k); !expr && (t.is("NOT") || t.is("NULL") || t.is("DEFAULT") || t.is("PRIMARY") || t.is("UNIQUE") ||
		t.is("REFERENCES") || t.is("CHECK") || t.is("CONSTRAINT") || t.is("GENERATED") || t.is("COLLATE") || t.punct("[")) {
		return false
	}
	p.indexed = append(p.indexed, bare...)
	return true
}

// constraintTail reads DEFERRABLE, INITIALLY …, NOT VALID and index parameters after a constraint.
func (p *parser) constraintTail(c *Constraint) {
	for p.err == nil {
		switch {
		case p.word("DEFERRABLE"):
			c.Deferrable = true
		case p.words("NOT", "VALID"):
			c.NotValid = true
		case p.words("NOT", "DEFERRABLE"), p.words("NO", "INHERIT"):
		case p.word("INITIALLY"):
			p.next()
		case p.peek().is("USING") && p.peekAt(1).is("INDEX"):
			p.i += 2
			if p.word("TABLESPACE") {
				p.next()
			}
		case p.word("INCLUDE"):
			p.nameList()
		case p.peek().is("WITH") && p.peekAt(1).punct("("):
			p.next()
			p.skipBalanced()
		case p.peek().is("ON") && p.peekAt(1).is("CONFLICT"):
			p.i += 2
			p.next()
		default:
			return
		}
	}
}

// references reads REFERENCES table [(cols)] [MATCH …] [ON DELETE action] [ON UPDATE action].
func (p *parser) references(c *Constraint) {
	p.expectWord("REFERENCES")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a referenced table")
		return
	}
	c.Kind = ConstraintForeignKey
	c.RefTable = n
	if p.peek().punct("(") {
		c.RefCols = p.nameList()
	}
	for p.err == nil {
		switch {
		case p.word("MATCH"):
			p.next()
		case p.words("ON", "DELETE"):
			c.OnDelete = p.action()
		case p.words("ON", "UPDATE"):
			c.OnUpdate = p.action()
		default:
			p.constraintTail(c)
			return
		}
	}
}

func (p *parser) action() Action {
	switch {
	case p.word("CASCADE"):
		return ActionCascade
	case p.word("RESTRICT"):
		return ActionRestrict
	case p.words("NO", "ACTION"):
		return ActionNoAction
	case p.words("SET", "NULL"):
		if p.peek().punct("(") {
			p.nameList()
		}
		return ActionSetNull
	case p.words("SET", "DEFAULT"):
		if p.peek().punct("(") {
			p.nameList()
		}
		return ActionSetDefault
	}
	p.fail("expected a referential action")
	return ActionNone
}

// checkAllowed reads the values a check allows a column, when it is "col IN (lits)", "col = lit OR col = lit …"
// (a cast on the column or the values allowed): the column and the values; none for any other check (its columns
// only).
func checkAllowed(e *node) (cols, allowed []string) {
	strip := func(n *node) *node {
		for n != nil && n.kind == nOther && n.op == "::" && len(n.args) == 1 {
			n = n.args[0]
		}
		return n
	}
	var col string
	var vals []string
	var walk func(n *node) bool
	walk = func(n *node) bool {
		n = strip(n)
		switch {
		case n == nil:
			return false
		case n.kind == nBinary && n.op == "OR":
			return walk(n.args[0]) && walk(n.args[1])
		case n.kind == nIn && n.op == "IN" && n.sub == nil:
			c := strip(n.args[0])
			if c.kind != nColumn || col != "" && c.name != col {
				return false
			}
			col = c.name
			for _, v := range n.args[1:] {
				v = strip(v)
				if v.kind == nOther && v.op == "ARRAY" {
					for _, x := range v.args {
						if x = strip(x); x.kind != nLiteral {
							return false
						}
						vals = append(vals, strip(x).text)
					}
					continue
				}
				if v.kind != nLiteral {
					return false
				}
				vals = append(vals, v.text)
			}
			return true
		case n.kind == nBinary && n.op == "=" && n.any:
			c := strip(n.args[0])
			arr := strip(n.args[1])
			if c.kind != nColumn || arr.kind != nOther || arr.op != "ARRAY" || col != "" && c.name != col {
				return false
			}
			col = c.name
			for _, x := range arr.args {
				if x = strip(x); x.kind != nLiteral {
					return false
				}
				vals = append(vals, x.text)
			}
			return true
		case n.kind == nBinary && n.op == "=":
			c, v := strip(n.args[0]), strip(n.args[1])
			if c.kind != nColumn || v.kind != nLiteral || col != "" && c.name != col {
				return false
			}
			col = c.name
			vals = append(vals, v.text)
			return true
		}
		return false
	}
	if walk(e) {
		return []string{col}, vals
	}
	return columnsOf(e), nil
}

// columnDef reads a column definition: name type [constraints…].
func (p *parser) columnDef() (ColumnDef, []Constraint) {
	var col ColumnDef
	var cons []Constraint
	n, ok := p.anyName()
	if !ok {
		p.fail("expected a column name")
		return col, nil
	}
	col.Name = n
	if !p.columnConstraintStart() {
		col.Type = p.typeName()
	}
	switch col.Type {
	case "serial", "bigserial", "smallserial", "serial4", "serial8", "serial2":
		col.Generated = true
	}
	for p.err == nil {
		var c Constraint
		if p.word("CONSTRAINT") {
			c.Name, _ = p.anyName()
		}
		switch {
		case p.words("NOT", "NULL"):
			col.NotNull = true
			p.conflictClause()
			continue
		case p.word("NULL"):
			continue
		case p.words("PRIMARY", "KEY"):
			c.Kind, c.Columns = ConstraintPrimaryKey, []string{n}
			col.NotNull = true
			if !p.word("ASC") {
				p.word("DESC")
			}
			p.conflictClause()
			if p.word("AUTOINCREMENT") {
				col.Generated = true
			}
		case p.word("UNIQUE"):
			c.Kind, c.Columns = ConstraintUnique, []string{n}
			p.word("KEY")
			p.conflictClause()
		case p.peek().is("REFERENCES"):
			c.Columns = []string{n}
			p.references(&c)
		case p.word("CHECK"):
			p.check(&c)
			if len(c.Columns) == 0 {
				c.Columns = []string{n}
			}
		case p.word("DEFAULT"):
			e := p.defaultExpr()
			col.Default = &e
			continue
		case p.word("GENERATED"):
			col.Generated = true
			for p.err == nil && !p.peek().punct(",") && !p.peek().punct(")") && !p.eof() &&
				!p.peek().is("NOT") && !p.peek().is("PRIMARY") && !p.peek().is("UNIQUE") && !p.peek().is("REFERENCES") {
				p.skipBalanced()
			}
			continue
		case p.word("AUTO_INCREMENT") || p.word("AUTOINCREMENT") || p.word("IDENTITY"):
			col.Generated = true
			if p.peek().punct("(") {
				p.skipBalanced()
			}
			continue
		case p.word("AS") && p.peek().punct("("):
			col.Generated = true
			p.skipBalanced()
			p.word("STORED")
			p.word("VIRTUAL")
			continue
		case p.word("COLLATE"):
			p.qualName()
			continue
		case p.word("COMMENT"):
			p.next()
			continue
		case p.words("ON", "UPDATE"):
			p.expr() // MySQL's ON UPDATE CURRENT_TIMESTAMP: the database writes it at each update
			continue
		case p.word("UNSIGNED") || p.word("SIGNED") || p.word("ZEROFILL") || p.word("BINARY"):
			continue
		case p.words("CHARACTER", "SET") || p.word("CHARSET"):
			p.next()
			continue
		case p.word("STORAGE") || p.word("COMPRESSION"):
			p.next()
			continue
		case p.word("DEFERRABLE"), p.words("NOT", "DEFERRABLE"):
			continue
		case p.word("INITIALLY"):
			p.next()
			continue
		default:
			if c.Name != "" {
				p.fail("expected a constraint after CONSTRAINT %s", c.Name)
			}
			return col, cons
		}
		c.Line = p.lineAt(p.i - 1)
		cons = append(cons, c)
	}
	return col, cons
}

// columnConstraintStart reports whether a column constraint starts here (SQLite allows a column with no type).
func (p *parser) columnConstraintStart() bool {
	t := p.peek()
	if t.punct(",") || t.punct(")") || t.kind == tokEOF {
		return true
	}
	switch t.upper {
	case "PRIMARY", "UNIQUE", "REFERENCES", "CHECK", "DEFAULT", "CONSTRAINT", "GENERATED":
		return t.kind == tokWord
	case "NOT":
		return p.peekAt(1).is("NULL")
	}
	return false
}

// conflictClause reads SQLite's ON CONFLICT resolution of a column constraint.
func (p *parser) conflictClause() {
	if p.peek().is("ON") && p.peekAt(1).is("CONFLICT") {
		p.i += 2
		p.next()
	}
}

// defaultExpr reads a DEFAULT value: a constant, a function, or a parenthesised expression.
func (p *parser) defaultExpr() Expr {
	r := &resolver{st: &Statement{}}
	n := p.binExpr()
	return r.expr(n, nil)
}

// alterTable reads ALTER TABLE [IF EXISTS] [ONLY] name action, …, after ALTER.
func (p *parser) alterTable(st *Statement) {
	st.Kind = KindAlterTable
	p.expectWord("TABLE")
	p.words("IF", "EXISTS")
	p.word("ONLY")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return
	}
	st.AlterTable = n
	for p.err == nil {
		a := p.alterAction()
		if p.err != nil {
			return
		}
		st.Alter = append(st.Alter, a)
		if !p.punct(",") {
			break
		}
	}
	if !p.eof() {
		p.fail("expected the end of ALTER TABLE")
	}
}

func (p *parser) alterAction() AlterAction {
	var a AlterAction
	switch {
	case p.word("ADD"):
		if c, ok := p.tableConstraint(); ok {
			a.Kind, a.Constraint = AlterAddConstraint, c
			return a
		}
		if p.err != nil {
			return a
		}
		p.word("COLUMN")
		a.IfExists = p.words("IF", "NOT", "EXISTS")
		a.Kind = AlterAddColumn
		a.Column, a.Extra = p.columnDef()
		return a
	case p.word("DROP"):
		switch {
		case p.word("CONSTRAINT"):
			a.Kind = AlterDropConstraint
			a.IfExists = p.words("IF", "EXISTS")
			a.Name, _ = p.anyName()
		case p.words("PRIMARY", "KEY"):
			a.Kind = AlterDropConstraint
			a.Name = "PRIMARY KEY"
		case p.dropsIndex() || p.words("FOREIGN", "KEY"):
			a.Kind = AlterDropConstraint
			a.Name, _ = p.anyName()
		default:
			p.word("COLUMN")
			a.Kind = AlterDropColumn
			a.IfExists = p.words("IF", "EXISTS")
			n, ok := p.anyName()
			if !ok {
				p.fail("expected a column name")
			}
			a.Column.Name = n
		}
		if !p.word("CASCADE") {
			p.word("RESTRICT")
		}
		return a
	case p.word("RENAME"):
		switch {
		case p.word("TO") || p.word("AS"):
			a.Kind = AlterRenameTable
			n, ok := p.qualName()
			if !ok {
				p.fail("expected a table name")
			}
			a.To = n.Name
		case p.word("CONSTRAINT"):
			a.Kind = AlterOther
			p.anyName()
			p.expectWord("TO")
			p.anyName()
		default:
			p.word("COLUMN")
			a.Kind = AlterRenameColumn
			n, ok := p.anyName()
			if !ok {
				p.fail("expected a column name")
			}
			a.Column.Name = n
			p.expectWord("TO")
			a.To, _ = p.anyName()
		}
		return a
	case p.word("MODIFY"):
		// MySQL: MODIFY [COLUMN] col type …
		p.word("COLUMN")
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a column name")
			return a
		}
		a.Kind = AlterColumnType
		a.Column = p.columnType(n)
		return a
	case p.word("CHANGE"):
		// MySQL: CHANGE [COLUMN] old new type …: a rename and a type
		p.word("COLUMN")
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a column name")
			return a
		}
		to, ok := p.anyName()
		if !ok {
			p.fail("expected the new column name")
			return a
		}
		a.Kind, a.To = AlterRenameColumn, to
		a.Column = p.columnType(n)
		return a
	case p.word("ALTER"):
		p.word("COLUMN")
		n, ok := p.anyName()
		if !ok {
			p.fail("expected a column name")
			return a
		}
		a.Column.Name = n
		switch {
		case p.words("SET", "DATA", "TYPE") || p.word("TYPE"):
			a.Kind = AlterColumnType
			a.Column.Type = p.typeName()
			if p.word("USING") {
				p.expr()
			}
		case p.words("SET", "DEFAULT"):
			a.Kind = AlterSetDefault
			e := p.defaultExpr()
			a.Column.Default = &e
		case p.words("DROP", "DEFAULT"):
			a.Kind = AlterDropDefault
		case p.words("SET", "NOT", "NULL"):
			a.Kind = AlterSetNotNull
		case p.words("DROP", "NOT", "NULL"):
			a.Kind = AlterDropNotNull
		default:
			// SET STATISTICS, SET STORAGE, ADD GENERATED …: no column fact changes
			a.Kind = AlterOther
			for !p.eof() && !p.peek().punct(",") {
				p.skipBalanced()
			}
		}
		return a
	}
	// OWNER TO, SET (…), ENABLE / DISABLE TRIGGER, ATTACH PARTITION, …: no column or constraint changes
	a.Kind = AlterOther
	for !p.eof() && !p.peek().punct(",") {
		p.skipBalanced()
	}
	return a
}

// dropsIndex reads MySQL's INDEX | KEY of DROP {INDEX | KEY} name; with no name after it the word is a column's own name.
func (p *parser) dropsIndex() bool {
	if t := p.peekAt(1); t.kind != tokIdent && t.kind != tokWord || t.is("CASCADE") || t.is("RESTRICT") {
		return false
	}
	return p.word("INDEX") || p.word("KEY")
}

// columnType reads a MySQL MODIFY / CHANGE column's type, NOT NULL and DEFAULT for the column named name; its other
// attributes change no fact held.
func (p *parser) columnType(name string) ColumnDef {
	col := ColumnDef{Name: name, Type: p.typeName()}
	for p.err == nil && !p.eof() && !p.peek().punct(",") {
		switch {
		case p.words("NOT", "NULL"):
			col.NotNull = true
		case p.word("DEFAULT"):
			e := p.defaultExpr()
			col.Default = &e
		default:
			p.skipBalanced()
		}
	}
	return col
}

// createIndex reads CREATE [UNIQUE] INDEX [CONCURRENTLY] [IF NOT EXISTS] [name] ON table [USING m] (cols) [WHERE].
func (p *parser) createIndex(st *Statement, unique bool) {
	st.Kind = KindCreateIndex
	p.expectWord("INDEX")
	p.word("CONCURRENTLY")
	st.IfExists = p.words("IF", "NOT", "EXISTS")
	ix := &IndexDef{Unique: unique}
	st.Index = ix
	if !p.peek().is("ON") {
		n, ok := p.qualName()
		if !ok {
			p.fail("expected an index name")
			return
		}
		ix.Name = n.Name
	}
	p.expectWord("ON")
	p.word("ONLY")
	t, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return
	}
	ix.Table = t
	if p.word("USING") {
		p.next()
	}
	p.expect("(")
	for p.err == nil {
		e := p.expr()
		if e.kind == nColumn {
			ix.Columns = append(ix.Columns, e.name)
		} else {
			ix.Columns = append(ix.Columns, "")
		}
		for !p.eof() && !p.peek().punct(",") && !p.peek().punct(")") {
			p.skipBalanced() // an operator class, ASC/DESC, NULLS …, COLLATE …
		}
		if !p.punct(",") {
			break
		}
	}
	p.expect(")")
	for p.err == nil && !p.eof() {
		if p.word("WHERE") {
			ix.Partial = true
			from := p.i
			p.expr()
			ix.Where = p.between(from, p.i)
			continue
		}
		p.skipBalanced() // INCLUDE (…), WITH (…), TABLESPACE x, NULLS NOT DISTINCT
	}
}

// createType reads CREATE TYPE name AS ENUM ('a', …); any other type defines no values a column holds.
func (p *parser) createType(st *Statement) {
	p.expectWord("TYPE")
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a type name")
		return
	}
	if !p.words("AS", "ENUM") {
		st.Kind = KindNoData
		for !p.eof() {
			p.skipBalanced()
		}
		return
	}
	st.Kind = KindCreateType
	e := &EnumDef{Name: n}
	p.expect("(")
	for p.err == nil && !p.peek().punct(")") {
		t := p.next()
		if t.kind != tokString {
			p.fail("expected an enum value")
			return
		}
		e.Values = append(e.Values, t.text)
		if !p.punct(",") {
			break
		}
	}
	p.expect(")")
	st.Enum = e
}

// createTrigger reads CREATE [OR REPLACE] [CONSTRAINT] TRIGGER [IF NOT EXISTS] name timing events ON table … .
func (p *parser) createTrigger(st *Statement) {
	st.Kind = KindCreateTrigger
	p.expectWord("TRIGGER")
	p.words("IF", "NOT", "EXISTS")
	tr := &Trigger{}
	st.Trigger = tr
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a trigger name")
		return
	}
	tr.Name = n.Name
	switch {
	case p.word("BEFORE"):
		tr.Timing = "BEFORE"
	case p.word("AFTER"):
		tr.Timing = "AFTER"
	case p.words("INSTEAD", "OF"):
		tr.Timing = "INSTEAD OF"
	}
	for p.err == nil {
		switch {
		case p.word("INSERT"):
			tr.Events = append(tr.Events, "INSERT")
		case p.word("DELETE"):
			tr.Events = append(tr.Events, "DELETE")
		case p.word("TRUNCATE"):
			tr.Events = append(tr.Events, "TRUNCATE")
		case p.word("UPDATE"):
			tr.Events = append(tr.Events, "UPDATE")
			if p.word("OF") {
				for p.err == nil {
					c, _ := p.anyName()
					tr.Columns = append(tr.Columns, c)
					if !p.punct(",") {
						break
					}
				}
			}
		default:
			p.fail("expected a trigger event")
			return
		}
		if !p.word("OR") {
			break
		}
	}
	p.expectWord("ON")
	t, ok := p.qualName()
	if !ok {
		p.fail("expected a table name")
		return
	}
	tr.Table = t
	for p.err == nil && !p.eof() {
		switch {
		case p.words("FOR", "EACH", "ROW") || p.words("FOR", "ROW"):
			tr.EachRow = true
		case p.words("EXECUTE", "FUNCTION") || p.words("EXECUTE", "PROCEDURE"):
			f, ok := p.qualName()
			if !ok {
				p.fail("expected a function name")
				return
			}
			tr.Function = f
			p.skipBalanced()
		case p.word("BEGIN"):
			// SQLite / MySQL: the trigger's body is its statements up to END
			body := p.t[p.i:]
			end := len(body)
			for k := len(body) - 1; k >= 0; k-- {
				if body[k].is("END") {
					end = k
					break
				}
			}
			tr.EachRow = true
			for _, part := range split(body[:end]) {
				tr.Body = append(tr.Body, readTokens(part, p.src))
			}
			p.i = len(p.t)
		case p.word("WHEN"):
			p.skipBalanced()
		default:
			p.skipBalanced() // FROM …, REFERENCING …, DEFERRABLE …
		}
	}
}

// createFunction reads CREATE [OR REPLACE] FUNCTION / PROCEDURE name (args) [RETURNS t] … AS body LANGUAGE l.
func (p *parser) createFunction(st *Statement) {
	st.Kind = KindCreateFunction
	p.next() // FUNCTION / PROCEDURE
	n, ok := p.qualName()
	if !ok {
		p.fail("expected a function name")
		return
	}
	fn := &Function{Name: n}
	st.Function = fn
	p.skipBalanced() // the parameters
	var body string
	haveBody := false
	for p.err == nil && !p.eof() {
		switch {
		case p.word("RETURNS"):
			if p.word("TRIGGER") {
				fn.Trigger = true
				continue
			}
			if p.word("TABLE") {
				p.skipBalanced()
				continue
			}
			p.word("SETOF")
			p.typeName()
		case p.word("LANGUAGE"):
			t := p.next()
			fn.Language = strings.ToLower(identText(t))
			if t.kind == tokString {
				fn.Language = strings.ToLower(t.text)
			}
		case p.word("AS"):
			t := p.next()
			if t.kind != tokString {
				p.fail("expected the function's body")
				return
			}
			body, haveBody = t.text, true
			if p.punct(",") {
				p.next() // a C function's link symbol
			}
		case p.word("BEGIN"):
			// a SQL-standard body: BEGIN ATOMIC … END
			p.word("ATOMIC")
			rest := p.t[p.i:]
			end := len(rest)
			for k := len(rest) - 1; k >= 0; k-- {
				if rest[k].is("END") {
					end = k
					break
				}
			}
			for _, part := range split(rest[:end]) {
				fn.Body = append(fn.Body, readTokens(part, p.src))
			}
			p.i = len(p.t)
			fn.Language = "sql"
		case p.word("RETURN"):
			fn.Language = "sql"
			p.expr()
		default:
			p.skipBalanced() // IMMUTABLE, STABLE, SECURITY DEFINER, SET x = y, COST n, …
		}
	}
	if !haveBody {
		return
	}
	switch fn.Language {
	case "sql":
		fn.Body = Read(body)
	case "plpgsql":
		fn.Body, fn.BodyGap = readProcedural(body)
	default:
		fn.BodyGap = "a body in language " + fn.Language + " is not read"
	}
}

// dropStatement reads DROP TABLE / VIEW / INDEX / TYPE / TRIGGER / FUNCTION / … after DROP.
func (p *parser) dropStatement(st *Statement) {
	p.word("MATERIALIZED")
	t := p.next()
	switch t.upper {
	case "TABLE":
		st.Kind = KindDropTable
	case "VIEW":
		st.Kind = KindDropView
	case "INDEX":
		st.Kind = KindDropIndex
		p.word("CONCURRENTLY")
	case "TYPE":
		st.Kind = KindDropType
	case "TRIGGER":
		st.Kind = KindDropTrigger
	case "FUNCTION", "PROCEDURE":
		st.Kind = KindDropFunction
	default:
		st.Kind = KindNoData
		for !p.eof() {
			p.skipBalanced()
		}
		return
	}
	st.IfExists = p.words("IF", "EXISTS")
	for p.err == nil {
		n, ok := p.qualName()
		if !ok {
			p.fail("expected a name")
			return
		}
		st.Dropped = append(st.Dropped, n)
		if p.peek().punct("(") {
			p.skipBalanced() // a function's argument types
		}
		if !p.punct(",") {
			break
		}
	}
	if st.Kind == KindDropTrigger && p.word("ON") {
		tn, _ := p.qualName()
		st.Dropped = append(st.Dropped, tn) // the trigger's table, after the trigger
	}
	switch {
	case p.word("CASCADE"):
		st.Cascade = true
	case p.word("RESTRICT"):
	}
}
