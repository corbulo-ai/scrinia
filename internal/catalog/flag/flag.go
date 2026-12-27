// Package flag is the catalogue of flag: command-line flags as configuration keys.
package flag

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "flag"

// Package is the flag catalogue package.
var Package = &c.Package{ID: 4, Name: "flag", Entries: entries()}

// values are the types flag defines a flag of one value for: a function of the name returning the variable, and one
// with Var after it taking its address; each also a method of FlagSet.
var values = []string{"String", "Int", "Int64", "Uint", "Uint64", "Bool", "Float64", "Duration"}

func entries() []c.Entry {
	a0, a1, a2, r0 := c.Arg(0), c.Arg(1), c.Arg(2), c.Res(0)
	below := func(e c.Endpoint) c.Endpoint { e.Below = true; return e }
	labels := []model.LabelKind{model.LabelEnvRead}
	read := c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
	var out []c.Entry
	for _, callee := range []func(name string) c.Callee{
		func(name string) c.Callee { return c.Fn(pkg, name) }, // on the command line's flag set (CommandLine)
		func(name string) c.Callee { return c.M(pkg, "FlagSet", name) },
	} {
		// The value states its default and the command line: p := new(T); TVar(p, …); return p, where newTValue sets
		// *p = value; the flag set keeps p, and Parse later sets *p from the command line (flag@go1.25.7
		// src/flag/flag.go; testdata/oracles.txt cites the lines of each type). Var panics on a name starting with "-"
		// or containing "=", and on a redefinition. What the flag set keeps of the name and the usage is not stated:
		// the rules are not complete.
		for _, t := range values {
			out = append(out,
				c.Rule(callee(t), c.Entry{Labels: labels, Module: c.StandardModule, Versions: read,
					Wiring: []c.Wiring{{Kind: c.WireConfigFlag, Path: &a0, Handler: &r0}},
					Summary: &c.Summary{Params: 3, NResults: 1, Panics: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
						Flows:     []c.Flow{{From: a1, To: below(r0), How: c.HowCopy}},
						Externals: []c.External{{To: below(r0), Source: model.InputArgs}}}}),
				c.Rule(callee(t+"Var"), c.Entry{Labels: labels, Module: c.StandardModule, Versions: read,
					Wiring: []c.Wiring{{Kind: c.WireConfigFlag, Path: &a1, Handler: &a0}},
					Summary: &c.Summary{Params: 4, Panics: true,
						Flows:     []c.Flow{{From: a2, To: below(a0), How: c.HowCopy}},
						Externals: []c.External{{To: below(a0), Source: model.InputArgs}}}}))
		}
		out = append(out,
			c.Rule(callee("Func"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigFlag, Path: &a0}}}),
			c.Rule(callee("TextVar"), c.Entry{Labels: labels, Wiring: []c.Wiring{{Kind: c.WireConfigFlag, Path: &a1}}}))
	}
	return out
}
