// Package javaconc is the catalogue of Java's threads, executors, CompletableFuture, monitors and locks as Java
// programs call them (lang/java names a JDK method java:<package>.<class>.<name>(<erased parameter types>), a
// nested class by its binary name, Outer$Inner; a constructor is <init>): a thread or task started running its
// Runnable, Callable or Supplier, a lock taken and given back.
//
// The method a callback runs is called through the argument's type: its Match is the slot of the interface method
// (Runnable's run(), Callable's call(), Supplier's get()), so a lambda or method reference passed is linked to
// itself, an object of a repository class to the class's method in that slot, and any other value to the dispatch
// node of the slot over its type's subtypes (link nominalCallback).
//
// A synchronized block or method enters the object's monitor before its body and exits it on every way out
// (lang/java monitor): <monitorenter> and <monitorexit> of java.lang.Object, the JVM's instructions, take and give
// back the object's lock. A Lock's lock()/lockInterruptibly() take it, tryLock() takes it only where it returns
// true, unlock() gives it back.
package javaconc

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	lang       = "java:java.lang"
	concurrent = "java:java.util.concurrent"
	locks      = "java:java.util.concurrent.locks"
	function   = "java:java.util.function"
	source     = "Java SE 21 API: java.lang.Thread, java.util.concurrent (Executor, ExecutorService, ScheduledExecutorService, " +
		"CompletableFuture), java.util.concurrent.locks.Lock, java.util.Timer; JLS 17.1 (synchronization), JVMS 6.5 monitorenter/monitorexit"
)

// Package is the Java concurrency catalogue package.
var Package = &c.Package{ID: 327, Name: "javaconc", Entries: entries()}

// task is a functional interface whose one method a library runs: its type and its method's name and slot.
type task struct {
	pkg, class, slot string
}

var (
	runnable = task{lang, "Runnable", "run()"}
	callable = task{concurrent, "Callable", "call()"}
	supplier = task{function, "Supplier", "get()"}
	fn       = task{function, "Function", "apply(java.lang.Object)"}
	consumer = task{function, "Consumer", "accept(java.lang.Object)"}
	bifn     = task{function, "BiFunction", "apply(java.lang.Object,java.lang.Object)"}
	biconsum = task{function, "BiConsumer", "accept(java.lang.Object,java.lang.Object)"}
)

const (
	rn   = "java.lang.Runnable"
	cl   = "java.util.concurrent.Callable"
	unit = "java.util.concurrent.TimeUnit"
	exe  = "java.util.concurrent.Executor"
	obj  = "java.lang.Object"
	str  = "java.lang.String"
)

func entries() []c.Entry {
	recv := c.Recv()
	// runs is a callback of the task at endpoint at, run when (after the call returns: once, or repeatedly)
	runs := func(at c.Endpoint, t task, when c.When) c.Callback {
		m := c.M(t.pkg, t.class, t.slot)
		return c.Callback{Function: at, Method: &m, Match: t.slot, When: when}
	}
	// a summary of params parameters returning a fresh object (a Future, a Thread) or nothing
	fresh := func(params uint8, cbs ...c.Callback) *c.Summary {
		return &c.Summary{Params: params, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}, Callbacks: cbs}
	}
	void := func(params uint8, cbs ...c.Callback) *c.Summary { return &c.Summary{Params: params, Callbacks: cbs} }
	ev := func(callee c.Callee, k c.EventKind, object c.Endpoint, s *c.Summary, labels ...model.LabelKind) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Summary: s, Events: []c.Event{{Kind: k, Object: object}}, Labels: labels})
	}
	plain := func(callee c.Callee, s *c.Summary) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Summary: s})
	}
	var out []c.Entry

	// Thread: a constructor given a Runnable keeps it as the thread's target, which run() (the thread's body, which
	// a subclass may replace) runs once start() is called; join() waits for the thread to end
	for _, k := range []struct {
		sig string
		at  uint8
	}{{"(" + rn + ")", 0}, {"(" + rn + "," + str + ")", 0}, {"(java.lang.ThreadGroup," + rn + ")", 1},
		{"(java.lang.ThreadGroup," + rn + "," + str + ")", 1}, {"(java.lang.ThreadGroup," + rn + "," + str + ",long)", 1},
		{"(java.lang.ThreadGroup," + rn + "," + str + ",long,boolean)", 1}} {
		out = append(out, plain(c.M(lang, "Thread", "<init>"+k.sig), void(params(k.sig), runs(c.Arg(k.at), runnable, c.WhenLater))))
	}
	thread := task{lang, "Thread", "run()"}
	out = append(out,
		ev(c.M(lang, "Thread", "start()"), c.EventSpawn, recv, void(0, runs(recv, thread, c.WhenLater)), model.LabelSpawn),
		ev(c.M(lang, "Thread", "startVirtualThread("+rn+")"), c.EventSpawn, c.Res(0), fresh(1, runs(c.Arg(0), runnable, c.WhenLater)), model.LabelSpawn),
		ev(c.M(lang, "Thread", "join()"), c.EventJoin, recv, void(0), model.LabelJoin, model.LabelBlocking),
		ev(c.M(lang, "Thread", "join(long)"), c.EventJoin, recv, void(1), model.LabelJoin, model.LabelBlocking))

	// executors: execute and submit run the task on one of the executor's threads after the call returns (the
	// executor is the spawn's object); schedule runs it after a delay, scheduleAtFixedRate/WithFixedDelay
	// repeatedly. A method is named by the class that declares it, so each declaring class has its rule.
	type submit struct {
		class, name, sig string
		t                task
		result           bool
		kind             c.EventKind
		when             c.When
	}
	var subs []submit
	for _, class := range []string{"Executor", "ExecutorService", "ScheduledExecutorService", "AbstractExecutorService",
		"ThreadPoolExecutor", "ScheduledThreadPoolExecutor", "ForkJoinPool"} {
		if class != "AbstractExecutorService" {
			subs = append(subs, submit{class, "execute", "(" + rn + ")", runnable, false, c.EventSpawn, c.WhenLater})
		}
		if class != "Executor" && class != "ThreadPoolExecutor" {
			subs = append(subs, submit{class, "submit", "(" + rn + ")", runnable, true, c.EventSpawn, c.WhenLater},
				submit{class, "submit", "(" + rn + "," + obj + ")", runnable, true, c.EventSpawn, c.WhenLater},
				submit{class, "submit", "(" + cl + ")", callable, true, c.EventSpawn, c.WhenLater})
		}
		if class == "ScheduledExecutorService" || class == "ScheduledThreadPoolExecutor" {
			subs = append(subs, submit{class, "schedule", "(" + rn + ",long," + unit + ")", runnable, true, c.EventSchedule, c.WhenLater},
				submit{class, "schedule", "(" + cl + ",long," + unit + ")", callable, true, c.EventSchedule, c.WhenLater},
				submit{class, "scheduleAtFixedRate", "(" + rn + ",long,long," + unit + ")", runnable, true, c.EventSchedule, c.WhenRepeated},
				submit{class, "scheduleWithFixedDelay", "(" + rn + ",long,long," + unit + ")", runnable, true, c.EventSchedule, c.WhenRepeated})
		}
	}
	for _, s := range subs {
		cb := runs(c.Arg(0), s.t, s.when)
		sum := void(params(s.sig), cb)
		if s.result {
			sum = fresh(params(s.sig), cb)
		}
		out = append(out, ev(c.M(concurrent, s.class, s.name+s.sig), s.kind, recv, sum, model.LabelSpawn))
	}
	join := func(class, name string, params uint8) c.Entry {
		return ev(c.M(concurrent, class, name), c.EventJoin, recv, &c.Summary{Params: params, NResults: 1}, model.LabelJoin, model.LabelBlocking)
	}
	out = append(out, join("Future", "get()", 0), join("Future", "get(long,"+unit+")", 2),
		join("FutureTask", "get()", 0), join("FutureTask", "get(long,"+unit+")", 2),
		join("CompletableFuture", "get()", 0), join("CompletableFuture", "get(long,"+unit+")", 2), join("CompletableFuture", "join()", 0),
		// CompletableFuture: runAsync and supplyAsync run the task on the common pool (or the executor given) after
		// the call returns, the new future being the spawn's object; a dependent stage's function runs once this
		// future completes (in the completing thread, or for the *Async forms on the pool), each a callback after
		// the call returns that makes a new future
		ev(c.M(concurrent, "CompletableFuture", "runAsync("+rn+")"), c.EventSpawn, c.Res(0), fresh(1, runs(c.Arg(0), runnable, c.WhenLater)), model.LabelSpawn),
		ev(c.M(concurrent, "CompletableFuture", "runAsync("+rn+","+exe+")"), c.EventSpawn, c.Res(0), fresh(2, runs(c.Arg(0), runnable, c.WhenLater)), model.LabelSpawn),
		ev(c.M(concurrent, "CompletableFuture", "supplyAsync(java.util.function.Supplier)"), c.EventSpawn, c.Res(0), fresh(1, runs(c.Arg(0), supplier, c.WhenLater)), model.LabelSpawn),
		ev(c.M(concurrent, "CompletableFuture", "supplyAsync(java.util.function.Supplier,"+exe+")"), c.EventSpawn, c.Res(0), fresh(2, runs(c.Arg(0), supplier, c.WhenLater)), model.LabelSpawn))
	for _, st := range []struct {
		name, param string
		t           task
	}{{"thenApply", "java.util.function.Function", fn}, {"thenAccept", "java.util.function.Consumer", consumer},
		{"thenRun", rn, runnable}, {"thenCompose", "java.util.function.Function", fn},
		{"handle", "java.util.function.BiFunction", bifn}, {"whenComplete", "java.util.function.BiConsumer", biconsum}} {
		out = append(out, plain(c.M(concurrent, "CompletableFuture", st.name+"("+st.param+")"), fresh(1, runs(c.Arg(0), st.t, c.WhenLater))),
			ev(c.M(concurrent, "CompletableFuture", st.name+"Async("+st.param+")"), c.EventSpawn, c.Res(0),
				fresh(1, runs(c.Arg(0), st.t, c.WhenLater)), model.LabelSpawn),
			ev(c.M(concurrent, "CompletableFuture", st.name+"Async("+st.param+","+exe+")"), c.EventSpawn, c.Res(0),
				fresh(2, runs(c.Arg(0), st.t, c.WhenLater)), model.LabelSpawn))
	}
	out = append(out, plain(c.M(concurrent, "CompletableFuture", "exceptionally(java.util.function.Function)"), fresh(1, runs(c.Arg(0), fn, c.WhenLater))),
		// monitors and locks
		ev(c.M(lang, "Object", "<monitorenter>"), c.EventLockAcquire, recv, void(0), model.LabelLockAcquire, model.LabelBlocking),
		ev(c.M(lang, "Object", "<monitorexit>"), c.EventLockRelease, recv, void(0), model.LabelLockRelease))
	for _, class := range []string{"Lock", "ReentrantLock", "ReentrantReadWriteLock$ReadLock", "ReentrantReadWriteLock$WriteLock"} {
		out = append(out,
			ev(c.M(locks, class, "lock()"), c.EventLockAcquire, recv, void(0), model.LabelLockAcquire, model.LabelBlocking),
			ev(c.M(locks, class, "lockInterruptibly()"), c.EventLockAcquire, recv, void(0), model.LabelLockAcquire, model.LabelBlocking),
			ev(c.M(locks, class, "tryLock()"), c.EventLockTryAcquire, recv, &c.Summary{Params: 0, NResults: 1}, model.LabelLockAcquire),
			ev(c.M(locks, class, "tryLock(long,"+unit+")"), c.EventLockTryAcquire, recv, &c.Summary{Params: 2, NResults: 1}, model.LabelLockAcquire, model.LabelBlocking),
			ev(c.M(locks, class, "unlock()"), c.EventLockRelease, recv, void(0), model.LabelLockRelease))
	}
	// java.util.Timer: schedule runs the TimerTask's run() on the timer's thread, once, or repeatedly when a period is
	// given; the task given is what is scheduled (TimerTask.cancel ends it)
	timer := task{"java:java.util", "TimerTask", "run()"}
	const tt = "java.util.TimerTask"
	for _, s := range []struct {
		name, sig string
		when      c.When
	}{{"schedule", "(" + tt + ",long)", c.WhenLater}, {"schedule", "(" + tt + ",java.util.Date)", c.WhenLater},
		{"schedule", "(" + tt + ",long,long)", c.WhenRepeated}, {"schedule", "(" + tt + ",java.util.Date,long)", c.WhenRepeated},
		{"scheduleAtFixedRate", "(" + tt + ",long,long)", c.WhenRepeated}, {"scheduleAtFixedRate", "(" + tt + ",java.util.Date,long)", c.WhenRepeated}} {
		out = append(out, ev(c.M("java:java.util", "Timer", s.name+s.sig), c.EventSchedule, c.Arg(0), void(params(s.sig), runs(c.Arg(0), timer, s.when)), model.LabelSchedule))
	}
	return out
}

// params is the parameter count of an erased signature "(a,b)".
func params(sig string) uint8 {
	if sig == "()" {
		return 0
	}
	return uint8(strings.Count(sig, ",") + 1)
}
