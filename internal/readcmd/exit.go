package readcmd

import (
	"errors"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The exit statuses of a one-shot command (and of a session that ends on a fault).
const (
	ExitAnswered = 0 // the command was answered
	ExitFault    = 1 // the command could not be answered: a fault of the reader or the process
	ExitRefused  = 2 // the command was asked wrongly: a refusal with its typed code
	ExitStatus   = 3 // the generation cannot be read as asked: stale, or written by another format (needs re-index)
)

// ExitCode is the exit status of a command that ended with err.
func ExitCode(err error) int {
	var r *query.Refusal
	switch {
	case err == nil:
		return ExitAnswered
	case errors.As(err, &r):
		return ExitRefused
	case errors.Is(err, query.ErrStale), errors.Is(err, query.ErrNeedsReindex):
		return ExitStatus
	}
	return ExitFault
}
