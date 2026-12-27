package translate

import "github.com/corbulo-ai/scrinia/internal/model"

// Status is what a construct row does with its construct (G2).
type Status uint8

// Row statuses.
const (
	StatusInvalid         Status = iota // zero value
	StatusModeled                       // translated into model primitives
	StatusDeclarationOnly               // contributes declarations or types only; no body ops
	StatusNotModeled                    // recorded as a not-modeled record with Reason
)

// Row is one construct-table row of a language: a construct in a context and what translation does with it.
type Row struct {
	No     uint16       // stable row number: stored in ConstructID, never reused
	Name   string       // construct · context, for reports and fixtures
	Status Status       // what translation does
	Reason model.Reason // for StatusNotModeled
	Ledger []string     // capability-ledger rows it carries
}

// SymSpec is a symbol by name, interned per fragment.
type SymSpec struct {
	Kind model.SymKind // kind
	Pkg  string        // package path
	Name string        // name
	Recv string        // owning type or callable
	Ord  uint32        // ordinal (closures, repeated local type names)
	// Match is the match key of a method of an anonymous interface (model.Syms.Match); "" otherwise.
	Match string
	// Seal is the sealing package of a sealed method of an anonymous interface (model.Syms.Seal); "" otherwise.
	Seal string
	// Overload is the target's overload key (model.Syms.Overload); "" when its name is that identity.
	Overload string
	Flags    model.SymFlags // model.Syms.Flags
}
