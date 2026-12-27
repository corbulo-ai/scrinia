// Package logging is the effect kind of the log and tracing crates' logging macros (library half): a
// call of info!, warn!, … writes a log record (effect kind Log). Keys are the macros' identities: each is a
// #[macro_export] macro_rules at its crate's root (log src/macros.rs, read at 0.4.14, 0.4.29, 0.4.33 and 0.4.35;
// tracing src/macros.rs, read at 0.1.29 and 0.1.44).
//
// Today no call names them: the front end leaves another crate's logger macro an opaque call whose arguments are
// translated, with no symbol on it (lang/rust body_format.go loggerCall), so link has no identity to look up. The
// rule applies once the opaque call carries the macro's symbol (the crate and the macro's name).
package logging

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the logging macros' package.
var Package = &c.Package{ID: 114, Name: "rust-logging", Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	for _, crate := range []struct {
		name     string
		versions c.Versions
		macros   []string
	}{
		{"log", c.Versions{Min: "0.4.14", Max: "0.4.35"}, []string{"log", "error", "warn", "info", "debug", "trace"}},
		{"tracing", c.Versions{Min: "0.1.29", Max: "0.1.44"}, []string{"event", "error", "warn", "info", "debug", "trace"}},
	} {
		for _, m := range crate.macros {
			e := c.Rule(c.Fn(crate.name, m), c.Entry{Labels: []model.LabelKind{model.LabelLog}})
			e.Module, e.Versions = crate.name, crate.versions
			out = append(out, e)
		}
	}
	return out
}
