package readcmd

import (
	"context"
	"errors"
	"os"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// ErrNobodyReads is why a session ends whose asker is gone.
var ErrNobodyReads = errors.New("the process that asked is gone")

// parentWatch is how often a session looks whether the process that started it still runs.
const parentWatch = time.Second

// WhileAsked is ctx until the process that started the session is gone, when the answers go to a pipe: a question
// running then is cancelled, where it would otherwise go on for as long as it takes with nobody to answer. parent
// gives the parent's id (os.Getppid): it changes when the parent ends. The end of the input says nothing of the kind:
// a session given its questions by a pipe has read to the end before it answers the last. Answers written to a file
// or a terminal are read by somebody else, or later: that session goes on without its parent. A parent that lives on
// and has closed the pipe is not seen here.
func (p Program) WhileAsked(ctx context.Context, out *os.File, parent func() int, every time.Duration) (context.Context, context.CancelCauseFunc) {
	ctx, cancel := context.WithCancelCause(ctx)
	info, err := out.Stat()
	if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
		return ctx, cancel
	}
	asker := parent()
	capacity.Every(ctx, p.Name+" parent watch", every, func(context.Context) {
		if parent() != asker {
			cancel(ErrNobodyReads) // which ends the watch
		}
	})
	return ctx, cancel
}
