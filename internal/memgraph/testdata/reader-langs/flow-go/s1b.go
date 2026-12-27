package flow

import (
	"context"
	"time"
)

// Stored-flow holes for the behaviour-model slice S1b, read with Function.flow; not fixed by S1.
// Tick: ranging over a ticker's channel keeps a false exit from the range header to the return (G67).
// Wait: ctx.Done() and ctx.Err() break every then question as open_dispatch though a rule covers them (G64).

func Tick(t *time.Ticker, f func()) {
	for range t.C {
		f()
	}
}

func Wait(ctx context.Context, f func()) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}
	f()
	return nil
}
