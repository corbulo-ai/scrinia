// Package builtin is the catalogue of the Go language's predeclared functions that are translated as calls: print
// and println (Go spec, "Bootstrapping": they write their arguments to standard error and return nothing; the
// implementation is the runtime's, go1.25.7 src/runtime/print.go:68-90 printlock … printunlock, writing through
// gwrite to file descriptor 2).
package builtin

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "builtin"

// Package is the builtin catalogue package.
var Package = &c.Package{ID: 33, Name: "builtin", Entries: entries()}

func entries() []c.Entry {
	// printed is the summary of both: any number of arguments, no result, nothing kept and nothing passed on; the
	// arguments are formatted to standard error.
	printed := func(name string) c.Entry {
		e := c.Rule(c.Fn(pkg, name), c.Entry{Labels: []model.LabelKind{model.LabelLog}})
		e.Summary = &c.Summary{Params: 1, Variadic: true, Complete: true}
		e.Module, e.Versions = c.StandardModule, c.Versions{Min: "go1.25.7", Max: "go1.25.7"}
		return e
	}
	return []c.Entry{printed("print"), printed("println")}
}
