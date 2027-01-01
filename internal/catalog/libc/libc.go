// Package libc is the catalogue of the C library (ISO C and POSIX) as C and C++ programs call it: functions with C
// linkage, named under the C library package (lang/cfamily.LibC) by their names alone. It states what changes the
// graph: the allocators' fresh results, the exits, the copies between the memory two pointers point at, the
// environment reads, what the library does beyond the program — files (files, streams), programs started (programs),
// the network (network), the machine, the clock and chance (surroundings) — the texts put together (textual), and POSIX
// threads' synchronisation: a mutex taken and given back, a thread started running its function and joined. What none
// of them states is told apart in package stdlib: a function that only computes, and one of which nothing is known.
package libc

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// pkg is the C library package (lang/cfamily.LibC; the catalogue imports no language package).
const pkg = "c"

// Package is the C library catalogue package.
var Package = &c.Package{ID: 300, Name: "libc", Entries: entries()}

type fn struct {
	name   string
	params uint8
}

func entries() []c.Entry {
	var out []c.Entry
	below := func(kind model.PositionKind, i uint8) c.Endpoint {
		return c.Endpoint{Kind: kind, Index: i, Below: true}
	}
	// the allocators: a fresh object, or NULL when the allocation fails (C11 7.22.3, POSIX strdup/strndup); a
	// reallocation or a string copy holds what its source pointed at
	for _, f := range []fn{{"malloc", 1}, {"calloc", 2}, {"aligned_alloc", 2}, {"realloc", 2}, {"reallocarray", 3}, {"strdup", 1},
		{"strndup", 2}} {
		s := &c.Summary{Params: f.params, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilMaybe}}}
		switch f.name {
		case "realloc", "reallocarray", "strdup", "strndup":
			s.Flows = []c.Flow{{From: below(model.PositionArg, 0), To: below(model.PositionResult, 0), How: c.HowCopy}}
		}
		out = append(out, c.Rule(c.Fn(pkg, f.name), c.Entry{Summary: s, Source: "ISO C11 7.22.3; POSIX.1-2008 strdup"}))
	}
	// the exits: the process ends
	for _, name := range []string{"exit", "_exit", "_Exit", "abort", "quick_exit"} {
		out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Exit: model.LeaveProcessExit, Source: "ISO C11 7.22.4"}))
	}
	// a failed assert(): the assert macro of <assert.h> calls the library's failure function, which aborts (glibc
	// __assert_fail, BSD and macOS __assert_rtn, musl and others __assert): an assertion
	for _, name := range []string{"__assert_fail", "__assert_rtn", "__assert", "_assert"} {
		out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Exit: model.LeaveProcessExit, Labels: []model.LabelKind{model.LabelAssert},
			Source: "ISO C11 7.2.1.1; glibc assert/assert.h"}))
	}
	// the copies: what the source points at is written where the destination points; the result is the destination
	for _, f := range []fn{{"memcpy", 3}, {"memmove", 3}, {"strcpy", 2}, {"strncpy", 3}, {"strcat", 2}, {"strncat", 3}} {
		s := &c.Summary{Params: f.params, NResults: 1, Complete: true,
			Flows:   []c.Flow{{From: below(model.PositionArg, 1), To: below(model.PositionArg, 0), How: c.HowCopy}},
			Results: []c.Result{{Slot: 0, Alias: &c.Endpoint{Kind: model.PositionArg, Index: 0}, Nil: c.NilNever}}}
		out = append(out, c.Rule(c.Fn(pkg, f.name), c.Entry{Summary: s, Source: "ISO C11 7.24.2-7.24.3"}))
	}
	// the environment reads: the result is the value of the environment variable the string argument names, or NULL
	// when it is not set (as os.Getenv in Go; secure_getenv is getenv that answers NULL in a set-user-ID process):
	// the value comes from outside the program, and the call writes nothing
	a0, r0 := c.Arg(0), c.Res(0)
	for _, name := range []string{"getenv", "secure_getenv"} {
		s := &c.Summary{Params: 1, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
			Externals: []c.External{{To: r0, Source: model.InputEnv}}}
		out = append(out, c.Rule(c.Fn(pkg, name), c.Entry{Labels: []model.LabelKind{model.LabelEnvRead}, Summary: s,
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: &a0, Handler: &r0}}, Source: "ISO C11 7.22.4.6; glibc secure_getenv(3)"}))
	}
	for _, es := range [][]c.Entry{files(), streams(), descriptors(), programs(), network(), surroundings(), textual(), hooks(), threads()} {
		out = append(out, es...)
	}
	return out
}

// hooks are the registrations of a function the library calls later (a registered function is called): atexit
// and at_quick_exit register a function the process calls once at exit (ISO C11 7.22.4.2, 7.22.4.3: "the function
// pointed to by func, to be called without arguments at normal program termination"); signal installs a handler
// the process calls each time the signal is delivered, with the signal number (ISO C11 7.14.1.1); its result is
// the previous handler, a value the library holds (or SIG_ERR). A handler of SIG_DFL or SIG_IGN is no function the
// repository declares: nothing is registered.
func hooks() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	exitFn := func(name string) c.Entry {
		return c.Rule(c.Fn(pkg, name), c.Entry{Source: "ISO C11 7.22.4.2 atexit, 7.22.4.3 at_quick_exit",
			Summary: &c.Summary{Params: 1, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}})
	}
	return []c.Entry{exitFn("atexit"), exitFn("at_quick_exit"),
		c.Rule(c.Fn(pkg, "signal"), c.Entry{Source: "ISO C11 7.14.1.1 signal",
			Summary: &c.Summary{Params: 2, NResults: 1,
				Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated, Params: []c.Passed{c.Pass(a0)}}}}}),
	}
}

// pthreadSource is where the POSIX threads functions are specified.
const pthreadSource = "POSIX.1-2017 (IEEE Std 1003.1-2017) pthread_mutex_lock, pthread_spin_lock, pthread_rwlock_rdlock, pthread_create, pthread_join"

// threads are POSIX threads' events, each on the object its first argument points at (the mutex, the spin lock, the
// rwlock, the thread): a lock or a spin lock taken (waiting for it) and given back; trylock takes it only where it
// returns 0, which no truth test of its result says, so it is held nowhere; a read-write lock's unlock gives back
// whichever lock the caller holds, which no event kind states, so its operations are not modelled (an Open event
// on the lock). pthread_create starts a thread running its third argument, passed its fourth, after it returns;
// pthread_join waits for the thread to end. A lock call returns an error number the library makes: its result is
// stated complete.
func threads() []c.Entry {
	a0 := c.Arg(0)
	// each takes the object its one argument points at and returns an error number the library makes
	status := func() *c.Summary {
		return &c.Summary{Params: 1, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}
	}
	ev := func(name string, k c.EventKind, labels ...model.LabelKind) c.Entry {
		return c.Rule(c.Fn(pkg, name), c.Entry{Summary: status(), Events: []c.Event{{Kind: k, Object: a0}}, Labels: labels,
			Source: pthreadSource})
	}
	out := []c.Entry{
		ev("pthread_mutex_lock", c.EventLockAcquire, model.LabelLockAcquire, model.LabelBlocking),
		ev("pthread_mutex_trylock", c.EventLockTryAcquire, model.LabelLockAcquire),
		ev("pthread_mutex_unlock", c.EventLockRelease, model.LabelLockRelease),
		ev("pthread_spin_lock", c.EventLockAcquire, model.LabelLockAcquire, model.LabelBlocking),
		ev("pthread_spin_trylock", c.EventLockTryAcquire, model.LabelLockAcquire),
		ev("pthread_spin_unlock", c.EventLockRelease, model.LabelLockRelease),
	}
	for _, name := range []string{"pthread_rwlock_rdlock", "pthread_rwlock_wrlock", "pthread_rwlock_tryrdlock", "pthread_rwlock_trywrlock",
		"pthread_rwlock_unlock"} {
		out = append(out, ev(name, c.EventNotModelled))
	}
	start := c.Arg(3)
	return append(out,
		c.Rule(c.Fn(pkg, "pthread_create"), c.Entry{Source: pthreadSource,
			Summary: &c.Summary{Params: 4, NResults: 1, Callbacks: []c.Callback{{Function: c.Arg(2), When: c.WhenLater, Params: []c.Passed{c.Pass(start)}}}},
			Events:  []c.Event{{Kind: c.EventSpawn, Object: a0}}, Labels: []model.LabelKind{model.LabelSpawn}}),
		c.Rule(c.Fn(pkg, "pthread_join"), c.Entry{Source: pthreadSource, Events: []c.Event{{Kind: c.EventJoin, Object: a0}},
			Labels: []model.LabelKind{model.LabelJoin, model.LabelBlocking}}),
	)
}
