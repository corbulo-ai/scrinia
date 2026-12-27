package model

// StorageSpace is the address space a state variable's slot is in.
type StorageSpace uint8

// Storage spaces.
const (
	StorageSpaceInvalid   StorageSpace = iota // zero value; never stored
	StorageSpaceStorage                       // persistent storage of the instance
	StorageSpaceTransient                     // transient storage, cleared when the transaction ends
)

// Word is a 256-bit unsigned value, big-endian (a storage slot number).
type Word [32]byte

// StorageSlots is a file fragment's table of state variable places: for every type of the file whose instances hold
// state, one row per variable it holds, inherited ones included, in layout order (a variable's place is a fact of
// the type holding it: a base's variable moves when other bases precede it). A type whose layout is not known has
// one row: Var NoSym, Slot and Offset zero, Why the reason (a base or a type that does not resolve, an unevaluated
// size or base slot).
type StorageSlots struct {
	Holder []DeclIx       // the type declaration holding the variable
	Var    []SymIx        // the variable: its field symbol (declared in the holder or in a base); NoSym for an unknown layout
	Slot   []Word         // its slot
	Offset []uint8        // its byte offset within the slot
	Space  []StorageSpace // the space the slot is in
	Why    []Reason       // why the layout is not known; ReasonInvalid when it is
}

// StorageBases is a file fragment's table of declared storage base slots: a type whose layout starts at a stated slot
// (rather than slot 0) has one row; Why is NotBuilt-like when the stated slot is an expression not evaluated (Slot
// zero).
type StorageBases struct {
	Holder []DeclIx // the type declaration
	Slot   []Word   // its first storage slot
	Why    []Reason // why the slot is not known; ReasonInvalid when it is
}
