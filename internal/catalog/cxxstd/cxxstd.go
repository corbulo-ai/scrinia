// Package cxxstd is the catalogue of the C++ standard library's containers, atomics, mutexes and threads as C++
// programs call them: members named
// under the C++ library package (lang/cpp.LibCXX) by their class's qualified name (no template arguments) and
// their own name. It states the element flow: what an insertion stores below the container, and what an access
// returns (a reference: the result points at the element, below the container). A reference parameter receives
// its argument's address, so a stored argument is what the argument points at.
package cxxstd

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// pkg is the C++ library package (lang/cpp.LibCXX; the catalogue imports no language package).
const pkg = "c++"

// containers are the classes whose elements this package states, each with its elements' cell.
var containers = []string{"std::vector", "std::deque", "std::list", "std::map", "std::unordered_map", "std::basic_string"}

// cell is the elements' cell of container class: the elements it holds below it (a string's characters).
func cell(class string) string { return pkg + "." + class + "#elements" }

// Package is the C++ standard containers catalogue package.
var Package = &c.Package{ID: 310, Name: "c++ std", Entries: entries(), Cells: cells()}

func cells() []c.Cell {
	out := make([]c.Cell, 0, len(containers))
	for _, class := range containers {
		out = append(out, c.Cell{Name: cell(class), Element: true, Source: source + ": the elements a " + class + " holds"})
	}
	return out
}

const source = "ISO C++17 [sequences], [associative], [unord], [basic.string]"

// object is the object a member runs on, as a flow's source: what the receiver points at (a member is called with
// its object's address, this, as lang/cpp calls it). A flow into the receiver writes what it points at already.
func object() c.Endpoint {
	e := c.Recv()
	e.Below = true
	return e
}

func entries() []c.Entry {
	elems := func(class string) c.Endpoint { return c.CellOf(c.Recv(), cell(class)) }
	// an insertion of the element its one argument refers to (a reference parameter receives the element's address)
	insert := func(class, name string) c.Entry {
		return c.Rule(c.M(pkg, class, name), c.Entry{Source: source, Summary: &c.Summary{Params: 1,
			Flows: []c.Flow{{From: c.Endpoint{Kind: model.PositionArg, Index: 0, Below: true}, To: elems(class), How: c.HowCopy}}}})
	}
	// an access returning a reference to an element: the result points at the elements' cell
	access := func(class, name string, params uint8) c.Entry {
		p := elems(class)
		return c.Rule(c.M(pkg, class, name), c.Entry{Source: source, Summary: &c.Summary{Params: params, NResults: 1,
			Results: []c.Result{{Slot: 0, Points: &p, Nil: c.NilNever}}}})
	}
	var out []c.Entry
	for _, class := range []string{"std::vector", "std::deque", "std::list"} {
		out = append(out, insert(class, "push_back"), insert(class, "emplace_back"), access(class, "back", 0),
			access(class, "front", 0))
	}
	for _, class := range []string{"std::vector", "std::deque", "std::map", "std::unordered_map"} {
		out = append(out, access(class, "operator[]", 1), access(class, "at", 1))
	}
	const str = "std::basic_string"
	out = append(out, insert(str, "push_back"), access(str, "operator[]", 1), access(str, "at", 1), concat(), construct())
	out = append(out, stringMembers()...)
	out = append(out, atomics()...)
	out = append(out, files()...)
	return append(out, threads()...)
}

// stringSource is where basic_string's members are specified.
const stringSource = "ISO C++17 [string.assign], [string.append], [string.op+=], [string.accessors], [string.capacity], [string.substr]"

// stringFlows are the flows of a basic_string member that writes characters computed from its first params
// arguments (the last of them variadic: every argument from it on) into the string it runs on (the constructors'
// flows, construct): each argument's value, what it points at, and the characters of a string it refers to reach
// the receiver, and those characters its elements.
func stringFlows(params uint8) []c.Flow {
	const str = "std::basic_string"
	var out []c.Flow
	for i := range params {
		below, chars := c.Arg(i), c.CellOf(c.Arg(i), cell(str))
		below.Below = true
		out = append(out, c.Flow{From: c.Arg(i), To: c.Recv(), How: c.HowDerived}, c.Flow{From: below, To: c.Recv(), How: c.HowDerived},
			c.Flow{From: chars, To: c.CellOf(c.Recv(), cell(str)), How: c.HowDerived})
	}
	return out
}

// stringMembers are basic_string's members that write, read or measure its characters, each complete (no code of
// the program runs in them: the character traits and allocator are the library's):
//   - assign and operator= replace the characters with ones computed from the arguments; append and operator+= add
//     such characters after them ([string.assign], [string.append], [string.op+=]). Each overload takes its
//     characters from its first argument (a string, a character pointer, a character, an initializer list, an
//     iterator) and a count, a position or a second iterator after it, so the first two arguments' values, what they
//     point at and a referred string's characters reach the string (stringFlows); each returns *this (its result is
//     the receiver) and may throw only length_error, out_of_range or bad_alloc. The flows add to what the receiver
//     held: a replacement is stated as no less than an addition (no rule states a whole write of a cell).
//   - c_str and data return the address of the characters (the result points at the elements' cell, and is
//     derived from the string, as its text: a string's value stands for its characters, as for operator+); noexcept.
//   - size and length return the count of characters: a number the library computes, no character of the string;
//     noexcept.
//   - substr returns a new string holding characters of this one ([string.substr]): the receiver's value and its
//     characters reach the fresh result; it may throw out_of_range or bad_alloc.
func stringMembers() []c.Entry {
	const str = "std::basic_string"
	recv := c.Recv()
	self := []c.Result{{Slot: 0, Alias: &recv, Nil: c.NilNever}}
	// assign and append take one to three arguments (the characters' source, then counts, a position or a second
	// iterator): two parameters, the second variadic; operator= and operator+= take one
	write := func(name string, params uint8) c.Entry {
		return c.Rule(c.M(pkg, str, name), c.Entry{Source: stringSource, Summary: &c.Summary{Params: params, Variadic: params > 1,
			NResults: 1, Complete: true, Panics: true, Flows: stringFlows(params), Results: self}})
	}
	elems := c.CellOf(c.Recv(), cell(str))
	chars := func(name string) c.Entry {
		return c.Rule(c.M(pkg, str, name), c.Entry{Source: stringSource, Summary: &c.Summary{Params: 0, NResults: 1, Complete: true,
			Flows:   []c.Flow{{From: object(), To: c.Res(0), How: c.HowDerived}},
			Results: []c.Result{{Slot: 0, Points: &elems, Nil: c.NilNever}}}})
	}
	count := func(name string) c.Entry {
		return c.Rule(c.M(pkg, str, name), c.Entry{Source: stringSource, Summary: &c.Summary{Params: 0, NResults: 1, Complete: true,
			Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}})
	}
	substr := c.Rule(c.M(pkg, str, "substr"), c.Entry{Source: stringSource, Summary: &c.Summary{Params: 0, Variadic: true, NResults: 1,
		Complete: true, Panics: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}},
		Flows: []c.Flow{{From: object(), To: c.Res(0), How: c.HowDerived}, {From: elems, To: c.Res(0), How: c.HowDerived}}}})
	return []c.Entry{write("assign", 2), write("operator=", 1), write("append", 2), write("operator+=", 1),
		chars("c_str"), chars("data"), count("size"), count("length"), substr}
}

// concat is std::operator+ of strings ([string.op.plus]): a new basic_string holding lhs's characters then rhs's,
// each operand a string, a character pointer or a character, by reference or by value, so its value or what it
// points at reaches the result; it may throw only length_error or bad_alloc.
func concat() c.Entry {
	s := &c.Summary{Params: 2, NResults: 1, Complete: true, Panics: true, Results: []c.Result{{Slot: 0, Fresh: true, Nil: c.NilNever}}}
	for i := range uint8(2) {
		below := c.Arg(i)
		below.Below = true
		s.Flows = append(s.Flows, c.Flow{From: c.Arg(i), To: c.Res(0), How: c.HowDerived}, c.Flow{From: below, To: c.Res(0), How: c.HowDerived})
	}
	return c.Rule(c.Fn(pkg, "std::operator+"), c.Entry{Source: "ISO C++17 [string.op.plus]", Summary: s})
}

// construct is basic_string's constructors ([string.cons]), one rule for every overload (a rule names a member, not
// an overload): the string made, which the constructor runs on, holds characters computed from its arguments. Every
// overload's characters come from an argument's value (a count and a character, an iterator, an initializer list),
// an element of it (an iterator's or a list's values), what it points at (a character pointer; a string or a
// string_view-like object, passed by reference) or a string's characters (its elements, below the object the
// reference points at): the copy constructor's copy carries the source's content. The allocator arguments add
// nothing. A string_view-like argument's characters lie below the view it points at, a load further than any
// endpoint states; a view of a value is made by a conversion or constructor of the library that no rule states, so
// what reaches it is open where it is made. It may throw only length_error or bad_alloc.
func construct() c.Entry {
	const str = "std::basic_string"
	s := &c.Summary{Params: 1, Variadic: true, Complete: true, Panics: true}
	below, chars := c.Arg(0), c.CellOf(c.Arg(0), cell(str))
	below.Below = true
	for _, from := range []c.Endpoint{c.Arg(0), below} {
		s.Flows = append(s.Flows, c.Flow{From: from, To: c.Recv(), How: c.HowDerived})
	}
	s.Flows = append(s.Flows, c.Flow{From: chars, To: c.CellOf(c.Recv(), cell(str)), How: c.HowDerived})
	return c.Rule(c.M(pkg, str, "basic_string"), c.Entry{Source: "ISO C++17 [string.cons]", Summary: s})
}

// atomicSource is where the atomic operations are specified.
const atomicSource = "ISO C++20 [atomics.types.generic], [atomics.types.int], [atomics.types.pointer], [atomics.flag]"

// atomicOps are, per class, its atomic operations ([atomics.types.operations] and the integral, pointer and flag
// members): each an atomic read, write or read-modify-write of the object, and a not-modelled event on it (no rule
// models atomics as synchronisation yet). wait blocks until the value changes and a notify wakes it
// ([atomics.wait]).
var atomicOps = map[string][]string{
	"std::atomic": {"load", "store", "exchange", "compare_exchange_weak", "compare_exchange_strong", "fetch_add", "fetch_sub",
		"fetch_and", "fetch_or", "fetch_xor", "operator=", "operator++", "operator--", "operator+=", "operator-=", "operator&=",
		"operator|=", "operator^=", "wait", "notify_one", "notify_all"},
	"std::atomic_flag": {"test", "test_and_set", "clear", "wait", "notify_one", "notify_all"},
}

func atomics() []c.Entry {
	var out []c.Entry
	for _, class := range []string{"std::atomic", "std::atomic_flag"} {
		for _, m := range atomicOps[class] {
			labels := []model.LabelKind{model.LabelAtomic}
			if m == "wait" {
				labels = append(labels, model.LabelBlocking)
			}
			out = append(out, c.Rule(c.M(pkg, class, m), c.Entry{Source: atomicSource,
				Events: []c.Event{{Kind: c.EventNotModelled, Object: c.Recv()}}, Labels: labels}))
		}
	}
	return out
}

// threadSource is where the mutexes and threads are specified.
const threadSource = "ISO C++20 [thread.mutex.requirements], [thread.sharedmutex.requirements], [thread.lock], [thread.thread.constr], [thread.thread.member]"

// threads are the standard mutexes' and threads' events, each on the object the member is called on: lock waits for
// the mutex and takes it, unlock gives it back, try_lock takes it only where it returns true; a shared mutex's
// lock_shared and unlock_shared take and give back its read lock. A std::thread's construction starts a thread
// running its first argument, passed the arguments after it, after the construction returns (lang/cpp calls a
// library class's constructor); join waits for it. A lock guard's construction (lock_guard, unique_lock,
// scoped_lock) takes its mutex, but its destruction, which gives it back, is no call the front end makes (a library
// destructor): the construction is a not-modelled event on the mutex, never a lock held past the guard.
func threads() []c.Entry {
	recv, rest := c.Recv(), c.Arg(1)
	ev := func(class, name string, k c.EventKind, labels ...model.LabelKind) c.Entry {
		return c.Rule(c.M(pkg, class, name), c.Entry{Source: threadSource, Events: []c.Event{{Kind: k, Object: recv}}, Labels: labels})
	}
	var out []c.Entry
	for _, class := range []string{"std::mutex", "std::recursive_mutex", "std::timed_mutex", "std::recursive_timed_mutex", "std::shared_mutex",
		"std::shared_timed_mutex"} {
		out = append(out, ev(class, "lock", c.EventLockAcquire, model.LabelLockAcquire, model.LabelBlocking),
			ev(class, "try_lock", c.EventLockTryAcquire, model.LabelLockAcquire),
			ev(class, "unlock", c.EventLockRelease, model.LabelLockRelease))
	}
	for _, class := range []string{"std::shared_mutex", "std::shared_timed_mutex"} {
		out = append(out, ev(class, "lock_shared", c.EventRLockAcquire, model.LabelLockAcquire, model.LabelBlocking),
			ev(class, "try_lock_shared", c.EventRLockTryAcquire, model.LabelLockAcquire),
			ev(class, "unlock_shared", c.EventRLockRelease, model.LabelLockRelease))
	}
	for _, class := range []string{"std::lock_guard", "std::unique_lock", "std::scoped_lock", "std::shared_lock"} {
		ctor := class[len("std::"):]
		out = append(out, c.Rule(c.M(pkg, class, ctor), c.Entry{Source: threadSource,
			Events: []c.Event{{Kind: c.EventNotModelled, Object: c.Arg(0)}}, Labels: []model.LabelKind{model.LabelLockAcquire}}))
	}
	for _, class := range []string{"std::thread", "std::jthread"} {
		ctor := class[len("std::"):] // a constructor is named by its class
		out = append(out,
			c.Rule(c.M(pkg, class, ctor), c.Entry{Source: threadSource, Events: []c.Event{{Kind: c.EventSpawn, Object: recv}},
				Labels:  []model.LabelKind{model.LabelSpawn},
				Summary: &c.Summary{Params: 2, Variadic: true, Callbacks: []c.Callback{{Function: c.Arg(0), When: c.WhenLater, Rest: &rest}}}}),
			ev(class, "join", c.EventJoin, model.LabelJoin, model.LabelBlocking))
	}
	return out
}
