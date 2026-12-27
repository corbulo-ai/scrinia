package model

// CodeOrigin is where a build unit's code comes from: the repository indexed, or a library slice — the
// part of a dependency's source at the locked version that the repository's calls reach, imported into the
// repository's generation. Every node of a unit has its unit's origin: one attribute, set when the unit is
// translated, never inferred later.
type CodeOrigin uint8

// Origin kinds.
const (
	CodeOriginInvalid    CodeOrigin = iota // zero value; never stored
	CodeOriginRepository                   // the repository's own code (a vendored copy in the checkout included)
	CodeOriginLibrary                      // a dependency's code imported as a library slice; the unit names the library
)
