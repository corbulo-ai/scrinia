package model

// OpIx is the row of an op in its Body's Ops table.
type OpIx uint32

// ValIx names a value: the row of the op that produces it. Every value has exactly one defining op (parameters,
// the receiver and captures enter as ops in the entry block), so a value needs no table of its own.
type ValIx = OpIx

// BlockIx is the row of a block in its Body's Blocks table. Block 0 is the entry block.
type BlockIx uint32

// LocalIx is the row of a local storage slot in its Body's Locals table.
type LocalIx uint32

// SymIx is the row of a symbolic reference in its fragment's Syms table.
type SymIx uint32

// TypeIx is the row of a type in its fragment's Types table.
type TypeIx uint32

// LitIx is the row of a literal in its fragment's Lits table.
type LitIx uint32

// StrIx is the row of a string in its fragment's Strings pool.
type StrIx uint32

// DeclIx is the row of a declaration in its file fragment's Decls table.
type DeclIx uint32

// CondIx is the row of a presence condition in its fragment's Conds table.
type CondIx uint32

// OpaqueIx is the row of a not-modeled record in its fragment's Opaques table.
type OpaqueIx uint32

// RegionIx is the row of a structured control region in its Body's Regions table.
type RegionIx uint32

// Sentinels: the "none" value of each index type. They are the all-ones value so that a zeroed column never reads
// as "none" by accident.
const (
	NoOp     OpIx     = ^OpIx(0)     // no op / no value
	NoBlock  BlockIx  = ^BlockIx(0)  // no block
	NoLocal  LocalIx  = ^LocalIx(0)  // no local
	NoSym    SymIx    = ^SymIx(0)    // no symbol
	NoType   TypeIx   = ^TypeIx(0)   // no type: the op yields no value, or the column does not apply
	NoLit    LitIx    = ^LitIx(0)    // no literal
	NoStr    StrIx    = ^StrIx(0)    // no string
	NoDecl   DeclIx   = ^DeclIx(0)   // no declaration (e.g. the parent of a top-level declaration)
	NoCond   CondIx   = ^CondIx(0)   // unconditional: present in every build configuration
	NoOpaque OpaqueIx = ^OpaqueIx(0) // no not-modeled record
	NoRegion RegionIx = ^RegionIx(0) // no region (a block no protected region holds; a region without a parent)
)

// IndexNones are the "none" values of the index types: a column or field of one of these types that a generation
// does not store reads as its none, never as row 0 (a real reference).
func IndexNones() []any {
	return []any{NoOp, NoBlock, NoLocal, NoSym, NoType, NoLit, NoStr, NoDecl, NoCond, NoOpaque, NoRegion}
}

// Span is a contiguous run of rows [Off, Off+N) in another column.
type Span struct {
	Off uint32 // first row
	N   uint32 // number of rows
}
