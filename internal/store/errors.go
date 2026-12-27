package store

import (
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Typed errors. Every failure to read a blob is one of these; a reader never gets a view of a blob that failed.
var (
	// ErrCorrupt: the bytes are not a well-formed blob (truncated, bit-flipped, inconsistent sizes).
	ErrCorrupt = errors.New("corrupt blob")
	// ErrHostOrder: the host is not little-endian, or the blob does not declare little-endian order.
	ErrHostOrder = errors.New("byte order not supported")
	// ErrAddress: the bytes do not hash to the address they were stored or fetched under.
	ErrAddress = errors.New("blob address mismatch")
	// ErrTooLarge: a count or offset does not fit its stored width (the model's checked narrowing's error).
	ErrTooLarge = model.ErrTooLarge
	// ErrNotFound: no blob, section or generation under that name.
	ErrNotFound = errors.New("not found")
	// ErrProjectInUse: a project's directory is not removed while a reader or a writer holds a live lease in it.
	ErrProjectInUse = errors.New("project in use")
	// ErrNeedsReindex: the generation predates named columns (wrapped in an *UnnamedError), or stores a kind this
	// reader must interpret under a name it does not know (an *UnknownKindError): it is re-indexed once. A generation
	// of any other format, layout or model version is read by its names.
	ErrNeedsReindex = errors.New("needs re-index")
	// ErrAbsent: the facts asked for are absent because the unit that computes them failed alone. Returned
	// wrapped in an *AbsentError naming the unit and the failure's reason.
	ErrAbsent = errors.New("absent")
)

// AbsentError is a read of facts a failed unit would have computed: the unit failed alone and its outputs are
// typed Absent.
type AbsentError struct {
	What   string       // what was read ("link facts of unit 3")
	Reason model.Reason // the failure's reason
}

func (e *AbsentError) Error() string { return fmt.Sprintf("%s: %v (%v)", e.What, ErrAbsent, e.Reason) }

// Unwrap makes errors.Is(err, ErrAbsent) hold.
func (e *AbsentError) Unwrap() error { return ErrAbsent }

// ErrUnnamed (an ErrNeedsReindex): the generation predates named columns (NamedFormat): nothing states what its sections hold, so no
// reader but the code that wrote it reads it; it is re-indexed. Returned wrapped in an *UnnamedError.
var ErrUnnamed = fmt.Errorf("the generation predates named columns and must be re-indexed: %w", ErrNeedsReindex)

// UnnamedError is a blob or pointer of a format before NamedFormat: the one generation a reader refuses.
type UnnamedError struct {
	Format int // the format that wrote it
}

func (e *UnnamedError) Error() string {
	return fmt.Sprintf("format %d (named columns start at format %d): %v", e.Format, NamedFormat, ErrUnnamed)
}

// Unwrap makes errors.Is hold for ErrUnnamed, and through it for ErrNeedsReindex (what it asks for).
func (e *UnnamedError) Unwrap() error { return ErrUnnamed }

// ErrUnknownKind (an ErrNeedsReindex): the generation stores, under a name this reader does not know, a kind the
// reader must interpret to hold the graph at all (structuralEnums). Reading by name does not cover a kind removed or
// renamed while stored generations use it, as it does not cover a name whose meaning changed. Returned wrapped in an
// *UnknownKindError.
var ErrUnknownKind = fmt.Errorf("a kind this reader does not know: %w", ErrNeedsReindex)

// UnknownKindError names the enum and the stored value name of a kind the reader does not know.
type UnknownKindError struct {
	Enum string // the model enum
	Name string // the name the generation stores
}

func (e *UnknownKindError) Error() string {
	return fmt.Sprintf("the generation stores %s %s, %v", e.Enum, e.Name, ErrUnknownKind)
}

// Unwrap makes errors.Is hold for ErrUnknownKind, and through it for ErrNeedsReindex.
func (e *UnknownKindError) Unwrap() error { return ErrUnknownKind }

// corrupt wraps ErrCorrupt with what is wrong.
func corrupt(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrCorrupt, fmt.Sprintf(format, args...))
}

// UnboundError is a read of a section of a blob another layout wrote before the names it is read by were bound
// (Generation.bind): which names to read it by is not settled, so it is not read. It is not ErrNeedsReindex: the
// blob is read once its layout's names are bound.
type UnboundError struct {
	Layout [32]byte // the blob's layout stamp
}

func (e *UnboundError) Error() string {
	return fmt.Sprintf("a blob of layout %x is read by its layout's names, and none are bound", e.Layout[:8])
}
