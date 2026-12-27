package model

// LitKind is the kind of a literal constant (primitive V1).
type LitKind uint8

// Literal kinds.
const (
	LitInvalid   LitKind = iota // zero value; never stored
	LitBool                     // Bits is 0 or 1
	LitInt                      // Bits holds the two's-complement value if it fits 64 bits; Text holds the exact value
	LitFloat                    // Bits holds the IEEE-754 binary64 value; Text holds the exact value
	LitImaginary                // Text holds the exact value
	LitRune                     // Bits holds the code point
	LitString                   // Text holds the decoded value (the empty string too: never NoStr)
	LitNil                      // the language's absent value (nil, null, None)
	LitUndefined                // the language's undefined value, distinct from LitNil
	LitRegex                    // a regular expression literal; Text holds it as written, delimiters and flags included
)

// Lits is a fragment's literal table.
type Lits struct {
	Kind []LitKind // kind
	Bits []uint64  // fixed-width value (see LitKind)
	Text []StrIx   // exact value as text; NoStr if Bits is exact
}
