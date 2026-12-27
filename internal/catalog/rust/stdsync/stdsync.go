// Package stdsync is the hand-written concurrency set of Rust's standard library: spawning and
// joining threads, once, and the synchronisers no rule models yet as Open events on their objects. Keys are the
// identities the Rust front end gives a call into std: the declaring crate and module path, read through the std
// shapes of the pinned toolchain (rustc 1.99.1, library/std/src): thread::spawn is declared in thread/functions.rs,
// JoinHandle in thread/join_handle.rs, scope and Scope in thread/scoped.rs, Once in sync/once.rs, Mutex, RwLock and
// Condvar in sync/poison/{mutex,rwlock,condvar}.rs, Barrier in sync/barrier.rs, the channel ends in sync/mpsc.rs.
//
// Locks: Mutex::lock and RwLock::read/write wait for the lock and hand back a guard over it, and the lock is given
// back when the guard is dropped (mutex.rs:490, 728-745; rwlock.rs:408-549). The guard is the lock as the index sees
// it (the hunted lock rule: its Ok payload aliases the receiver), and the front end calls a guard's Drop impl where
// the guard is dropped (lang/rust body_drop.go: its scope's end, a panic unwinding, mem::drop): so a lock call takes
// the receiver and a guard's drop gives back what the guard points at (an event below its operand, &mut guard). The
// try forms take it only where a truth test of their result says so, which no Result is: they are held nowhere.
// Condvar, Barrier and the atomics are not modelled yet: Open events on their objects. The channel ends' send and
// receive are send and receive events on the channel the halves share (the hunted channel rule's shared object).
package stdsync

import (
	"slices"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "std"

// Package is the Rust standard library's concurrency set.
var Package = &c.Package{ID: 112, Name: "rust-std-sync", Entries: entries()}

func entries() []c.Entry {
	a0, recv := c.Arg(0), c.Recv()
	at := func(callee c.Callee, e c.Entry) c.Entry {
		e = c.Rule(callee, e)
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	// spawned is a spawn's rule: the closure runs on a new thread after the call returns, and the handle the call
	// returns is the thread's (functions.rs:125, scoped.rs:201): a join on that handle waits for it.
	spawned := func(callee c.Callee, params, closure uint8) c.Entry {
		return at(callee, c.Entry{Events: []c.Event{{Kind: c.EventSpawn, Object: c.Res(0)}}, Labels: []model.LabelKind{model.LabelSpawn},
			Summary: &c.Summary{Params: params, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: c.Arg(closure), When: c.WhenLater}}}})
	}
	// a join waits for the thread to finish (join_handle.rs:120, scoped.rs:300)
	joined := func(callee c.Callee) c.Entry {
		return at(callee, c.Entry{Events: []c.Event{{Kind: c.EventJoin, Object: recv}}, Labels: []model.LabelKind{model.LabelJoin, model.LabelBlocking}})
	}
	notModelled := func(callee c.Callee, labels ...model.LabelKind) c.Entry {
		return at(callee, c.Entry{Events: []c.Event{{Kind: c.EventNotModelled, Object: recv}}, Labels: labels})
	}
	out := []c.Entry{
		spawned(c.Fn(pkg, "thread::functions::spawn"), 1, 0),
		spawned(c.M(pkg, "thread::scoped::Scope", "spawn"), 1, 0),
		// Builder::spawn(self, f) and spawn_scoped(self, scope, f): the same, the handle in the Ok of an io::Result
		// (The Rust Standard Library, std::thread::Builder; builder.rs, scoped.rs)
		spawned(c.M(pkg, "thread::builder::Builder", "spawn"), 1, 0),
		spawned(c.M(pkg, "thread::builder::Builder", "spawn_scoped"), 2, 1),
		joined(c.M(pkg, "thread::join_handle::JoinHandle", "join")),
		joined(c.M(pkg, "thread::scoped::ScopedJoinHandle", "join")),
		// scope calls its closure now with the scope it makes and joins every thread spawned on it before it returns
		// (scoped.rs:141-180)
		at(c.Fn(pkg, "thread::scoped::scope"), c.Entry{Labels: []model.LabelKind{model.LabelJoin},
			Summary: &c.Summary{Params: 1, NResults: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenNow, Params: []c.Passed{c.Made()}}}}}),
	}
	// call_once runs the closure at most once over the Once's life, every other caller waiting for it (once.rs:156, 216)
	for _, m := range []string{"call_once", "call_once_force"} {
		out = append(out, at(c.M(pkg, "sync::once::Once", m), c.Entry{Events: []c.Event{{Kind: c.EventOnce, Object: recv}},
			Summary: &c.Summary{Params: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenMaybe}}}}))
	}
	// lock, read and write wait for the lock (mutex.rs:490, rwlock.rs:408, 503); their try forms return at once
	event := func(callee c.Callee, k c.EventKind, object c.Endpoint, labels ...model.LabelKind) c.Entry {
		return at(callee, c.Entry{Events: []c.Event{{Kind: k, Object: object}}, Labels: labels})
	}
	const mutex, rwlock = "sync::poison::mutex::", "sync::poison::rwlock::"
	out = append(out,
		event(c.M(pkg, mutex+"Mutex", "lock"), c.EventLockAcquire, recv, model.LabelLockAcquire, model.LabelBlocking),
		event(c.M(pkg, mutex+"Mutex", "try_lock"), c.EventLockTryAcquire, recv, model.LabelLockAcquire),
		event(c.M(pkg, rwlock+"RwLock", "write"), c.EventLockAcquire, recv, model.LabelLockAcquire, model.LabelBlocking),
		event(c.M(pkg, rwlock+"RwLock", "try_write"), c.EventLockTryAcquire, recv, model.LabelLockAcquire),
		event(c.M(pkg, rwlock+"RwLock", "read"), c.EventRLockAcquire, recv, model.LabelLockAcquire, model.LabelBlocking),
		event(c.M(pkg, rwlock+"RwLock", "try_read"), c.EventRLockTryAcquire, recv, model.LabelLockAcquire))
	// a guard's drop (and a mapped guard's: map keeps the guard's lock) gives back the lock it points at (mutex.rs:745,
	// rwlock.rs:760-790): the drop's receiver is &mut guard
	guard := c.Endpoint{Kind: model.PositionReceiver, Below: true}
	dropOf := func(t string) c.Callee { return c.M(pkg, "<"+t+" as core::ops::drop::Drop>", "drop") }
	for _, g := range []struct {
		t    string
		kind c.EventKind
	}{{mutex + "MutexGuard", c.EventLockRelease}, {mutex + "MappedMutexGuard", c.EventLockRelease},
		{rwlock + "RwLockWriteGuard", c.EventLockRelease}, {rwlock + "MappedRwLockWriteGuard", c.EventLockRelease},
		{rwlock + "RwLockReadGuard", c.EventRLockRelease}, {rwlock + "MappedRwLockReadGuard", c.EventRLockRelease}} {
		out = append(out, event(dropOf(g.t), g.kind, guard, model.LabelLockRelease))
	}
	// the waits block until notified (condvar.rs:180-420); the notifications return at once
	for _, m := range []string{"wait", "wait_while", "wait_timeout", "notify_one", "notify_all"} {
		out = append(out, notModelled(c.M(pkg, "sync::poison::condvar::Condvar", m), blockingIf(m != "notify_one" && m != "notify_all")...))
	}
	out = append(out, notModelled(c.M(pkg, "sync::barrier::Barrier", "wait"), model.LabelBlocking)) // barrier.rs:120
	// a bounded channel's send waits for room and a receive for a message (mpsc.rs: SyncSender::send, Receiver::recv);
	// an unbounded send returns at once. Each acts on the channel the halves share: what the half (the receiver) is
	// (the channel rule's shared object). The try forms may hand over nothing: not modelled
	for _, s := range []struct {
		recv, name string
		kind       c.EventKind
		blocks     bool
	}{{"Sender", "send", c.EventSend, false}, {"SyncSender", "send", c.EventSend, true}, {"Receiver", "recv", c.EventReceive, true}} {
		out = append(out, event(c.M(pkg, "sync::mpsc::"+s.recv, s.name), s.kind, recv, blockingIf(s.blocks)...))
	}
	out = append(out, notModelled(c.M(pkg, "sync::mpsc::SyncSender", "try_send")), notModelled(c.M(pkg, "sync::mpsc::Receiver", "try_recv")),
		// channel() has no limit and takes none; sync_channel(bound) holds bound messages, at 0 each send waits for its receive (mpsc.rs)
		at(c.Fn(pkg, "sync::mpsc::channel"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectSizeNeverLimited}}}),
		at(c.Fn(pkg, "sync::mpsc::sync_channel"), c.Entry{Roles: []c.OperandRole{{Role: model.EffectSize, At: a0}}}))
	return append(out, atomics(at)...)
}

// blockingIf is labels with LabelBlocking added when blocks.
func blockingIf(blocks bool, labels ...model.LabelKind) []model.LabelKind {
	if blocks {
		return append(labels, model.LabelBlocking)
	}
	return labels
}

// atomicOps are, per type of core::sync::atomic (library/core/src/sync/atomic.rs; std::sync::atomic re-exports them,
// so the declaring crate is core), its atomic operations: each an atomic read, write or read-modify-write of the
// receiver, and a not-modelled event on it (no rule models atomics as synchronisation yet).
var atomicOps = func() map[string][]string {
	common := []string{"load", "store", "swap", "compare_exchange", "compare_exchange_weak", "fetch_update"}
	ints := append(append([]string(nil), common...), "fetch_add", "fetch_sub", "fetch_and", "fetch_nand", "fetch_or", "fetch_xor",
		"fetch_max", "fetch_min")
	out := map[string][]string{
		"AtomicBool": append(append([]string(nil), common...), "fetch_and", "fetch_nand", "fetch_or", "fetch_xor", "fetch_not"),
		"AtomicPtr": append(append([]string(nil), common...), "fetch_ptr_add", "fetch_ptr_sub", "fetch_byte_add", "fetch_byte_sub",
			"fetch_or", "fetch_and", "fetch_xor"),
	}
	for _, t := range []string{"AtomicI8", "AtomicU8", "AtomicI16", "AtomicU16", "AtomicI32", "AtomicU32", "AtomicI64", "AtomicU64",
		"AtomicIsize", "AtomicUsize"} {
		out[t] = ints
	}
	return out
}()

func atomics(at func(c.Callee, c.Entry) c.Entry) []c.Entry {
	types := make([]string, 0, len(atomicOps))
	for t := range atomicOps {
		types = append(types, t)
	}
	slices.Sort(types)
	var out []c.Entry
	for _, t := range types {
		for _, m := range atomicOps[t] {
			out = append(out, at(c.M("core", "sync::atomic::"+t, m), c.Entry{Events: []c.Event{{Kind: c.EventNotModelled, Object: c.Recv()}},
				Labels: []model.LabelKind{model.LabelAtomic}}))
		}
	}
	return out
}
