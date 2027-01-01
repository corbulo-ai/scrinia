package model

// Body is one callable's translated body: the unit a translator emits per function and the store maps in place.
// Every index inside it is a row of one of its own tables.
type Body struct {
	Locals         Locals         // local storage slots
	Ops            Ops            // ops, contiguous per block
	Operands       []Operand      // variable-length operands of ops and block exits
	Blocks         Blocks         // blocks; 0 is the entry
	Succs          Succs          // control successors of blocks
	Regions        Regions        // structured control regions
	CallArgs       CallArgs       // spread arguments of calls that are not the last operand
	Syms           Syms           // references to declarations outside the body
	Types          Types          // types used by the body
	TypeMembers    TypeMembers    // members of those types
	Lits           Lits           // literal constants
	Strings        Strings        // string pool
	Opaques        Opaques        // not-modeled records
	Unresolveds    Unresolveds    // references that resolved to nothing
	Expansions     Expansions     // the ops a macro's definition wrote
	Discards       Discards       // the values the program discards by name
	InterfaceTurns InterfaceTurns // the interfaces whose values become another interface's
	Prints         Prints         // the methods that calls run of the values they print
}

// FileFragment is one file's translated declarations.
type FileFragment struct {
	Header      FileHeader      // the file
	Stamp       Stamp           // producing versions
	Catalogue   CatalogueStamps // catalogue packages the fragment's facts depend on
	LineStarts  []uint32        // byte offset of the start of each line
	Decls       Decls           // declarations
	Callables   Callables       // callables with bodies
	Attributes  Attributes      // unevaluated attributes
	Conds       Conds           // presence conditions
	Syms        Syms            // references to declarations outside the file
	Types       Types           // types used by declarations
	TypeMembers TypeMembers     // members of those types
	Lits        Lits            // constant values
	Strings     Strings         // string pool
	Opaques     Opaques         // not-modeled records
	Unresolveds Unresolveds     // references that resolved to nothing
	Data        DataEntries     // the keys a data file states (a format's file; empty for source)
	DataRefs    DataRefs        // what those keys' values and imports refer to
	Scopes      DataScopes      // the parts of a deployment those keys apply to
	Visibility  Visibilities    // the visibilities declarations state
	Effects     StateEffects    // the state effects callables declare
	Overrides   Overrides       // the bases overriding members name
	Slots       StorageSlots    // the places of state variables, per holding type
	Bases       StorageBases    // the stated storage base slots of types
	UsingFor    UsingFor        // member attachments to types
	// Schema are the persisted-schema steps the file states (a migration's statements, a model's declaration), in
	// order; SchemaConstraints the constraints they add; SchemaNames the names their spans hold
	Schema            SchemaSteps
	SchemaConstraints SchemaConstraints // the constraints the schema steps add
	SchemaNames       []StrIx           // the names the schema tables' spans hold
}
