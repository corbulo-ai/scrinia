package main

import (
	"context"
)

// a task runner in the shape of fanout.Start: the goroutine it starts runs fn, which is a parameter
type task struct {
	err error
}

func start(ctx context.Context, fn func(context.Context) error) *task {
	t := &task{}
	go func() {
		t.err = fn(ctx)
	}()
	return t
}

var worked, afterwards int

func work()  { worked++ }
func after() { afterwards++ }

// every value start's fn receives is a closure made here: start's goroutine calls it, so the call through fn has a
// closed callee set
func use(ctx context.Context) {
	start(ctx, func(context.Context) error {
		work()
		return nil
	})
	after()
}

// apply calls a function value one of its callers passes from a library: context.WithCancel's cancel function, made
// outside the program, so the callee set of the call is open
func apply(f func()) {
	f()
}

func cancelIt(ctx context.Context) {
	_, cancel := context.WithCancel(ctx)
	apply(cancel)
	apply(after)
}

func main() {
	ctx := context.Background()
	use(ctx)
	cancelIt(ctx)
}
