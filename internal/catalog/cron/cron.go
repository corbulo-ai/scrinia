// Package cron is the catalogue of github.com/robfig/cron: a function or a Job's Run added to a Cron is an entry the scheduler runs
// on its schedule, the spec string being the entry's key. testdata/wiring_oracles.txt cites, per rule, where the library
// stores the function and where it runs it.
//
// Read at v1.2.0, the version in the local module cache; github.com/robfig/cron/v3 (AddFunc returns an EntryID,
// options wrap jobs) was not read and has no rule.
package cron

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const cronPkg = "github.com/robfig/cron"

// Package is the robfig/cron catalogue package.
var Package = &c.Package{ID: 51, Name: "cron", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	// AddFunc's job runs on a goroutine of its own at each activation (cron.go:199), so a run still going when the
	// next activation is due overlaps it: concurrent with itself.
	add := c.Rule(c.M(cronPkg, "Cron", "AddFunc"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1,
		Entry: model.EntryScheduled, Runs: model.RunsConcurrent}}})
	// AddJob schedules a Job: the scheduler calls its Run at each activation, the same way (cron.go:156-165, 199).
	job := c.Rule(c.M(cronPkg, "Cron", "AddJob"), c.Entry{Wiring: []c.Wiring{{Kind: c.WireRegister, Path: &a0, Handler: &a1,
		Entry: model.EntryScheduled, Runs: model.RunsConcurrent,
		Methods: &c.MethodFilter{Form: c.MethodsNamed, Calls: []c.Callee{c.M(cronPkg, "Job", "Run")}}}}})
	for _, e := range []*c.Entry{&add, &job} {
		e.Module, e.Versions = cronPkg, c.Versions{Min: "v1.2.0", Max: "v1.2.0"}
	}
	return []c.Entry{add, job}
}
