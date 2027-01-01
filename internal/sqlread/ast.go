package sqlread

// The parse tree of one statement, read first in whole (parse.go) and then resolved (resolve.go): a column's
// access is decided only when every source of its block is known, and a select list is written before its FROM.

// nodeKind is an expression node's kind.
type nodeKind uint8

const (
	nInvalid nodeKind = iota
	nColumn           // qual.name
	nStar             // * or qual.*
	nParam            // a placeholder
	nLiteral          // a constant
	nNull             // NULL
	nDefault          // DEFAULT
	nFunc             // a function call: text its name, args its arguments
	nBinary           // args[0] op args[1]
	nUnary            // op args[0]
	nIn               // args[0] [NOT] IN (args[1:]) or IN (sub)
	nSub              // a sub-query (sub)
	nExists           // EXISTS (sub)
	nList             // a parenthesised list or row: args
	nOther            // computed from args (CASE, BETWEEN, IS, a cast's operand, ARRAY[…])
)

// node is an expression.
type node struct {
	kind  nodeKind
	op    string // nBinary, nUnary: the operator (upper-cased word operators: "AND", "LIKE", "IS"); nIn: "IN" / "NOT IN"
	qual  string // nColumn, nStar: the qualifier ("" none)
	name  string // nColumn: the column; nParam: the placeholder's name ("" for a numbered one)
	param int    // nParam: its number (1-based)
	text  string // nLiteral: the text; IS [NOT] NULL: "NULL" or "NOT NULL"; nFunc: the function's name (lower-cased, qualified as written)
	args  []*node
	sub   *stmtAST // nSub, nExists, nIn over a sub-query
	// any: an = ANY(x) / IN-like comparison of nBinary
	any bool
}

// selItem is one item of a select list.
type selItem struct {
	expr  *node
	alias string
}

// fromKind is a FROM item's kind.
type fromKind uint8

const (
	fromTable fromKind = iota + 1
	fromSub
	fromFunc
	fromJoin
	fromValues
)

// fromItem is one FROM item.
type fromItem struct {
	kind        fromKind
	table       Name
	alias       string
	cols        []string // column aliases written after the alias
	sub         *stmtAST
	fn          *node
	left, right *fromItem
	on          *node
	using       []string
	lateral     bool
}

// cte is one common table expression of a WITH.
type cte struct {
	name string
	cols []string
	stmt *stmtAST
}

// selectAST is a query block: a SELECT, or a VALUES list, with its set operations.
type selectAST struct {
	items      []selItem
	distinctOn []*node
	from       []*fromItem
	where      *node
	groupBy    []*node
	having     *node
	orderBy    []*node
	limit      []*node
	lock       Lock
	lockOf     []string
	values     [][]*node
	union      []*stmtAST // the other operands of UNION / INTERSECT / EXCEPT
	into       bool       // SELECT … INTO: makes a table (not read)
}

// setItem is one assignment of an UPDATE's SET (or an ON CONFLICT DO UPDATE / ON DUPLICATE KEY UPDATE).
type setItem struct {
	cols   []string
	values []*node // one per column; a (c1, c2) = (sub-query) has one nSub value for all
	sub    *node
}

// stmtAST is a data statement's tree.
type stmtAST struct {
	kind          Kind
	with          []cte
	sel           *selectAST
	target        Name
	alias         string
	cols          []string    // INSERT's column list
	rows          [][]*node   // INSERT … VALUES rows
	query         *stmtAST    // INSERT … SELECT
	defVals       bool        // INSERT … DEFAULT VALUES
	set           []setItem   // UPDATE's SET; an upsert's DO UPDATE SET
	from          []*fromItem // UPDATE … FROM, DELETE … USING
	where         *node
	conflictCols  []string
	conflictWhere *node
	doNothing     bool
	upsert        []setItem
	upsertWhere   *node
	returning     []selItem
}
