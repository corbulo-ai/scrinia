package ecma

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	s "github.com/corbulo-ai/scrinia/internal/catalog/js/shape"
)

// Promise members (inventory S16) and PromiseConstructor statics (S39, the joins). A promise's fulfilled value is
// its Elem part, its rejection reason its Rejected part.
var promiseProto = []s.Row{
	s.R("then", func() *s.S { return s.Then(2, 0, 1) }),
	s.R("catch", func() *s.S { return s.Then(1, s.None, 0) }),
	s.R("finally", s.Finally),
}

var promiseStatic = []s.Row{
	s.R("all", func() *s.S { return s.Combinator(s.JoinAll) }),
	s.R("allSettled", func() *s.S { return s.Combinator(s.JoinSettled) }),
	s.R("race", func() *s.S { return s.Combinator(s.JoinRace) }),
	s.R("any", func() *s.S { return s.Combinator(s.JoinAny) }),
	// resolve(v): v itself when v is a native promise of this constructor (§27.2.4.7 PromiseResolve), else a new
	// promise fulfilled with v; a thenable is adopted: its then is called later and its settlement is the promise's
	s.R("resolve", func() *s.S {
		return s.Sig(1).Copy(s.A0).Into(s.R0.Elem(), s.A0, s.A0.Elem()).Into(s.R0.Rejected(), s.A0.Rejected()).
			Calls(c.Callback{Function: s.A0.At("then"), When: c.WhenLater, Params: []c.Passed{c.Made(), c.Made()}})
	}),
	s.R("reject", func() *s.S { return s.Sig(1).Fresh().Into(s.R0.Rejected(), s.A0) }),
	// withResolvers returns {promise, resolve, reject}, not a promise (old known-wrong #9)
	s.R("withResolvers", func() *s.S { return s.Sig(0).Fresh().Open() }),
	// try(f, ...args) calls f now with args; its result (awaited) fulfils, its throw rejects
	s.R("try", func() *s.S {
		return s.Sig(2).Variadic().Fresh().Calls(c.Callback{Function: s.A0, When: c.WhenNow, Rest: s.P(s.A1), Results: s.Ret(s.P(s.R0.Elem())), Awaited: true}).Catches()
	}),
}

func promiseEntries() []c.Entry {
	out := append(rules(promiseProto, "Promise"), rules(promiseStatic, "PromiseConstructor")...)
	out = append(out, promiseProto[0].Rule(m("PromiseLike", "then"))) // lib.es5 PromiseLike declares then only
	// new Promise(executor) calls the executor now with (resolve, reject), functions the constructor makes: what a
	// call of resolve passes is the promise's fulfilled value, what a call of reject passes its rejection (§27.2.1.3
	// CreateResolvingFunctions). What the executor throws rejects the promise (§27.2.3.1 step 10: the abrupt
	// completion calls reject).
	rejected := s.Self.Rejected()
	return append(out, c.Rule(ctor("Promise"), s.Sig(1).Void().
		Calls(c.Callback{Function: s.A0, When: c.WhenNow, Params: []c.Passed{c.SetterInto(s.Self.Elem()), c.SetterInto(rejected)},
			Rejects: &rejected}).Catches().Entry()))
}
