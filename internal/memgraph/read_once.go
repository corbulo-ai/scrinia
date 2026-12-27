package memgraph

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
)

// readOnce is a value the held graph reads from the store on the first question that needs it and keeps for its life.
// Questions asking it at once share one read. Only a value is kept: a read that ends with an error (its question was
// cancelled, the store failed) is that question's alone, and the next one reads again.
type readOnce[T any] struct {
	kept atomic.Pointer[T] // read without the lock: a question asks at every call it follows
	mu   sync.Mutex
	// reading is closed when the read running now ends; nil: none runs
	reading chan struct{}
}

// get is the value kept, or else what read returns. A question that finds another's read running waits for it, until
// its own ctx ends, and reads itself where that one failed. read returns no nil value without an error.
func (o *readOnce[T]) get(ctx context.Context, read func(context.Context) (*T, error)) (*T, error) {
	for {
		if v := o.kept.Load(); v != nil {
			return v, nil
		}
		other, mine := o.turn()
		if mine != nil {
			return o.readNow(ctx, mine, read)
		}
		if other == nil {
			continue // kept since it was looked for above
		}
		select {
		case <-other:
		case <-ctx.Done():
			return nil, fmt.Errorf("memgraph: waiting for another question's read of the store: %w", ctx.Err())
		}
	}
}

// turn is the read another question runs, or else the caller's own to run; both nil where the value is kept.
func (o *readOnce[T]) turn() (other, mine chan struct{}) {
	o.mu.Lock()
	defer o.mu.Unlock()
	switch {
	case o.kept.Load() != nil:
		return nil, nil
	case o.reading != nil:
		return o.reading, nil
	}
	o.reading = make(chan struct{})
	return nil, o.reading
}

// readNow runs the caller's read and ends its turn, also where read panics: nothing is kept then.
func (o *readOnce[T]) readNow(ctx context.Context, ended chan struct{}, read func(context.Context) (*T, error)) (v *T, err error) {
	defer func() {
		o.mu.Lock()
		defer o.mu.Unlock()
		if err == nil && v != nil {
			o.kept.Store(v)
		}
		o.reading = nil
		close(ended)
	}()
	return read(ctx)
}
