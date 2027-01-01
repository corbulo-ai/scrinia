package libc

import (
	"strings"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A rule of this package that states an effect is written as the names of the functions it is of and what holds for each of them:
//
//	of("unlink rmdir", 1, write(model.LabelFile), operand(model.EffectPath, 0), status)
//
// is two functions of one parameter that change the file system at the path that is their first argument.

// says is one thing a rule states.
type says func(*c.Entry)

// of are the rules of the functions names, each of params parameters: every operand that has a role is stated.
func of(names string, params uint8, source string, all ...says) []c.Entry {
	var out []c.Entry
	for _, name := range strings.Fields(names) {
		e := c.Entry{Summary: &c.Summary{Params: params}, Source: source, RolesComplete: true}
		for _, s := range all {
			s(&e)
		}
		if len(e.Roles) == 0 {
			e.RolesComplete = false
		}
		out = append(out, c.Rule(c.Fn(pkg, name), e))
	}
	return out
}

// under is the memory argument i points at.
func under(i uint8) c.Endpoint {
	e := c.Arg(i)
	e.Below = true
	return e
}

// has gives the call labels.
func has(labels ...model.LabelKind) says {
	return func(e *c.Entry) { e.Labels = append(e.Labels, labels...) }
}

// read and write give the call label, which reads or changes.
func read(label model.LabelKind) says {
	return func(e *c.Entry) { e.Labels, e.Access = append(e.Labels, label), append(e.Access, c.Read(label)) }
}

func write(label model.LabelKind) says {
	return func(e *c.Entry) { e.Labels, e.Access = append(e.Labels, label), append(e.Access, c.Write(label)) }
}

// opens is a file opened to be read or written, as the flags or the mode in argument i say.
func opens(i uint8) says {
	return func(e *c.Entry) {
		e.Labels, e.Access = append(e.Labels, model.LabelFile), append(e.Access, c.ByOpenMode(model.LabelFile, c.Arg(i), model.AccessInvalid))
	}
}

// texts are the roles whose operand is a text, or bytes, given by its address.
var texts = map[model.EffectRole]bool{model.EffectPath: true, model.EffectCommand: true, model.EffectCommandArg: true, model.EffectPattern: true,
	model.EffectHost: true, model.EffectData: true}

// operand is what the arguments at are to the effect.
func operand(role model.EffectRole, at ...uint8) says {
	return func(e *c.Entry) {
		for _, i := range at {
			e.Roles = append(e.Roles, c.OperandRole{Role: role, At: c.Arg(i), Pointed: texts[role]})
		}
	}
}

// more: the function takes any number of arguments from its last parameter on. A role of that parameter is stated last and holds for all.
func more(e *c.Entry) {
	e.Summary.Variadic = true
	n := len(e.Roles)
	e.RolesVariadic = n > 0 && e.Roles[n-1].At.Index == e.Summary.Params-1 && e.Roles[n-1].Role != model.EffectFormat
}

// status: the call gives a number the library makes (0, -1, a descriptor), and nothing of what it is given reaches it.
func status(e *c.Entry) {
	e.Summary.NResults, e.Summary.Complete = 1, true
	e.Summary.Results = append(e.Summary.Results, c.Result{Slot: 0, Nil: c.NilNever})
}

// nothing: the call gives no value.
func nothing(e *c.Entry) { e.Summary.Complete = true }

// made: the call gives a pointer to something the library makes, or NULL.
func made(e *c.Entry) {
	e.Summary.NResults, e.Summary.Complete = 1, true
	e.Summary.Results = append(e.Summary.Results, c.Result{Slot: 0, Fresh: true, Nil: c.NilMaybe})
}

// gives: the call gives argument i back, or NULL.
func gives(i uint8) says {
	return func(e *c.Entry) {
		a := c.Arg(i)
		e.Summary.NResults, e.Summary.Complete = 1, true
		e.Summary.Results = append(e.Summary.Results, c.Result{Slot: 0, Alias: &a, Nil: c.NilMaybe})
	}
}

// partial: not all the call writes, or gives, is stated.
func partial(e *c.Entry) { e.Summary.Complete = false }

// fills: the call writes the memory arguments at point at, from nothing it is given.
func fills(at ...uint8) says {
	return func(e *c.Entry) {
		for _, i := range at {
			e.Summary.Writes = append(e.Summary.Writes, under(i))
		}
	}
}

// brings: what the arguments at point at holds, after the call, what comes from source.
func brings(source model.InputSource, at ...uint8) says {
	return func(e *c.Entry) {
		for _, i := range at {
			e.Summary.Externals = append(e.Summary.Externals, c.External{To: under(i), Source: source})
		}
	}
}

// answers: the value the call gives, and what it points at, comes from source.
func answers(source model.InputSource) says {
	return func(e *c.Entry) {
		e.Summary.NResults = 1
		e.Summary.Externals = append(e.Summary.Externals, c.External{To: c.Res(0), Source: source})
	}
}

// goes: what the arguments from hold, and what they point at, goes into to.
func goes(to c.Endpoint, from ...uint8) says {
	return func(e *c.Entry) {
		for _, i := range from {
			e.Summary.Flows = append(e.Summary.Flows, c.Flow{From: c.Arg(i), To: to, How: c.HowDerived}, c.Flow{From: under(i), To: to, How: c.HowDerived})
		}
	}
}

// within: the call gives a pointer into what argument i points at, or NULL.
func within(i uint8) says {
	return func(e *c.Entry) {
		e.Summary.NResults = 1
		e.Summary.Flows = append(e.Summary.Flows, c.Flow{From: c.Arg(i), To: c.Res(0), How: c.HowDerived})
		e.Summary.Results = append(e.Summary.Results, c.Result{Slot: 0, Nil: c.NilMaybe})
	}
}
