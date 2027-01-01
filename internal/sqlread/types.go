package sqlread

import (
	"strconv"
	"strings"
)

// Kind is what a statement does.
type Kind uint8

// Statement kinds.
const (
	KindInvalid Kind = iota // zero value; never returned
	KindSelect              // a query (SELECT, VALUES, TABLE, a WITH whose main statement is one)
	KindInsert              // INSERT, REPLACE (an ON CONFLICT … DO UPDATE also updates: Access rows say so)
	KindUpdate
	KindDelete
	KindMerge          // MERGE: reads and writes stated per action; read as a Gap until a consumer needs it
	KindCreateTable    // CREATE TABLE
	KindCreateView     // CREATE [MATERIALIZED] VIEW: a collection whose rows are its query's
	KindAlterTable     // ALTER TABLE
	KindDropTable      // DROP TABLE
	KindDropView       // DROP [MATERIALIZED] VIEW
	KindCreateIndex    // CREATE INDEX (a UNIQUE one is a unique constraint)
	KindDropIndex      // DROP INDEX
	KindCreateType     // CREATE TYPE … AS ENUM: the values a column of the type may hold
	KindDropType       // DROP TYPE
	KindCreateTrigger  // CREATE TRIGGER: a function the database runs at a table's writes
	KindDropTrigger    // DROP TRIGGER
	KindCreateFunction // CREATE FUNCTION / PROCEDURE: a body the database runs
	KindDropFunction   // DROP FUNCTION / PROCEDURE
	KindTruncate       // TRUNCATE: deletes every row
	KindBegin          // BEGIN, START TRANSACTION
	KindCommit         // COMMIT, END
	KindRollback       // ROLLBACK (to a savepoint: RollbackTo)
	KindSavepoint      // SAVEPOINT
	KindRelease        // RELEASE SAVEPOINT
	KindSet            // SET, a session setting (SET TRANSACTION ISOLATION LEVEL: Isolation)
	KindLock           // LOCK TABLE: a table lock
	KindNoData         // a statement that reads and writes no collection (COMMENT ON, GRANT, CREATE EXTENSION, ANALYZE, a DO block…)
	KindGap            // a statement this reader does not read: Gap says why
)

// Mode is how an access touches a collection.
type Mode uint8

// Access modes.
const (
	ModeInvalid Mode = iota // zero value; never returned
	ModeRead
	ModeInsert
	ModeUpdate
	ModeDelete
)

// Role is what a column is to the statement using it.
type Role uint8

// Column roles.
const (
	RoleInvalid  Role = iota // zero value; never returned
	RoleSelected             // a value the statement returns (its output list, a RETURNING list): Pos is its output position
	RoleKey                  // a WHERE (or ON CONFLICT target) column compared for equality with a value: the row it selects
	RoleFilter               // read by a condition (WHERE, JOIN ON, HAVING) other than an equality key
	RoleOrder                // read by ORDER BY, GROUP BY, DISTINCT ON
	RoleWritten              // a column an INSERT or UPDATE writes: Value is what it writes
	RoleRead                 // read to compute something else (a value written, a function argument)
)

// Lock is the row lock a query takes.
type Lock uint8

// Row locks.
const (
	LockNone        Lock = iota
	LockUpdate           // FOR UPDATE
	LockNoKeyUpdate      // FOR NO KEY UPDATE
	LockShare            // FOR SHARE
	LockKeyShare         // FOR KEY SHARE
)

// ExprKind is what a value expression is, as far as the persisted-data facts need it.
type ExprKind uint8

// Expression kinds.
const (
	ExprInvalid  ExprKind = iota // zero value; never returned
	ExprParam                    // a placeholder: Param is its number ($n, ?n), or its order among the ? and named ones
	ExprLiteral                  // a constant: Text its text
	ExprNull                     // NULL
	ExprDefault                  // DEFAULT: the column's default
	ExprColumn                   // a column: Table is the access it reads (index into Statement.Accesses; -1 not decided), Column its name
	ExprFunc                     // a call of a function the database computes (NOW(), gen_random_uuid()): Text its name, Args its arguments
	ExprComputed                 // anything else computed from its Args (arithmetic, CASE, COALESCE, a cast's operand, a sub-query)
)

// Expr is a value expression.
type Expr struct {
	Kind   ExprKind
	Param  int    // ExprParam: its number (1-based); 0 for a named one never numbered
	Name   string // ExprParam: a named placeholder's name (":id", "@id" → "id"); ExprColumn: the column
	Text   string // ExprLiteral: the text; ExprFunc: the function's name (lower-cased)
	Table  int    // ExprColumn: the access it reads; -1 when the statement does not decide which
	Qual   string // ExprColumn: the qualifier written (an alias or a table name), "" for none
	Args   []Expr // ExprFunc, ExprComputed: the operands
	Values []Expr // ExprComputed of an IN list: the listed values
}

// ColumnUse is one use of a column of an access.
type ColumnUse struct {
	Column string // its name; "*" for every column (SELECT *, t.*)
	Role   Role
	Pos    int  // RoleSelected: its position in the output (0-based)
	Value  Expr // RoleWritten: what is written; RoleKey: what it is compared with
	Op     string
}

// Access is one collection a statement touches, and how.
type Access struct {
	Table   Name   // the collection as written
	Alias   string // its alias in the statement ("" for none)
	Mode    Mode
	Columns []ColumnUse
	Lock    Lock
	// Conflict: an INSERT's ON CONFLICT: DoUpdate holds the columns it updates (Mode ModeInsert, and these are also
	// written); DoNothing marks that a conflicting row is left as it is
	DoNothing bool
	Upsert    []ColumnUse
	// Every: the access touches every row (an UPDATE or DELETE with no WHERE, a TRUNCATE)
	Every bool
}

// Name is a qualified name.
type Name struct {
	Schema string
	Name   string
}

func (n Name) String() string {
	if n.Schema == "" {
		return n.Name
	}
	return n.Schema + "." + n.Name
}

// Unattributed is a column the statement uses that no qualifier ties to one access, with several in scope: which
// one it is is decided against the schema (the access whose collection has the column).
type Unattributed struct {
	Column     string
	Role       Role
	Pos        int
	Value      Expr
	Op         string
	Candidates []int // the accesses in scope (indexes into Statement.Accesses)
}

// Output is one value a statement returns, in output order: a SELECT list's item, a RETURNING item.
type Output struct {
	Pos  int
	Expr Expr
	Name string // its output name (the alias, or the column's name)
	Star bool   // a * or t.*: every column of its sources
	// a star's sources: the accesses whose every column it returns, in FROM order; Derived: one of them is a
	// sub-query, a common table expression or a function, whose columns this reader does not know
	Sources []int
	Derived bool
}

// Statement is one statement as read.
type Statement struct {
	Kind       Kind
	Start, End int    // its byte span in the text
	Gap        string // KindGap: why it is not read; for another kind, a part not read ("" when all is)
	// the collections it touches: a query's, a write's target and every collection its sub-queries read
	Accesses     []Access
	Unattributed []Unattributed
	Outputs      []Output
	ByName       bool // ByName stands before it
	// definitions
	Table      *TableDef     // CreateTable, CreateView (View: the query's accesses are Accesses)
	Alter      []AlterAction // AlterTable
	AlterTable Name
	Index      *IndexDef // CreateIndex
	Enum       *EnumDef  // CreateType
	Trigger    *Trigger  // CreateTrigger
	Function   *Function // CreateFunction
	Dropped    []Name    // DropTable, DropView, DropIndex, DropType, DropTrigger, DropFunction, Truncate: the names
	IfExists   bool      // DROP … IF EXISTS, CREATE … IF NOT EXISTS
	Cascade    bool      // DROP … CASCADE, TRUNCATE … CASCADE
	Isolation  string    // Begin, Set: the isolation level stated ("READ COMMITTED", …); "" none
	ReadOnly   bool      // Begin, Set: READ ONLY
	Savepoint  string    // Savepoint, Release, Rollback TO: its name
	Params     int       // the number of distinct placeholders
	ParamNames []string  // the named placeholders, in first-use order
	Locked     []Name    // KindLock: the tables
}

// TableDef is a CREATE TABLE or CREATE VIEW.
type TableDef struct {
	Name        Name
	Columns     []ColumnDef
	Constraints []Constraint
	View        bool
	Temporary   bool
	Like        []Name // LIKE sources: the table takes their columns, before its own
	PartitionOf Name   // PARTITION OF: a partition of this table, holding its rows ("" none)
}

// ColumnDef is a column's definition.
type ColumnDef struct {
	Name      string
	Type      string // as written, lower-cased, with its arguments ("varchar(20)")
	NotNull   bool
	Default   *Expr
	Generated bool // GENERATED … AS, SERIAL, IDENTITY, AUTOINCREMENT: the database writes it
	// constraints written on the column (PRIMARY KEY, UNIQUE, REFERENCES, CHECK) are returned as table constraints
	// naming it alone, in TableDef.Constraints / AlterAction.Constraint
}

// ConstraintKind is a constraint's kind.
type ConstraintKind uint8

// Constraint kinds.
const (
	ConstraintInvalid ConstraintKind = iota
	ConstraintPrimaryKey
	ConstraintUnique
	ConstraintForeignKey
	ConstraintCheck
	ConstraintNotNull
)

// Action is a foreign key's referential action.
type Action uint8

// Referential actions.
const (
	ActionNone Action = iota // not stated: the database's default (NO ACTION)
	ActionNoAction
	ActionRestrict
	ActionCascade
	ActionSetNull
	ActionSetDefault
)

// Constraint is a table or column constraint.
type Constraint struct {
	Kind       ConstraintKind
	Name       string
	Columns    []string
	RefTable   Name     // ForeignKey: the referenced table
	RefCols    []string // ForeignKey: its columns ("" none written: its primary key)
	OnDelete   Action
	OnUpdate   Action
	Allowed    []string // Check: the values a column may hold, when the check is "col IN (…)" or "col = …" ORs
	Checks     []Check  // Check: what it says of the columns, part by part (the parts it joins with AND)
	Condition  string   // Check: the condition as written; a partial unique index: the condition on the rows
	NotValid   bool     // NOT VALID: the rows that were there before may not meet it
	Partial    bool     // Unique from a partial unique index (WHERE): unique among the rows it selects
	Deferrable bool
	Line       int // on which line of its statement it stands, the first being 0
}

// CheckKind is what a part of a check says of its columns.
type CheckKind uint8

// What a check says.
const (
	CheckUnread     CheckKind = iota // not read: the condition's text says it
	CheckFilled                      // each of the columns is filled
	CheckExactlyOne                  // exactly one of the columns is filled
	CheckAtLeastOne                  // one or more of them are
	CheckAtMostOne                   // none or one of them is
	CheckAllOrNone                   // all of them are, or none
	CheckAllowed                     // the column holds one of Allowed, or is empty
)

// Check is one part of a check.
type Check struct {
	Kind    CheckKind
	Columns []string
	Allowed []string
}

// AlterKind is one action of an ALTER TABLE.
type AlterKind uint8

// Alter actions.
const (
	AlterInvalid AlterKind = iota
	AlterAddColumn
	AlterDropColumn
	AlterRenameColumn
	AlterRenameTable
	AlterColumnType
	AlterSetDefault
	AlterDropDefault
	AlterSetNotNull
	AlterDropNotNull
	AlterAddConstraint
	AlterDropConstraint
	AlterOther // an action that changes no column or constraint (SET STORAGE, OWNER TO, ENABLE TRIGGER…)
)

// AlterAction is one action of an ALTER TABLE.
type AlterAction struct {
	Kind       AlterKind
	Column     ColumnDef  // AddColumn: the definition; other column actions: Column.Name (ColumnType: Type, SetDefault: Default)
	Constraint Constraint // AddConstraint (and an added column's constraints, in Constraints)
	Extra      []Constraint
	To         string // RenameColumn, RenameTable: the new name
	Name       string // DropConstraint: its name
	IfExists   bool
}

// IndexDef is a CREATE INDEX.
type IndexDef struct {
	Name    string
	Table   Name
	Columns []string // the columns indexed; an expression is "" (not a column)
	Unique  bool
	Partial bool
	Where   string // Partial: the condition on the rows, as written
}

// EnumDef is a CREATE TYPE … AS ENUM.
type EnumDef struct {
	Name   Name
	Values []string
}

// Trigger is a CREATE TRIGGER.
type Trigger struct {
	Name     string
	Table    Name
	Timing   string      // BEFORE, AFTER, INSTEAD OF
	Events   []string    // INSERT, UPDATE, DELETE, TRUNCATE
	Columns  []string    // UPDATE OF columns
	Function Name        // EXECUTE FUNCTION/PROCEDURE f
	Body     []Statement // SQLite / MySQL: the statements of its body
	EachRow  bool
}

// Function is a CREATE FUNCTION / PROCEDURE.
type Function struct {
	Name     Name
	Language string      // "sql", "plpgsql", …
	Trigger  bool        // RETURNS TRIGGER
	Body     []Statement // the body's statements, for a body read as SQL (LANGUAGE sql, and the plain statements of plpgsql)
	BodyGap  string      // why the body is not (wholly) read
}

// Source is the expression written back as text, for a stored default: a constant's text, a function's call with
// its arguments ("now()", "nextval('s')"), NULL, a placeholder; another expression is "(computed)".
func (e Expr) Source() string {
	switch e.Kind {
	case ExprLiteral:
		return e.Text
	case ExprNull:
		return "NULL"
	case ExprParam:
		if e.Name != "" {
			return "@" + e.Name
		}
		return "$" + strconv.Itoa(e.Param)
	case ExprColumn:
		return e.Name
	case ExprFunc:
		args := make([]string, len(e.Args))
		for i, a := range e.Args {
			args[i] = a.Source()
			if a.Kind == ExprLiteral {
				args[i] = "'" + a.Text + "'"
			}
		}
		return e.Text + "(" + strings.Join(args, ", ") + ")"
	}
	return "(computed)"
}
