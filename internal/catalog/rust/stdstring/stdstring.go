// Package stdstring is where the text of Rust's standard library string conversions and formatting comes from
// (rustc 1.99.1 library/alloc/src/string.rs and library/alloc/src/fmt.rs): what the hunted std rules do not state, or
// state short of the source, written by hand as Go's fmt package states its own. Keys are the identities the Rust
// front end gives these calls (lang/rust body_format.go: format! is a call of alloc's fmt::format with the format
// string and the values its placeholders format).
package stdstring

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the Rust standard library's string conversions and formatting.
var Package = &c.Package{ID: 119, Name: "rust-std-string", Entries: entries()}

func entries() []c.Entry {
	at := func(callee c.Callee, e c.Entry) c.Entry {
		e = c.Rule(callee, e)
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	recv, below, r0 := c.Recv(), c.Recv(), c.Res(0)
	below.Below = true
	display := c.M("core", "fmt::Display", "fmt")
	return []c.Entry{
		// alloc/src/string.rs: the blanket `impl<T: fmt::Display + ?Sized> ToString for T`: to_string writes self
		// through its Display impl (`<T as Display>::fmt(self, &mut Formatter)`, once, before it returns; the str,
		// String and char specialisations copy the text) into a new String, which it returns. The result is a fresh
		// String derived from the receiver (a reference: the text is what it points at, or the value itself for a str
		// literal). The Display impl is the one method it runs: stated as the receiver's callback, which link resolves
		// by the receiver's type (a std type's impl is the library's own code).
		at(c.M("alloc", "<T as string::ToString>", "to_string"), c.Entry{
			Summary: &c.Summary{Params: 0, NResults: 1, Panics: true, Complete: true,
				Flows:     []c.Flow{{From: recv, To: r0, How: c.HowDerived}, {From: below, To: r0, How: c.HowDerived}},
				Results:   []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: recv, Method: &display, When: c.WhenNow, Params: []c.Passed{c.Made()}, Results: []c.Returned{{How: c.HowDerived}}}}},
			Source: "alloc@1.99.1 alloc/src/string.rs: impl<T: fmt::Display + ?Sized> ToString for T, to_string (Display::fmt into a new String)"}),
		// alloc/src/string.rs: `impl Add<&str> for String`: add(mut self, other: &str) pushes other's text onto the
		// owned self (push_str, which reserves and may panic on capacity overflow) and returns self. Its result holds
		// the receiver's text and the text the argument points at, and nothing else: the hunted record left it
		// incomplete although the body calls no code but the push.
		at(c.M("alloc", "<string::String as core::ops::arith::Add<&str>>", "add"), c.Entry{
			Summary: &c.Summary{Params: 1, NResults: 1, Panics: true, Complete: true,
				Flows: []c.Flow{{From: recv, To: r0, How: c.HowDerived}, {From: below, To: r0, How: c.HowDerived},
					{From: c.Endpoint{Kind: model.PositionArg, Index: 0, Below: true}, To: r0, How: c.HowDerived}}},
			Source: "alloc@1.99.1 alloc/src/string.rs:2812-2815: impl Add<&str> for String, add (self.push_str(other); self)"}),
		// alloc/src/fmt.rs: format(args: Arguments<'_>) -> String writes the arguments' text into a new String
		// (estimated_capacity, then fmt::Write::write_fmt; it panics when a formatting trait impl returns an error).
		// format! passes the format string (argument 0, in std::fmt's syntax) and the values its placeholders format
		// (the arguments after it): each reaches the fresh result. Not complete: each value's formatting trait impl
		// runs (Display, Debug, LowerHex, … by its placeholder), and it may be repository code.
		at(c.Fn("alloc", "fmt::format"), c.Entry{
			Roles: []c.OperandRole{{Role: model.EffectFormatBraces, At: c.Arg(0)}}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Panics: true,
				Flows:   []c.Flow{{From: c.Arg(0), To: r0, How: c.HowDerived}, {From: c.Arg(1), To: r0, How: c.HowDerived}},
				Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}},
			Source: "alloc@1.99.1 alloc/src/fmt.rs: format (format_inner: a new String, write_fmt of the arguments, expect on a formatting error)"}),
		// format_args!(fmt, args) builds the fmt::Arguments of its format string and the values its placeholders
		// format (a compiler builtin: core/src/macros/mod.rs declares it with no body; lang/rust body_format.go names
		// the call by the macro, with the format string as argument 0 and the values after it). It runs no code:
		// the values' formatting impls run where the Arguments are written. Complete; its result is a fresh
		// Arguments derived from every argument.
		at(c.Fn("std", "format_args!"), c.Entry{
			Roles: []c.OperandRole{{Role: model.EffectFormatBraces, At: c.Arg(0)}}, RolesComplete: true,
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Complete: true,
				Flows:   []c.Flow{{From: c.Arg(0), To: r0, How: c.HowDerived}, {From: c.Arg(1), To: r0, How: c.HowDerived}},
				Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}},
			Source: "core@1.99.1 core/src/macros/mod.rs: format_args! (builtin: constructs the parameters for the other string-formatting macros)"}),
		writeFmt("core", "fmt::Write", "core@1.99.1 core/src/fmt/mod.rs: trait Write, write_fmt (the provided method: write(self, args), each piece through write_str)"),
		writeFmt("core", "fmt::Formatter", "core@1.99.1 core/src/fmt/mod.rs: Formatter::write_fmt (write(self.buf, args))"),
		writeFmt("std", "io::Write", "std@1.99.1 std/src/io/mod.rs: trait Write, write_fmt (the provided method: an Adapter over self, fmt::write, write_all of each piece)"),
	}
}

// writeFmt is the write_fmt method of recv, as write! and writeln! call it (lang/rust body_format.go writeMacro: the
// format_args! the method is handed is its own operands, the format string as argument 0, then the values its
// placeholders format): the text the arguments format is written into the destination (what the receiver points
// at). Not complete: each value's formatting trait impl runs, and the destination's write_str (write_all) impl, and
// either may be repository code; its result is the Result the writes give.
func writeFmt(pkg, recv, source string) c.Entry {
	below := c.Recv()
	below.Below = true
	e := c.Rule(c.M(pkg, recv, "write_fmt"), c.Entry{
		Roles: []c.OperandRole{{Role: model.EffectFormatBraces, At: c.Arg(0)}}, RolesComplete: true,
		Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Panics: true,
			Flows: []c.Flow{{From: c.Arg(0), To: below, How: c.HowDerived}, {From: c.Arg(1), To: below, How: c.HowDerived}}},
		Source: source})
	e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
	return e
}
