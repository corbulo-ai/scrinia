package model

// Persisted schema as a file states it: the steps a schema source takes, in the order it writes them. A
// source is a migration file's statements, a schema file's declarations (Prisma), an ORM model's declaration in
// code: whatever the source, each step names a collection (a table, a view, a key space, a document collection),
// and a field of it (a column, a document field), by name; the generation's persisted-data run applies the steps of
// every source in their order and resolves the names (model.PersistRecord). The steps name no database: what is
// specific to a store is read at the boundary (the source's reader) into these generic steps.

// SchemaStepKind is what one schema step does.
type SchemaStepKind uint8

// Schema step kinds.
const (
	StepInvalid          SchemaStepKind = iota // zero value; never stored
	StepCreateCollection                       // Collection is created (Flags: view, temporary, if-not-exists)
	StepDropCollection                         // Collection is dropped (Flags: if-exists, cascade)
	StepRenameCollection                       // Collection is renamed To
	StepCopyFields                             // Collection takes the fields To has (CREATE TABLE … (LIKE To))
	StepPartitionOf                            // Collection is a partition of To: its rows are To's
	StepAddField                               // Field is added to Collection: Text its type, Value its default (Flags: required, generated, default-literal, if-not-exists)
	StepDropField                              // Field is dropped (Flags: if-exists)
	StepRenameField                            // Field is renamed To
	StepFieldType                              // Field's type becomes Text
	StepFieldDefault                           // Field's default becomes Value (Flags: default-literal); NoStr: dropped
	StepFieldRequired                          // Field becomes required (Flags: required) or optional (not set)
	StepAddConstraint                          // Constraint is added to Collection
	StepDropConstraint                         // the constraint named Text is dropped from Collection
	StepDefineEnum                             // the enum type named Collection holds the values of Constraint's allowed values
	StepDropEnum                               // the enum type named Collection is dropped
	StepAddIndex                               // an index named Text over Constraint's fields (a unique one is also a unique constraint, StepAddConstraint)
	StepDropIndex                              // the index named Text is dropped
	StepCreateTrigger                          // trigger Field runs routine Text at Value's writes of Collection: their modes by name ("Update Insert"), then for an update of named fields "|a,b" (Flags: each-row)
	StepDropTrigger                            // trigger Field is dropped from Collection
	StepViewReads                              // view Collection's rows are read from collection To (Field: a field the view reads; NoStr: the collection)
	StepDefineRoutine                          // routine Collection (a function a trigger runs) is (re)defined: its accesses are the StepRoutineAccess rows after it
	StepRoutineAccess                          // routine Collection (a function a trigger runs) touches collection To by Mode (Field: the field; NoStr: the collection)
	StepRoutineOpen                            // routine Collection's body is not wholly read: Text says why
	StepNotRead                                // a statement of the source is not read: Text says why (its site is the statement)
)

// SchemaFlags are a step's properties.
type SchemaFlags uint16

// Schema step flags.
const (
	SchemaIfExists       SchemaFlags = 1 << iota // IF [NOT] EXISTS: the step does nothing when its subject already is (or is not)
	SchemaView                                   // the collection is a view: its rows are its query's
	SchemaTemporary                              // the collection lives for a session only
	SchemaRequired                               // the field may not be empty (NOT NULL, a required model field)
	SchemaGenerated                              // the store writes the field (an identity, a serial, a generated column)
	SchemaDefaultLiteral                         // Value is a constant the default writes; otherwise an expression the store computes (now())
	SchemaCascade                                // a drop's CASCADE: what depends on the subject is dropped too
	SchemaEachRow                                // a trigger runs once per row
	SchemaDown                                   // the source reverses another (a down migration): its steps are not applied
)

// StoreMode is how an access touches a collection.
type StoreMode uint8

// Store access modes.
const (
	StoreModeInvalid StoreMode = iota // zero value; never stored
	StoreModeRead                     // rows are read
	StoreModeInsert                   // rows are added
	StoreModeUpdate                   // rows are changed
	StoreModeDelete                   // rows are removed
)

// SchemaConstraintKind is a constraint's kind.
type SchemaConstraintKind uint8

// Schema constraint kinds.
const (
	ConstraintKindInvalid    SchemaConstraintKind = iota // zero value; never stored
	ConstraintKindKey                                    // the fields identify a row (a primary key)
	ConstraintKindUnique                                 // no two rows hold the same values of the fields
	ConstraintKindReference                              // the fields hold the values of RefFields of a row of RefCollection
	ConstraintKindAllowed                                // the field holds one of Values only
	ConstraintKindCheck                                  // a condition over the fields that rows must meet, not read further: Condition is its text
	ConstraintKindIndex                                  // an index over the fields (no constraint: StepAddIndex's fields)
	ConstraintKindFilled                                 // each of the fields holds a value (a check; a field's own NOT NULL is FieldRequired)
	ConstraintKindExactlyOne                             // exactly one of the fields holds a value: the row is of one or of another
	ConstraintKindAtLeastOne                             // one or more of the fields hold a value
	ConstraintKindAtMostOne                              // none or one of the fields holds a value
	ConstraintKindAllOrNone                              // all of the fields hold a value, or none
)

// RefAction is what a reference does to the referencing rows when the referenced row is deleted or its key changed.
type RefAction uint8

// Referential actions.
const (
	RefActionInvalid    RefAction = iota // zero value: not stated (the store's default, no action)
	RefActionNoAction                    // the change fails while referencing rows remain (checked at the statement's end)
	RefActionRestrict                    // the change fails while referencing rows remain
	RefActionCascade                     // the referencing rows are deleted (updated) with it
	RefActionSetNull                     // the referencing fields are set empty
	RefActionSetDefault                  // the referencing fields are set to their defaults
)

// ConstraintFlags are a constraint's properties.
type ConstraintFlags uint8

// Constraint flags.
const (
	ConstraintPartial        ConstraintFlags = 1 << iota // unique among the rows a condition selects (a partial unique index)
	ConstraintDeferrable                                 // checked at commit
	ConstraintEnforcedByCode                             // enforced by the program's library (an ORM), not by the store
	ConstraintNotValid                                   // rows that were there before it may not meet it (NOT VALID)
)

// SchemaSteps are the schema steps a file states, in its order: one row per step.
type SchemaSteps struct {
	Kind       []SchemaStepKind // what the step does
	Collection []StrIx          // the collection (or enum type, or routine) the step is of, as named ("schema.name" or "name")
	Field      []StrIx          // the field; NoStr for none
	To         []StrIx          // a rename's new name, the collection copied, partitioned, or read; NoStr for none
	Text       []StrIx          // a field's type, a constraint's or index's name, a routine, why a statement is not read; NoStr for none
	Value      []StrIx          // a default's text; a trigger's events (space-separated); NoStr for none
	Mode       []StoreMode      // StepRoutineAccess, StepViewReads: how the collection is touched; StoreModeInvalid otherwise
	Flags      []SchemaFlags    // the step's flags
	Constraint []uint32         `none:"index"` // the step's row of SchemaConstraints; NoIndex for none
	Statement  []uint32         // the statement of the source the step is of (its ordinal in the file)
	Site       []Site           // the statement
}

// SchemaConstraints are the constraints a file's schema steps add.
type SchemaConstraints struct {
	Kind          []SchemaConstraintKind // the constraint's kind
	Name          []StrIx                // its name; NoStr when it has none
	Fields        []Span                 // its fields: a run of SchemaNames
	RefCollection []StrIx                // ConstraintKindReference: the collection referenced
	RefFields     []Span                 // ConstraintKindReference: its fields (none written: its key), a run of SchemaNames
	OnDelete      []RefAction            // ConstraintKindReference: on the referenced row's deletion
	OnUpdate      []RefAction            // ConstraintKindReference: on the referenced key's change
	Values        []Span                 // ConstraintKindAllowed: the values allowed, a run of SchemaNames
	Flags         []ConstraintFlags      // its properties
	Condition     []StrIx                // a check's condition as written, a partial index's or unique constraint's condition on the rows; NoStr for none
	Line          []uint32               // on which line of its statement it stands, the first being 0
}

// SchemaStepSpec is the builder input for one SchemaSteps row.
type SchemaStepSpec struct {
	Kind       SchemaStepKind        // what the step does
	Collection string                // the collection, enum type or routine it is of
	Field      string                // its field; "" for none
	To         string                // a rename's new name, the collection copied, partitioned or read; "" for none
	Text       string                // a type, a constraint's or index's name, a routine; "" for none
	Value      string                // a default's text, a trigger's events; "" for none
	Mode       StoreMode             // how a routine or view touches To
	Flags      SchemaFlags           // the step's flags
	Constraint *SchemaConstraintSpec // nil for none
	Statement  uint32                // the statement's ordinal in the source
	Site       Site                  // the statement
}

// SchemaConstraintSpec is the builder input for one SchemaConstraints row.
type SchemaConstraintSpec struct {
	Kind          SchemaConstraintKind // the constraint's kind
	Name          string               // its name; "" for none
	Fields        []string             // its fields
	RefCollection string               // ConstraintKindReference: the collection referenced
	RefFields     []string             // ConstraintKindReference: the fields referenced (none: its key)
	OnDelete      RefAction            // ConstraintKindReference: on the referenced row's deletion
	OnUpdate      RefAction            // ConstraintKindReference: on the referenced key's change
	Values        []string             // ConstraintKindAllowed: the values allowed
	Flags         ConstraintFlags      // the constraint's properties
	Condition     string               // a check's condition, or that of a partial index; "" for none
	Line          uint32               // on which line of its statement it stands, the first being 0
}

// AddSchemaStep appends a schema step (and its constraint).
func (b *FileBuilder) AddSchemaStep(s SchemaStepSpec) {
	str := func(x string) StrIx {
		if x == "" {
			return NoStr
		}
		return b.String(x)
	}
	names := func(xs []string) Span {
		sp := Span{Off: uint32(len(b.f.SchemaNames)), N: uint32(len(xs))}
		for _, x := range xs {
			b.f.SchemaNames = append(b.f.SchemaNames, b.String(x))
		}
		return sp
	}
	cons := NoIndex
	if c := s.Constraint; c != nil {
		t := &b.f.SchemaConstraints
		cons = uint32(len(t.Kind))
		t.Kind = append(t.Kind, c.Kind)
		t.Name = append(t.Name, str(c.Name))
		t.Fields = append(t.Fields, names(c.Fields))
		t.RefCollection = append(t.RefCollection, str(c.RefCollection))
		t.RefFields = append(t.RefFields, names(c.RefFields))
		t.OnDelete = append(t.OnDelete, c.OnDelete)
		t.OnUpdate = append(t.OnUpdate, c.OnUpdate)
		t.Values = append(t.Values, names(c.Values))
		t.Flags = append(t.Flags, c.Flags)
		t.Condition = append(t.Condition, str(c.Condition))
		t.Line = append(t.Line, c.Line)
	}
	t := &b.f.Schema
	t.Kind = append(t.Kind, s.Kind)
	t.Collection = append(t.Collection, str(s.Collection))
	t.Field = append(t.Field, str(s.Field))
	t.To = append(t.To, str(s.To))
	t.Text = append(t.Text, str(s.Text))
	t.Value = append(t.Value, str(s.Value))
	t.Mode = append(t.Mode, s.Mode)
	t.Flags = append(t.Flags, s.Flags)
	t.Constraint = append(t.Constraint, cons)
	t.Statement = append(t.Statement, s.Statement)
	t.Site = append(t.Site, s.Site)
}
