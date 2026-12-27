// Package tokio is the hand-written concurrency set of tokio 1: spawning tasks, and the
// synchronisers no rule models yet as Open events on their objects. Keys are the identities tokio's source
// declares (read at 1.14.0, 1.49.0, 1.52.1 and 1.54.1, the stubbed versions): task::spawn in task/spawn.rs,
// spawn_blocking in task/blocking.rs, JoinSet in task/join_set.rs (from 1.21; read at the three later versions),
// Mutex, RwLock and Notify in sync/{mutex,rwlock,notify}.rs, the bounded channel's ends in sync/mpsc/bounded.rs.
//
// tokio declares these inside its own cfg_rt!/cfg_sync! macros, which the stubs' generation expands (R14): the
// synchronisers' calls name their callees and these rules apply; a tokio::spawn call still names no callee (the
// concurrency fixture's [R14] defect), so the spawn rules do not apply yet. A task's
// join is an .await of its JoinHandle (no call); a guard's drop releases a tokio lock (no call row): both are why
// the locks are not-modelled events and no join event is stated.
package tokio

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "tokio"

// Package is tokio's concurrency set.
var Package = &c.Package{ID: 113, Name: "tokio", Entries: entries(), Cells: []c.Cell{
	{Name: workers, Source: "tokio@1.49.0 src/runtime/builder.rs: Builder.worker_threads, written by Builder::worker_threads alone"},
	{Name: settings, Source: "tokio@1.49.0 src/runtime/builder.rs: the Builder's other fields, each written by its own method"},
}}

// workers is the number of threads a runtime builder holds.
const workers = "tokio.runtime::Builder#worker_threads"

// settings is what a runtime builder's other methods set: none of them the number of worker threads.
const settings = "tokio.runtime::Builder#settings"

func entries() []c.Entry {
	a0, recv := c.Arg(0), c.Recv()
	// The hunted tokio rules (catalog/hunted, rules/rust/tokio) hold at 1.54.1 alone. One callee's rule sets of one
	// module must not overlap (catalog.ruleSets), so each hand fact is stated per set: up to 1.52.1, and at 1.54.1,
	// where it adds its events and labels to the hunted rule of the same set.
	hunted := c.Versions{Min: "1.54.1", Max: "1.54.1"}
	all := []c.Versions{{Min: "1.14.0", Max: "1.52.1"}, hunted}
	at := func(callee c.Callee, vs []c.Versions, e c.Entry) []c.Entry {
		var out []c.Entry
		for _, v := range vs {
			r := c.Rule(callee, e)
			r.Module, r.Versions = pkg, v
			out = append(out, r)
		}
		return out
	}
	// spawned: the future (or, for spawn_blocking, the closure) runs on the runtime after the call returns; the
	// object the task belongs to is the returned handle, or the JoinSet it is spawned on (join_set.rs:142, 254).
	spawned := func(callee c.Callee, v []c.Versions, object c.Endpoint) []c.Entry {
		return at(callee, v, c.Entry{Events: []c.Event{{Kind: c.EventSpawn, Object: object}}, Labels: []model.LabelKind{model.LabelSpawn},
			Summary: &c.Summary{Params: 1, NResults: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}})
	}
	notModelled := func(callee c.Callee, labels ...model.LabelKind) []c.Entry {
		return at(callee, all, c.Entry{Events: []c.Event{{Kind: c.EventNotModelled, Object: recv}}, Labels: labels})
	}
	size := []c.OperandRole{{Role: model.EffectSize, At: a0}}
	joinSet := []c.Versions{{Min: "1.49.0", Max: "1.52.1"}, hunted}
	var out []c.Entry
	out = append(out, spawned(c.Fn(pkg, "task::spawn::spawn"), all, c.Res(0))...)
	out = append(out, spawned(c.Fn(pkg, "task::blocking::spawn_blocking"), all, c.Res(0))...)
	// Runtime::spawn(&self, future) and Runtime::spawn_blocking(&self, func), and a Handle's: the same on the runtime
	// they are called on (tokio API, runtime::Runtime, runtime::Handle)
	for _, t := range []string{"runtime::runtime::Runtime", "runtime::handle::Handle"} {
		out = append(out, spawned(c.M(pkg, t, "spawn"), all, c.Res(0))...)
		out = append(out, spawned(c.M(pkg, t, "spawn_blocking"), all, c.Res(0))...)
	}
	out = append(out, spawned(c.M(pkg, "task::join_set::JoinSet", "spawn"), joinSet, recv)...)
	out = append(out, spawned(c.M(pkg, "task::join_set::JoinSet", "spawn_blocking"), joinSet, recv)...)
	for _, m := range []string{"lock", "try_lock", "blocking_lock"} {
		out = append(out, notModelled(c.M(pkg, "sync::mutex::Mutex", m), model.LabelLockAcquire)...)
	}
	for _, m := range []string{"read", "write"} {
		out = append(out, notModelled(c.M(pkg, "sync::rwlock::RwLock", m), model.LabelLockAcquire)...)
	}
	for _, m := range []string{"notify_one", "notified"} {
		out = append(out, notModelled(c.M(pkg, "sync::notify::Notify", m))...)
	}
	out = append(out, notModelled(c.M(pkg, "sync::mpsc::bounded::Sender", "send"))...)
	out = append(out, notModelled(c.M(pkg, "sync::mpsc::bounded::Receiver", "recv"))...)
	// How many at once (read at 1.14.0, 1.49.0, 1.52.1 and 1.54.1): Semaphore::new(permits) (sync/semaphore.rs);
	// channel(buffer), which panics at 0 (sync/mpsc/bounded.rs), and unbounded_channel() (sync/mpsc/unbounded.rs);
	// Builder::worker_threads(val), which panics at 0 and replaces the number set before, and new_multi_thread(), whose
	// number is TOKIO_WORKER_THREADS or the machine's cores until then (runtime/builder.rs).
	out = append(out, at(c.M(pkg, "sync::semaphore::Semaphore", "new"), all, c.Entry{Roles: size})...)
	out = append(out, at(c.Fn(pkg, "sync::mpsc::bounded::channel"), all, c.Entry{Roles: size})...)
	out = append(out, at(c.Fn(pkg, "sync::mpsc::unbounded::unbounded_channel"), all, c.Entry{Roles: []c.OperandRole{{Role: model.EffectSizeNeverLimited}}})...)
	// worker_threads stores the number in the builder and gives the builder back; new_multi_thread makes one.
	out = append(out, at(c.M(pkg, "runtime::builder::Builder", "worker_threads"), all, c.Entry{Roles: size, Summary: &c.Summary{Params: 1, NResults: 1,
		Complete: true, Panics: true, Flows: []c.Flow{{From: recv, To: c.Res(0), How: c.HowCopy}, {From: a0, To: c.CellOf(recv, workers), How: c.HowCopy}}}})...)
	out = append(out, at(c.M(pkg, "runtime::builder::Builder", "new_multi_thread"), all, c.Entry{Roles: []c.OperandRole{{Role: model.EffectSizeAutomatic}},
		Summary: &c.Summary{NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}})...)
	return append(out, builderSettings(at, all, joinSet)...)
}

// builderSettings are the builder's methods that set something else and give back the builder they are called on
// (runtime/builder.rs, each read at every version it is stated for; its last expression is self, it returns nowhere
// else, and it does not write worker_threads). A method not read has no rule: what it gives back stays open.
func builderSettings(at func(c.Callee, []c.Versions, c.Entry) []c.Entry, all, later []c.Versions) []c.Entry {
	recv, a0 := c.Recv(), c.Arg(0)
	set := c.CellOf(recv, settings)
	back := c.Flow{From: recv, To: c.Res(0), How: c.HowCopy}
	var out []c.Entry
	add := func(vs []c.Versions, s c.Summary, names ...string) {
		for _, m := range names {
			one := s
			one.NResults, one.Complete = 1, true
			out = append(out, at(c.M(pkg, "runtime::builder::Builder", m), vs, c.Entry{Summary: &one})...)
		}
	}
	add(all, c.Summary{Flows: []c.Flow{back}, Writes: []c.Endpoint{set}}, "enable_all", "enable_io", "enable_time")
	kept := []c.Flow{back, {From: a0, To: set, How: c.HowCopy}}
	add(all, c.Summary{Params: 1, Flows: kept}, "thread_keep_alive", "thread_stack_size")
	add(all, c.Summary{Params: 1, Flows: kept, Panics: true}, "max_blocking_threads") // assert!(val > 0)
	// the last two assert a number above zero, the first from 1.54.1 on
	add(later, c.Summary{Params: 1, Flows: kept, Panics: true}, "max_io_events_per_tick", "event_interval", "global_queue_interval")
	// a function the runtime's threads run, or the names of theirs come from, once it is built
	add(all, c.Summary{Params: 1, Flows: kept, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}},
		"on_thread_start", "on_thread_stop", "on_thread_park", "on_thread_unpark", "thread_name_fn")
	// val: impl Into<String>; the argument's own into() is called
	into := c.M("core", "convert::Into", "into")
	add(all, c.Summary{Params: 1, Flows: []c.Flow{back, {From: a0, To: set, How: c.HowDerived}},
		Callbacks: []c.Callback{{Function: a0, Method: &into, When: c.WhenNow, Results: []c.Returned{{To: &set, How: c.HowCopy}}}}}, "thread_name")
	return out
}
