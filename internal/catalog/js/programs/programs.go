// Package programs is the catalogue of two libraries that start programs as node:child_process does: execa (npm:execa) and
// cross-spawn (npm:cross-spawn). Both hand the program, its arguments and the option shell on to spawn or spawnSync, so a shell
// reads them exactly where the option says so (shape.ShellOption).
//
// Read at execa 5.1.1 (index.js: execa, sync, command, commandSync, node; lib/command.js parseCommand: the text is split at its
// spaces, no shell reads it) and its 9.5.2 documentation (docs/api.md: the names execa, execaSync, execaNode and $, the form
// with a template literal, and the form with options alone), and at cross-spawn 7.0.6 (index.js, lib/parse.js).
//
// Keys: both are called by what the module exports (npm:execa, "", execa), or as its default, whose members are (npm:execa,
// default, sync).
package programs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"execa", "crossspawn"}

const (
	execa = "npm:execa"
	cross = "npm:cross-spawn"
)

// Package is the catalogue package.
var Package = &c.Package{ID: 373, Name: "programs", Entries: entries()}

func entries() []c.Entry {
	var out []c.Entry
	add := func(of func() *s.S, names ...c.Callee) {
		for _, n := range names {
			out = append(out, c.Rule(n, of().Entry()))
		}
	}
	started := func(n uint8) *s.S { return s.Sig(n).Label(model.LabelProcExec).Fresh().Throws().Open() }
	spawn := func() *s.S { return s.ShellOption(started(3), false) }
	// a whole command in one text: shell is an option of it too
	command := func() *s.S {
		shell := s.A1.At("shell")
		return started(2).RoleIf(model.EffectCommand, s.A0, *c.Arity(shell, c.FormNotSet)).RoleIf(model.EffectCommandArg, s.A0, *c.Arity(shell, c.FormNotSet)).
			RoleIf(model.EffectCommandLine, s.A0, *c.Arity(shell, c.FormSet))
	}
	// a script that node runs: shell is set to false
	script := func() *s.S {
		return started(3).Role(model.EffectCommandArg, s.A0).RoleIf(model.EffectCommandArg, s.A1, *c.Arity(s.A1, c.FormList))
	}
	add(spawn, c.Fn(execa, "default"), c.Fn(execa, "execa"), c.Fn(execa, "execaSync"), c.M(execa, "default", "sync"), c.Fn(execa, "sync"), c.Fn(execa, "$"), c.M(execa, "$", "sync"),
		c.Fn(cross, "default"), c.Fn(cross, "spawn"), c.M(cross, "default", "spawn"), c.M(cross, "default", "sync"), c.M(cross, "spawn", "sync"), c.Fn(cross, "sync"))
	add(command, c.Fn(execa, "execaCommand"), c.Fn(execa, "execaCommandSync"), c.M(execa, "default", "command"), c.M(execa, "default", "commandSync"),
		c.Fn(execa, "command"), c.Fn(execa, "commandSync"))
	add(script, c.Fn(execa, "execaNode"), c.M(execa, "default", "node"), c.Fn(execa, "node"))
	return out
}
