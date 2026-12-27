package model

// DeclaredExpansions is what a fragment states of the ops its macro expansions produced (FileHeader.Expansions).
type DeclaredExpansions uint8

// Declared expansions.
const (
	// DeclaredExpansionsInvalid: zero value; never stored by a current front end: a fragment that holds it was written
	// before the model stated it, and whether a macro's definition wrote an op is not recorded
	DeclaredExpansionsInvalid DeclaredExpansions = iota
	// DeclaredExpansionsFlagged: the ops an expansion produced carry OpExpanded, with no Expansions row (Rust: which
	// macro and which expansion wrote an op is not recorded)
	DeclaredExpansionsFlagged
	// DeclaredExpansionsStated: every op whose own token a macro's definition spells (the token is no argument the
	// invocation passed) has its Expansions row and carries OpExpanded; an op with no row was written in the file it
	// stands in (directly, or as an argument of a macro invocation written there). A language with no macros states it
	// with no rows.
	DeclaredExpansionsStated
)

// Expansions is a Body's side table of the ops a macro expansion produced (a C or C++ preprocessor macro): one row
// per op whose own token the macro's definition spells, rows sorted by Op without repeats. The op's Site is the
// outermost invocation's, as for every op of an expansion (OpExpanded); the row says which macro wrote it and
// where in that macro's definition its token is, so a comparison a definition writes is told from one the file
// writes, and two ops of one expansion from two expansions.
type Expansions struct {
	Op    []OpIx  // the op
	Macro []StrIx // the macro whose definition spells the op's token
	// File is the repository-relative path of the file holding that definition; NoStr for a definition outside the
	// repository (a system or library header)
	File []StrIx
	At   []uint32 // byte offset of the op's token in File's content (0 when File is NoStr)
	Line []uint32 // the line of that token in File, from 1 (0 when File is NoStr)
	// Expansion numbers the body's expansions from 0 in the order of their first row: the rows of one expansion of a
	// macro (its definition's tokens as one invocation substituted them) share it; another invocation of the same
	// macro, or a macro another expansion invokes, has its own
	Expansion []uint32
}

// ExpansionOf is the Expansions row of op i, or -1 when it has none.
func (b *Body) ExpansionOf(i OpIx) int {
	e := &b.Expansions
	lo, hi := 0, len(e.Op)
	for lo < hi {
		m := (lo + hi) / 2
		switch {
		case e.Op[m] < i:
			lo = m + 1
		case e.Op[m] > i:
			hi = m
		default:
			return m
		}
	}
	return -1
}
