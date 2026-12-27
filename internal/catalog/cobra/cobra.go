// Package cobra is the catalogue of github.com/spf13/cobra's commands: a Command literal lists its run
// functions under the command's name (the Use string up to its first space), and Execute hands the root command to
// cobra, which finds the command the arguments name and runs its functions. testdata/wiring_oracles.txt cites the
// library lines.
//
// Read at v1.10.2, the version in the local module cache.
package cobra

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "github.com/spf13/cobra"

// Package is the cobra catalogue package.
var Package = &c.Package{ID: 54, Name: "cobra", Entries: entries(), Tables: tables()}

// runMembers are the Command members holding the functions execute runs for the command found.
var runMembers = []string{"PersistentPreRun", "PersistentPreRunE", "PreRun", "PreRunE", "Run", "RunE", "PostRun", "PostRunE",
	"PersistentPostRun", "PersistentPostRunE"}

func entries() []c.Entry {
	r := c.Recv()
	var out []c.Entry
	for _, name := range []string{"Execute", "ExecuteC", "ExecuteContext", "ExecuteContextC"} {
		e := c.Rule(c.M(pkg, "Command", name), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Table: &r, Entry: model.EntryCommand}}})
		e.Module, e.Versions = pkg, c.Versions{Min: "v1.10.2", Max: "v1.10.2"}
		out = append(out, e)
	}
	return out
}

func tables() []c.TableRule {
	var out []c.TableRule
	for _, m := range runMembers {
		out = append(out, c.TableOf(c.Member{Pkg: pkg, Type: "Command", Name: m}, c.TableRule{Key: "Use", KeyWord: true}))
	}
	return out
}
