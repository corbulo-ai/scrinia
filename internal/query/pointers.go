package query

// ChangeablePointer is a column that names a row of another table and that code comes to through pointers of other tables: a domain names a
// project, and the project's group_id a group. Whoever changes it changes what all those rows are good for.
type ChangeablePointer struct {
	Column string
	// Movers are the store calls that change Column in a row that stands.
	Movers []string
	// Setters set an attribute of the name on an object that a known way brings out of the table of Column: a service is given the row that its
	// caller loaded. It is stored when the object is saved.
	Setters []string
	// Possible set an attribute of the name on an object of which it is not known whose row it is; PossibleLeftOut counts them where they are
	// many and many tables have a column of the name, which makes them say nothing. Namesakes are those tables, this one among them.
	Possible        []string
	PossibleLeftOut int
	Namesakes       int
	Hanging         []HangingPointer
}

// HangingPointer is a pointer whose row code leaves again by a ChangeablePointer.
type HangingPointer struct {
	Column string
	Reads  []PointerRead
	// From is the least guarded place from which one of the reads is known to be run.
	From ReadFrom
	// Enqueued are the calls that hand over the jobs in which a read runs.
	Enqueued []string
	// Unseen is how many of the movers come to no store call on the table of Column.
	Unseen int
}

// PointerRead is a way through both pointers: the store calls that load the row which the first names, and the one the second names.
type PointerRead struct{ First, Second string }

// ReadFrom is from where a read is run.
type ReadFrom string

// The places, the least guarded first.
const (
	ReadFromJob     ReadFrom = "Job"          // a job: nobody asks there who wanted it
	ReadFromOpen    ReadFrom = "OpenRoute"    // a route in front of which nothing is known to refuse
	ReadFromUnknown ReadFrom = "Unknown"      // no job and no route is known to come to it
	ReadFromChecked ReadFrom = "GuardedRoute" // routes only, with something in front of each that can refuse
)

// ChangeablePointersAnswer is the answer of Reader.ChangeablePointers.
type ChangeablePointersAnswer struct {
	Rows []ChangeablePointer
	// References are the columns that name a row of another table, as the schema says it; Followed those by which code comes to such a row.
	References, Followed int
}

// PossibleWriters are the writes that may change a field of the store: they set its name on an object of which it is not known what it is.
type PossibleWriters struct {
	Calls []string
	// Namesakes are the tables that have a field of the name, its own among them: the more, the less a write says.
	Namesakes int
}
