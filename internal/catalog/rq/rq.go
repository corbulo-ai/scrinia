// Package rq is the catalogue of RQ (py:rq; lang/python names a Python module m as py:m): a function enqueued on a
// queue, which a worker process runs later, and a function a job decorator marks for enqueueing.
//
// Keys: Queue is a class (rq.Queue, a known library class of the Python translation), so q.enqueue(f) is keyed on
// (py:rq, Queue, enqueue); the job decorator on (py:rq.decorators, job). A function enqueued by its dotted name
// (q.enqueue("app.tasks.add")) is invoked by that path: RQ keeps no registry of names, the worker imports the module
// and calls the function the path names (rq/utils.py import_attribute), so the string's role is EffectCallablePath,
// matched to the program's function declared under that path; a function value is invoked by value (the callback).
package rq

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"rq"}

const (
	pkg    = "py:rq"
	source = "RQ 1.16 rq/queue.py: Queue.enqueue(f, *args, **kwargs), enqueue_call(func, args, kwargs, ...), " +
		"enqueue_at(datetime, f, *args), enqueue_in(time_delta, func, *args) create a Job holding f and push it; a worker " +
		"process pops the job and calls f(*args) (rq/job.py Job.perform); each returns the Job; rq/decorators.py job(queue, " +
		"...) returns a decorator wrapping f with a delay method enqueueing it"
)

// Package is the RQ catalogue package.
var Package = &c.Package{ID: 309, Name: "rq", Entries: entries()}

func entries() []c.Entry {
	// enqueued is a call enqueueing the function at argument fn with the arguments from fn+1 on: a worker runs it
	// later (another process), once per job; the result is the Job, a fresh object
	enqueued := func(fn uint8) c.Entry {
		f, rest := c.Arg(fn), c.Arg(fn+1)
		return c.Entry{Source: source, Labels: []model.LabelKind{model.LabelSchedule, model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectCallablePath, At: f}},
			Summary: &c.Summary{Params: fn + 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: f, When: c.WhenLater, Rest: &rest}}}}
	}
	return []c.Entry{
		c.Rule(c.Fn(pkg, "Queue"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.M(pkg, "Queue", "enqueue"), enqueued(0)),
		c.Rule(c.M(pkg, "Queue", "enqueue_call"), enqueued(0)),
		c.Rule(c.M(pkg, "Queue", "enqueue_at"), enqueued(1)),
		c.Rule(c.M(pkg, "Queue", "enqueue_in"), enqueued(1)),
		// @job(queue): the decorated function is a job a worker runs later, once per f.delay(...)
		c.Rule(c.Fn("py:rq.decorators", "job"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}},
			Wiring:  []c.Wiring{{Kind: c.WireRegister, Target: true, Entry: model.EntryConsumer, Runs: model.RunsConcurrent}}}),
	}
}
