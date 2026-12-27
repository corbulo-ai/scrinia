// Package asyncrt is the catalogue of the calls that start a task on the smaller Rust async runtimes: smol,
// async-std, actix-rt and wasm-bindgen-futures (tokio has its own package). Keys are the identities the crates'
// source declares, read at the versions stated.
//
// smol::spawn and async_std::task::spawn give the future to an executor of threads: a spawn. actix_rt::spawn and
// spawn_local run it on the current thread, when the caller next gives way: scheduled, never beside the caller (as
// asyncio's create_task, catalog/pyasyncio).
package asyncrt

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the smaller Rust async runtimes' catalogue package.
var Package = &c.Package{ID: 332, Name: "rust-asyncrt", Entries: entries()}

func entries() []c.Entry {
	started := func(crate, fn, version, source string, kind c.EventKind, label model.LabelKind, results uint8) c.Entry {
		e := c.Rule(c.Fn(crate, fn), c.Entry{Source: source, Labels: []model.LabelKind{label}, Events: []c.Event{{Kind: kind, Object: c.Arg(0)}},
			Summary: &c.Summary{Params: 1, NResults: results,
				Callbacks: []c.Callback{{Function: c.Arg(0), When: c.WhenLater, Queued: kind == c.EventSchedule}}}})
		if results > 0 {
			e.Events[0].Object = c.Res(0) // the task's handle
			e.Summary.Results = []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
		}
		e.Module, e.Versions = crate, c.Versions{Min: version, Max: version}
		return e
	}
	return []c.Entry{
		started("smol", "spawn::spawn", "2.0.2", "smol 2.0.2 API, smol::spawn: spawns a task onto the global executor (src/spawn.rs)",
			c.EventSpawn, model.LabelSpawn, 1),
		started("async-std", "task::spawn::spawn", "1.13.2", "async-std 1.13.2 API, async_std::task::spawn: spawns a task, as std::thread::spawn does a thread (src/task/spawn.rs)",
			c.EventSpawn, model.LabelSpawn, 1),
		started("actix-rt", "spawn", "2.16.1", "actix-rt 2.16.1 API, actix_rt::spawn: spawns a future on the current thread as a new task (src/lib.rs)",
			c.EventSchedule, model.LabelSchedule, 1),
		// declared in the crate itself up to the versions that take it from js-sys
		started("wasm-bindgen-futures", "spawn_local", "0.4.80", "wasm-bindgen-futures 0.4.80 API, spawn_local: runs a Rust Future on the current thread",
			c.EventSchedule, model.LabelSchedule, 0),
		started("js-sys", "futures::spawn_local", "0.3.107", "js-sys 0.3.107 API, futures::spawn_local (src/futures/mod.rs), which wasm-bindgen-futures 0.4.80 exports",
			c.EventSchedule, model.LabelSchedule, 0),
	}
}
