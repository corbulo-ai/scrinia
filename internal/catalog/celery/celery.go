// Package celery is the catalogue of Celery (py:celery; lang/python names a Python module m as py:m): a function
// registered as a task, which a worker runs later per message, and a task sent by its name.
//
// Keys: @app.task applied to a def (the decorator form without arguments) is a call of the application's task method
// with the decorated function as argument 0, keyed on the resolved method (py:celery, Celery, task); @shared_task
// likewise on (py:celery, shared_task). The decorator form with arguments (@app.task(name=...)) returns the
// decorator: the call applying it registers the function (a decorator factory's registration); its keyword arguments
// bind by name: the item is open, and the registration's name is its name keyword when the call gives one.
package celery

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"celery"}

const (
	pkg    = "py:celery"
	source = "Celery 5.3 celery/app/base.py: Celery.task (a function given registers a task: _task_from_fun, whose " +
		"name is gen_task_name(app, fun.__name__, fun.__module__), module.function; the decorated name is bound to the " +
		"task), Celery.send_task(name, args=None, kwargs=None, ...) sends a message naming the task; " +
		"celery/app/__init__.py shared_task; celery/app/task.py Task.run is the function, called by a worker per message"
)

// Package is the Celery catalogue package.
var Package = &c.Package{ID: 307, Name: "celery", Entries: entries()}

func entries() []c.Entry {
	a0 := c.Arg(0)
	fn, factory := c.Arity(a0, c.FormFunction), c.Arity(a0, c.FormAbsent)
	// a function registered as a task: a worker calls it later, once per message naming the task, with the message's
	// arguments; it is registered under its module-qualified name. Called with options only (@app.task(name=...),
	// no function) the method returns the decorator, which registers what it is applied to: a decorator factory's
	// registration (catalog.Wiring.Target), under the name its name keyword gives (Task.name; else module.function)
	register := c.Entry{Source: source,
		Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated, If: fn}}},
		Wiring: []c.Wiring{
			{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: fn},
			{Kind: c.WireRegister, Target: true, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: factory},
		},
		Roles: []c.OperandRole{{Role: model.EffectHandlerPath, At: a0}, {Role: model.EffectTopic, At: c.Named(1, "name")}}, RolesComplete: true}
	return []c.Entry{
		c.Rule(c.Fn(pkg, "Celery"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
		c.Rule(c.M(pkg, "Celery", "task"), register),
		c.Rule(c.Fn(pkg, "shared_task"), register),
		// app.send_task(name, args): publishes a message naming the task; a worker runs the task registered under it
		c.Rule(c.M(pkg, "Celery", "send_task"), c.Entry{Source: source, Labels: []model.LabelKind{model.LabelPublish},
			Roles: []c.OperandRole{{Role: model.EffectTopic, At: a0}, {Role: model.EffectData, At: c.Arg(1)}}, RolesComplete: true,
			Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
	}
}
