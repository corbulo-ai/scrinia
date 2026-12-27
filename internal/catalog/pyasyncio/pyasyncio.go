// Package pyasyncio is the catalogue of Python's asyncio module as Python programs call it (lang/python names a Python
// module m as py:m, and a value of a library class the source fixes calls its methods under the class's name): the
// calls that run a coroutine or a function value, now or later on the event loop or an executor's thread.
//
// A coroutine function's call runs nothing of its body (Python Language Reference 8.8.1; DeclAsync with DeclGenerator,
// model.LazyCall): the coroutine it returns runs where it is awaited, or where one of these calls takes it. A call
// taking a coroutine states a callback on that operand; memgraph runs the coroutine's function there (invokedMade).
//
// to_thread is a coroutine function whose await runs its function in another thread and waits for it: the call is
// stated as starting that thread. That the await waits for its end is no event the model has (an await is no call).
//
// Not stated: wait_for is a coroutine function itself (its work runs where its own coroutine is awaited); wait takes
// an iterable of tasks already scheduled.
package pyasyncio

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	asyncio = "py:asyncio"
	source  = "Python 3.12 Library Reference, asyncio: Runners (asyncio.run), Coroutines and Tasks (create_task, " +
		"ensure_future, gather, shield, TaskGroup.create_task, to_thread, run_coroutine_threadsafe), Event Loop (run_until_complete, create_task, call_soon, " +
		"call_soon_threadsafe, call_later, call_at, run_in_executor)"
)

// Package is the Python asyncio catalogue package.
var Package = &c.Package{ID: 325, Name: "pyasyncio", Entries: entries()}

func entries() []c.Entry {
	a0, a1, a2, recv, r0 := c.Arg(0), c.Arg(1), c.Arg(2), c.Recv(), c.Res(0)
	// now: the call runs the coroutine in argument 0 to completion before it returns (asyncio.run, a loop's
	// run_until_complete)
	now := func(callee c.Callee, params uint8) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Summary: &c.Summary{Params: params, NResults: 1,
			Callbacks: []c.Callback{{Function: a0, When: c.WhenNow}}}})
	}
	// task: the coroutine in argument 0 is wrapped in a task the event loop runs after the call returns; the task is
	// the object scheduled, the result or the receiver (a TaskGroup) when it holds it
	task := func(callee c.Callee, variadic bool, object c.Endpoint, fresh bool) c.Entry {
		s := &c.Summary{Params: 1, Variadic: variadic, NResults: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater, Queued: true}}}
		if fresh {
			s.Results = []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}
		}
		return c.Rule(callee, c.Entry{Source: source, Summary: s, Events: []c.Event{{Kind: c.EventSchedule, Object: object}},
			Labels: []model.LabelKind{model.LabelSchedule}})
	}
	// later: the loop calls the function value at fn with the arguments from rest on after the call returns, on the
	// loop's thread (call_soon and the timers: queued, running when the caller next suspends) or an executor's
	// (run_in_executor), or queued from another thread (call_soon_threadsafe: the caller is not on the loop); the
	// handle or future it returns is the object scheduled
	later := func(callee c.Callee, params uint8, fn, rest c.Endpoint, queued bool) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Events: []c.Event{{Kind: c.EventSchedule, Object: r0}},
			Labels: []model.LabelKind{model.LabelSchedule},
			Summary: &c.Summary{Params: params, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: fn, When: c.WhenLater, Rest: &rest, Queued: queued}}}})
	}
	var out []c.Entry
	out = append(out,
		now(c.Fn(asyncio, "run"), 2),
		// create_task(coro, *, name=None, context=None) and a loop's create_task: a new task
		task(c.Fn(asyncio, "create_task"), false, r0, true),
		// ensure_future(obj): a coroutine is wrapped in a new task; a future or task is returned as it is
		task(c.Fn(asyncio, "ensure_future"), false, r0, false),
		// gather(*aws): each coroutine is wrapped in a task; the result is a future of their results
		task(c.Fn(asyncio, "gather"), true, r0, true),
		// shield(aw): a coroutine is wrapped in a task (ensure_future); the result is a new future over it
		task(c.Fn(asyncio, "shield"), false, r0, true),
		// to_thread(func, /, *args, **kwargs): func(*args) runs in a separate thread
		c.Rule(c.Fn(asyncio, "to_thread"), c.Entry{Source: source, Events: []c.Event{{Kind: c.EventSpawn, Object: r0}},
			Labels: []model.LabelKind{model.LabelSpawn},
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenLater, Rest: &a1}}}}),
		// run_coroutine_threadsafe(coro, loop): the coroutine is submitted to the loop, which runs in another thread; the
		// result is a concurrent.futures.Future over it
		c.Rule(c.Fn(asyncio, "run_coroutine_threadsafe"), c.Entry{Source: source, Events: []c.Event{{Kind: c.EventSchedule, Object: r0}},
			Labels: []model.LabelKind{model.LabelSchedule},
			Summary: &c.Summary{Params: 2, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}}),
		// TaskGroup.create_task(coro): a new task the group holds and awaits on its exit
		task(c.M(asyncio, "TaskGroup", "create_task"), false, recv, true))
	for _, loop := range []string{"AbstractEventLoop", "BaseEventLoop"} {
		out = append(out,
			now(c.M(asyncio, loop, "run_until_complete"), 1),
			task(c.M(asyncio, loop, "create_task"), false, r0, true),
			// call_soon(callback, *args), call_soon_threadsafe(callback, *args)
			later(c.M(asyncio, loop, "call_soon"), 2, a0, a1, true),
			later(c.M(asyncio, loop, "call_soon_threadsafe"), 2, a0, a1, false),
			// call_later(delay, callback, *args), call_at(when, callback, *args)
			later(c.M(asyncio, loop, "call_later"), 3, a1, a2, true),
			later(c.M(asyncio, loop, "call_at"), 3, a1, a2, true),
			// run_in_executor(executor, func, *args): func(*args) runs on the executor's thread
			later(c.M(asyncio, loop, "run_in_executor"), 3, a1, a2, false))
	}
	return out
}
