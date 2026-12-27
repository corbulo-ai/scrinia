package memgraph

import (
	"context"
	"errors"
	"sync"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// slowRead is a read of the store that ends when release is closed, or with its question's context.
type slowRead struct {
	mu      sync.Mutex
	reads   int
	release chan struct{}
}

func (s *slowRead) read(ctx context.Context) (*int, error) {
	s.mu.Lock()
	s.reads++
	n := s.reads
	s.mu.Unlock()
	select {
	case <-s.release:
		return &n, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// TestReadOnce_onlyAValueIsKept: a read that is cancelled, fails or panics is not kept: the next question reads again. A value is kept,
// and a question asked after it with a context that has ended has it.
func TestReadOnce_onlyAValueIsKept(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	var o readOnce[int]
	failed := errors.New("the store failed")
	for _, end := range []error{context.Canceled, context.DeadlineExceeded, failed} {
		_, err := o.get(ctx, func(context.Context) (*int, error) { return new(int), end })
		require.ErrorIs(t, err, end)
	}
	require.Panics(t, func() {
		v, err := o.get(ctx, func(context.Context) (*int, error) { panic("a broken record") })
		t.Error("returned", v, err)
	})
	want := 7
	v, err := o.get(ctx, func(context.Context) (*int, error) { return &want, nil })
	require.NoError(t, err)
	require.Same(t, &want, v)
	ended, cancel := context.WithCancel(ctx)
	cancel()
	v, err = o.get(ended, func(context.Context) (*int, error) { return nil, failed })
	require.NoError(t, err)
	require.Same(t, &want, v)
}

// TestReadOnce_concurrentQuestions: questions asked while one reads wait for its read and share it.
func TestReadOnce_concurrentQuestions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o readOnce[int]
		s := &slowRead{release: make(chan struct{})}
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				v, err := o.get(t.Context(), s.read)
				if assert.NoError(t, err) {
					assert.Equal(t, 1, *v)
				}
			})
		}
		synctest.Wait() // one reads, seven wait
		close(s.release)
		wg.Wait()
		require.Equal(t, 1, s.reads)
	})
}

// TestReadOnce_waitersKeepTheirOwnQuestion: the question reading is cancelled while others wait for it: it alone has the cancellation,
// one of the others reads, and all of them have what it read. A waiting question that is cancelled itself ends then, while the read
// it waits for goes on.
func TestReadOnce_waitersKeepTheirOwnQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var o readOnce[int]
		s := &slowRead{release: make(chan struct{})}
		ask := func(ctx context.Context, end *error, v **int) func() {
			return func() { *v, *end = o.get(ctx, s.read) }
		}
		var wg sync.WaitGroup
		var ends [4]error
		var got [4]*int
		first, cancelFirst := context.WithCancel(t.Context())
		defer cancelFirst()
		wg.Go(ask(first, &ends[0], &got[0]))
		synctest.Wait() // the first reads
		wg.Go(ask(t.Context(), &ends[1], &got[1]))
		wg.Go(ask(t.Context(), &ends[2], &got[2]))
		synctest.Wait() // the two wait for it
		cancelFirst()
		synctest.Wait() // one of the two reads, the other waits for it
		require.ErrorIs(t, ends[0], context.Canceled)
		require.Equal(t, 2, s.reads)
		last, cancelLast := context.WithCancel(t.Context())
		defer cancelLast()
		ended := make(chan struct{})
		go func() {
			defer close(ended)
			ask(last, &ends[3], &got[3])()
		}()
		synctest.Wait()
		cancelLast()
		<-ended // though the read it waited for still runs
		require.ErrorIs(t, ends[3], context.Canceled)
		close(s.release)
		wg.Wait()
		for _, i := range []int{1, 2} {
			require.NoError(t, ends[i])
			require.Equal(t, 2, *got[i])
		}
		require.Equal(t, 2, s.reads)
	})
}
