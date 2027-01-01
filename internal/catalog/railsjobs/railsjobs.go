// Package railsjobs is the catalogue of work that a class of a Ruby program hands over by a class method and an object of
// the class does: Sidekiq's and Active Job's jobs and Action Mailer's messages. lang/ruby (jobs.go) passes the method
// that does it as the call's block, argument 0, and says register_job, a name of its own, of each job class.
package railsjobs

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"sidekiq", "activejob", "actionmailer"}

const source = "Sidekiq 7.3 lib/sidekiq/job.rb (ClassMethods: perform_async(*args), perform_in and perform_at(time, *args), " +
	"perform_inline and perform_sync(*args) run it in the caller, perform_bulk(list of argument lists)), processor.rb " +
	"(execute_job: inst.perform(*cloned_args)); Rails 8.0 activejob enqueuing.rb (perform_later), execution.rb (perform_now); " +
	"actionmailer base.rb (method_missing: MessageDelivery.new(self, action, *args)), message_delivery.rb (processed_mailer: process(action, *args))"

// Package is the catalogue package.
var Package = &c.Package{ID: 363, Name: "rails-jobs", Entries: entries()}

func entries() []c.Entry {
	work := c.Arg(0)
	// run is the work done with the call's arguments from first on, after the block that a Ruby method takes first.
	run := func(when c.When, first uint8) []c.Callback {
		from := c.Arg(first)
		return []c.Callback{{Function: work, When: when, Params: []c.Passed{{Kind: c.PassMade}}, Rest: &from}}
	}
	call := func(owner, name string, cbs []c.Callback, labels ...model.LabelKind) c.Entry {
		params := uint8(2) // the block, and what follows it
		if r := cbs[0].Rest; r != nil {
			params = r.Index + 1
		}
		return c.Rule(c.M("ruby", owner, name), c.Entry{Source: source, Labels: labels, Summary: &c.Summary{Params: params, Variadic: true,
			NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}, Callbacks: cbs}})
	}
	const sidekiq, job = "Sidekiq::Job::ClassMethods", "#<Class:ActiveJob::Base>"
	return []c.Entry{
		c.Rule(c.M("ruby", "Sidekiq::Job", "register_job"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: c.Arg(1), When: c.WhenRepeated}}},
			Wiring: []c.Wiring{{Kind: c.WireRegister, Handler: ptr(c.Arg(1)), Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}}),
		call(sidekiq, "perform_async", run(c.WhenLater, 1), model.LabelSchedule),
		call(sidekiq, "perform_in", run(c.WhenLater, 2), model.LabelSchedule),
		call(sidekiq, "perform_at", run(c.WhenLater, 2), model.LabelSchedule),
		call(sidekiq, "perform_inline", run(c.WhenNow, 1)),
		call(sidekiq, "perform_sync", run(c.WhenNow, 1)),
		call(sidekiq, "perform_bulk", []c.Callback{{Function: work, When: c.WhenRepeated}}, model.LabelSchedule),
		call(job, "perform_later", run(c.WhenLater, 1), model.LabelSchedule),
		call(job, "perform_now", run(c.WhenNow, 1)),
		call("#<Class:ActionMailer::Base>", "message", run(c.WhenLater, 1)),
	}
}

func ptr(e c.Endpoint) *c.Endpoint { return &e }
