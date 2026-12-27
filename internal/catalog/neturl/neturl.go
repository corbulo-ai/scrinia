// Package neturl is the catalogue of net/url's URL building: the text JoinPath computes from its inputs (the roles
// of the inputs, a base and path elements, are the roles package's).
package neturl

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

const pkg = "net/url"

// Package is the net/url catalogue package.
var Package = &c.Package{ID: 66, Name: "neturl", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	rule := func(callee c.Callee, s *c.Summary) c.Entry {
		return c.Rule(callee, c.Entry{Summary: s, Module: c.StandardModule, Versions: c.Versions{Min: "go1.25.7", Max: "go1.25.7"}})
	}
	return []c.Entry{
		// net/url@go1.25.7 src/net/url/url.go:1362-1369: Parse(base), then url.JoinPath(elem...).String(); a parse
		// error (a new *url.Error naming base) is returned with an empty result, else a nil error
		rule(c.Fn(pkg, "JoinPath"), &c.Summary{Params: 2, Variadic: true, NResults: 2, Complete: true,
			Results: []c.Result{{Slot: 0, Fresh: true}, {Slot: 1, Fresh: true, Nil: c.NilMaybe}},
			Flows: []c.Flow{{From: a0, To: c.Res(0), How: c.HowDerived}, {From: a1, To: c.Res(0), How: c.HowDerived},
				{From: a0, To: c.Res(1), How: c.HowDerived}}}),
		// url.go:1286-1306: a new URL whose path is the receiver's escaped path joined with the elements (path.Join,
		// a trailing slash kept)
		rule(c.M(pkg, "URL", "JoinPath"), &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
			Results: []c.Result{{Slot: 0, Fresh: true}},
			Flows:   []c.Flow{{From: c.Recv(), To: c.Res(0), How: c.HowDerived}, {From: a0, To: c.Res(0), How: c.HowDerived}}}),
	}
}
