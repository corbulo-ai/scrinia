package model

// DeclaredAbstracts is what a fragment states of which of its types are abstract (FileHeader.Abstracts).
type DeclaredAbstracts uint8

// Declared abstracts.
const (
	// DeclaredAbstractsInvalid: zero value; a fragment that holds it does not state it (written before the model did, a
	// language whose translation states no such thing, a contract known by its ABI): a type without DeclAbstract may
	// be abstract
	DeclaredAbstractsInvalid DeclaredAbstracts = iota
	// DeclaredAbstractsStated: every type the source declares abstract is flagged DeclAbstract; one without the flag is not
	DeclaredAbstractsStated
)
