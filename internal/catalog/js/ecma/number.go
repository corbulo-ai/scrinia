package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Global functions: conversions and URI codecs compute their result from argument 0.
var globalFns = []s.Row{
	s.R("parseInt", func() *s.S { return s.Pure(2, s.A0) }),
	s.R("parseFloat", func() *s.S { return s.Pure(1, s.A0) }),
	s.R("Number", func() *s.S { return s.Pure(1, s.A0) }),
	s.R("Boolean", func() *s.S { return s.Test(1) }),
	s.R("BigInt", func() *s.S { return s.Pure(1, s.A0).Throws() }),
	s.R("isNaN", func() *s.S { return s.Test(1) }),
	s.R("isFinite", func() *s.S { return s.Test(1) }),
	s.R("encodeURIComponent", func() *s.S { return s.Pure(1, s.A0).Throws() }),
	s.R("encodeURI", func() *s.S { return s.Pure(1, s.A0).Throws() }),
	s.R("decodeURIComponent", func() *s.S { return s.Pure(1, s.A0).Throws() }),
	s.R("decodeURI", func() *s.S { return s.Pure(1, s.A0).Throws() }),
	s.R("escape", func() *s.S { return s.Pure(1, s.A0) }),
	s.R("unescape", func() *s.S { return s.Pure(1, s.A0) }),
}

// NumberConstructor statics and Number members.
var numberStatic = []s.Row{
	s.R("isNaN", func() *s.S { return s.Test(1) }),
	s.R("isFinite", func() *s.S { return s.Test(1) }),
	s.R("isInteger", func() *s.S { return s.Test(1) }),
	s.R("isSafeInteger", func() *s.S { return s.Test(1) }),
	s.R("parseInt", func() *s.S { return s.Pure(2, s.A0) }),
	s.R("parseFloat", func() *s.S { return s.Pure(1, s.A0) }),
}

var numberProto = []s.Row{
	s.R("toFixed", func() *s.S { return s.Pure(1, s.Self).Throws() }),
	s.R("toPrecision", func() *s.S { return s.Pure(1, s.Self).Throws() }),
	s.R("toExponential", func() *s.S { return s.Pure(1, s.Self).Throws() }),
	s.R("toString", func() *s.S { return s.Pure(1, s.Self).Throws() }),
	s.R("toLocaleString", func() *s.S { return s.Pure(2, s.Self) }),
	s.R("valueOf", func() *s.S { return s.Sig(0).Copy(s.Self) }),
}

// mathDerived are the Math functions computing their result from their arguments.
var mathDerived = []string{"abs", "acos", "acosh", "asin", "asinh", "atan", "atan2", "atanh", "cbrt", "ceil", "clz32", "cos",
	"cosh", "exp", "expm1", "floor", "fround", "hypot", "imul", "log", "log10", "log1p", "log2", "pow", "round", "sign", "sin",
	"sinh", "sqrt", "tan", "tanh", "trunc"}

func numberEntries() []c.Entry {
	out := []c.Entry{}
	for _, r := range globalFns {
		out = append(out, r.Rule(g(r.Name)))
	}
	out = append(out, rules(numberStatic, "NumberConstructor")...)
	out = append(out, rules(numberProto, "Number")...)
	for _, name := range mathDerived {
		out = append(out, c.Rule(m("Math", name), s.Pure(2, s.A0, s.A1).Variadic().
			Deterministic(det("math."+name, "Math."+name+" returns a Number computed from ToNumber of its arguments alone")).Entry()))
	}
	// max and min return ToNumber of one of their arguments, NaN, or an infinity for none
	out = append(out,
		c.Rule(m("Math", "max"), s.Sig(1).Variadic().Derive(s.A0).Entry()),
		c.Rule(m("Math", "min"), s.Sig(1).Variadic().Derive(s.A0).Entry()),
		c.Rule(m("Math", "random"), s.Sig(0).External(s.R0, model.InputRandom).Label(model.LabelRandomRead).Entry()),
	)
	return out
}

// jsonEntries: JSON.parse and JSON.stringify (inventory S01): codecs whose result is computed from argument 0; a
// reviver or a replacer function is called per member with (key, value) and its result replaces the value.
func jsonEntries() []c.Entry {
	member := func(fn c.Endpoint, this c.Passed, args ...c.Passed) c.Callback {
		return c.Callback{Function: fn, When: c.WhenEach, This: s.T(this), Params: args, Results: s.Ret(s.P(s.R0)), If: c.Arity(fn, c.FormFunction)}
	}
	text := c.PassDerived(s.A0)
	return []c.Entry{
		// parse's value is computed from the text: null for "null", a primitive for a scalar text (not a fresh
		// object); its keys and member values too, and the reviver receives them
		c.Rule(m("JSON", "parse"), s.Sig(2).Maybe().Derive(s.A0).DeriveInto(s.R0.Elem(), s.A0).DeriveInto(s.R0.Keys(), s.A0).
			Calls(member(s.A1, text, text, text)).Label(model.LabelCodec).Throws().Entry()),
		// stringify's result is absent for undefined, a function or a symbol; it throws on cycles and BigInt
		c.Rule(m("JSON", "stringify"), s.Sig(3).Derive(s.A0, s.A0.Elem(), s.A0.Keys(), s.A2).Maybe().
			Calls(member(s.A1, c.PassDerived(s.A0), c.PassDerived(s.A0.Keys()), c.PassDerived(s.A0.Elem()))).Label(model.LabelCodec).Throws().Entry()),
	}
}
