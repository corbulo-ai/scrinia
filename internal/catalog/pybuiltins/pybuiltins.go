// Package pybuiltins is the catalogue of Python's builtins module as Python programs call it: the methods of the
// builtin list, dict, set and str values and the builtin function len, named under the builtins module's package
// (py:builtins; lang/python names a Python module m as py:m, apart from Go import paths in the shared catalogue).
// It states where values go: an element appended to a list is an element of the list, an element taken out of it
// is the result, a string built from strings is derived from them.
package pybuiltins

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// pkg is the builtins module's package (lang/python's pyPkg("builtins"); the catalogue imports no language package).
const pkg = "py:builtins"

// source is where the rules' evidence is: the Python 3.10 library reference's builtin types.
const source = "Python 3.10 Library Reference, Built-in Types: Sequence Types (list), Mapping Types (dict), Set Types, Text Sequence Type (str); Built-in Functions: len"

// Package is the Python builtins catalogue package.
var Package = &c.Package{ID: 301, Name: "pybuiltins", Entries: entries(), Members: members()}

// members are the module variables of the standard library whose value comes from outside the program: os.environ, the
// mapping of the environment, and sys.argv, the list of the command line's arguments.
func members() []c.MemberRule {
	return []c.MemberRule{
		c.MemberOf(c.Member{Pkg: "py:os", Name: "environ"}, c.MemberRule{Input: model.InputEnv}),
		c.MemberOf(c.Member{Pkg: "py:os", Name: "environb"}, c.MemberRule{Input: model.InputEnv}),
		c.MemberOf(c.Member{Pkg: "py:sys", Name: "argv"}, c.MemberRule{Input: model.InputArgs}),
	}
}

var (
	a0, a1 = c.Arg(0), c.Arg(1)
	self   = c.Recv()
	r0     = c.Res(0)
)

// sig is a method of n parameters (the last optional when variadic) whose result is r.
type sig struct {
	name     string
	params   uint8
	variadic bool
	result   c.Result
	flows    []c.Flow
	writes   []c.Endpoint
	panics   bool
	complete bool
}

func entries() []c.Entry {
	none := c.Result{Slot: 0, Nil: c.NilAlways} // the method returns None
	made := c.Result{Slot: 0, Nil: c.NilNever}  // a value the method makes
	maybe := c.Result{Slot: 0, Nil: c.NilMaybe} // a value that may be None (an element, a default)
	copyTo := func(to c.Endpoint, from ...c.Endpoint) []c.Flow {
		var out []c.Flow
		for _, f := range from {
			out = append(out, c.Flow{From: f, To: to, How: c.HowCopy})
		}
		return out
	}
	deriveTo := func(to c.Endpoint, from ...c.Endpoint) []c.Flow {
		var out []c.Flow
		for _, f := range from {
			out = append(out, c.Flow{From: f, To: to, How: c.HowDerived})
		}
		return out
	}
	types := map[string][]sig{
		"list": {
			{name: "append", params: 1, result: none, flows: copyTo(self.Elem(), a0), complete: true},
			{name: "extend", params: 1, result: none, flows: copyTo(self.Elem(), a0.Elem()), complete: true},
			{name: "insert", params: 2, result: none, flows: copyTo(self.Elem(), a1), complete: true},
			// pop([i]) takes an element out (IndexError on an empty list or a bad index): an element may be None
			{name: "pop", params: 1, variadic: true, result: maybe, flows: copyTo(r0, self.Elem()), writes: []c.Endpoint{self.Elem()},
				panics: true, complete: true},
		},
		"dict": {
			// get(k[, default]): the value under k, else the default (None when none is given)
			{name: "get", params: 2, variadic: true, result: maybe, flows: copyTo(r0, self.Elem(), a1), complete: true},
			{name: "setdefault", params: 2, variadic: true, result: maybe, flows: append(copyTo(self.Elem(), a1), copyTo(r0, self.Elem(), a1)...),
				complete: true},
			// pop(k[, default]): the value taken out, else the default (KeyError without one); either may be None
			{name: "pop", params: 2, variadic: true, result: maybe, flows: copyTo(r0, self.Elem(), a1), writes: []c.Endpoint{self.Elem()},
				panics: true, complete: true},
			{name: "values", params: 0, result: made, flows: copyTo(r0.Elem(), self.Elem()), complete: true},
			{name: "keys", params: 0, result: made, flows: copyTo(r0.Elem(), self.Keys()), complete: true},
			{name: "items", params: 0, result: made, flows: deriveTo(r0.Elem(), self.Keys(), self.Elem()), complete: true},
			{name: "update", params: 1, variadic: true, result: none, flows: append(copyTo(self.Elem(), a0.Elem()), copyTo(self.Keys(), a0.Keys())...),
				complete: true},
		},
		"set": {
			{name: "add", params: 1, result: none, flows: copyTo(self.Elem(), a0), complete: true},
		},
		"str": {
			{name: "join", params: 1, result: made, flows: deriveTo(r0, self, a0.Elem()), complete: true},
			{name: "format", params: 1, variadic: true, result: made, flows: deriveTo(r0, self, a0), complete: true},
			{name: "strip", params: 1, variadic: true, result: made, flows: deriveTo(r0, self), complete: true},
			{name: "split", params: 2, variadic: true, result: made, flows: deriveTo(r0.Elem(), self), complete: true},
		},
	}
	var out []c.Entry
	for _, recv := range []string{"list", "dict", "set", "str"} {
		for _, m := range types[recv] {
			s := &c.Summary{Params: m.params, Variadic: m.variadic, NResults: 1, Complete: m.complete, Flows: m.flows,
				Results: []c.Result{m.result}, Writes: m.writes, Panics: m.panics}
			out = append(out, c.Rule(c.M(pkg, recv, m.name), c.Entry{Summary: s, Source: source}))
		}
	}
	return append(out,
		// vars(x) and getattr(x, name[, default]): reflective member reads. vars gives x's __dict__, every attribute
		// x holds; getattr the attribute a name computed at run time names (lang/python translates a getattr with a
		// constant name as a read of that attribute). Which member is read is not stated, so a call is a gap of
		// reason Reflection, never a read of one member
		c.Rule(c.Fn(pkg, "vars"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1, Reflects: true}, Source: reflectiveSource}),
		c.Rule(c.Fn(pkg, "getattr"), c.Entry{Summary: &c.Summary{Params: 3, NResults: 1, Variadic: true, Reflects: true},
			Source: reflectiveSource}),
		// setattr(x, name, value): a reflective member write, of the attribute a name computed at run time names
		// (lang/python translates a setattr with a constant name as a store of that attribute): a gap of reason
		// Reflection, never a write of one member
		c.Rule(c.Fn(pkg, "setattr"), c.Entry{Summary: &c.Summary{Params: 3, NResults: 1, Reflects: true}, Source: reflectiveSource}),
		// len(x): the number of x's elements, which no input's value flows into: the result is not described (open)
		c.Rule(c.Fn(pkg, "len"), c.Entry{Summary: &c.Summary{Params: 1, NResults: 1,
			Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}, Source: source}),
		// open(file, mode="r", ...): a new file object, through which the program reads the file's content: what is read
		// of it comes from the file system (the result is not described further: its class depends on the mode)
		c.Rule(c.Fn(pkg, "open"), c.Entry{Summary: &c.Summary{Params: 8, Variadic: true, NResults: 1,
			Results: []c.Result{{Slot: 0, Nil: c.NilNever}}, Externals: []c.External{{To: r0, Source: model.InputFile}}},
			Source: "Python 3.10 Library Reference, Built-in Functions: open (open file and return a corresponding file object)"}),
		// AssertionError(...): the exception a failed assert statement raises (lang/python translates `assert t, m`
		// as `if not t: raise AssertionError(m)`), and what a test raises by hand to fail: an assertion
		c.Rule(c.Fn(pkg, "AssertionError"), c.Entry{Labels: []model.LabelKind{model.LabelAssert},
			Source: "Python 3.10 Language Reference 7.3, The assert statement"}),
		// the program's exits: sys.exit and the exit and quit the site module adds to builtins raise SystemExit (a
		// raise: finally blocks run and an except of SystemExit or BaseException may resume), os._exit ends the
		// process at once (no finally block runs)
		c.Rule(c.Fn("py:sys", "exit"), c.Entry{Exit: model.LeavePanic, Source: exitSource}),
		c.Rule(c.Fn(pkg, "exit"), c.Entry{Exit: model.LeavePanic, Source: exitSource}),
		c.Rule(c.Fn(pkg, "quit"), c.Entry{Exit: model.LeavePanic, Source: exitSource}),
		c.Rule(c.Fn("py:os", "_exit"), c.Entry{Exit: model.LeaveProcessExit, Source: exitSource}),
		// the environment reads: os.getenv(key, default=None) and os.environ.get(key, default=None) answer the value
		// of the environment variable key names, else the default (as os.Getenv in Go)
		envRead(c.Fn("py:os", "getenv")), envRead(c.Fn("py:os.environ", "get")), envRead(c.Fn("py:os.environ", "pop")),
		// the same variables as bytes
		envRead(c.Fn("py:os", "getenvb")), envRead(c.Fn("py:os.environb", "get")), envRead(c.Fn("py:os.environb", "pop")),
		// all of them at once
		envAll(c.Fn("py:os.environ", "copy"), r0), envAll(c.Fn("py:os.environb", "copy"), r0),
		envAll(c.Fn("py:os.environ", "values"), r0.Elem()), envAll(c.Fn("py:os.environ", "items"), r0.Elem()))
}

// envAll is a call that answers the whole environment, its values at to, from outside the program.
func envAll(callee c.Callee, to c.Endpoint) c.Entry {
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelEnvRead},
		Summary: &c.Summary{NResults: 1, Complete: true, Externals: []c.External{{To: to, Source: model.InputEnv}}},
		Source:  "Python 3.10 Library Reference, os: os.environ (a mapping object where keys and values are strings that represent the process environment), os.environb (bytes version of environ); Mapping Types: copy, values, items"})
}

// envRead is an environment read whose first argument names the variable and whose result is its value, from
// outside the program, or the optional second argument when the variable is not set.
func envRead(callee c.Callee) c.Entry {
	s := &c.Summary{Params: 2, Variadic: true, NResults: 1, Complete: true,
		Flows: []c.Flow{{From: a1, To: r0, How: c.HowCopy}}, Externals: []c.External{{To: r0, Source: model.InputEnv}}}
	return c.Rule(callee, c.Entry{Labels: []model.LabelKind{model.LabelEnvRead}, Summary: s,
		Wiring: []c.Wiring{{Kind: c.WireConfigEnv, Path: &a0, Handler: &r0}},
		Source: "Python 3.10 Library Reference, os: os.getenv (return the value of the environment variable key as a string if it exists, or default if it doesn't), os.environ (a mapping object of the environment)"})
}

// reflectiveSource is where the reflective member reads' and writes' rules are read from.
const reflectiveSource = "Python 3.10 Library Reference, Built-in Functions: vars (returns the __dict__ attribute of the object), getattr (returns the value of the named attribute of object; name must be a string), setattr (assigns the value to the attribute the string names)"

// exitSource is where the exits' rules are read from.
const exitSource = "Python 3.10 Library Reference: sys.exit (raises SystemExit), site (exit, quit: raise SystemExit), os._exit (exits the process without cleanup handlers)"
