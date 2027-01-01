package shape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// ShellOption states, of a call (file, args?, options?) that starts a program, what its arguments are to it. Without the
// option shell, argument 0 is the program and the list after it its arguments, and no shell reads them. Where shell is true or
// names a shell, the program and the arguments are put together with spaces between them, and the shell reads that text (node
// v22.12.0 lib/child_process.js:613-645, normalizeSpawnArguments). The list may be left out: argument 1 is then the options, if
// nothing follows it, or, where the call takes a callback last, the callback does. Where the call does not show whether shell is
// set, both are said.
func ShellOption(e *S, callback bool) *S {
	is := func(at c.Endpoint, f c.ArgForm) c.Condition { return *c.Arity(at, f) }
	second, third := A1.At("shell"), A2.At("shell")
	e.RoleIf(model.EffectCommand, A0, is(second, c.FormNotSet), is(third, c.FormNotSet))
	e.RoleIf(model.EffectCommandArg, A1, is(A1, c.FormList), is(third, c.FormNotSet))
	e.RoleIf(model.EffectCommandLine, A0, is(third, c.FormSet))
	e.RoleIf(model.EffectCommandLine, A1, is(A1, c.FormList), is(third, c.FormSet))
	e.RoleIf(model.EffectCommandLine, A0, is(second, c.FormSet), is(A2, c.FormAbsent))
	if callback {
		e.RoleIf(model.EffectCommandLine, A0, is(second, c.FormSet), is(A2, c.FormFunction))
	}
	return e
}
