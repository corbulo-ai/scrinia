// Package procfile is the catalogue of Procfiles (format procfile): the command of each process type.
package procfile

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the Procfile catalogue package.
var Package = &c.Package{ID: 207, Name: "procfile", Docs: []c.DocRule{{
	Format: "procfile",
	Match:  c.DocMatch{Names: []string{"Procfile"}, Prefixes: []string{"Procfile."}},
	Interp: c.InterpNone, // the command is the shell's text: what a variable in it is, the shell says when it runs
	Entries: []c.DocEntry{{At: []string{"*", "command"}, Form: c.FormValue, Role: model.KeyRunCommand,
		Scopes: []c.DocScope{{Depth: 0, Kind: model.DataScopeProcess}}}},
	Source: "devcenter.heroku.com/articles/procfile (<process type>: <command>); github.com/ddollar/foreman lib/foreman/procfile.rb",
}}}
