// Package make is the catalogue of make's files (format makefile): what a makefile states, for the build steps that run
// its targets.
package make

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the make catalogue package.
var Package = &c.Package{ID: 205, Name: "make", Docs: []c.DocRule{{
	Format:  "makefile",
	Match:   c.DocMatch{Names: []string{"GNUmakefile", "makefile", "Makefile"}, Suffixes: []string{".mk"}},
	Interp:  c.InterpNone,
	Entries: []c.DocEntry{{Form: c.FormMakefile, Role: model.KeyRecipe}},
	Source:  "GNU make manual §3 (the names looked for), §4 (rules), §5 (recipes), §6 (variables)",
}}}
