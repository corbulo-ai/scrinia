package model

// PersistRecord is the generation's persisted-data run, decided over the held generation once when it is
// published and stored as a named record under its manifest address (store.GenPersistName). It is the one model of
// persisted data for every store and language:
//
//   - the schema: the stores, their collections (tables, views, key spaces), the collections' fields (columns,
//     document fields) and constraints (keys, unique, references with their actions, allowed values), from every
//     schema source's steps (FileFragment.Schema) applied in the sources' order; each collection and field keeps
//     the steps that made and changed it (the Step columns);
//   - the accesses: each call that touches a collection (a statement it runs, read by the one SQL reader; an ORM or
//     key-value call by its catalogue rule), with how (read, insert, update, delete), the fields it uses and how
//     (selected, key, filter, written with its value), the rows it locks; and a gap row for each store call whose
//     collection is not known (its statement is built at run time or not read, its collection is in no schema).
//
// Callables are call-layer nodes, ops rows of their callable's body. Names are in Strings.
type PersistRecord struct {
	Head PersistHead // its size, or that the run failed
	// the stores
	StoreKind []StoreKind
	StoreName []StrIx // the store's name (its connection's configuration key where the code shows one; "default" otherwise)
	// the collections
	CollStore []uint32          // its store
	CollName  []StrIx           // its name as declared ("schema.name" or "name")
	CollFlags []CollectionFlags // the collection's properties
	// the fields, grouped by collection in declaration order
	FieldColl    []uint32     // its collection
	FieldName    []StrIx      // the field's name as declared
	FieldType    []StrIx      // its type as declared (lower-cased); NoStr when not stated
	FieldDefault []StrIx      // its default's text (the empty text for an empty constant); NoStr for none
	FieldFlags   []FieldFlags // the field's properties
	FieldOrdinal []uint32     `none:"index"` // its position among the collection's live fields (a positional insert's, a * read's order); NoIndex when dropped
	// the constraints
	ConsColl    []uint32               // the collection constrained
	ConsKind    []SchemaConstraintKind // the constraint's kind
	ConsName    []StrIx                // its name; NoStr when it has none
	ConsFields  []Span                 // its fields: a run of ConsField
	ConsRefColl []uint32               `none:"index"` // ConstraintKindReference: the collection referenced; NoIndex when it is in no schema
	ConsRefs    []Span                 // ConstraintKindReference: the fields referenced, a run of ConsField
	ConsDelete  []RefAction            // ConstraintKindReference: what the referencing rows undergo when the referenced row is deleted
	ConsUpdate  []RefAction            // ConstraintKindReference: what they undergo when the referenced key changes
	ConsValues  []Span                 // ConstraintKindAllowed: a run of ConsValue
	ConsFlags   []ConstraintFlags      // the constraint's properties
	// ConsCondition is a check's condition as written, or the condition on the rows of a partial index or unique constraint; NoStr for none
	ConsCondition []StrIx
	ConsPath      []StrIx  // the source file that states it; NoStr when no one line does (the values of an enum type)
	ConsLine      []uint32 // its line there (1-based); 0 with no path
	ConsField     []uint32 `none:"index"` // field rows of the spans above (NoIndex: a field the collection does not have)
	ConsValue     []StrIx  // allowed values
	// the steps that made and changed each collection and field (provenance)
	StepColl  []uint32         // the collection
	StepField []uint32         `none:"index"` // the field; NoIndex for a step of the collection
	StepKind  []SchemaStepKind // what the step does
	StepPath  []StrIx          // the source file
	StepLine  []uint32         // the statement's first line (1-based)
	StepFlags []SchemaFlags    // the step's flags (SchemaDown: stated by a down migration, not applied)
	// the accesses: one row per collection a store call touches
	AccFn      []uint32      // the call's callable
	AccOp      []OpIx        // the call
	AccColl    []uint32      // the collection (CollectionUndeclared when no schema source declares it)
	AccName    []StrIx       // the collection as the statement names it
	AccMode    []StoreMode   // how the access touches the collection
	AccLock    []RowLock     // the lock a read takes on the rows it reads
	AccFlags   []AccessFlags // the access's properties
	AccUses    []Span        // its field uses: a run of the Use columns
	AccCause   []uint32      `none:"index"` // an implied access: the reference constraint causing it (a cascade); NoIndex otherwise
	AccTrigger []StrIx       // an implied access: the trigger whose routine makes it; NoStr otherwise
	AccStmt    []uint32      // the statement's place among the call's statements (0 for a call running one)
	AccText    []uint32      `none:"index"` // the call's operand slot holding the statement's text; NoIndex for an implied access
	AccTxs     []Span        // the transactions the access may run in: a run of the Tx columns (the calls beginning them)
	// the field uses of the accesses
	UseField   []uint32         `none:"index"` // the field (FieldUndeclared when no schema source declares it); NoIndex for "*"
	UseName    []StrIx          // the field as named ("*" for every field)
	UseRole    []StoreRole      // what the field is to the access
	UsePos     []uint32         // StoreRoleSelected: its output position; StoreRoleWritten by position: its value's position; else 0
	UseKeyOp   []StoreKeyOp     // StoreRoleKey: how the field is compared
	UseValue   []StoreValueKind // StoreRoleKey, StoreRoleWritten: what the value compared with or written is
	UseOperand []uint32         `none:"index"` // StoreValueParam: the call's operand slot holding the parameter (NoIndex: not bound at the call)
	UseAt      []OpIx           // StoreValueParam: the call whose operand UseOperand is: NoOp for the access's own call (a statement built by a chain of calls: the step passing the value)
	UseElem    []uint32         `none:"index"` // StoreValueParam: the element of a list the operand is (the parameters passed as one list literal); NoIndex: the operand itself
	UseText    []StrIx          // StoreValueLiteral: its text; StoreValueFunc: the function; StoreValueParam: its name; else NoStr
	UseFrom    []uint32         `none:"index"` // StoreValueField: the field read; else NoIndex
	// the schema statements not read (a schema source's statement its reader does not read): the schema may lack what
	// they state
	OpenPath []StrIx  // the source file
	OpenLine []uint32 // the statement's first line (1-based)
	OpenWhy  []StrIx  // why it is not read
	// the transactions accesses run in: the call beginning each (its object: a Begin's result)
	TxFn []uint32 // the callable of the call beginning it
	TxOp []OpIx   // that call
	// the store calls whose accesses are not known, one row per call
	GapFn     []uint32
	GapOp     []OpIx   // the store call
	GapReason []Reason // why its accesses are not known
	GapDetail []StrIx  // what was not read (the reader's message, the collection named)
	// Strings holds the names; on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
}

// PersistHead states the record's size, or that the run failed.
type PersistHead struct {
	Stores      uint32 // store rows
	Collections uint32 // collection rows
	Fields      uint32 // field rows
	Constraints uint32 // constraint rows
	Steps       uint32 // step rows
	Accesses    uint32 // access rows
	Uses        uint32 // use rows
	Gaps        uint32 // gap rows
	Open        uint32 // schema statements not read
	Txs         uint32 // transaction rows
	// Absent is why the persisted-data run failed alone at publication: no collection and no access is
	// known; ReasonInvalid when the run succeeded
	Absent Reason
	// Lacks is, on a record the run made, the Absent reason of the input record it was made without (the reach record:
	// its run failed alone at publication): every decision the run reads that input for is a break or an
	// undecided row with this reason, and an answer reading what the record builds carries it. ReasonInvalid: made
	// with every input present (a record stored before the field reads so)
	Lacks Reason
}

// StoreKind is a store's kind.
type StoreKind uint8

// Store kinds.
const (
	StoreKindInvalid    StoreKind = iota // zero value; never stored
	StoreKindRelational                  // tables of rows with columns, read and written by statements (SQL)
	StoreKindKeyValue                    // values under keys (Redis, a cache)
	StoreKindDocument                    // collections of documents (MongoDB, Firestore)
	StoreKindVector                      // vectors with metadata, searched by similarity
	StoreKindSearch                      // indexed documents searched by text
	StoreKindFiles                       // files under paths
	StoreKindContract                    // a contract's storage on a chain
)

// CollectionFlags are a collection's properties.
type CollectionFlags uint8

// Collection flags.
const (
	CollectionView       CollectionFlags = 1 << iota // its rows are a query's (a view)
	CollectionTemporary                              // it lives for a session only
	CollectionDropped                                // the schema's last step drops it: it no longer exists at the generation's schema
	CollectionUndeclared                             // no schema source declares it: only accesses name it
)

// FieldFlags are a field's properties.
type FieldFlags uint8

// Field flags.
const (
	FieldRequired       FieldFlags = 1 << iota // may not be empty
	FieldGenerated                             // the store writes it
	FieldDefaultLiteral                        // FieldDefault is a constant
	FieldDropped                               // the schema's last step for it drops it
	FieldUndeclared                            // no schema source declares it: only accesses name it
)

// RowLock is the lock a read takes on the rows it reads.
type RowLock uint8

// Row locks.
const (
	RowLockInvalid     RowLock = iota // zero value; never stored
	RowLockNone                       // no lock
	RowLockUpdate                     // FOR UPDATE: exclusive
	RowLockNoKeyUpdate                // FOR NO KEY UPDATE
	RowLockShare                      // FOR SHARE: shared
	RowLockKeyShare                   // FOR KEY SHARE
)

// AccessFlags are an access's properties.
type AccessFlags uint16

// Access flags.
const (
	AccessEvery      AccessFlags = 1 << iota // touches every row (no key, no condition)
	AccessDoNothing                          // an insert that leaves a conflicting row as it is
	AccessUpsert                             // an insert that updates a conflicting row (its StoreRoleUpsert uses)
	AccessImplied                            // the store makes it, not the statement (a cascade: AccCause; a trigger's routine: AccTrigger)
	AccessFetched                            // the call returns the rows a statement an earlier call ran on the same object reads (a cursor's fetchone)
	AccessOutsideTx                          // the call may run outside every transaction its receiver may be (a pool's, a connection's own statement)
	AccessTxNotKnown                         // which transaction the call runs in is not known: it has no receiver, the executor is a later call's (sqlx's fetch_one(&mut tx))
	AccessBuiltText                          // the statement's text is built at run time from constant parts and values: read with each value spliced in place
	AccessByName                             // the front end knows the collection by the names in the call alone (sqlread.ByName): the type of what the call is on is not known
)

// StoreRole is what a field is to an access.
type StoreRole uint8

// Field roles.
const (
	StoreRoleInvalid  StoreRole = iota // zero value; never stored
	StoreRoleSelected                  // the access returns its value (a selected or returned field)
	StoreRoleKey                       // the access selects rows by its value (WHERE f = v, a conflict target)
	StoreRoleFilter                    // a condition reads it
	StoreRoleOrder                     // ordering or grouping reads it
	StoreRoleWritten                   // the access writes it
	StoreRoleUpsert                    // an upsert writes it when the row exists
	StoreRoleReadFor                   // read to compute a value written or returned
)

// StoreKeyOp is how a key field is compared.
type StoreKeyOp uint8

// Key comparisons.
const (
	KeyOpInvalid  StoreKeyOp = iota // zero value; never stored
	KeyOpNone                       // not a key use
	KeyOpEqual                      // f = v
	KeyOpIn                         // f IN (…), f = ANY(v)
	KeyOpConflict                   // an insert's conflict target
)

// StoreValueKind is what a value written or compared is.
type StoreValueKind uint8

// Value kinds.
const (
	StoreValueInvalid  StoreValueKind = iota // zero value; never stored
	StoreValueNone                           // no value (a use that writes and compares nothing)
	StoreValueParam                          // a parameter the call binds (UseOperand)
	StoreValueLiteral                        // a constant (UseText)
	StoreValueNull                           // empty
	StoreValueDefault                        // the field's default
	StoreValueField                          // another field's value (UseFrom)
	StoreValueFunc                           // a function the store computes (UseText: now(), gen_random_uuid())
	StoreValueComputed                       // computed from other values
	StoreValueSpliced                        // a value the program writes into the statement's text (a format's or a concatenation's value part), no parameter
)
