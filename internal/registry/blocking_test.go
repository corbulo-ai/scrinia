package registry

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCatalogueBlockingAndAtomic: the rules that state themselves blocking and the atomic accesses, from each
// library's source and specification. A rule states LabelBlocking where its events do not say it waits: a
// condition's, a barrier's and an atomic's wait, a bounded channel's send and receive, and Rust's lock and join (Rust
// is no lang.BlockingIO language: its async crates' calls return futures); a release, a try, a notify and an unbounded
// send do not block. A JavaScript fetch returns a promise at once: no rule of it blocks. A Go lock, wait or sleep is
// labelled at load from its events and labels (Go is lang.BlockingIO; gql_sync_callbacks_test.go). Go's sync/atomic,
// Rust's core::sync::atomic and C++'s std::atomic operations are atomic accesses.
func TestCatalogueBlockingAndAtomic(t *testing.T) {
	cat, err := Catalogue()
	require.NoError(t, err)
	labels := func(callee c.Callee) []model.LabelKind {
		es := cat.Lookup(callee)
		require.NotEmpty(t, es, callee.String())
		var out []model.LabelKind
		for _, e := range es {
			out = append(out, e.Labels...)
		}
		return out
	}
	tests := []struct {
		callee   c.Callee
		blocking bool
		atomic   bool
	}{
		{c.M("sync", "Cond", "Wait"), true, false},     // suspends until woken
		{c.M("sync", "Cond", "Signal"), false, false},  // wakes one waiter
		{c.Fn("sync/atomic", "AddInt64"), false, true}, // an atomic add
		{c.M("sync/atomic", "Int64", "CompareAndSwap"), false, true},
		{c.M("std", "sync::poison::mutex::Mutex", "lock"), true, false},
		{c.M("std", "sync::poison::mutex::Mutex", "try_lock"), false, false},
		{c.M("std", "sync::poison::condvar::Condvar", "wait"), true, false},
		{c.M("std", "sync::poison::condvar::Condvar", "notify_one"), false, false},
		{c.M("std", "sync::barrier::Barrier", "wait"), true, false},
		{c.M("std", "sync::mpsc::SyncSender", "send"), true, false},
		{c.M("std", "sync::mpsc::Sender", "send"), false, false},
		{c.M("std", "sync::mpsc::Receiver", "recv"), true, false},
		{c.M("std", "sync::mpsc::Receiver", "try_recv"), false, false},
		{c.M("std", "thread::join_handle::JoinHandle", "join"), true, false},
		{c.M("core", "sync::atomic::AtomicUsize", "fetch_add"), false, true},
		{c.M("core", "sync::atomic::AtomicBool", "fetch_not"), false, true},
		{c.M("core", "sync::atomic::AtomicPtr", "fetch_ptr_add"), false, true},
		{c.M("c++", "std::atomic", "load"), false, true},
		{c.M("c++", "std::atomic", "operator++"), false, true},
		{c.M("c++", "std::atomic", "wait"), true, true},
		{c.M("c++", "std::atomic_flag", "test_and_set"), false, true},
		{c.Fn("globalThis", "fetch"), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.callee.String(), func(t *testing.T) {
			ls := labels(tt.callee)
			require.Equal(t, tt.blocking, contains(ls, model.LabelBlocking), "blocking")
			require.Equal(t, tt.atomic, contains(ls, model.LabelAtomic), "atomic")
		})
	}
	// Rust's core::sync::atomic: bool has no fetch_add, an integer no fetch_not (atomic.rs)
	require.Empty(t, cat.Lookup(c.M("core", "sync::atomic::AtomicBool", "fetch_add")))
	require.Empty(t, cat.Lookup(c.M("core", "sync::atomic::AtomicUsize", "fetch_not")))
}

// TestCatalogueCallbackTiming: the spawning callbacks state when they run: sync.WaitGroup.Go and
// errgroup's Go and TryGo run their function on a new goroutine (Later) and spawn; time.AfterFunc runs its function in
// its own goroutine once the duration has elapsed (Later).
func TestCatalogueCallbackTiming(t *testing.T) {
	cat, err := Catalogue()
	require.NoError(t, err)
	for _, tt := range []struct {
		callee c.Callee
		spawns bool
	}{
		{c.M("sync", "WaitGroup", "Go"), true},
		{c.M("golang.org/x/sync/errgroup", "Group", "Go"), true},
		{c.M("golang.org/x/sync/errgroup", "Group", "TryGo"), true},
		{c.Fn("time", "AfterFunc"), false},
	} {
		t.Run(tt.callee.String(), func(t *testing.T) {
			es := cat.Lookup(tt.callee)
			require.Len(t, es, 1)
			e := es[0]
			require.NotNil(t, e.Summary)
			require.Len(t, e.Summary.Callbacks, 1)
			require.Equal(t, c.WhenLater, e.Summary.Callbacks[0].When)
			require.Empty(t, e.Summary.Invokes, "the callback is stated once, with its time")
			require.Equal(t, tt.spawns, contains(e.Labels, model.LabelSpawn))
		})
	}
}

func contains(ls []model.LabelKind, k model.LabelKind) bool {
	for _, l := range ls {
		if l == k {
			return true
		}
	}
	return false
}
