package model

// Basis is the kind of evidence a fact rests on.
type Basis uint8

// Bases, from the most to the least direct evidence about the source.
const (
	BasisInvalid       Basis = iota // zero value; never stored
	BasisSyntax                     // read off the syntax tree alone
	BasisResolved                   // needs name resolution (which declaration a name denotes)
	BasisTyped                      // needs type information
	BasisCatalogue                  // comes from a catalogue rule shipped in code
	BasisConvention                 // comes from a naming or path convention
	BasisNameHeuristic              // comes from a word in a name; a lead, not a proof
	BasisLLM                        // comes from a cached, provenance-carrying model classification
	BasisDerived                    // computed by link or derive from other stored facts; see Provenance.Weakest
)
