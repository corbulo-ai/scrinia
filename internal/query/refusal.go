package query

import (
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// RefusalCode is why a question asked wrongly is refused: one typed code each. There is
// no refusal for size or memory.
type RefusalCode string

// The refusal codes.
const (
	InvalidArguments   RefusalCode = "invalid_arguments"   // the query or its arguments do not decode or check
	WrongSubjectKind   RefusalCode = "wrong_subject_kind"  // a handle's kind does not name its node
	UnknownSubject     RefusalCode = "unknown_subject"     // a handle names no node of the generation
	PathNotRelative    RefusalCode = "path_not_relative"   // a path is not relative to the repository root
	FileNotFound       RefusalCode = "file_not_found"      // no file of the generation has the path
	RepositoryRequired RefusalCode = "repository_required" // the question reads one repository and none is named
)

// Refusal is a question refused with its code and the error that says why.
type Refusal struct {
	Code RefusalCode
	Err  error
}

// Refuse is a refusal of code because of err.
func Refuse(code RefusalCode, err error) *Refusal { return &Refusal{Code: code, Err: err} }

func (r *Refusal) Error() string { return fmt.Sprintf("refused (%s): %v", r.Code, r.Err) }

// Unwrap is the error the refusal is for.
func (r *Refusal) Unwrap() error { return r.Err }

// The statuses of the service: not refusals, the generation asked about cannot be read as asked.
var (
	// ErrStale: the handle or answer is of a generation that is no longer the one read; it is never re-resolved.
	ErrStale = errors.New("stale generation")
	// ErrNeedsReindex: the generation was written before named columns, or stores a kind this reader must interpret
	// under a name it does not know; any other version is read by its names.
	ErrNeedsReindex = store.ErrNeedsReindex
)
