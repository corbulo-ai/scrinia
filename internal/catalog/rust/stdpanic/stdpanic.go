// Package stdpanic is the hand-written panic set of Rust's standard library: a function
// registered as the panic hook, which the runtime calls on each panic after the call returns (a registered
// function is called), and catch_unwind, which stops a panic of the closure it runs. Keys are the identities the Rust
// front end gives a call into std: set_hook and take_hook are declared in panicking.rs of the pinned toolchain (rustc
// 1.99.1, library/std/src/panicking.rs; std::panic re-exports them), catch_unwind in library/std/src/panic.rs.
package stdpanic

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "std"

// Package is the Rust standard library's panic-hook set.
var Package = &c.Package{ID: 117, Name: "rust-std-panic", Entries: entries()}

func entries() []c.Entry {
	at := func(callee c.Callee, e c.Entry) c.Entry {
		e = c.Rule(callee, e)
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	// set_hook(hook: Box<dyn Fn(&PanicHookInfo<'_>) + Sync + Send + 'static>) replaces the hook the runtime calls on
	// every later panic with the panic's information (panicking.rs set_hook, rust_panic_with_hook); it panics when
	// called from a panicking thread
	return []c.Entry{
		at(c.Fn(pkg, "panicking::set_hook"), c.Entry{Summary: &c.Summary{Params: 1, Panics: true,
			Callbacks: []c.Callback{{Function: c.Arg(0), When: c.WhenRepeated, Params: []c.Passed{c.Made()}}}}}),
		// catch_unwind(f) calls f once before it returns (panic.rs:358-360 → panicking.rs catch_unwind, which runs f
		// through intrinsics::catch_unwind): a panic unwinding out of f stops there and the call returns a new Err
		// holding the panic's payload; otherwise it returns a new Ok holding f's result. It keeps nothing of f.
		at(c.Fn(pkg, "panic::catch_unwind"), c.Entry{Catches: true, Summary: &c.Summary{Params: 1, NResults: 1, Complete: true,
			Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: c.Arg(0), When: c.WhenNow,
				Results: []c.Returned{{To: &c.Endpoint{Kind: model.PositionResult, Below: true, Field: "core.result::Result#ok"}, How: c.HowCopy}}}}}}),
	}
}
