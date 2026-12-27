package spawn

import (
	"context"
	"time"

	"example.com/fanout"
)

// Poll starts a closure through fanout.Start.
func Poll(ctx context.Context) *fanout.Task {
	return fanout.Start(ctx, "poll", func(context.Context) error {
		hits++
		return nil
	})
}

// Tick runs a closure through fanout.Every.
func Tick(ctx context.Context) *fanout.Task {
	return fanout.Every(ctx, "tick", time.Second, func(context.Context) {
		hits--
	})
}
