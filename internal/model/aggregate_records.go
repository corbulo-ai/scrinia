package model

// CallCensusKind is the kind of a call row in a unit's call census: what the row reaches, decided once from the
// row's edge kind, its creation flag and the kind of the unit its callee end names.
type CallCensusKind uint8

// Call census kinds.
const (
	CallCensusInvalid   CallCensusKind = iota // zero value; never stored
	CallCensusStatic                          // a call of one declaration of the repository
	CallCensusInterface                       // a call through an interface: the row reaches its dispatch node
	CallCensusValue                           // a call of a function value: the row reaches its fallback node
	CallCensusCreation                        // the creation of a function value (a closure, or a function or method used as a value), not a call
	CallCensusExternal                        // a call of one declaration outside the repository (a library or an unresolved package)
	CallCensusOpaque                          // a call whose callee the language cannot name: the row reaches the opaque sink
)

// AggregatePortion is one unit's aggregate portion (section SecAggregate of a KindAggregate blob): counters over
// the unit's own files and link rows, each table sorted by its key columns with one row per key. The manifest holds
// the fold of every unit's counters (rows of one key summed). The portion names its unit, so two units with equal
// counters have different blobs.
type AggregatePortion struct {
	Units        LinkUnits             // the portion's unit table: row 0 is its own unit, then the targets of its unit edge rows
	Files        AggregateFiles        // its file rows
	Calls        CallCensus            // its call census rows
	Metrics      FunctionMetrics       // its function metric rows
	Edges        UnitEdges             // its unit edge rows
	EdgeSites    EdgeSites             // the call sites of its unit edge rows
	Effects      EffectRows            // its effect rows
	EffectSites  EffectSites           // their call sites
	Unclassified UnclassifiedLibraries // its unclassified library rows
	KeyReads     KeyReads              // its key-read rows
	TagKeys      TagKeys               // its tag-key rows
	Inputs       InputReads            // its input read rows
	Demand       Demand                // its demanded library callees
	Tests        TestShapes            // its test shape rows
	Counts       AggregateCounts       // its fixed counts
	Strings      Strings               // the portion's string pool
}

// UnitEdges are unit edge rows: per (class of the calling or importing file, target) what the unit's own call rows
// and import declarations say of the target. A target is a repository unit, or the dispatch or fallback node a
// call through an interface or a function value reaches (Node is its key): the node's candidates are stored once
// with the node, so the units a dispatch site reaches are read there. Sorted by (Class, Target, Node), one row per
// key; the unit itself is no target.
type UnitEdges struct {
	Class    []CodeClass // class of the calling or importing file
	Target   []uint32    // the target: a row of Units (a repository unit, or the unit row of a dispatch or fallback node)
	Node     []KeyHash   // the node's key; zero when the target is a unit
	NodeType []StrIx     // the interface type's name, for an interface method's node (with the target's package it names the node's candidate set); NoStr otherwise
	Exact    []uint64    // call sites reaching the target by a static call of one declaration, exactly
	Dispatch []uint64    // call sites reaching it otherwise: through the node, or by a static call that is not exact
	Imported []uint8     // 1 when a file of the class declares an import of the target unit's package
	Off      []uint32    // per row its first row of EdgeSites; one more entry closes the last range
}

// EdgeSites are the call sites of the unit edge rows, each row's in (Callable, Op) order: every site, whole.
type EdgeSites struct {
	Callable []uint32 // the calling callable's unit-wide index
	Op       []uint32 // the call op in its body
	Exact    []uint8  // 1 for an exact site
}

// FunctionMetrics are function metric rows: one row per callable of the unit with a body, in unit-wide callable
// order (row i is callable i of the unit's call layer). They hold what link knows of a callable; its cyclomatic
// complexity, nesting and lines are in its derived head and are not copied here.
type FunctionMetrics struct {
	Class  []CodeClass    // class of the callable's file: the callable class column
	Kind   []CallableKind // what the callable is
	Params []uint32       // parameters its signature declares (a receiver is not a parameter; a variadic one is one)
	FanOut []uint32       // distinct callables of the repository it calls exactly: static call rows to one declaration
}

// AggregateFiles are file rows: per (language, file class) the files of the unit and their lines. Sorted by
// (Lang, Class).
type AggregateFiles struct {
	Lang     []LanguageID // language of the files
	Class    []CodeClass  // their class
	Files    []uint64     // files
	Lines    []uint64     // their lines
	NonBlank []uint64     // their lines holding anything but white space
}

// CallCensus are call census rows: per (language, class of the calling file, kind) the unit's call rows and the
// call sites they leave. A site whose callee name has several declarations under different conditions has one row
// per declaration and is one site. Sorted by (Lang, Class, Kind).
type CallCensus struct {
	Lang  []LanguageID     // language of the calling file
	Class []CodeClass      // class of the calling file
	Kind  []CallCensusKind // what the rows reach
	Calls []uint64         // call rows
	Sites []uint64         // distinct call ops the rows leave
}

// EffectRows are effect rows: per (class of the calling file, label kind, library) the unit's call ops a catalogue
// rule labels. Library is the package path of the labelled callee. A site whose callee identity is open (a name
// only, a stub of another version) is a site and is counted in Open too. Sorted by (Class, Kind, Library text), one
// row per key.
type EffectRows struct {
	Class     []CodeClass // class of the calling file
	Kind      []LabelKind // the label
	Library   []StrIx     // package path of the labelled callee
	Sites     []uint64    // labelled call ops
	Callables []uint64    // distinct callables holding them
	Open      []uint64    // of Sites, those whose callee identity is open
	Off       []uint32    // per row its first row of EffectSites; one more entry closes the last range
}

// EffectSites are the call ops of the effect rows, each row's in (Callable, Op) order: every site, whole.
type EffectSites struct {
	Callable []uint32 // the calling callable's unit-wide index
	Op       []uint32 // the labelled op in its body
	Open     []uint8  // 1 when the callee identity is open
}

// InputReads are the unit's reads of a library type's member or a library's package variable whose value a
// catalogue member rule states comes from outside the program (catalog.MemberRule.Input: os.Args, process.argv), in
// (Callable, Op) order, one row per read and source.
type InputReads struct {
	Callable []uint32      // the reading callable's unit-wide index
	Op       []uint32      // the read op in its body
	Source   []InputSource // where the value comes from
}

// Demand are demanded library callees: each callee of a dependency module that a call looked up in the
// catalogue and found no rule for, with the module version selected for the calling unit's module: the callees a
// library slice starts from. Sorted by the text of (Ecosystem, Module, Version, Pkg, Recv, Name), one row per key.
// A unit's portion counts its own call ops; the generation aggregate holds the fold (sites summed).
type Demand struct {
	Ecosystem []StrIx // the dependency's ecosystem as its language names it ("go", "npm", …)
	Module    []StrIx // its module path or package name
	Version   []StrIx // the selected version; the empty string when no lock entry selects one
	Pkg       []StrIx // the callee's package (its identity is catalog.Callee's)
	Recv      []StrIx // its receiver type; the empty string for a function
	Name      []StrIx // its name
	// Reason: ReasonUnpinned when no version is selected (no slice of the dependency is imported);
	// ReasonInvalid otherwise.
	Reason []Reason
	Sites  []uint64 // call ops demanding it
}

// UnclassifiedLibraries are unclassified library rows: per (class of the calling file, library) how many of the
// unit's call ops reach declarations outside the repository with no catalogue label on the op. Counts only: the
// sites are the unit's call rows. Sorted by (Class, Library text), one row per key.
type UnclassifiedLibraries struct {
	Class   []CodeClass // class of the calling file
	Library []StrIx     // package path of the callee
	Sites   []uint64    // call ops without a label reaching it
}

// KeyState is how the key of an environment read is written at the reading call.
type KeyState uint8

// Key states.
const (
	KeyStateInvalid   KeyState = iota // zero value; never stored
	KeyStateLiteral                   // a string constant: KeyReads.Text is the key
	KeyStateParameter                 // the calling callable's own parameter, never written in its body: KeyReads.Param is its position
	KeyStateOther                     // any other value: KeyReads.Arg names the operand
)

// KeyReads are key-read rows: one row per call op that reads an environment variable by a key argument (a catalogue
// rule names the argument), in (Callable, Op) order. What the key is beyond the reading body is not decided here:
// Arg names the operand for a value query.
type KeyReads struct {
	Class    []CodeClass // class of the calling file
	State    []KeyState  // how the key is written
	Text     []StrIx     // KeyStateLiteral: the key; NoStr otherwise
	Param    []uint32    `none:"index"` // KeyStateParameter: the parameter's position; NoIndex otherwise
	Callable []uint32    // the reading callable's unit-wide index
	Op       []uint32    // the reading call op in its body
	Arg      []uint32    `none:"index"` // the op of the key operand in that body; NoIndex when the call's arguments are not known
	Library  []StrIx     // package path of the reading callee
	Open     []uint8     // 1 when the callee identity is open
}

// TagKeys are tag-key rows: one row per struct field whose tag, under a catalogue rule for environment
// configuration, binds the field to a variable name. They are tag keys, kept apart from the key reads of calls.
// Sorted by (Class, Key text, Type, Field).
type TagKeys struct {
	Class []CodeClass // class of the declaring file
	Key   []StrIx     // the variable name the tag binds
	Type  []KeyHash   // the struct's type declaration
	Field []KeyHash   // the field declaration
	// Default is the field's default value, the whole value of its default tag (envDefault), when the variable is
	// not set; NoStr where the field states none, and on a TagPrefix row. Empty in a generation written before it was
	// recorded.
	Default []StrIx
	// Role is what Key is: TagName the variable's name, TagPrefix the prefix of the variables of the fields of the
	// field's struct (envPrefix). Empty in a generation written before it was recorded, whose rows are all TagName.
	Role []TagRole
}

// TagRoleOf is row i's role: TagName in a generation that did not record roles.
func (t *TagKeys) TagRoleOf(i int) TagRole {
	if len(t.Role) == 0 {
		return TagName
	}
	return t.Role[i]
}

// TestShapes are test shape rows, in unit-wide callable order, with what Bodies states. With TestShapeBodiesNested:
// one row per callable the language's test runner calls by its declaration (a test, a benchmark, a fuzz target, an
// example) and per callable declared in a test file (a callback a test framework registers, a subtest, a helper),
// each with the labelled ops of its body and of the closures declared inside it, at any depth (a test's subtests and
// callbacks are part of it). What a helper it calls does is found by reach, not counted here.
type TestShapes struct {
	Bodies   TestShapeBodies // what the rows count; zero: written before the model stated it
	Callable []uint32        // the callable's unit-wide index
	Role     []CallableRole  // what the runner calls it as by its declaration; RoleNone for any other callable
	Asserts  []uint32        // ops labelled as assertions
	Doubles  []uint32        // ops labelled as test doubles
	Sleeps   []uint32        // ops labelled as sleeps
}

// TestShapeBodies is what a unit's test shape rows count (TestShapes.Bodies).
type TestShapeBodies uint8

// Test shape bodies.
const (
	TestShapeBodiesInvalid TestShapeBodies = iota // zero value; never stored: rows written before the model stated it, one per callable the runner calls by its declaration with the labelled ops of its own body only; a reader answers its counts as not recorded
	TestShapeBodiesNested                         // a row per callable the runner calls by its declaration and per callable of a test file, counting its body and the closures declared inside it at any depth
)

// AggregateCounts are a unit's fixed counts.
type AggregateCounts struct {
	Exported             uint64 // production functions callable from outside the repository
	TestFiles            uint64 // test files
	TestFilesWithoutCase uint64 // test files declaring no callable the test runner calls
	TestCases            uint64 // callables the test runner calls
}
