package sqlread

// Resolution: a parsed data statement's tree becomes its accesses. Each block's sources (its FROM items, a write's
// target) are a scope; a column is the access its qualifier names, or the one source of its scope, or — with several
// sources and no qualifier — Unattributed with the candidates, decided against the schema by the caller. A
// correlated column (a qualifier no source of its block names) is looked up in the enclosing blocks.

// source is one source of a scope.
type source struct {
	alias  string
	name   Name
	access int      // its access; -1 for a common table expression, a sub-query, a function or a VALUES list
	cols   []string // a sub-query's, CTE's or function's output names, when known
}

type scope struct {
	sources []source
	parent  *scope
}

// resolver accumulates a statement's accesses.
type resolver struct {
	st   *Statement
	excl map[string]Expr   // within an upsert's values: what the insert gives each column (EXCLUDED.c, VALUES(c))
	ctes []map[string]bool // the common table expressions visible, innermost last
}

func (r *resolver) isCTE(n Name) bool {
	if n.Schema != "" {
		return false
	}
	for i := len(r.ctes) - 1; i >= 0; i-- {
		if r.ctes[i][n.Name] {
			return true
		}
	}
	return false
}

// addAccess appends an access and returns its index.
func (r *resolver) addAccess(a Access) int {
	r.st.Accesses = append(r.st.Accesses, a)
	return len(r.st.Accesses) - 1
}

// use records a column use: attributed to its access, or Unattributed.
func (r *resolver) use(sc *scope, qual, col string, role Role, pos int, value Expr, op string) {
	if col == "" {
		return
	}
	if qual != "" {
		for s := sc; s != nil; s = s.parent {
			for _, src := range s.sources {
				if src.alias == qual || src.alias == "" && src.name.Name == qual {
					if src.access >= 0 {
						r.addUse(src.access, ColumnUse{Column: col, Role: role, Pos: pos, Value: value, Op: op})
					}
					return
				}
			}
		}
		return // a qualifier naming nothing in scope (a NEW/OLD row of a trigger body, EXCLUDED handled by the caller)
	}
	for s := sc; s != nil; s = s.parent {
		if len(s.sources) == 0 {
			continue
		}
		var cands []int
		derived := false
		for _, src := range s.sources {
			if src.access >= 0 {
				cands = append(cands, src.access)
				continue
			}
			for _, c := range src.cols {
				if c == col {
					return // a derived source's output: its own body recorded what it reads
				}
			}
			if src.cols == nil {
				derived = true
			}
		}
		switch {
		case len(cands) == 1 && !derived:
			r.addUse(cands[0], ColumnUse{Column: col, Role: role, Pos: pos, Value: value, Op: op})
		case len(cands) > 0:
			r.st.Unattributed = append(r.st.Unattributed, Unattributed{Column: col, Role: role, Pos: pos, Value: value,
				Op: op, Candidates: cands})
		}
		return
	}
}

func (r *resolver) addUse(access int, u ColumnUse) {
	a := &r.st.Accesses[access]
	for _, x := range a.Columns {
		if x.Column == u.Column && x.Role == u.Role && x.Pos == u.Pos && x.Op == u.Op && exprEqual(x.Value, u.Value) {
			return
		}
	}
	a.Columns = append(a.Columns, u)
}

func exprEqual(a, b Expr) bool {
	if a.Kind != b.Kind || a.Param != b.Param || a.Name != b.Name || a.Text != b.Text || a.Table != b.Table ||
		a.Qual != b.Qual || len(a.Args) != len(b.Args) || len(a.Values) != len(b.Values) {
		return false
	}
	for i := range a.Args {
		if !exprEqual(a.Args[i], b.Args[i]) {
			return false
		}
	}
	for i := range a.Values {
		if !exprEqual(a.Values[i], b.Values[i]) {
			return false
		}
	}
	return true
}

// statement resolves a data statement in the enclosing scope outer and returns its outputs' names (nil when not
// known) — what a CTE or sub-query source offers its block.
func (r *resolver) statement(s *stmtAST, outer *scope, top bool) []string {
	if s == nil {
		return nil
	}
	pushed := false
	if len(s.with) > 0 {
		m := map[string]bool{}
		r.ctes = append(r.ctes, m)
		pushed = true
		for _, c := range s.with {
			r.statement(c.stmt, outer, false)
			m[c.name] = true
		}
	}
	defer func() {
		if pushed {
			r.ctes = r.ctes[:len(r.ctes)-1]
		}
	}()
	switch s.kind {
	case KindSelect:
		return r.query(s.sel, outer, top)
	case KindInsert:
		r.insert(s, outer, top)
	case KindUpdate:
		r.update(s, outer, top)
	case KindDelete:
		r.deleteStmt(s, outer, top)
	}
	if len(s.returning) == 0 {
		return nil
	}
	var names []string
	for _, it := range s.returning {
		names = append(names, outName(it))
	}
	return names
}

func outName(it selItem) string {
	if it.alias != "" {
		return it.alias
	}
	if it.expr != nil && it.expr.kind == nColumn {
		return it.expr.name
	}
	return ""
}

// query resolves a query block and its set operations; the first block's items are the query's outputs.
func (r *resolver) query(b *selectAST, outer *scope, top bool) []string {
	if b == nil {
		return nil
	}
	names := r.block(b, outer, top)
	for _, u := range b.union {
		r.statement(u, outer, false)
	}
	return names
}

// block resolves one select block.
func (r *resolver) block(b *selectAST, outer *scope, top bool) []string {
	sc := &scope{parent: outer}
	if b.values != nil {
		for _, row := range b.values {
			for i, v := range row {
				e := r.expr(v, sc)
				if top {
					r.st.Outputs = append(r.st.Outputs, Output{Pos: i, Expr: e})
				}
			}
		}
		return nil
	}
	for _, f := range b.from {
		r.fromItem(f, sc, b)
	}
	var names []string
	known := true
	pos := 0
	for _, it := range b.items {
		if it.expr == nil {
			continue
		}
		if it.expr.kind == nStar {
			r.star(sc, it.expr.qual, pos, top)
			known = false
			pos++
			continue
		}
		e := r.selected(it.expr, sc, pos)
		if top {
			r.st.Outputs = append(r.st.Outputs, Output{Pos: pos, Expr: e, Name: outName(it)})
		}
		names = append(names, outName(it))
		pos++
	}
	for _, d := range b.distinctOn {
		r.walk(d, sc, RoleOrder)
	}
	r.where(b.where, sc)
	for _, g := range b.groupBy {
		r.walk(g, sc, RoleOrder)
	}
	r.walk(b.having, sc, RoleFilter)
	for _, o := range b.orderBy {
		r.walk(o, sc, RoleOrder)
	}
	for _, l := range b.limit {
		r.walk(l, sc, RoleRead)
	}
	if !known {
		return nil
	}
	return names
}

// star records a * or q.* of a select list: every column of the sources it names.
func (r *resolver) star(sc *scope, qual string, pos int, top bool) {
	table := -1
	o := Output{Pos: pos, Star: true}
	for _, src := range sc.sources {
		if qual != "" && src.alias != qual && (src.alias != "" || src.name.Name != qual) {
			continue
		}
		if src.access < 0 {
			o.Derived = true
			continue
		}
		r.addUse(src.access, ColumnUse{Column: "*", Role: RoleSelected, Pos: pos})
		o.Sources = append(o.Sources, src.access)
		if qual != "" || len(sc.sources) == 1 {
			table = src.access
		}
	}
	if top {
		o.Expr = Expr{Kind: ExprColumn, Table: table, Name: "*", Qual: qual}
		r.st.Outputs = append(r.st.Outputs, o)
	}
}

// fromItem adds a FROM item's sources to sc.
func (r *resolver) fromItem(f *fromItem, sc *scope, b *selectAST) {
	if f == nil {
		return
	}
	switch f.kind {
	case fromTable:
		if r.isCTE(f.table) {
			sc.sources = append(sc.sources, source{alias: f.alias, name: f.table, access: -1})
			return
		}
		a := Access{Table: f.table, Alias: f.alias, Mode: ModeRead}
		if b != nil && b.lock != LockNone {
			lock := len(b.lockOf) == 0
			for _, n := range b.lockOf {
				if n == f.alias || n == f.table.Name {
					lock = true
				}
			}
			if lock {
				a.Lock = b.lock
			}
		}
		sc.sources = append(sc.sources, source{alias: f.alias, name: f.table, access: r.addAccess(a)})
	case fromSub:
		parent := sc.parent
		if f.lateral {
			parent = sc
		}
		cols := r.statement(f.sub, parent, false)
		if f.cols != nil {
			cols = f.cols
		}
		sc.sources = append(sc.sources, source{alias: f.alias, access: -1, cols: nonNil(cols)})
	case fromFunc:
		r.walk(f.fn, sc, RoleRead)
		cols := f.cols
		if cols == nil && f.alias != "" {
			cols = []string{f.alias}
		}
		sc.sources = append(sc.sources, source{alias: f.alias, name: Name{Name: f.fn.text}, access: -1, cols: nonNil(cols)})
	case fromJoin:
		r.fromItem(f.left, sc, b)
		r.fromItem(f.right, sc, b)
		r.where(f.on, sc)
		for _, c := range f.using {
			r.use(sc, "", c, RoleFilter, 0, Expr{}, "")
		}
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// where resolves a condition. Its top-level AND terms comparing a column for equality with a value computed from
// no column of the same block (a placeholder, a constant, an outer column) are keys of the column's access; every
// other use is a filter.
func (r *resolver) where(n *node, sc *scope) {
	if n == nil {
		return
	}
	for _, t := range conjuncts(n) {
		if !r.key(t, sc) {
			r.walk(t, sc, RoleFilter)
		}
	}
}

func conjuncts(n *node) []*node {
	if n.kind == nBinary && n.op == "AND" {
		return append(conjuncts(n.args[0]), conjuncts(n.args[1])...)
	}
	return []*node{n}
}

// key records t as a key when it is "col = value", "value = col", "col IN (…)" or "col = ANY(value)".
func (r *resolver) key(t *node, sc *scope) bool {
	var col, val *node
	op := ""
	switch {
	case t.kind == nBinary && (t.op == "=" || t.op == "==") && t.args[0].kind == nColumn && !r.local(t.args[1], sc):
		col, val, op = t.args[0], t.args[1], "="
		if t.any {
			op = "IN"
		}
	case t.kind == nBinary && (t.op == "=" || t.op == "==") && !t.any && t.args[1].kind == nColumn && !r.local(t.args[0], sc):
		col, val, op = t.args[1], t.args[0], "="
	case t.kind == nIn && t.op == "IN" && t.args[0].kind == nColumn:
		col, op = t.args[0], "IN"
		if t.sub != nil {
			r.statement(t.sub, sc, false)
			val = &node{kind: nSub}
		} else {
			if len(t.args) == 2 {
				val = t.args[1]
			} else {
				val = &node{kind: nList, args: t.args[1:]}
			}
			if r.local(val, sc) {
				return false
			}
		}
	default:
		return false
	}
	e := r.expr(val, sc)
	if op == "IN" && val.kind == nList {
		e = Expr{Kind: ExprComputed, Values: e.Args}
	}
	r.use(sc, col.qual, col.name, RoleKey, 0, e, op)
	return true
}

// local reports whether n reads a column of block sc itself (a join condition between its sources is no key).
func (r *resolver) local(n *node, sc *scope) bool {
	if n == nil {
		return false
	}
	switch n.kind {
	case nColumn:
		if n.qual == "" {
			return true
		}
		for _, src := range sc.sources {
			if src.alias == n.qual || src.alias == "" && src.name.Name == n.qual {
				return true
			}
		}
		return false
	case nSub, nExists:
		return false
	}
	for _, a := range n.args {
		if r.local(a, sc) {
			return true
		}
	}
	return false
}

// selected records a select-list item: a column as selected at pos; any other expression's columns as read.
func (r *resolver) selected(n *node, sc *scope, pos int) Expr {
	if n.kind == nColumn {
		r.use(sc, n.qual, n.name, RoleSelected, pos, Expr{}, "")
		return r.expr(n, sc)
	}
	r.walk(n, sc, RoleRead)
	return r.expr(n, sc)
}

// walk records every column n reads with role, and resolves its sub-queries.
func (r *resolver) walk(n *node, sc *scope, role Role) {
	if n == nil {
		return
	}
	switch n.kind {
	case nColumn:
		r.use(sc, n.qual, n.name, role, 0, Expr{}, "")
		return
	case nSub, nExists:
		r.statement(n.sub, sc, false)
		return
	case nIn:
		if n.sub != nil {
			r.statement(n.sub, sc, false)
		}
	}
	for _, a := range n.args {
		r.walk(a, sc, role)
	}
}

// expr is n as an Expr, its columns attributed in sc (without recording uses: the caller walks what it reads).
func (r *resolver) expr(n *node, sc *scope) Expr {
	if n == nil {
		return Expr{}
	}
	switch n.kind {
	case nParam:
		return Expr{Kind: ExprParam, Param: n.param, Name: n.name}
	case nLiteral:
		return Expr{Kind: ExprLiteral, Text: n.text}
	case nNull:
		return Expr{Kind: ExprNull}
	case nDefault:
		return Expr{Kind: ExprDefault}
	case nColumn:
		if r.excl != nil && n.qual == "excluded" {
			if v, ok := r.excl[n.name]; ok {
				return v
			}
			return Expr{Kind: ExprComputed}
		}
		return Expr{Kind: ExprColumn, Name: n.name, Qual: n.qual, Table: r.attribute(sc, n.qual)}
	case nFunc:
		if r.excl != nil && n.text == "values" && len(n.args) == 1 && n.args[0].kind == nColumn {
			if v, ok := r.excl[n.args[0].name]; ok {
				return v
			}
		}
		e := Expr{Kind: ExprFunc, Text: n.text}
		for _, a := range n.args {
			e.Args = append(e.Args, r.expr(a, sc))
		}
		return e
	case nOther:
		if n.op == "::" && len(n.args) == 1 {
			return r.expr(n.args[0], sc) // a cast writes its operand's value
		}
	case nSub, nExists:
		return Expr{Kind: ExprComputed}
	}
	e := Expr{Kind: ExprComputed}
	for _, a := range n.args {
		e.Args = append(e.Args, r.expr(a, sc))
	}
	return e
}

// attribute is the access a qualified (or sole-source) column belongs to, -1 when not decided.
func (r *resolver) attribute(sc *scope, qual string) int {
	for s := sc; s != nil; s = s.parent {
		if qual == "" {
			if len(s.sources) == 0 {
				continue
			}
			if len(s.sources) == 1 {
				return s.sources[0].access
			}
			return -1
		}
		for _, src := range s.sources {
			if src.alias == qual || src.alias == "" && src.name.Name == qual {
				return src.access
			}
		}
	}
	return -1
}

// insert resolves an INSERT.
func (r *resolver) insert(s *stmtAST, outer *scope, top bool) {
	t := r.addAccess(Access{Table: s.target, Alias: s.alias, Mode: ModeInsert})
	sc := &scope{parent: outer}
	values := map[string]Expr{}
	written := func(i int, v Expr) {
		if i < len(s.cols) {
			r.addUse(t, ColumnUse{Column: s.cols[i], Role: RoleWritten, Pos: i, Value: v})
			values[s.cols[i]] = v
		} else {
			r.addUse(t, ColumnUse{Role: RoleWritten, Pos: i, Value: v}) // by position: the schema's column order
		}
	}
	for _, row := range s.rows {
		for i, v := range row {
			r.walk(v, sc, RoleRead)
			written(i, r.expr(v, sc))
		}
	}
	if s.query != nil {
		mark := len(r.st.Outputs)
		r.statement(s.query, outer, true) // its outputs are the values written, by position
		for _, o := range r.st.Outputs[mark:] {
			written(o.Pos, o.Expr)
		}
		r.st.Outputs = r.st.Outputs[:mark]
	}
	a := &r.st.Accesses[t]
	a.DoNothing = s.doNothing
	tsc := &scope{sources: []source{{alias: s.alias, name: s.target, access: t}}, parent: outer}
	for _, c := range s.conflictCols {
		r.addUse(t, ColumnUse{Column: c, Role: RoleKey, Op: "conflict", Value: values[c]})
	}
	r.walk(s.conflictWhere, tsc, RoleFilter)
	for _, it := range s.upsert {
		for i, c := range it.cols {
			var v Expr
			if i < len(it.values) {
				v = r.excluded(it.values[i], tsc, values)
				r.walk(it.values[i], tsc, RoleRead)
			}
			r.st.Accesses[t].Upsert = append(r.st.Accesses[t].Upsert, ColumnUse{Column: c, Role: RoleWritten, Value: v})
		}
	}
	r.walk(s.upsertWhere, tsc, RoleFilter)
	r.returning(s, tsc, top)
}

// excluded is an upsert's value with EXCLUDED.c (MySQL: VALUES(c)) replaced, at any depth, by the value the
// insert gives c.
func (r *resolver) excluded(n *node, sc *scope, values map[string]Expr) Expr {
	r.excl = values
	defer func() { r.excl = nil }()
	return r.expr(n, sc)
}

func (r *resolver) returning(s *stmtAST, sc *scope, top bool) {
	pos := 0
	for _, it := range s.returning {
		if it.expr.kind == nStar {
			r.star(sc, it.expr.qual, pos, top)
			pos++
			continue
		}
		e := r.selected(it.expr, sc, pos)
		if top {
			r.st.Outputs = append(r.st.Outputs, Output{Pos: pos, Expr: e, Name: outName(it)})
		}
		pos++
	}
}

// update resolves an UPDATE.
func (r *resolver) update(s *stmtAST, outer *scope, top bool) {
	t := r.addAccess(Access{Table: s.target, Alias: s.alias, Mode: ModeUpdate, Every: s.where == nil})
	sc := &scope{sources: []source{{alias: s.alias, name: s.target, access: t}}, parent: outer}
	for _, f := range s.from {
		r.fromItem(f, sc, nil)
	}
	r.setList(s.set, t, sc)
	r.where(s.where, sc)
	r.returning(s, sc, top)
}

func (r *resolver) setList(items []setItem, t int, sc *scope) {
	for _, it := range items {
		if it.sub != nil {
			r.walk(it.sub, sc, RoleRead)
			for _, c := range it.cols {
				r.addUse(t, ColumnUse{Column: c, Role: RoleWritten, Value: Expr{Kind: ExprComputed}})
			}
			continue
		}
		for i, c := range it.cols {
			var v Expr
			if i < len(it.values) {
				r.walk(it.values[i], sc, RoleRead)
				v = r.expr(it.values[i], sc)
			}
			r.addUse(t, ColumnUse{Column: c, Role: RoleWritten, Value: v})
		}
	}
}

// deleteStmt resolves a DELETE.
func (r *resolver) deleteStmt(s *stmtAST, outer *scope, top bool) {
	t := r.addAccess(Access{Table: s.target, Alias: s.alias, Mode: ModeDelete, Every: s.where == nil})
	sc := &scope{sources: []source{{alias: s.alias, name: s.target, access: t}}, parent: outer}
	for _, f := range s.from {
		r.fromItem(f, sc, nil)
	}
	r.where(s.where, sc)
	r.returning(s, sc, top)
}
