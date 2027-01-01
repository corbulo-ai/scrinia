package typescript

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// TestFileReads: a file that many ask for at once is read once, for all of them.
func TestFileReads(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	r := &fileReads{by: map[string]*fileRead{}}
	var opened atomic.Int64
	open := func() ([]byte, error) {
		opened.Add(1)
		return []byte("exports.a = function (x) { return x };\n"), nil
	}
	sideBySide(t, 8, 64, func(ctx context.Context, i int) error {
		f, err := r.read(ctx, l, fmt.Sprintf("f%d.js", i%4), open)
		if err != nil || f.err != nil || f.h == nil || f.s == nil || f.b == nil {
			return fmt.Errorf("%v %v", err, f)
		}
		return nil
	})
	require.Equal(t, int64(4), opened.Load())
}

// sideBySide runs n units of work at width.
func sideBySide(t *testing.T, width, n int, work func(ctx context.Context, i int) error) {
	t.Helper()
	lim, err := capacity.Effective(4<<30, width)
	require.NoError(t, err)
	units := make([]capacity.Unit, n)
	for i := range units {
		units[i] = capacity.Unit{Name: fmt.Sprint(i)}
	}
	require.NoError(t, capacity.Ordered(t.Context(), lim, capacity.ResolveMemory, "summary reads", units, nil,
		func(ctx context.Context, i int) (struct{}, error) { return struct{}{}, work(ctx, i) }, func(int, struct{}) error { return nil }))
}

// TestFileReads_cancelled: one that is cancelled while it reads, or waits, ends with its context's error and leaves nothing
// behind: the next reads the file.
func TestFileReads_cancelled(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	r := &fileReads{by: map[string]*fileRead{}}
	ctx, cancel := context.WithCancel(t.Context())
	begun, end := make(chan struct{}), make(chan struct{})
	first := make(chan error, 1)
	go func() {
		_, err := r.read(ctx, l, "a.js", func() ([]byte, error) { close(begun); <-end; return []byte("a();"), nil })
		first <- err
	}()
	<-begun
	waiter, stop := context.WithCancel(t.Context())
	stop()
	_, err = r.read(waiter, l, "a.js", nil)
	require.ErrorIs(t, err, context.Canceled, "it does not wait for the other")
	second := make(chan error, 1)
	go func() {
		f, err := r.read(t.Context(), l, "a.js", func() ([]byte, error) { return []byte("b();"), nil })
		if err == nil && string(f.data) != "b();" {
			err = errors.New("the reading that was given up was used")
		}
		second <- err
	}()
	cancel()
	close(end)
	require.ErrorIs(t, <-first, context.Canceled)
	require.NoError(t, <-second)
}

// TestFileReads_panics: a panic of a reading is told to each that asked for the file, and stops none of the others.
func TestFileReads_panics(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	r := &fileReads{by: map[string]*fileRead{}}
	sideBySide(t, 8, 16, func(ctx context.Context, i int) error {
		f, err := r.read(ctx, l, fmt.Sprintf("f%d.js", i%2), func() ([]byte, error) {
			if i%2 == 0 {
				panic("reader broke")
			}
			return []byte("a();"), nil
		})
		if err != nil {
			return err
		}
		var pe *capacity.PanicError
		if errors.As(f.err, &pe) != (i%2 == 0) {
			return fmt.Errorf("file %d: %v", i%2, f.err)
		}
		return nil
	})
}
