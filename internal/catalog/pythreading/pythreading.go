// Package pythreading is the catalogue of Python's threading and queue modules as Python programs call them
// (lang/python names a Python module m as py:m, and a value of a library class the source fixes calls its methods
// under the class's name: lang/python libraryClasses): a lock taken and given back, a thread started running its
// target, a queue's messages handed over. They are events on the object the method is called on.
//
// A with statement on a lock calls its __enter__ and __exit__ (PEP 343, lang/python except.go with): __enter__
// takes the lock (acquire), __exit__ gives it back, on every way out of the block. acquire(blocking=False) and
// acquire(timeout=t) take the lock only where they return True; the rule states the blocking form (the one the
// with statement and a plain acquire() call are), so such a call is read as taking it.
package pythreading

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	threading = "py:threading"
	queue     = "py:queue"
	futures   = "py:concurrent.futures"
	source    = "Python 3.10 Library Reference, threading: Lock Objects, RLock Objects, Thread Objects; queue: Queue Objects (put, get); " +
		"concurrent.futures: Executor Objects (submit)"
)

// Package is the Python threading and queue catalogue package.
var Package = &c.Package{ID: 306, Name: "pythreading", Entries: entries()}

func entries() []c.Entry {
	recv := c.Recv()
	ev := func(callee c.Callee, k c.EventKind, s *c.Summary, labels ...model.LabelKind) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Summary: s, Events: []c.Event{{Kind: k, Object: recv}}, Labels: labels})
	}
	// made is a constructor's summary: a fresh object, its arguments the object's settings
	made := func(params uint8) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	}
	// flag and none are a method's summary whose result the library makes from no input: a flag, None
	result := func(params uint8, n c.Nil) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: n}}}
	}
	flag := func(params uint8) *c.Summary { return result(params, c.NilNever) }
	none := func(params uint8) *c.Summary { return result(params, c.NilAlways) }
	var out []c.Entry
	for _, class := range []string{"Lock", "RLock"} {
		out = append(out, c.Rule(c.Fn(threading, class), c.Entry{Source: source, Summary: made(0)}),
			ev(c.M(threading, class, "acquire"), c.EventLockAcquire, flag(2), model.LabelLockAcquire, model.LabelBlocking),
			ev(c.M(threading, class, "__enter__"), c.EventLockAcquire, flag(0), model.LabelLockAcquire, model.LabelBlocking),
			ev(c.M(threading, class, "release"), c.EventLockRelease, none(0), model.LabelLockRelease),
			ev(c.M(threading, class, "__exit__"), c.EventLockRelease, none(3), model.LabelLockRelease))
	}
	// Thread(group=None, target=None, name=None, args=(), kwargs={}): the thread runs target(*args) once start() is
	// called, after the construction returns; start() starts it; join() waits for it to end
	target, args := c.Named(1, "target"), c.Named(3, "args").Elem()
	out = append(out,
		c.Rule(c.Fn(threading, "Thread"), c.Entry{Source: source, Summary: &c.Summary{Params: 6, NResults: 1,
			Results:   []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
			Callbacks: []c.Callback{{Function: target, When: c.WhenLater, Rest: &args}}}}),
		ev(c.M(threading, "Thread", "start"), c.EventSpawn, none(0), model.LabelSpawn),
		ev(c.M(threading, "Thread", "join"), c.EventJoin, none(1), model.LabelJoin, model.LabelBlocking))
	// an executor's submit(fn, /, *args, **kwargs) schedules fn(*args) on one of its threads (or processes) and returns the
	// future of its result
	a1 := c.Arg(1)
	for _, class := range []string{"Executor", "ThreadPoolExecutor", "ProcessPoolExecutor"} {
		out = append(out, c.Rule(c.M(futures, class, "submit"), c.Entry{Source: source, Events: []c.Event{{Kind: c.EventSpawn, Object: c.Res(0)}},
			Labels: []model.LabelKind{model.LabelSpawn},
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: c.Arg(0), When: c.WhenLater, Rest: &a1}}}}))
	}
	// a queue's put hands an item to it (waiting for room when it is bounded and full), get takes one out (waiting
	// for one): the item put is an element of the queue, the item got one of its elements
	for _, class := range []string{"Queue", "LifoQueue", "PriorityQueue", "SimpleQueue"} {
		out = append(out, c.Rule(c.Fn(queue, class), c.Entry{Source: source, Summary: made(1)}),
			ev(c.M(queue, class, "put"), c.EventSend, &c.Summary{Params: 3, NResults: 1, Complete: true,
				Results: []c.Result{{Slot: 0, Nil: c.NilAlways}}, Flows: []c.Flow{{From: c.Named(0, "item"), To: recv.Elem(), How: c.HowCopy}}}, model.LabelBlocking),
			ev(c.M(queue, class, "get"), c.EventReceive, &c.Summary{Params: 2, NResults: 1, Complete: true,
				Flows: []c.Flow{{From: recv.Elem(), To: c.Res(0), How: c.HowCopy}}}, model.LabelBlocking))
	}
	return out
}
