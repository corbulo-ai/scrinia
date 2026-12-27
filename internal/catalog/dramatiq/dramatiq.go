// Package dramatiq is the catalogue of Dramatiq (py:dramatiq; lang/python names a Python module m as py:m): a function
// declared an actor, which a worker runs later, once per message sent to it.
//
// Keys: @dramatiq.actor applied to a def (the decorator form without arguments) is a call of (py:dramatiq, actor)
// with the function as argument 0: its callback; @dramatiq.actor(queue_name=...) returns the decorator, which the
// call applying it hands the function: a decorator factory's registration (catalog.Wiring.Target). The actor's send
// is a method of the Actor object the decorator binds to the function's name, invoked by value: no rule states it.
package dramatiq

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"dramatiq"}

const (
	pkg    = "py:dramatiq"
	source = "Dramatiq 1.16 dramatiq/actor.py: actor(fn=None, *, actor_class=Actor, actor_name=None, queue_name='default', " +
		"priority=0, broker=None, **options) declares fn an Actor (named fn.__name__ unless actor_name is given) when fn is " +
		"given, else returns the decorator; a worker (dramatiq/worker.py _WorkerThread.process_message) calls the actor's " +
		"fn with each message's arguments"
)

// Package is the Dramatiq catalogue package.
var Package = &c.Package{ID: 311, Name: "dramatiq", Entries: entries()}

func entries() []c.Entry {
	a0 := c.Arg(0)
	fn, factory := c.Arity(a0, c.FormFunction), c.Arity(a0, c.FormAbsent)
	return []c.Entry{
		c.Rule(c.Fn(pkg, "actor"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenRepeated, If: fn}}},
			Wiring: []c.Wiring{
				{Kind: c.WireRegister, Handler: &a0, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: fn},
				{Kind: c.WireRegister, Target: true, Entry: model.EntryConsumer, Runs: model.RunsConcurrent, If: factory},
			}}),
	}
}
