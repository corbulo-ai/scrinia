// Declarations of github.com/jackc/pgx/v5/pgconn/ctxwatch at v5.8.0 (declarations only, no body).

package ctxwatch

import (
	p1 "context"
	p0 "sync"
)

type ContextWatcher struct {
	handler           Handler
	unwatchChan       chan struct{}
	lock              p0.Mutex
	watchInProgress   bool
	onCancelWasCalled bool
}

func (*ContextWatcher) Watch(ctx p1.Context)
func (*ContextWatcher) Unwatch()

type Handler interface {
	HandleCancel(canceledCtx p1.Context)
	HandleUnwatchAfterCancel()
}

func NewContextWatcher(handler Handler) *ContextWatcher
