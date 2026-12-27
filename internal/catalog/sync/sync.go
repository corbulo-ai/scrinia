// Package sync is the catalogue of sync: lock acquire and release, wait-group counters and joins, once, as events
// on the object the call acts on (D-20; happens-before D-21 and lock protection D-22 are derived from them); and the
// synchronisers it does not model yet (sync.Map, sync.Cond, sync/atomic) as Open events on their objects.
package sync

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const pkg = "sync"

// Package is the sync catalogue package.
var Package = &c.Package{ID: 7, Name: "sync", Entries: append(entries(), containerRules()...), Cells: cells()}

func entries() []c.Entry {
	recv, a0 := c.Recv(), c.Arg(0)
	ev := func(recvType, name string, k c.EventKind, l model.LabelKind) c.Entry {
		return c.Rule(c.M(pkg, recvType, name), c.Entry{Events: []c.Event{{Kind: k, Object: recv}}, Labels: []model.LabelKind{l}})
	}
	return append([]c.Entry{
		ev("Mutex", "Lock", c.EventLockAcquire, model.LabelLockAcquire),
		ev("Mutex", "Unlock", c.EventLockRelease, model.LabelLockRelease),
		// TryLock holds the lock only where it returned true (the success edge of a branch on its result)
		ev("Mutex", "TryLock", c.EventLockTryAcquire, model.LabelLockAcquire),
		ev("RWMutex", "TryLock", c.EventLockTryAcquire, model.LabelLockAcquire),
		ev("RWMutex", "TryRLock", c.EventRLockTryAcquire, model.LabelLockAcquire),
		ev("RWMutex", "Lock", c.EventLockAcquire, model.LabelLockAcquire),
		ev("RWMutex", "Unlock", c.EventLockRelease, model.LabelLockRelease),
		ev("RWMutex", "RLock", c.EventRLockAcquire, model.LabelLockAcquire),
		ev("RWMutex", "RUnlock", c.EventRLockRelease, model.LabelLockRelease),
		ev("WaitGroup", "Add", c.EventGroupAdd, model.LabelJoin),
		ev("WaitGroup", "Done", c.EventGroupDone, model.LabelJoin),
		ev("WaitGroup", "Wait", c.EventJoin, model.LabelJoin),
		c.Rule(c.M(pkg, "WaitGroup", "Go"), c.Entry{Events: []c.Event{{Kind: c.EventSpawn, Object: recv}}, Labels: []model.LabelKind{model.LabelJoin, model.LabelSpawn},
			Summary: &c.Summary{Params: 1, Callbacks: []c.Callback{{Function: a0, When: c.WhenLater}}}}),
		// its summary (it calls its argument) is the recorded one ported from sync's source
		c.Rule(c.M(pkg, "Once", "Do"), c.Entry{Events: []c.Event{{Kind: c.EventOnce, Object: recv}}}),
	}, notModelled()...)
}

// notModelled are the synchronisers no rule models yet: every method of sync.Map and sync.Cond and
// every operation of sync/atomic is an Open event on the object it acts on (the receiver, or what a function's first
// argument points to), so a reader asking how that object is synchronised sees a typed gap, never silence.
func notModelled() []c.Entry {
	const atomic = "sync/atomic"
	recv, a0 := c.Recv(), c.Arg(0)
	on := func(callee c.Callee, at c.Endpoint) c.Entry {
		e := c.Entry{Events: []c.Event{{Kind: c.EventNotModelled, Object: at}}}
		if callee.Pkg == atomic {
			e.Labels = []model.LabelKind{model.LabelAtomic} // an atomic read, write or compare-and-swap
		}
		return c.Rule(callee, e)
	}
	var out []c.Entry
	for _, m := range []string{"Clear", "CompareAndDelete", "CompareAndSwap", "Delete", "Load", "LoadAndDelete", "LoadOrStore", "Range", "Store", "Swap"} {
		out = append(out, on(c.M(pkg, "Map", m), recv))
	}
	for _, m := range []string{"Broadcast", "Signal", "Wait"} {
		e := on(c.M(pkg, "Cond", m), recv)
		if m == "Wait" {
			e.Labels = []model.LabelKind{model.LabelBlocking} // src/sync/cond.go:62-73: Wait suspends until woken
		}
		out = append(out, e)
	}
	ints := []string{"Int32", "Int64", "Uint32", "Uint64", "Uintptr"}
	for _, t := range ints {
		for _, m := range []string{"Add", "And", "CompareAndSwap", "Load", "Or", "Store", "Swap"} {
			out = append(out, on(c.M(atomic, t, m), recv))
		}
	}
	for _, t := range []string{"Bool", "Pointer", "Value"} {
		for _, m := range []string{"CompareAndSwap", "Load", "Store", "Swap"} {
			out = append(out, on(c.M(atomic, t, m), recv))
		}
	}
	for _, op := range []string{"Add", "And", "Or"} {
		for _, t := range ints {
			out = append(out, on(c.Fn(atomic, op+t), a0))
		}
	}
	for _, op := range []string{"CompareAndSwap", "Load", "Store", "Swap"} {
		for _, t := range append(append([]string(nil), ints...), "Pointer") {
			out = append(out, on(c.Fn(atomic, op+t), a0))
		}
	}
	return out
}
