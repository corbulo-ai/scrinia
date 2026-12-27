// Package pyprocess is the catalogue of the Python standard library's process hooks (py:atexit, py:signal; lang/python
// names a Python module m as py:m): a function registered to run at the interpreter's exit, and a handler the
// interpreter runs each time a signal arrives (a registered function is called).
package pyprocess

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

const source = "Python 3.12 Library Reference: atexit.register(func, *args, **kwargs) registers func to be executed at normal " +
	"interpreter termination with args and returns func; signal.signal(signalnum, handler) sets the handler, called " +
	"with (signum, frame) in the main thread whenever the signal arrives, and returns the previous handler"

// Package is the Python process-hooks catalogue package.
var Package = &c.Package{ID: 308, Name: "pyprocess", Entries: entries()}

func entries() []c.Entry {
	a0, a1 := c.Arg(0), c.Arg(1)
	rest := a1
	return []c.Entry{
		// atexit.register(func, *args): func runs once at exit with the arguments after it; register returns func
		// (so it serves as a decorator)
		c.Rule(c.Fn("py:atexit", "register"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, Variadic: true, NResults: 1, Results: []c.Result{{Slot: 0, Alias: &a0, Nil: c.NilNever}},
				Flows:     []c.Flow{{From: a0, To: c.Res(0), How: c.HowCopy}},
				Callbacks: []c.Callback{{Function: a0, When: c.WhenLater, Rest: &rest}}}}),
		// signal.signal(signalnum, handler): the handler runs each time the signal arrives, with the signal number
		// and the current frame (a value the interpreter makes); SIG_DFL and SIG_IGN are no functions
		c.Rule(c.Fn("py:signal", "signal"), c.Entry{Source: source,
			Summary: &c.Summary{Params: 2, NResults: 1,
				Callbacks: []c.Callback{{Function: a1, When: c.WhenRepeated, Params: []c.Passed{c.Pass(a0), c.Made()}}}}}),
	}
}
