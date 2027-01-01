package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// dateGetters compute a number or a string from the date's time value.
var dateGetters = []string{"getTime", "valueOf", "getFullYear", "getMonth", "getDate", "getDay", "getHours", "getMinutes",
	"getSeconds", "getMilliseconds", "getTimezoneOffset", "getUTCFullYear", "getUTCMonth", "getUTCDate", "getUTCDay",
	"getUTCHours", "getUTCMinutes", "getUTCSeconds", "getUTCMilliseconds", "toString",
	"toDateString", "toTimeString", "toUTCString", "toLocaleString", "toLocaleDateString", "toLocaleTimeString"}

// dateSetters write the date's time value from their arguments.
var dateSetters = []string{"setTime", "setFullYear", "setMonth", "setDate", "setHours", "setMinutes", "setSeconds",
	"setMilliseconds", "setUTCFullYear", "setUTCMonth", "setUTCDate", "setUTCHours", "setUTCMinutes", "setUTCSeconds",
	"setUTCMilliseconds"}

func dateRegexpEntries() []c.Entry {
	var out []c.Entry
	for _, name := range dateGetters {
		out = append(out, c.Rule(m("Date", name), s.Pure(2, s.Self).Entry()))
	}
	// toISOString throws RangeError for an invalid date; toJSON is null for one (§21.4.4.36, .37)
	out = append(out, c.Rule(m("Date", "toISOString"), s.Pure(0, s.Self).Throws().Entry()),
		c.Rule(m("Date", "toJSON"), s.Pure(1, s.Self).Maybe().Entry()))
	for _, name := range dateSetters {
		out = append(out, c.Rule(m("Date", name), s.Sig(4).DeriveInto(s.Self, s.A0, s.A1, s.A2, s.A3).Entry()))
	}
	return append(out,
		// new Date() reads the clock; new Date(v) computes from v. A label holds for every call, so the clock
		// read is stated on the constructor and Date.now; the reader tells the forms apart by the argument count.
		c.Rule(ctor("Date"), s.Sig(7).Variadic().Void().DeriveInto(s.Self, s.A0).Label(model.LabelTimeRead).Entry()),
		c.Rule(g("Date"), s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead).Entry()), // Date() is the current time as a string
		c.Rule(m("DateConstructor", "now"), s.Sig(0).External(s.R0, model.InputClock).Label(model.LabelTimeRead).Entry()),
		c.Rule(m("DateConstructor", "parse"), s.Pure(1, s.A0).Entry()),
		c.Rule(m("DateConstructor", "UTC"), s.Pure(7, s.A0).Variadic().Entry()),
		// a regular expression keeps its pattern and its lastIndex state
		c.Rule(ctor("RegExp"), s.Sig(2).Void().DeriveInto(s.Self, s.A0, s.A1).Throws().Entry()),
		// RegExp(re) without new is re itself when re is a RegExp whose constructor is RegExp and flags are
		// undefined (§22.2.4.1 step 4.b); otherwise a new expression of the pattern
		c.Rule(g("RegExp"), s.Sig(2).Copy(s.A0).Derive(s.A0, s.A1).Throws().Entry()),
		c.Rule(m("RegExp", "exec"), s.Sig(1).Fresh().Maybe().DeriveInto(s.R0.Elem(), s.A0).Clears(s.Self).Entry()),
		c.Rule(m("RegExp", "test"), s.Test(1).Clears(s.Self).Entry()),
		c.Rule(m("RegExp", "toString"), s.Pure(0, s.Self).Entry()),
	)
}

// errorClasses are the Error constructors whose message and options.cause land on the new error.
var errorClasses = []string{"Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError", "EvalError", "URIError"}

func errorEntries() []c.Entry {
	var out []c.Entry
	for _, name := range errorClasses {
		out = append(out,
			c.Rule(ctor(name), s.Sig(2).Void().Into(s.Self.At("message"), s.A0).Into(s.Self.At("cause"), s.A1.At("cause")).Entry()),
			// calling an Error class without new constructs too
			c.Rule(g(name), s.Sig(2).Fresh().Into(s.R0.At("message"), s.A0).Into(s.R0.At("cause"), s.A1.At("cause")).Entry()))
	}
	return append(out,
		c.Rule(ctor("AggregateError"), s.Sig(3).Void().Into(s.Self.At("errors").Elem(), s.A0.Elem()).Into(s.Self.At("message"), s.A1).
			Into(s.Self.At("cause"), s.A2.At("cause")).Entry()),
		c.Rule(m("ErrorConstructor", "captureStackTrace"), s.Sig(2).Void().Clears(s.A0.At("stack")).Entry()),
		c.Rule(m("Error", "toString"), s.Pure(0, s.Self.At("name"), s.Self.At("message")).Entry()),
		// a symbol is a fresh value; Symbol.for returns the registry's symbol for the key
		c.Rule(g("Symbol"), s.Sig(1).Fresh().Entry()),
		c.Rule(m("SymbolConstructor", "for"), s.Sig(1).Entry()),
		c.Rule(m("SymbolConstructor", "keyFor"), s.Sig(1).Maybe().Entry()),
	)
}

// reflectEntries: Reflect's operations and Function.prototype's call, apply and bind call or wrap a function.
func reflectEntries() []c.Entry {
	return []c.Entry{
		c.Rule(m("Reflect", "apply"), s.Sig(3).Calls(c.Callback{Function: s.A0, When: c.WhenNow, This: s.T(c.Pass(s.A1)), Rest: s.P(s.A2.Elem()), Results: s.Ret(s.P(s.R0))}).Entry()),
		// construct(C, args) runs C's constructor on a new object: what it writes is C's, not stated here
		c.Rule(m("Reflect", "construct"), s.Sig(3).Fresh().Open().Calls(c.Callback{Function: s.A0, When: c.WhenNow, Rest: s.P(s.A1.Elem())}).Entry()),
		c.Rule(m("Reflect", "get"), s.Sig(3).Copy(s.A0.Elem()).Maybe().Entry()),
		c.Rule(m("Reflect", "set"), s.Sig(4).Into(s.A0.Elem(), s.A2).Convert(s.A0.Keys(), s.A1).Throws().Entry()),
		c.Rule(m("Reflect", "has"), s.Test(2).Entry()),
		c.Rule(m("Reflect", "ownKeys"), s.Sig(1).Fresh().Into(s.R0.Elem(), s.A0.Keys()).Entry()),
		c.Rule(m("Reflect", "deleteProperty"), s.Test(2).Clears(s.A0.Elem()).Entry()),
		c.Rule(m("Reflect", "defineProperty"), s.Test(3).DeriveInto(s.A0.Elem(), s.A2.Elem()).Open().Entry()),
		c.Rule(m("Reflect", "getPrototypeOf"), s.Pure(1, s.A0).Maybe().Entry()),
		c.Rule(m("Reflect", "setPrototypeOf"), s.Test(2).Open().Entry()),
		c.Rule(m("Function", "call"), s.Sig(2).Variadic().Calls(c.Callback{Function: s.Self, When: c.WhenNow, This: s.T(c.Pass(s.A0)), Rest: s.P(s.A1), Results: s.Ret(s.P(s.R0))}).Entry()),
		c.Rule(m("Function", "apply"), s.Sig(2).Calls(c.Callback{Function: s.Self, When: c.WhenNow, This: s.T(c.Pass(s.A0)), Rest: s.P(s.A1.Elem()), Results: s.Ret(s.P(s.R0))}).Entry()),
		// bind returns a new function that calls the receiver with this = argument 0 and the bound arguments first
		c.Rule(m("Function", "bind"), s.Sig(2).Variadic().Fresh().Derive(s.Self, s.A0, s.A1).Entry()),
	}
}

// codeEntries are the globals that make a program of a text (ECMA-262 §19.2.1 eval(x), §20.2.1.1 Function(...parameterArgs, bodyArg):
// every argument is source text, the names of the parameters too), and the dynamic import (§13.3.10), whose argument names the module that
// is run. What the code does and gives is its own: none is complete. A module named by a fixed text is the program's own choice, as one
// that an import statement names: it has no such effect.
func codeEntries() []c.Entry {
	made := func(callee c.Callee, of *s.S) c.Entry {
		e := of.Variadic().Open().Throws().Label(model.LabelProcExec).Role(model.EffectCode, s.A0).Entry()
		e.RolesVariadic = true
		return c.Rule(callee, e)
	}
	loads := s.Sig(2).Fresh().Open().Label(model.LabelProcExec).Role(model.EffectModule, s.A0).Entry()
	loads.Where = &c.LabelsWhere{At: c.Arg(0), Fixed: true}
	return []c.Entry{
		c.Rule(g("eval"), s.Sig(1).Maybe().Open().Throws().Label(model.LabelProcExec).Role(model.EffectCode, s.A0).Entry()),
		made(ctor("Function"), s.Sig(1).Void()), made(g("Function"), s.Sig(1).Fresh()),
		c.Rule(g("import"), loads),
	}
}
