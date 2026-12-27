// Package rubycore is the catalogue of Ruby's core classes as Ruby programs call them (lang/ruby names a core
// method ruby:<owner>.<name>, the owner the class of the receiver as the source fixes it: an instance's class
// (Array), a class's singleton class as Ruby names it (#<Class:Thread>), and an object constant by its own name
// (ENV)). Every Ruby call passes its block as argument 0, so a method's first written
// argument is argument 1.
//
// It states threads started running their block, a mutex taken and given back, a queue's messages handed over,
// where values go through arrays, hashes and strings, the environment read through ENV, and the block File.open
// runs with the file it opened.
package rubycore

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

const (
	pkg    = "ruby"
	source = "Ruby 3.4 core documentation: Thread (new, start, fork, join, value), Thread::Mutex (synchronize, lock, " +
		"unlock, try_lock), Thread::Queue (push, <<, enq, pop, shift, deq), Array, Hash, String, ENV, File.open"
)

// Package is the Ruby core catalogue package.
var Package = &c.Package{ID: 329, Name: "rubycore", Entries: entries()}

var (
	blk, a1, a2 = c.Arg(0), c.Arg(1), c.Arg(2)
	self        = c.Recv()
	r0          = c.Res(0)
)

func copyTo(to c.Endpoint, from ...c.Endpoint) []c.Flow {
	var out []c.Flow
	for _, f := range from {
		out = append(out, c.Flow{From: f, To: to, How: c.HowCopy})
	}
	return out
}

func deriveTo(to c.Endpoint, from ...c.Endpoint) []c.Flow {
	var out []c.Flow
	for _, f := range from {
		out = append(out, c.Flow{From: f, To: to, How: c.HowDerived})
	}
	return out
}

// method is one method's rule: its name, its written parameters after the block (variadic: any number from there),
// its result, where values go, the block it runs and whether it may raise.
type method struct {
	name     string
	params   uint8
	variadic bool
	result   *c.Result
	flows    []c.Flow
	each     []c.Passed // the block is run before the call returns, once per element, passed these
	panics   bool
}

func entries() []c.Entry {
	made := &c.Result{Slot: 0, Nil: c.NilNever} // a value the method makes
	fresh := &c.Result{Slot: 0, Fresh: true, Nil: c.NilNever}
	maybe := &c.Result{Slot: 0, Nil: c.NilMaybe} // an element, which may be nil, or nil for none
	elem := c.Passed{Kind: c.PassValue, From: ptr(self.Elem())}
	key := c.Passed{Kind: c.PassValue, From: ptr(self.Keys())}
	array := []method{
		{name: "push", params: 1, variadic: true, result: made, flows: append(copyTo(self.Elem(), a1), copyTo(r0, self)...)},
		{name: "append", params: 1, variadic: true, result: made, flows: append(copyTo(self.Elem(), a1), copyTo(r0, self)...)},
		{name: "<<", params: 1, result: made, flows: append(copyTo(self.Elem(), a1), copyTo(r0, self)...)},
		{name: "unshift", params: 1, variadic: true, result: made, flows: append(copyTo(self.Elem(), a1), copyTo(r0, self)...)},
		{name: "insert", params: 2, variadic: true, result: made, flows: append(copyTo(self.Elem(), a2), copyTo(r0, self)...)},
		{name: "concat", params: 1, variadic: true, result: made, flows: append(copyTo(self.Elem(), a1.Elem()), copyTo(r0, self)...)},
		{name: "first", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "last", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "pop", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "shift", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "sample", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "dig", params: 1, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "fetch", params: 2, result: maybe, flows: copyTo(r0, self.Elem(), a2), panics: true},
		{name: "each", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{elem}},
		{name: "each_with_index", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{elem, {Kind: c.PassMade}}},
		{name: "reverse_each", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{elem}},
		{name: "map", params: 0, result: fresh, each: []c.Passed{elem}},
		{name: "flat_map", params: 0, result: fresh, each: []c.Passed{elem}},
		{name: "select", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem()), each: []c.Passed{elem}},
		{name: "filter", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem()), each: []c.Passed{elem}},
		{name: "reject", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem()), each: []c.Passed{elem}},
		{name: "sort_by", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem()), each: []c.Passed{elem}},
		{name: "find", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem()), each: []c.Passed{elem}},
		{name: "detect", params: 0, variadic: true, result: maybe, flows: copyTo(r0, self.Elem()), each: []c.Passed{elem}},
		{name: "compact", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "uniq", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "sort", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "reverse", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "dup", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "to_a", params: 0, result: made, flows: copyTo(r0, self)},
		{name: "join", params: 1, result: fresh, flows: deriveTo(r0, self.Elem(), a1)},
	}
	hash := []method{
		{name: "[]=", params: 2, result: made, flows: append(append(copyTo(self.Keys(), a1), copyTo(self.Elem(), a2)...), copyTo(r0, a2)...)},
		{name: "store", params: 2, result: made, flows: append(append(copyTo(self.Keys(), a1), copyTo(self.Elem(), a2)...), copyTo(r0, a2)...)},
		{name: "[]", params: 1, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "dig", params: 1, variadic: true, result: maybe, flows: copyTo(r0, self.Elem())},
		// fetch(key) raises KeyError when the key is absent and no default or block is given
		{name: "fetch", params: 2, result: maybe, flows: copyTo(r0, self.Elem(), a2), panics: true},
		{name: "delete", params: 1, result: maybe, flows: copyTo(r0, self.Elem())},
		{name: "keys", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Keys())},
		{name: "values", params: 0, result: fresh, flows: copyTo(r0.Elem(), self.Elem())},
		{name: "merge", params: 1, variadic: true, result: fresh, flows: append(copyTo(r0.Keys(), self.Keys(), a1.Keys()),
			copyTo(r0.Elem(), self.Elem(), a1.Elem())...)},
		{name: "each", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{key, elem}},
		{name: "each_pair", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{key, elem}},
		{name: "each_value", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{elem}},
		{name: "each_key", params: 0, result: made, flows: copyTo(r0, self), each: []c.Passed{key}},
		{name: "map", params: 0, result: fresh, each: []c.Passed{key, elem}},
		{name: "select", params: 0, result: fresh, flows: append(copyTo(r0.Keys(), self.Keys()), copyTo(r0.Elem(), self.Elem())...),
			each: []c.Passed{key, elem}},
		{name: "dup", params: 0, result: fresh, flows: append(copyTo(r0.Keys(), self.Keys()), copyTo(r0.Elem(), self.Elem())...)},
	}
	str := func(name string, params uint8, variadic bool, from ...c.Endpoint) method {
		return method{name: name, params: params, variadic: variadic, result: fresh, flows: deriveTo(r0, append([]c.Endpoint{self}, from...)...)}
	}
	// part is a string's slice and []: a new string of the characters asked for, or nil when the index or the range is
	// outside the string or the text or pattern is not found in it
	part := func(name string) method {
		m := str(name, 1, true)
		m.result = &c.Result{Slot: 0, Fresh: true, Nil: c.NilMaybe}
		return m
	}
	text := []method{
		str("strip", 0, false), str("lstrip", 0, false), str("rstrip", 0, false), str("chomp", 0, true),
		str("downcase", 0, true), str("upcase", 0, true), str("capitalize", 0, true), str("to_s", 0, false),
		str("to_str", 0, false), str("to_sym", 0, false), str("dup", 0, false), str("freeze", 0, false),
		str("+", 1, false, a1), str("*", 1, false), str("%", 1, false, a1, a1.Elem()),
		str("sub", 2, true, a2), str("gsub", 2, true, a2), str("tr", 2, false, a2), str("center", 1, true), str("ljust", 1, true),
		str("rjust", 1, true), part("slice"), part("[]"),
		{name: "split", params: 0, variadic: true, result: fresh, flows: deriveTo(r0.Elem(), self)},
		{name: "<<", params: 1, result: made, flows: append(deriveTo(self, a1), copyTo(r0, self)...)},
		{name: "concat", params: 1, variadic: true, result: made, flows: append(deriveTo(self, a1), copyTo(r0, self)...)},
		{name: "each_line", params: 0, variadic: true, result: made, flows: copyTo(r0, self),
			each: []c.Passed{{Kind: c.PassValue, From: ptr(self), Derived: true}}},
		{name: "each_char", params: 0, result: made, flows: copyTo(r0, self),
			each: []c.Passed{{Kind: c.PassValue, From: ptr(self), Derived: true}}},
	}
	var out []c.Entry
	for _, t := range []struct {
		class   string
		methods []method
	}{{"Array", array}, {"Hash", hash}, {"String", text}} {
		for _, m := range t.methods {
			s := &c.Summary{Params: m.params + 1, Variadic: m.variadic, Complete: m.each == nil, Flows: m.flows, Panics: m.panics}
			if m.result != nil {
				s.NResults, s.Results = 1, []c.Result{*m.result}
			}
			if m.each != nil {
				s.Callbacks = []c.Callback{{Function: blk, When: c.WhenEach, Params: blockArgs(m.each...)}}
			}
			out = append(out, c.Rule(c.M(pkg, t.class, m.name), c.Entry{Summary: s, Source: source}))
		}
	}
	return append(append(out, concurrency()...), environment()...)
}

// concurrency are Thread, Mutex and Queue: Thread.new, start and fork run their block on a new thread after the
// call returns, passed the call's other arguments, and return the thread; join and value wait for it to end. A
// mutex's synchronize takes it, runs the block and gives it back on every way out (Thread::Mutex#synchronize, as
// OpenZeppelin's guard: both events and the block's run); lock takes it, try_lock takes it only where it returns
// true, unlock gives it back. A queue's push hands it an element, pop takes one out (waiting for one).
func concurrency() []c.Entry {
	ev := func(callee c.Callee, s *c.Summary, events []c.Event, labels ...model.LabelKind) c.Entry {
		return c.Rule(callee, c.Entry{Source: source, Summary: s, Events: events, Labels: labels})
	}
	on := func(k c.EventKind, object c.Endpoint) []c.Event { return []c.Event{{Kind: k, Object: object}} }
	newThread := &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
		Callbacks: []c.Callback{{Function: blk, When: c.WhenLater}}}
	var out []c.Entry
	for _, name := range []string{"new", "start", "fork"} {
		out = append(out, ev(c.M(pkg, "#<Class:Thread>", name), newThread, on(c.EventSpawn, r0), model.LabelSpawn))
	}
	waits := &c.Summary{Params: 1, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}}
	out = append(out,
		ev(c.M(pkg, "Thread", "join"), waits, on(c.EventJoin, self), model.LabelJoin, model.LabelBlocking),
		ev(c.M(pkg, "Thread", "value"), waits, on(c.EventJoin, self), model.LabelJoin, model.LabelBlocking))
	const mutex = "Thread::Mutex"
	flag := &c.Summary{Params: 1, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}
	out = append(out,
		ev(c.M(pkg, "#<Class:"+mutex+">", "new"), &c.Summary{Params: 1, NResults: 1, Complete: true,
			Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}, nil),
		ev(c.M(pkg, mutex, "synchronize"), &c.Summary{Params: 1, NResults: 1, Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}},
			Callbacks: []c.Callback{{Function: blk, When: c.WhenNow}}},
			[]c.Event{{Kind: c.EventLockAcquire, Object: self}, {Kind: c.EventLockRelease, Object: self}},
			model.LabelLockAcquire, model.LabelLockRelease, model.LabelBlocking),
		ev(c.M(pkg, mutex, "lock"), flag, on(c.EventLockAcquire, self), model.LabelLockAcquire, model.LabelBlocking),
		ev(c.M(pkg, mutex, "try_lock"), flag, on(c.EventLockTryAcquire, self), model.LabelLockAcquire),
		ev(c.M(pkg, mutex, "unlock"), flag, on(c.EventLockRelease, self), model.LabelLockRelease))
	for _, q := range []string{"Thread::Queue", "Thread::SizedQueue"} {
		out = append(out, ev(c.M(pkg, "#<Class:"+q+">", "new"), &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
			Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}, nil))
		for _, name := range []string{"push", "<<", "enq"} {
			out = append(out, ev(c.M(pkg, q, name), &c.Summary{Params: 2, Variadic: true, NResults: 1, Complete: true,
				Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Flows: append(copyTo(self.Elem(), a1), copyTo(r0, self)...)},
				on(c.EventSend, self), model.LabelBlocking))
		}
		for _, name := range []string{"pop", "shift", "deq"} {
			out = append(out, ev(c.M(pkg, q, name), &c.Summary{Params: 1, Variadic: true, NResults: 1, Complete: true,
				Results: []c.Result{{Slot: 0, Nil: c.NilMaybe}}, Flows: copyTo(r0, self.Elem())},
				on(c.EventReceive, self), model.LabelBlocking))
		}
	}
	return out
}

// environment is ENV's read of a variable by name (ENV[name], ENV.fetch(name): the value from outside the program,
// nil when it is not set; fetch raises KeyError then, unless given a default or a block) and File.open's block,
// run with the file it opened when it opens it (the file is closed when the block ends: the block form is never a
// leak, and the index states no resource of either form).
func environment() []c.Entry {
	read := func(name string, params uint8, variadic, panics bool, nils c.Nil) c.Entry {
		return c.Rule(c.M(pkg, "ENV", name), c.Entry{Labels: []model.LabelKind{model.LabelEnvRead},
			Summary: &c.Summary{Params: params, Variadic: variadic, NResults: 1, Panics: panics, Results: []c.Result{{Slot: 0, Nil: nils}},
				Externals: []c.External{{To: r0, Source: model.InputEnv}}},
			Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: ptr(a1), Handler: ptr(r0)}},
			Source: "Ruby 3.4 core documentation: ENV.[] (the value of the variable, or nil), ENV.fetch (raises KeyError " +
				"when the variable is not set and no default is given)"})
	}
	return []c.Entry{read("[]", 2, false, false, c.NilMaybe), read("fetch", 2, true, true, c.NilMaybe),
		c.Rule(c.M(pkg, "#<Class:File>", "open"), c.Entry{Source: source, Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1,
			Results:   []c.Result{{Slot: 0, Nil: c.NilMaybe}},
			Callbacks: []c.Callback{{Function: blk, When: c.WhenMaybe, Params: blockArgs(c.Passed{Kind: c.PassMade, Class: &c.ClassName{Pkg: pkg, Name: "File"}})}}}})}
}

func ptr(e c.Endpoint) *c.Endpoint { return &e }

// blockArgs are what a library method passes the block it runs: the block's own block (parameter 0 of every Ruby
// callable, lang/ruby: none is given, a nil the library makes), then ps, its parameters by position.
func blockArgs(ps ...c.Passed) []c.Passed {
	return append([]c.Passed{c.Made()}, ps...)
}
