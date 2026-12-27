// Package stdtime is the catalogue of what Rust's standard library reads from the machine a program runs on besides
// its files and environment: the clocks (std/src/time.rs), the number a program takes from a clock's reading
// (core/src/time.rs) and the number of processors (std/src/thread/functions.rs), read at rustc 1.99.1.
package stdtime

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "std"

// Package is the Rust standard library's clocks and processor count.
var Package = &c.Package{ID: 335, Name: "rust-std-time", Entries: entries()}

func entries() []c.Entry {
	r0, recv := c.Res(0), c.Recv()
	at := func(callee c.Callee, labels []model.LabelKind, s *c.Summary) c.Entry {
		e := c.Rule(callee, c.Entry{Labels: labels, Summary: s})
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "1.99.1", Max: "1.99.1"}
		return e
	}
	clock := []model.LabelKind{model.LabelTimeRead}
	var out []c.Entry
	for _, t := range []string{"time::Instant", "time::SystemTime"} {
		out = append(out,
			// time.rs:285, 601: the operating system's clock now
			at(c.M(pkg, t, "now"), clock, &c.Summary{NResults: 1, Complete: true, Externals: []c.External{{To: r0, Source: model.InputClock}}}),
			// time.rs:388, 660: now less the receiver; SystemTime's in a Result whose error is the same difference
			at(c.M(pkg, t, "elapsed"), clock, &c.Summary{NResults: 1, Complete: true, Externals: []c.External{{To: r0, Source: model.InputClock}},
				Flows: []c.Flow{{From: recv, To: r0, How: c.HowDerived}}}),
			// time.rs:314, 630: the receiver less the argument, both given: no clock is read
			at(c.M(pkg, t, "duration_since"), nil, &c.Summary{Params: 1, NResults: 1, Complete: true,
				Flows: []c.Flow{{From: recv, To: r0, How: c.HowDerived}, {From: c.Arg(0), To: r0, How: c.HowDerived}}}))
	}
	// core/src/time.rs:506, 593, 612, 631: the duration in one unit
	for _, m := range []string{"as_secs", "as_millis", "as_micros", "as_nanos"} {
		out = append(out, at(c.M("core", "time::Duration", m), nil, &c.Summary{NResults: 1, Complete: true,
			Flows: []c.Flow{{From: recv, To: r0, How: c.HowDerived}}}))
	}
	// core/src/num/nonzero.rs: the number held (what available_parallelism's result is read with)
	out = append(out, at(c.M("core", "num::nonzero::NonZero", "get"), nil, &c.Summary{NResults: 1, Complete: true,
		Flows: []c.Flow{{From: recv, To: r0, How: c.HowCopy}}}))
	// functions.rs:694: the processors the scheduler lets the process use, or the error of asking
	return append(out, at(c.Fn(pkg, "thread::functions::available_parallelism"), nil,
		&c.Summary{NResults: 1, Complete: true, Externals: []c.External{{To: r0, Source: model.InputHost}}}))
}
