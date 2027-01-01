package gql

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The errors of one field: each nulls its field and is answered beside the data, never
// ending the document. A refusal is the agent's to fix in its query and carries no code, but for the two that a program tells
// apart (CodeNoCallRoles, CodeNameOnly); the others carry a code (extensions.code) a program counts them by.
const (
	// CodeNameOnly: what was asked is of a function of which the graph holds the name alone, such as a library's: it has no body here, so
	// there is no answer to miss.
	CodeNameOnly = "name_only"
	// codeStopped: the document's time bound was reached (Config.Bound). A list that had rows by then holds these and is
	// not complete, and the message names the row that the rest follow after; any other field has no answer.
	codeStopped = "stopped"
	// codeDefect: a stored fact of the generation the field reads is missing or is no value the schema names, so
	// the field has no answer on this generation (defect).
	codeDefect = "defect"
	// codePageEnded: the answer had passed the bytes it may hold (Config.AnswerBytes) when a list's next row was
	// reached: the list's page ends at the rows answered, and the next document reads the rest with rows(after:).
	codePageEnded = "page_ended"
)

// pageEnded is a list page reached past the answer's bound: it ends after shown rows (at least one, so every page
// advances), and its answer is the rows shown; the rest follow with rows(after:). Only a page (a list's rows) ends
// so: any other field is answered whole, its size bounded by the selection that asks it; but __schema and __type, which
// a selection of any size can be asked of, are refused past the bound (introspection.go, describe).
type pageEnded struct {
	limit int64
	shown int
}

func (e *pageEnded) Error() string {
	return fmt.Sprintf("the answer passed its bound of %d bytes: this page ends after %d rows", e.limit, e.shown)
}

// fieldError is an error an agent fixes in its query: it is answered beside the data, never ending the document.
type fieldError struct{ msg string }

func (e *fieldError) Error() string { return e.msg }

func refuse(format string, args ...any) error { return &fieldError{msg: fmt.Sprintf(format, args...)} }

// nameOnlyError refuses what would be read from the body or the callers of a function of which only the name is held (CodeNameOnly).
type nameOnlyError struct{ name, field string }

func (e *nameOnlyError) Error() string {
	return fmt.Sprintf("%s is a callee's name the graph holds no function of (code outside the repository, or a method declared without a body): it has no %s", e.name, e.field)
}

// storedDefect is a field the generation's stored facts leave unanswerable: what the reader found there is missing
// or outside the schema. The field fails alone, loudly, and the rest of the document is answered.
type storedDefect struct{ msg string }

func (e *storedDefect) Error() string { return e.msg }

// defect is the error of a field whose stored facts are missing or no value the schema names.
func defect(format string, args ...any) error {
	return &storedDefect{msg: "the generation's stored facts do not answer this field: " + fmt.Sprintf(format, args...)}
}

// engineError is an error the engine returned while a field was answered: stored rows that disagree, a record that
// names what the generation does not hold. Whichever check of the engine fired, the field has no answer on this
// generation and fails alone, as a stored defect does (codeDefect). The engine's refusals, a stale generation and a
// context's end are not of this kind and keep their own outcome (fieldError reads them first).
type engineError struct{ err error }

func (e *engineError) Error() string {
	return "the generation's stored facts do not answer this field: " + e.err.Error()
}

func (e *engineError) Unwrap() error { return e.err }

// fromEngine is an engine call's answer, its error marked as the engine's.
func fromEngine[T any](v T, err error) (T, error) {
	if err != nil {
		return v, &engineError{err: err}
	}
	return v, nil
}

// gqlError is one error of the response, with the path of the field it belongs to.
type gqlError struct {
	Message    string         `json:"message"`
	Path       []any          `json:"path,omitempty"`
	Extensions *gqlExtensions `json:"extensions,omitempty"`
}

// gqlExtensions carries a field error's code.
type gqlExtensions struct {
	Code string `json:"code"`
}

// fieldError is err as the error of the field at path, or false when err is a fault that ends the document.
func (x *executor) fieldError(ctx context.Context, err error, path []any) (gqlError, bool) {
	var fe *fieldError
	var r *query.Refusal
	var sd *storedDefect
	var ee *engineError
	var no *nameOnlyError
	var st *stoppedAt
	switch {
	case errors.As(err, &no):
		return gqlError{Message: err.Error(), Path: path, Extensions: &gqlExtensions{Code: CodeNameOnly}}, true
	case errors.As(err, &fe), errors.Is(err, ErrStale):
		return gqlError{Message: err.Error(), Path: path}, true
	case errors.Is(err, errKeysOnly):
		return gqlError{Message: err.Error(), Path: path, Extensions: &gqlExtensions{Code: CodeNoCallRoles}}, true
	case errors.As(err, &r):
		return gqlError{Message: r.Error(), Path: path}, true
	case errors.As(err, &sd):
		return gqlError{Message: err.Error(), Path: path, Extensions: &gqlExtensions{Code: codeDefect}}, true
	case x.stopped(ctx, err) && errors.As(err, &st):
		return gqlError{Message: fmt.Sprintf("%s stopped at the time bound of %s: %s", pathText(path), x.bound, st.what),
			Path: path, Extensions: &gqlExtensions{Code: codeStopped}}, true
	case x.stopped(ctx, err):
		return gqlError{Message: fmt.Sprintf("%s stopped at the time bound of %s: it has no answer", pathText(path), x.bound),
			Path: path, Extensions: &gqlExtensions{Code: codeStopped}}, true
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return gqlError{}, false // the caller's cancellation or deadline: its error, no document
	case errors.As(err, &ee):
		return gqlError{Message: err.Error(), Path: path, Extensions: &gqlExtensions{Code: codeDefect}}, true
	}
	return gqlError{}, false
}

// stopped reports whether err is the document's own time bound ending a field: the bound's context has ended and
// the caller's has not (a caller that cancels, or whose own deadline passes, gets its error, not a document).
func (x *executor) stopped(ctx context.Context, err error) bool {
	return x.bound > 0 && errors.Is(err, context.DeadlineExceeded) && ctx.Err() != nil && x.caller.Err() == nil
}

// pathText is a field's path as text: its keys and row numbers joined by dots.
func pathText(path []any) string {
	ps := make([]string, len(path))
	for i, p := range path {
		ps[i] = fmt.Sprint(p)
	}
	return strings.Join(ps, ".")
}
