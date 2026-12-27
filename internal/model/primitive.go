package model

// StorageShape is where a primitive of the language-neutral catalogue (MODEL-primitives.md, 130 primitives in 8
// families) lives in this model.
type StorageShape uint8

// Storage shapes.
const (
	ShapeInvalid     StorageShape = iota // zero value; never in the table
	ShapeDeclaration                     // a declaration row, a declaration column or a file / build unit header
	ShapeOp                              // an op kind, an op sub-kind or an op column
	ShapeBlockExit                       // a block exit kind, or the block table itself
	ShapeRegion                          // a structured control region kind
	ShapeEdge                            // an edge kind
	ShapeLabel                           // a label kind (catalogue-attached role on an op)
	ShapeWiringRow                       // a row of a wiring table
	ShapeRecord                          // a typed table of its own (types, conditions, not-modeled, unresolved)
	ShapeDerived                         // computed by derive and stored in the derived blob
	ShapeDeferred                        // not used by the languages built so far; declared when a language needs it
	ShapeReaderSide                      // a judgement role: never stored; the reader's role table carries it (Note names where)
	ShapePending                         // not stored yet: a named later piece stores it (Note says which)
)

// Producer is the step that stores a primitive's element: the earliest step that has all its inputs.
type Producer uint8

// Producers.
const (
	ProducerInvalid   Producer = iota // zero value; never in the table
	ProducerNone                      // nothing stores it: the row is deferred, reader-side or pending
	ProducerTranslate                 // translate (one file, with types), including the language packages
	ProducerLink                      // link (between declarations and build units)
	ProducerDerive                    // derive per function (one body)
	ProducerAcross                    // derive across (one body, through memory)
	ProducerCatalogue                 // a catalogue rule (per library), attached by the registry
	ProducerPublish                   // publication (generation-wide tables written once per generation, from its published parts)
)

// Followed is the Backward or Forward column of a row the reader follows in that direction. Any other value is
// "deferred: " and a one-line reason.
const Followed = "yes"

// Primitive is one row of the primitive catalogue: its id, its name, the model element that implements it, the
// step that stores that element and whether the reader follows it in each direction. It is code-side metadata,
// never stored.
type Primitive struct {
	ID         string       // catalogue id (D1…U6)
	Name       string       // catalogue name
	Shape      StorageShape // where it lives
	Element    string       // the model identifier that implements it; "" when deferred, reader-side or pending
	Note       string       // for a reader-side or pending primitive: where it is carried, or which piece stores it
	ProducedBy Producer     // the step that stores Element; ProducerNone when Element is ""
	Backward   string       // Followed when the reader steps back over it; otherwise "deferred: <reason>"
	Forward    string       // Followed when the reader steps forward over it; otherwise "deferred: <reason>"
	// BackwardFixture and ForwardFixture name, for a direction it is followed in, a passing lineage fixture whose
	// answer in that direction exercises it; "" otherwise.
	BackwardFixture, ForwardFixture string
}

// SubRows returns the stored facts below the catalogue's primitives (link rows, facts of derive and derive across),
// each under the primitive whose value it carries.
func SubRows() []Primitive {
	out := make([]Primitive, len(subRows))
	copy(out, subRows)
	return out
}

// Primitives returns the whole catalogue in catalogue order.
func Primitives() []Primitive {
	out := make([]Primitive, len(primitives))
	copy(out, primitives)
	return out
}
