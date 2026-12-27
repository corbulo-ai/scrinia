// Package apscheduler is the catalogue of APScheduler 3 (py:apscheduler.schedulers.*; lang/python names a Python module
// m as py:m): a function added to a scheduler as a job, which the scheduler runs later on its trigger.
//
// Keys: the schedulers are known library classes of the Python translation, by the module declaring each
// (apscheduler.schedulers.background.BackgroundScheduler, …), so sched.add_job(f, "interval", ...) is keyed on
// (py:apscheduler.schedulers.background, BackgroundScheduler, add_job); @sched.scheduled_job("cron", ...) returns
// the decorator, which the call applying it hands the function: a decorator factory's registration
// (catalog.Wiring.Target). A job given by its textual reference ("pkg.module:func") is resolved by import at run time:
// no rule states the string.
package apscheduler

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"apscheduler"}

const source = "APScheduler 3.10 apscheduler/schedulers/base.py BaseScheduler.add_job(func, trigger=None, args=None, kwargs=None, " +
	"...) adds a Job the scheduler runs on each fire time of its trigger, in its executor (a thread or process pool: runs " +
	"may overlap up to max_instances), and returns the Job; scheduled_job(trigger, args=None, ...) returns a decorator " +
	"calling add_job with the function; the subclasses in apscheduler/schedulers/{background,blocking,asyncio,gevent," +
	"tornado,twisted,qt}.py"

// Schedulers are the scheduler classes, by the module declaring each.
var Schedulers = []struct{ Module, Class string }{
	{"apscheduler.schedulers.background", "BackgroundScheduler"}, {"apscheduler.schedulers.blocking", "BlockingScheduler"},
	{"apscheduler.schedulers.asyncio", "AsyncIOScheduler"}, {"apscheduler.schedulers.gevent", "GeventScheduler"},
	{"apscheduler.schedulers.tornado", "TornadoScheduler"}, {"apscheduler.schedulers.twisted", "TwistedScheduler"},
	{"apscheduler.schedulers.qt", "QtScheduler"},
}

// Package is the APScheduler catalogue package.
var Package = &c.Package{ID: 313, Name: "apscheduler", Entries: entries()}

func entries() []c.Entry {
	a0 := c.Arg(0)
	fresh := []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
	var out []c.Entry
	for _, s := range Schedulers {
		pkg := "py:" + s.Module
		out = append(out,
			c.Rule(c.Fn(pkg, s.Class), c.Entry{Source: source, Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Results: fresh}}),
			c.Rule(c.M(pkg, s.Class, "add_job"), c.Entry{Source: source,
				Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: fresh,
					Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated}}},
				Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryScheduled, Runs: model.RunsConcurrent}}}),
			c.Rule(c.M(pkg, s.Class, "scheduled_job"), c.Entry{Source: source,
				Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: fresh},
				Wiring:  []c.Wiring{{Kind: c.WireRegister, Target: true, Entry: model.EntryScheduled, Runs: model.RunsConcurrent}}}))
	}
	return out
}
