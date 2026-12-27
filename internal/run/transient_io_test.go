package run

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// Only a deterministic failure is never re-run on an unchanged input key. A unit whose work fails once
// with an environmental I/O error that no code classified (a store read wrapped by fmt.Errorf, as a part read in
// store/publish.go returns it) and then would succeed must run again on the next ModeRun, not be reused as failed.
//
// Control: the same unit failing with a classified transient failure (Fail(ClassTransient, …)) runs again
// (TestRun_failureClasses).
func TestRun_unclassifiedIOErrorIsNotCachedAsFailure(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(1, false)
	p.fail = func(int) error { return fmt.Errorf("reading part blob: %w", syscall.EIO) }
	e := open(t, cfg, ModeRun)
	res := runStep(t, e, p.step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, StateFailed, res[0].State)
	t.Logf("first run: class %v, message %q", res[0].Err.Class, res[0].Err.Message)

	p.fail = nil // the disk is back
	e = open(t, cfg, ModeRun)
	res = runStep(t, e, p.step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, int64(2), p.calls[0].Load(), "the unit runs again once the environment recovers")
	require.Equal(t, StateDone, res[0].State)
}

// classify decides by the failure's source, never by the errno alone.
//   - Reading the checkout (SourceCheckout) is the input's: EACCES, ENOENT, EISDIR, ENAMETOOLONG, ELOOP are
//     deterministic, wrapped or not.
//   - The same errnos from the store (SourceStore: an evicted blob's ENOENT, a swept temporary file) or with no stated
//     source are the environment's: transient.
//   - An environmental errno (I/O, space, process resource limits, the network) is transient whatever its source, the
//     checkout's included; so is a cancelled context; so is a network error.
//   - Control: an error no code classified and that is no I/O stays internal.
func TestClassify_bySource(t *testing.T) {
	checkout := func(e error) error {
		return FromSource(SourceCheckout, fmt.Errorf("reading input.dat: %w", &fs.PathError{Op: "open", Path: "input.dat", Err: e}))
	}
	store := func(e error) error { return FromSource(SourceStore, fmt.Errorf("opening blob ab12: %w", e)) }
	for _, e := range []syscall.Errno{syscall.EACCES, syscall.ENOENT, syscall.EISDIR, syscall.ENAMETOOLONG, syscall.ELOOP} {
		require.Equal(t, ClassDeterministic, classify(checkout(e)).Class, "checkout %v", e)
		require.Equal(t, ClassDeterministic, classify(fmt.Errorf("unit: %w", checkout(e))).Class, "checkout %v, wrapped again", e)
		require.Equal(t, ClassTransient, classify(store(e)).Class, "store %v", e)
		require.Equal(t, ClassTransient, classify(fmt.Errorf("reading part blob: %w", e)).Class, "no stated source %v", e)
	}
	require.Equal(t, ClassTransient, classify(store(errors.New("blob not found"))).Class, "an evicted blob, no errno")
	env := []syscall.Errno{syscall.EIO, syscall.ENOSPC, syscall.EDQUOT, syscall.EROFS, syscall.ESTALE, syscall.EBUSY,
		syscall.EMFILE, syscall.ENFILE, syscall.ENOMEM, syscall.ENOBUFS, syscall.EAGAIN, syscall.EINTR,
		syscall.ETIMEDOUT, syscall.ECONNRESET, syscall.ECONNREFUSED, syscall.ECONNABORTED, syscall.EPIPE}
	for _, e := range env {
		require.Equal(t, ClassTransient, classify(checkout(e)).Class, "checkout %v", e)
		require.Equal(t, ClassTransient, classify(store(e)).Class, "store %v", e)
		require.Equal(t, ClassTransient, classify(fmt.Errorf("dialing postgres: %w", e)).Class, "no stated source %v", e)
	}
	require.Equal(t, ClassTransient, classify(fmt.Errorf("query: %w", &net.OpError{Op: "read", Net: "tcp", Err: timeoutErr{}})).Class, "a network error")
	require.Equal(t, ClassTransient, classify(fmt.Errorf("step: %w", context.Canceled)).Class)
	require.Equal(t, ClassTransient, classify(checkout(context.DeadlineExceeded)).Class, "cancellation inside a checkout read")
	require.Equal(t, ClassInternal, classify(errors.New("broken invariant")).Class, "control: no I/O, no source")
}

type timeoutErr struct{}

func (timeoutErr) Error() string   { return "i/o timeout" }
func (timeoutErr) Timeout() bool   { return true }
func (timeoutErr) Temporary() bool { return true }

// A unit failing on an unreadable checkout file is not re-run on the next ModeRun of the same key.
func TestRun_checkoutReadErrorIsCached(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(1, false)
	p.fail = func(int) error {
		return FromSource(SourceCheckout, fmt.Errorf("reading input.dat: %w", syscall.EACCES))
	}
	for range 2 {
		e := open(t, cfg, ModeRun)
		res := runStep(t, e, p.step())
		_, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		require.Equal(t, StateFailed, res[0].State)
		require.Equal(t, ClassDeterministic, res[0].Err.Class)
	}
	require.Equal(t, int64(1), p.calls[0].Load(), "the failure is reused, not re-run")
}

// A unit failing because the store lost a blob (an evicted blob's ENOENT) or because the process ran out of file
// descriptors runs again on the next ModeRun of the same key, and succeeds once the environment recovers: eviction is
// always safe.
func TestRun_storeAndResourceErrorsAreNotCached(t *testing.T) {
	for name, fail := range map[string]error{
		"evicted blob":  FromSource(SourceStore, fmt.Errorf("opening blob ab12: %w", &fs.PathError{Op: "open", Path: "blob/ab/ab12", Err: syscall.ENOENT})),
		"fd exhaustion": FromSource(SourceCheckout, fmt.Errorf("reading input.dat: %w", syscall.EMFILE)),
	} {
		t.Run(name, func(t *testing.T) {
			cfg := testConfig(t, t.TempDir())
			p := newPlan(1, false)
			p.fail = func(int) error { return fail }
			e := open(t, cfg, ModeRun)
			res := runStep(t, e, p.step())
			_, err := e.Close(OutcomeCompleted)
			require.NoError(t, err)
			require.Equal(t, StateFailed, res[0].State)
			require.Equal(t, ClassTransient, res[0].Err.Class)

			p.fail = nil
			e = open(t, cfg, ModeRun)
			res = runStep(t, e, p.step())
			_, err = e.Close(OutcomeCompleted)
			require.NoError(t, err)
			require.Equal(t, int64(2), p.calls[0].Load(), "the unit runs again")
			require.Equal(t, StateDone, res[0].State)
		})
	}
}
