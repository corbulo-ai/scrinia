// Package nodecron is the catalogue of node-cron (npm:node-cron): a function scheduled on a cron expression, which the
// scheduler calls later, on every match of the expression (a registered function is called).
//
// Keys: node-cron's entry exports schedule (index.d.ts, @types/node-cron 3: `export function schedule(cronExpression:
// string, func: ((now: Date | "manual" | "init") => void) | string, options?: ScheduleOptions): ScheduledTask`), so
// cron.schedule(expr, fn) is (npm:node-cron, "", schedule). A string in place of the function names a script file
// node-cron forks (a background task), no function of the program.
package nodecron

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"nodecron"}

// Package is the node-cron catalogue package.
var Package = &c.Package{ID: 71, Name: "node-cron", Entries: entries()}

func entries() []c.Entry {
	// schedule(expression, fn, options): fn runs on each match, given the time it fired; the task is returned (a
	// fresh object the library makes)
	return []c.Entry{
		s.R("schedule", func() *s.S {
			return s.Sig(3).Fresh().Calls(c.Callback{Function: s.A1, When: c.WhenRepeated, Params: []c.Passed{c.Made()}}).
				Wire(c.Wiring{Kind: c.WireRegister, Path: s.P(s.A0), Handler: s.P(s.A1), Entry: model.EntryScheduled, Runs: model.RunsConcurrent})
		}).Rule(c.Fn("npm:node-cron", "schedule")),
	}
}
