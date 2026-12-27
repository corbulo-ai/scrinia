package fanout

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"
)

// Task is one supervised background goroutine: a ticker, a watcher, a stream
// reader, one side of a pipe. Its panic is recovered, logged with its stack and
// returned by Wait and Stop as a *UnitPanic.
type Task struct {
	name   string
	cancel context.CancelCauseFunc
	done   chan struct{}

	once  sync.Once
	err   error
	cause error // the task context's cause when fn returned: errStopped when Stop's cancel came first
}

// errStopped is the cause Stop cancels a task's context with: it tells Stop's own cancel from a parent's.
var errStopped = errors.New("fanout: task stopped")

// Start runs fn on its own goroutine under a context Stop cancels.
func Start(ctx context.Context, name string, fn func(context.Context) error) *Task {
	taskCtx, cancel := context.WithCancelCause(ctx)
	task := &Task{name: name, cancel: cancel, done: make(chan struct{})}
	go func() {
		defer close(task.done)
		task.err = runTask(taskCtx, name, fn)
		task.cause = context.Cause(taskCtx) // read before done closes: Stop and Wait read it after
	}()
	return task
}

func runTask(ctx context.Context, name string, fn func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			stack := debug.Stack()
			slog.Error("background task panicked", "task", name, "panic", fmt.Sprint(recovered), "stack", string(stack))
			err = &UnitPanic{Lane: "background", Unit: name, Value: recovered, Stack: stack}
		}
	}()
	if fn == nil {
		return fmt.Errorf("background task %s has no function", name)
	}
	return fn(ctx)
}

// Done is closed when the task's function has returned.
func (t *Task) Done() <-chan struct{} { return t.done }

// Wait waits for the task's function to return and returns its error.
func (t *Task) Wait() error {
	<-t.done
	t.once.Do(func() { t.cancel(nil) })
	return t.err
}

// Stop cancels the task's context, waits for its function to return and
// returns its error; a function that returned a cancellation because Stop
// cancelled it returns no error. A cancellation Stop did not cause (the parent
// context's, or one the function met on its own before Stop) is returned, as
// Wait returns it.
func (t *Task) Stop() error {
	t.once.Do(func() { t.cancel(errStopped) })
	<-t.done
	if errors.Is(t.err, context.Canceled) && errors.Is(t.cause, errStopped) {
		return nil
	}
	return t.err
}

// Every runs tick every interval until stopped. Ticks never overlap.
func Every(ctx context.Context, name string, interval time.Duration, tick func(context.Context)) *Task {
	return Start(ctx, name, func(ctx context.Context) error {
		if interval <= 0 {
			return fmt.Errorf("background task %s requires a positive interval, got %s", name, interval)
		}
		if tick == nil {
			return fmt.Errorf("background task %s has no tick", name)
		}
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return nil
			case <-ticker.C:
				tick(ctx)
			}
		}
	})
}
