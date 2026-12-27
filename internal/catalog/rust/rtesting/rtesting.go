// Package rtesting is the test vocabulary of Rust's standard library: the assertion macros a test fails by and the
// thread sleep a test waits with. Keys are the identities the Rust front end gives them: an assertion macro's failing
// side is a call named by the macro (lang/rust body_format.go assertMacro: std's assert!, assert_eq!, assert_ne!;
// debug_assert! and its forms run the same assertion where debug assertions are on), and thread::sleep is declared
// in thread/functions.rs of the pinned toolchain's std (rustc 1.99.1, library/std/src).
package rtesting

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "std"

// Package is the Rust standard library's test vocabulary.
var Package = &c.Package{ID: 115, Name: "rust-std-testing", Entries: entries()}

func entries() []c.Entry {
	at := func(callee c.Callee, e c.Entry) c.Entry {
		e = c.Rule(callee, e)
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	var out []c.Entry
	for _, m := range []string{"assert!", "assert_eq!", "assert_ne!"} {
		out = append(out, at(c.Fn(pkg, m), c.Entry{Labels: []model.LabelKind{model.LabelAssert},
			Source: "The Rust Standard Library, macros assert, assert_eq, assert_ne (core/src/macros/mod.rs)"}))
	}
	for _, f := range []string{"thread::functions::sleep", "thread::functions::sleep_ms", "thread::functions::sleep_until"} {
		out = append(out, at(c.Fn(pkg, f), c.Entry{Labels: []model.LabelKind{model.LabelSleep},
			Source: "The Rust Standard Library, std::thread::sleep (thread/functions.rs)"}))
	}
	return out
}
