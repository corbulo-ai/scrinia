package model

// OpaqueKind is what a not-modeled record stands for (primitive family A8).
type OpaqueKind uint8

// Not-modeled kinds.
const (
	OpaqueInvalid   OpaqueKind = iota // zero value; never stored
	OpaqueRegion                      // U1 code present but not translated
	OpaqueCall                        // U2 a call whose callee behaviour is unknown
	OpaqueValue                       // U3 a value whose relation to its operands is unknown
	OpaqueSyntaxGap                   // U5 a parse error the parser recovered from
	OpaqueTruncated                   // U6 work stopped at a budget; the irreducible unit is named
)

// Layers is the set of layers a not-modeled record leaves open.
type Layers uint8

// Open layers.
const (
	LayerControl Layers = 1 << iota // control flow inside the span is unknown
	LayerValue                      // value flow through the span is unknown
	LayerCall                       // calls made inside the span are unknown
	LayerDecl                       // declarations made by the span are unknown: it may declare types, members or implementations the index does not see (an unexpanded macro)
)

// ConstructID names a row of a language's construct table by number, never by syntax name.
type ConstructID struct {
	Lang LanguageID // language
	Row  uint16     // construct table row
}

// Opaques is a fragment's table of not-modeled records. Each is a recorded fact about what is missing.
type Opaques struct {
	Kind      []OpaqueKind  // kind
	Reason    []Reason      // why
	Construct []ConstructID // construct table row of the source construct
	Open      []Layers      // layers left open
	Site      []Site        // anchor
	Sym       []SymIx       // the callee or member the record names (an OpaqueCall's callee); NoSym if none
	Op        []OpIx        // the op standing for the record in its body; NoOp for a file-level record
}
