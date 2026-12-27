// Package shell is the catalogue of shell scripts (format shellscript): the commands a script holds, for the programs that run
// it.
package shell

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Package is the shell catalogue package.
var Package = &c.Package{ID: 214, Name: "shell", Options: Options, Docs: []c.DocRule{{
	Format:  "shellscript",
	Match:   c.DocMatch{Exts: []string{".sh", ".bash", ".dash", ".ash", ""}}, // "": a name with no ending, whose first line names a shell (the format)
	Interp:  c.InterpNone,
	Entries: []c.DocEntry{{Form: c.FormScript, Role: model.KeyRecipe}},
	Source:  "POSIX.1-2017 XCU 2 (Shell Command Language), 2.10.2 (complete_command)",
}}}
