package query

// SisterTables are tables of nearly the same form, of which one is read with a condition that the reads of another don't have.
type SisterTables struct {
	// Shared are the columns of all of them, the rarest first. Columns that most tables have are left out.
	Shared []string
	Tables []SisterTable
	// Unread are those of the same form that no store call is known to read.
	Unread []string
}

// SisterTable is one of them.
type SisterTable struct {
	Name string
	// Only are its columns that not all of them have.
	Only  []string
	Reads int
	// Asks are the conditions of its reads that another table's don't have; Lacks the columns that another's reads compare with a value and no query
	// of the functions that read this one does.
	Asks  []SisterAsk
	Lacks []string
}

// SisterAsk is a column that reads compare with a value, one of the table itself by its name alone.
type SisterAsk struct {
	Column string
	Calls  []string
}

// SisterTablesAnswer is the answer of Reader.SisterTables.
type SisterTablesAnswer struct {
	Rows []SisterTables
	// Groups are all groups of tables of nearly the same form; Unread those of which fewer than two are read.
	Groups, Unread int
}
