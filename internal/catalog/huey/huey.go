// Package huey is the catalogue of Huey (py:huey; lang/python names a Python module m as py:m): a function declared a
// task or a periodic task of a Huey instance, which the consumer runs later — per enqueued call, or on its schedule.
//
// Keys: the Huey classes are known library classes of the Python translation (huey.RedisHuey and its kin), so
// @huey.task() is a call of the instance's task method returning the decorator, keyed on (py:huey, <class>, task);
// the call applying the decorator hands the function: a decorator factory's registration (catalog.Wiring.Target).
// Calling the decorated function enqueues it (by value, through the TaskWrapper the decorator returns): no rule
// states that call.
package huey

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Vocabulary are the names of this package that shared packages must not contain (R2).
var Vocabulary = []string{"huey"}

const (
	pkg    = "py:huey"
	source = "Huey 2.5 huey/api.py: class Huey with task(retries=0, retry_delay=0, priority=None, context=False, name=None, " +
		"expires=None, **kwargs) and periodic_task(validate_datetime, retries=0, ...), each returning a decorator that " +
		"registers the function (Huey._registry) as a TaskWrapper; the consumer (huey/consumer.py) executes a task per " +
		"message, and a periodic task whenever validate_datetime accepts the time; huey/__init__.py exports Huey and the " +
		"storage subclasses RedisHuey, RedisExpireHuey, PriorityRedisHuey, PriorityRedisExpireHuey, SqliteHuey, MemoryHuey, " +
		"FileHuey"
)

// Classes are the Huey classes whose instances register tasks (huey/__init__.py).
var Classes = []string{"Huey", "RedisHuey", "RedisExpireHuey", "PriorityRedisHuey", "PriorityRedisExpireHuey", "SqliteHuey",
	"MemoryHuey", "FileHuey"}

// Package is the Huey catalogue package.
var Package = &c.Package{ID: 312, Name: "huey", Entries: entries()}

func entries() []c.Entry {
	decorator := func(params uint8, entry model.EntryKind) c.Entry {
		return c.Entry{Source: source,
			Summary: &c.Summary{Params: params, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}},
			Wiring:  []c.Wiring{{Kind: c.WireRegister, Target: true, Entry: entry, Runs: model.RunsConcurrent}}}
	}
	var out []c.Entry
	for _, cls := range Classes {
		out = append(out,
			c.Rule(c.Fn(pkg, cls), c.Entry{Source: source,
				Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}}),
			c.Rule(c.M(pkg, cls, "task"), decorator(0, model.EntryConsumer)),
			c.Rule(c.M(pkg, cls, "periodic_task"), decorator(1, model.EntryScheduled)))
	}
	return out
}
